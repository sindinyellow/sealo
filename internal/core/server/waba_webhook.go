package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/wa"
	"github.com/sindinyellow/sealo/internal/model"
)

func generateVerifyToken() string {
	rnd := make([]byte, 8)
	_, _ = rand.Read(rnd)
	return "sealo_verify_" + hex.EncodeToString(rnd)
}

// checkWABA24hWindow enforces the 24h Meta Customer Service Window strictly on waba_api channels.
// Personal QR channels (both shared_main and bound_private) have ZERO 24h window restrictions.
func (s *Server) checkWABA24hWindow(contactID uint, ch model.WAChannel) (open bool, remSec int64, hasInbound bool) {
	return inbox.CheckWABA24hWindow(s.db, contactID, ch)
}

func (s *Server) verifyAndActivateWABAChannel(ctx context.Context, ch *model.WAChannel) error {
	if ch.DeviceNote != "SIMULATED" && (strings.TrimSpace(ch.WABAPhoneNumberID) == "" || strings.TrimSpace(ch.WABAAccessToken) == "") {
		return errors.New("请先填写官方 Cloud API 的 Phone Number ID 与 Access Token")
	}

	if strings.TrimSpace(ch.ProxyURL) != "" {
		if err := wa.ProbeProxy(ctx, ch.ProxyURL, 5*time.Second); err != nil {
			s.pipeline.HandleCircuitTripped(ch.ID, err.Error())
			return err
		}
	}

	displayPhone, _, err := wa.VerifyWABAChannel(ctx, *ch)
	if err != nil {
		ch.Status = model.ChannelStatusOffline
		_ = s.db.Model(ch).Update("status", model.ChannelStatusOffline).Error
		return err
	}

	ch.Status = model.ChannelStatusOnline
	ch.CircuitState = model.CircuitClosed
	ch.CircuitReason = ""
	if displayPhone != "" && strings.TrimSpace(ch.Phone) == "" {
		ch.Phone = displayPhone
	}
	if strings.TrimSpace(ch.JID) == "" && strings.TrimSpace(ch.Phone) != "" {
		if digits, dErr := wa.NormalizeRecipientDigits(ch.Phone); dErr == nil {
			ch.JID = digits + "@s.whatsapp.net"
		}
	}

	if err := s.db.Save(ch).Error; err != nil {
		return err
	}
	ch.PopulateAdminWABAView()
	s.hub.BroadcastAdmins("channel.updated", *ch)
	return nil
}

func (s *Server) handleVerifyWABAWebhook(c *gin.Context) {
	mode := strings.TrimSpace(c.Query("hub.mode"))
	token := strings.TrimSpace(c.Query("hub.verify_token"))
	challenge := c.Query("hub.challenge")

	if mode != "subscribe" || token == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "webhook verify token mismatch"})
		return
	}

	var ch model.WAChannel
	if err := s.db.Where("channel_type = ? AND waba_verify_token = ?", model.ChannelTypeWABAAPI, token).
		Limit(1).
		Find(&ch).Error; err != nil || ch.ID == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "webhook verify token mismatch"})
		return
	}

	c.String(http.StatusOK, challenge)
}

type wabaWebhookPayload struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				MessagingProduct string `json:"messaging_product"`
				Metadata         struct {
					DisplayPhoneNumber string `json:"display_phone_number"`
					PhoneNumberID      string `json:"phone_number_id"`
				} `json:"metadata"`
				Contacts []struct {
					WaID    string `json:"wa_id"`
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
				} `json:"contacts"`
				Messages []struct {
					From      string `json:"from"`
					ID        string `json:"id"`
					Timestamp string `json:"timestamp"`
					Type      string `json:"type"`
					Text      *struct {
						Body string `json:"body"`
					} `json:"text"`
					Image *struct {
						ID      string `json:"id"`
						Caption string `json:"caption"`
					} `json:"image"`
					Video *struct {
						ID      string `json:"id"`
						Caption string `json:"caption"`
					} `json:"video"`
					Audio *struct {
						ID string `json:"id"`
					} `json:"audio"`
					Document *struct {
						ID       string `json:"id"`
						Caption  string `json:"caption"`
						Filename string `json:"filename"`
					} `json:"document"`
					Sticker *struct {
						ID       string `json:"id"`
						MimeType string `json:"mime_type"`
						Animated bool   `json:"animated"`
					} `json:"sticker"`
					Reaction *struct {
						MessageID string `json:"message_id"`
						Emoji     string `json:"emoji"`
					} `json:"reaction"`
					Button *struct {
						Text string `json:"text"`
					} `json:"button"`
					Interactive *struct {
						ButtonReply *struct {
							Title string `json:"title"`
						} `json:"button_reply"`
						ListReply *struct {
							Title string `json:"title"`
						} `json:"list_reply"`
					} `json:"interactive"`
				} `json:"messages"`
				Statuses []struct {
					ID     string `json:"id"`
					Status string `json:"status"`
				} `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

func verifyHubSignature256(secret string, rawBody []byte, headerVal string) bool {
	trimmed := strings.TrimSpace(headerVal)
	if !strings.HasPrefix(strings.ToLower(trimmed), "sha256=") {
		return false
	}
	sigHex := strings.TrimSpace(trimmed[7:])
	gotMAC, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(rawBody)
	expectedMAC := mac.Sum(nil)
	return hmac.Equal(gotMAC, expectedMAC)
}

func parseUnixTimestampString(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now()
	}
	sec, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || sec <= 0 {
		return time.Now()
	}
	return time.Unix(sec, 0)
}

func (s *Server) handleReceiveWABAWebhook(c *gin.Context) {
	rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 4<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法读取 Webhook 请求体"})
		return
	}

	var payload wabaWebhookPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Webhook JSON 格式无效"})
		return
	}

	sigHeader := c.GetHeader("X-Hub-Signature-256")

	for _, entry := range payload.Entry {
		for _, chg := range entry.Changes {
			val := chg.Value
			if chg.Field != "messages" && val.MessagingProduct != "whatsapp" {
				continue
			}

			var ch model.WAChannel
			if pid := strings.TrimSpace(val.Metadata.PhoneNumberID); pid != "" {
				_ = s.db.Where("channel_type = ? AND waba_phone_number_id = ?", model.ChannelTypeWABAAPI, pid).
					Limit(1).
					Find(&ch).Error
			}
			if ch.ID == 0 && strings.TrimSpace(entry.ID) != "" {
				_ = s.db.Where("channel_type = ? AND waba_business_id = ?", model.ChannelTypeWABAAPI, strings.TrimSpace(entry.ID)).
					Limit(1).
					Find(&ch).Error
			}
			if ch.ID == 0 {
				continue
			}

			if secret := strings.TrimSpace(ch.WABAAppSecret); secret != "" {
				if !verifyHubSignature256(secret, rawBody, sigHeader) {
					c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid X-Hub-Signature-256"})
					return
				}
			}

			if ch.Status != model.ChannelStatusOnline {
				_ = s.db.Model(&ch).Updates(map[string]any{
					"status":        model.ChannelStatusOnline,
					"circuit_state": model.CircuitClosed,
				}).Error
				ch.Status = model.ChannelStatusOnline
			}

			pushNames := make(map[string]string, len(val.Contacts))
			for _, ct := range val.Contacts {
				if ct.WaID != "" && strings.TrimSpace(ct.Profile.Name) != "" {
					pushNames[ct.WaID] = strings.TrimSpace(ct.Profile.Name)
				}
			}

			for _, m := range val.Messages {
				digits, dErr := wa.NormalizeRecipientDigits(m.From)
				if dErr != nil {
					continue
				}
				pnJID := digits + "@s.whatsapp.net"
				msgTypeKey := strings.ToLower(strings.TrimSpace(m.Type))
				if msgTypeKey == "reaction" {
					if m.Reaction != nil && strings.TrimSpace(m.Reaction.MessageID) != "" {
						actorName := strings.TrimSpace(pushNames[m.From])
						if actorName == "" {
							actorName = "+" + digits
						}
						_, _ = s.pipeline.HandleInboundReaction(inbox.InboundReactionInput{
							ChannelID:     ch.ID,
							TargetWAMsgID: strings.TrimSpace(m.Reaction.MessageID),
							ChatJID:       pnJID,
							ActorKey:      "customer",
							ActorName:     actorName,
							FromMe:        false,
							Emoji:         strings.TrimSpace(m.Reaction.Emoji),
							Timestamp:     parseUnixTimestampString(m.Timestamp),
						})
					}
					continue
				}

				msgType := "text"
				content := ""
				mediaURL := ""

				switch msgTypeKey {
				case "text":
					if m.Text != nil {
						content = m.Text.Body
					}
				case "image":
					msgType = "image"
					if m.Image != nil {
						content = strings.TrimSpace(m.Image.Caption)
						if content == "" {
							content = "[图片]"
						}
						if u, dlErr := wa.DownloadWABAMediaToStore(c.Request.Context(), ch, m.Image.ID, s.mediaStore, ".jpg"); dlErr == nil {
							mediaURL = u
						}
					}
				case "sticker":
					msgType = "sticker"
					content = "[贴纸表情]"
					if m.Sticker != nil && strings.TrimSpace(m.Sticker.ID) != "" {
						if u, dlErr := wa.DownloadWABAMediaToStore(c.Request.Context(), ch, m.Sticker.ID, s.mediaStore, ".webp"); dlErr == nil {
							mediaURL = u
						}
					}
				case "video":
					msgType = "video"
					if m.Video != nil {
						content = strings.TrimSpace(m.Video.Caption)
						if content == "" {
							content = "[视频消息]"
						}
						if u, dlErr := wa.DownloadWABAMediaToStore(c.Request.Context(), ch, m.Video.ID, s.mediaStore, ".mp4"); dlErr == nil {
							mediaURL = u
						}
					}
				case "document":
					msgType = "document"
					if m.Document != nil {
						fname := strings.TrimSpace(m.Document.Filename)
						capTxt := strings.TrimSpace(m.Document.Caption)
						if fname != "" && capTxt != "" {
							content = fname + "\n" + capTxt
						} else if fname != "" {
							content = fname
						} else if capTxt != "" {
							content = capTxt
						} else {
							content = "[文件]"
						}
						ext := filepath.Ext(fname)
						if ext == "" {
							ext = ".bin"
						}
						if u, dlErr := wa.DownloadWABAMediaToStore(c.Request.Context(), ch, m.Document.ID, s.mediaStore, ext); dlErr == nil {
							mediaURL = u
						}
					}
				case "audio", "voice":
					msgType = "audio"
					content = "[语音消息]"
					if m.Audio != nil && strings.TrimSpace(m.Audio.ID) != "" {
						if u, dlErr := wa.DownloadWABAMediaToStore(c.Request.Context(), ch, m.Audio.ID, s.mediaStore, ".ogg"); dlErr == nil {
							mediaURL = u
						}
					}
				case "button":
					if m.Button != nil {
						content = strings.TrimSpace(m.Button.Text)
					}
				case "interactive":
					if m.Interactive != nil {
						if m.Interactive.ButtonReply != nil {
							content = strings.TrimSpace(m.Interactive.ButtonReply.Title)
						} else if m.Interactive.ListReply != nil {
							content = strings.TrimSpace(m.Interactive.ListReply.Title)
						}
					}
				}
				if strings.TrimSpace(content) == "" {
					content = fmt.Sprintf("[官方API %s 消息]", m.Type)
				}

				_, _, _ = s.pipeline.IngestMessage(inbox.IngestMsgInput{
					ChannelID: ch.ID,
					WAMsgID:   strings.TrimSpace(m.ID),
					PNJID:     pnJID,
					PushName:  pushNames[m.From],
					Direction: "in",
					Source:    "customer",
					MsgType:   msgType,
					Content:   content,
					MediaURL:  mediaURL,
					SentAt:    parseUnixTimestampString(m.Timestamp),
				})
			}

			for _, st := range val.Statuses {
				ack := strings.ToLower(strings.TrimSpace(st.Status))
				if st.ID != "" && (ack == "sent" || ack == "delivered" || ack == "read") {
					s.pipeline.HandleReceipt(ch.ID, []string{st.ID}, ack)
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"received": true})
}
