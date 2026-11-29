package wa

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/sindinyellow/sealo/internal/core/storage"
	"github.com/sindinyellow/sealo/internal/model"
)

// DefaultWABABaseURL points to Meta's official WhatsApp Cloud Graph API endpoint.
const DefaultWABABaseURL = "https://graph.facebook.com/v21.0"

// ResolveWABABaseURL trims trailing slashes and falls back to Meta's default Graph API v21.0 endpoint.
func ResolveWABABaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return DefaultWABABaseURL
	}
	return trimmed
}

// NormalizeRecipientDigits converts a JID or phone string into Meta-compatible E.164 digits without "+".
func NormalizeRecipientDigits(targetJIDOrPhone string) (string, error) {
	raw := strings.TrimSpace(targetJIDOrPhone)
	if strings.HasSuffix(strings.ToLower(raw), "@lid") {
		return "", errors.New("官方 Cloud API 需要客户真实手机号，当前仅有隐私 LID 标识")
	}
	if idx := strings.Index(raw, "@"); idx >= 0 {
		raw = raw[:idx]
	}
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if digits == "" {
		return "", errors.New("无效的客户手机号，无法通过官方 Cloud API 发送")
	}
	return digits, nil
}

func buildWABAHTTPClient(ctx context.Context, ch model.WAChannel) (*http.Client, error) {
	if ch.CircuitState == model.CircuitTripped {
		return nil, fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止直连发出请求", ch.CircuitReason)
	}
	if strings.TrimSpace(ch.ProxyURL) != "" {
		if err := ProbeProxy(ctx, ch.ProxyURL, 5*time.Second); err != nil {
			return nil, err
		}
	}
	_, mediaClient, err := BuildChannelHTTPClients(ch.ProxyURL)
	if err != nil {
		return nil, err
	}
	return mediaClient, nil
}

type graphAPIErrorResp struct {
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

func parseGraphAPIError(statusCode int, body []byte) error {
	var errResp graphAPIErrorResp
	if json.Unmarshal(body, &errResp) == nil && strings.TrimSpace(errResp.Error.Message) != "" {
		return fmt.Errorf("Meta Cloud API 错误 (%d): %s", statusCode, errResp.Error.Message)
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 220 {
		snippet = snippet[:220]
	}
	if snippet == "" {
		snippet = http.StatusText(statusCode)
	}
	return fmt.Errorf("Meta Cloud API 请求失败 (%d): %s", statusCode, snippet)
}

// VerifyWABAChannel verifies official Cloud API credentials via GET /{phone_number_id}.
func VerifyWABAChannel(ctx context.Context, ch model.WAChannel) (displayPhone string, verifiedName string, err error) {
	if ch.DeviceNote == "SIMULATED" {
		return ch.Phone, ch.Name, nil
	}
	phoneID := strings.TrimSpace(ch.WABAPhoneNumberID)
	token := strings.TrimSpace(ch.WABAAccessToken)
	if phoneID == "" || token == "" {
		return "", "", errors.New("请填写官方 Cloud API 的 Phone Number ID 与 Permanent Access Token")
	}

	client, err := buildWABAHTTPClient(ctx, ch)
	if err != nil {
		return "", "", err
	}

	endpoint := fmt.Sprintf("%s/%s?fields=display_phone_number,verified_name", ResolveWABABaseURL(ch.WABABaseURL), phoneID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("请求 Meta Cloud API 失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", parseGraphAPIError(resp.StatusCode, body)
	}

	var parsed struct {
		DisplayPhoneNumber string `json:"display_phone_number"`
		VerifiedName       string `json:"verified_name"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", "", fmt.Errorf("解析 Meta 响应失败: %w", err)
	}
	return strings.TrimSpace(parsed.DisplayPhoneNumber), strings.TrimSpace(parsed.VerifiedName), nil
}

// SendWABAText dispatches a text message via Meta WhatsApp Cloud Graph API.
func SendWABAText(ctx context.Context, ch model.WAChannel, targetJIDOrPhone string, text string) (string, error) {
	if ch.CircuitState == model.CircuitTripped {
		return "", fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止发出消息以防暴露原生 IP", ch.CircuitReason)
	}
	if ch.DeviceNote == "SIMULATED" {
		return fmt.Sprintf("WABA-SIM-OUT-%d", time.Now().UnixNano()), nil
	}

	phoneID := strings.TrimSpace(ch.WABAPhoneNumberID)
	token := strings.TrimSpace(ch.WABAAccessToken)
	if phoneID == "" || token == "" {
		return "", errors.New("官方 Cloud API 通道尚未配置 Phone Number ID 或 Access Token")
	}

	toDigits, err := NormalizeRecipientDigits(targetJIDOrPhone)
	if err != nil {
		return "", err
	}

	client, err := buildWABAHTTPClient(ctx, ch)
	if err != nil {
		return "", err
	}

	payload := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                toDigits,
		"type":              "text",
		"text": map[string]any{
			"preview_url": false,
			"body":        text,
		},
	}
	rawBody, _ := json.Marshal(payload)

	endpoint := fmt.Sprintf("%s/%s/messages", ResolveWABABaseURL(ch.WABABaseURL), phoneID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("发送官方 Cloud API 文本失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", parseGraphAPIError(resp.StatusCode, respBytes)
	}

	var parsed struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(respBytes, &parsed)
	if len(parsed.Messages) > 0 && parsed.Messages[0].ID != "" {
		return parsed.Messages[0].ID, nil
	}
	return fmt.Sprintf("WABA-OUT-%d", time.Now().UnixNano()), nil
}

// SendWABAReaction dispatches or removes a message reaction via Meta WhatsApp Cloud Graph API.
func SendWABAReaction(ctx context.Context, ch model.WAChannel, targetJIDOrPhone string, targetWAMsgID string, emoji string) (string, error) {
	if ch.CircuitState == model.CircuitTripped {
		return "", fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止发出消息以防暴露原生 IP", ch.CircuitReason)
	}
	if ch.DeviceNote == model.DeviceNoteSandboxLab {
		return fmt.Sprintf("WABA-SIM-REACT-%d", time.Now().UnixNano()), nil
	}

	phoneID := strings.TrimSpace(ch.WABAPhoneNumberID)
	token := strings.TrimSpace(ch.WABAAccessToken)
	if phoneID == "" || token == "" {
		return "", errors.New("官方 Cloud API 通道尚未配置 Phone Number ID 或 Access Token")
	}

	toDigits, err := NormalizeRecipientDigits(targetJIDOrPhone)
	if err != nil {
		return "", err
	}

	client, err := buildWABAHTTPClient(ctx, ch)
	if err != nil {
		return "", err
	}

	payload := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                toDigits,
		"type":              "reaction",
		"reaction": map[string]any{
			"message_id": strings.TrimSpace(targetWAMsgID),
			"emoji":      emoji,
		},
	}
	rawBody, _ := json.Marshal(payload)

	endpoint := fmt.Sprintf("%s/%s/messages", ResolveWABABaseURL(ch.WABABaseURL), phoneID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("发送官方 Cloud API 表情回应失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", parseGraphAPIError(resp.StatusCode, respBytes)
	}

	var parsed struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(respBytes, &parsed)
	if len(parsed.Messages) > 0 && parsed.Messages[0].ID != "" {
		return parsed.Messages[0].ID, nil
	}
	return fmt.Sprintf("WABA-REACT-%d", time.Now().UnixNano()), nil
}

const (
	wabaMaxNativeImageBytes = 5 << 20  // Meta Cloud API native image limit: 5 MB
	wabaMaxNativeAVBytes    = 16 << 20 // Meta Cloud API native video/audio limit: 16 MB
)

func resolveWABAEffectiveMediaType(requestedType, mimeType string, sizeBytes int) string {
	mt := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch requestedType {
	case "image":
		if sizeBytes <= wabaMaxNativeImageBytes && (mt == "image/jpeg" || mt == "image/png" || mt == "image/webp") {
			return "image"
		}
		return "document"
	case "video":
		if sizeBytes <= wabaMaxNativeAVBytes && (mt == "video/mp4" || mt == "video/3gpp") {
			return "video"
		}
		return "document"
	case "audio":
		if sizeBytes <= wabaMaxNativeAVBytes && (mt == "audio/aac" || mt == "audio/mp4" || mt == "audio/mpeg" || mt == "audio/amr" || mt == "audio/ogg") {
			return "audio"
		}
		return "document"
	default:
		return "document"
	}
}

func dispatchWABAMediaMessage(
	ctx context.Context,
	client *http.Client,
	baseURL, phoneID, token, toDigits, mediaID, msgMediaType, safeName, caption string,
) (msgID string, statusCode int, err error) {
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                toDigits,
	}
	trimmedCap := strings.TrimSpace(caption)
	switch msgMediaType {
	case "image":
		imgObj := map[string]any{"id": mediaID}
		if trimmedCap != "" {
			imgObj["caption"] = trimmedCap
		}
		payload["type"] = "image"
		payload["image"] = imgObj
	case "video":
		vidObj := map[string]any{"id": mediaID}
		if trimmedCap != "" {
			vidObj["caption"] = trimmedCap
		}
		payload["type"] = "video"
		payload["video"] = vidObj
	case "audio":
		payload["type"] = "audio"
		payload["audio"] = map[string]any{"id": mediaID}
	default:
		docObj := map[string]any{
			"id":       mediaID,
			"filename": safeName,
		}
		if trimmedCap != "" {
			docObj["caption"] = trimmedCap
		}
		payload["type"] = "document"
		payload["document"] = docObj
	}

	msgBytes, _ := json.Marshal(payload)
	msgEndpoint := fmt.Sprintf("%s/%s/messages", baseURL, phoneID)
	msgReq, err := http.NewRequestWithContext(ctx, http.MethodPost, msgEndpoint, bytes.NewReader(msgBytes))
	if err != nil {
		return "", 0, err
	}
	msgReq.Header.Set("Authorization", "Bearer "+token)
	msgReq.Header.Set("Content-Type", "application/json")

	msgResp, err := client.Do(msgReq)
	if err != nil {
		return "", 0, fmt.Errorf("发送官方 Cloud API 附件消息失败: %w", err)
	}
	defer msgResp.Body.Close()
	msgRespBytes, _ := io.ReadAll(io.LimitReader(msgResp.Body, 1<<20))
	if msgResp.StatusCode < 200 || msgResp.StatusCode >= 300 {
		return "", msgResp.StatusCode, parseGraphAPIError(msgResp.StatusCode, msgRespBytes)
	}

	var msgParsed struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(msgRespBytes, &msgParsed)
	if len(msgParsed.Messages) > 0 && msgParsed.Messages[0].ID != "" {
		return msgParsed.Messages[0].ID, msgResp.StatusCode, nil
	}
	return fmt.Sprintf("WABA-MEDIA-OUT-%d", time.Now().UnixNano()), msgResp.StatusCode, nil
}

// SendWABAMedia uploads media to Meta Graph API and dispatches an image, video, audio, or document message (with document fallback).
func SendWABAMedia(ctx context.Context, ch model.WAChannel, targetJIDOrPhone, mediaType, mimeType, fileName string, fileBytes []byte, caption string) (string, string, error) {
	if ch.CircuitState == model.CircuitTripped {
		return "", "", fmt.Errorf("该通道代理已触发硬熔断保护 (%s)，禁止发出消息以防暴露原生 IP", ch.CircuitReason)
	}
	if ch.DeviceNote == "SIMULATED" {
		return fmt.Sprintf("WABA-SIM-MEDIA-%d", time.Now().UnixNano()), mediaType, nil
	}

	phoneID := strings.TrimSpace(ch.WABAPhoneNumberID)
	token := strings.TrimSpace(ch.WABAAccessToken)
	if phoneID == "" || token == "" {
		return "", "", errors.New("官方 Cloud API 通道尚未配置 Phone Number ID 或 Access Token")
	}

	toDigits, err := NormalizeRecipientDigits(targetJIDOrPhone)
	if err != nil {
		return "", "", err
	}

	client, err := buildWABAHTTPClient(ctx, ch)
	if err != nil {
		return "", "", err
	}

	baseURL := ResolveWABABaseURL(ch.WABABaseURL)
	effectiveType := resolveWABAEffectiveMediaType(mediaType, mimeType, len(fileBytes))

	// Step 1: Upload binary media to /{phone_number_id}/media
	var formBuf bytes.Buffer
	mw := multipart.NewWriter(&formBuf)
	_ = mw.WriteField("messaging_product", "whatsapp")
	if strings.TrimSpace(mimeType) != "" {
		_ = mw.WriteField("type", mimeType)
	}
	partHdr := make(textproto.MIMEHeader)
	safeName := strings.ReplaceAll(strings.TrimSpace(fileName), `"`, "_")
	if safeName == "" {
		safeName = "attachment"
	}
	partHdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, safeName))
	if strings.TrimSpace(mimeType) != "" {
		partHdr.Set("Content-Type", mimeType)
	} else {
		partHdr.Set("Content-Type", "application/octet-stream")
	}
	fw, err := mw.CreatePart(partHdr)
	if err != nil {
		return "", "", err
	}
	if _, err := fw.Write(fileBytes); err != nil {
		return "", "", err
	}
	if err := mw.Close(); err != nil {
		return "", "", err
	}

	upEndpoint := fmt.Sprintf("%s/%s/media", baseURL, phoneID)
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, upEndpoint, &formBuf)
	if err != nil {
		return "", "", err
	}
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())

	upResp, err := client.Do(upReq)
	if err != nil {
		return "", "", fmt.Errorf("上传附件到 Meta Cloud API 失败: %w", err)
	}
	upBody, _ := io.ReadAll(io.LimitReader(upResp.Body, 1<<20))
	_ = upResp.Body.Close()
	if upResp.StatusCode < 200 || upResp.StatusCode >= 300 {
		return "", "", parseGraphAPIError(upResp.StatusCode, upBody)
	}

	var upParsed struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(upBody, &upParsed); err != nil || strings.TrimSpace(upParsed.ID) == "" {
		return "", "", errors.New("Meta 媒体上传成功但未返回 media id")
	}

	// Step 2: Send media message referencing uploaded media id (fallback to document on 4xx Graph error)
	msgID, statusCode, sendErr := dispatchWABAMediaMessage(ctx, client, baseURL, phoneID, token, toDigits, upParsed.ID, effectiveType, safeName, caption)
	if sendErr != nil && effectiveType != "document" && statusCode >= 400 && statusCode < 500 {
		if docMsgID, _, docErr := dispatchWABAMediaMessage(ctx, client, baseURL, phoneID, token, toDigits, upParsed.ID, "document", safeName, caption); docErr == nil {
			return docMsgID, "document", nil
		}
	}
	if sendErr != nil {
		return "", "", sendErr
	}
	if effectiveType == "audio" && strings.TrimSpace(caption) != "" {
		_, _ = SendWABAText(ctx, ch, targetJIDOrPhone, strings.TrimSpace(caption))
	}
	return msgID, effectiveType, nil
}

// DownloadWABAMedia fetches a media URL from Meta Graph API by media ID and archives it in mediaDir.
func DownloadWABAMedia(ctx context.Context, ch model.WAChannel, mediaID, mediaDir, fallbackExt string) (string, error) {
	if strings.TrimSpace(mediaDir) == "" {
		return "", errors.New("skip")
	}
	return DownloadWABAMediaToStore(ctx, ch, mediaID, storage.NewMediaStore(mediaDir, nil), fallbackExt)
}

// DownloadWABAMediaToStore fetches a media URL from Meta Graph API by media ID and archives it via MediaStore (Aliyun OSS or local disk).
func DownloadWABAMediaToStore(ctx context.Context, ch model.WAChannel, mediaID string, store *storage.MediaStore, fallbackExt string) (string, error) {
	if strings.TrimSpace(mediaID) == "" || store == nil || strings.TrimSpace(ch.WABAAccessToken) == "" {
		return "", errors.New("skip")
	}
	client, err := buildWABAHTTPClient(ctx, ch)
	if err != nil {
		return "", err
	}

	token := strings.TrimSpace(ch.WABAAccessToken)
	metaEndpoint := fmt.Sprintf("%s/%s", ResolveWABABaseURL(ch.WABABaseURL), strings.TrimSpace(mediaID))
	metaReq, err := http.NewRequestWithContext(ctx, http.MethodGet, metaEndpoint, nil)
	if err != nil {
		return "", err
	}
	metaReq.Header.Set("Authorization", "Bearer "+token)

	metaResp, err := client.Do(metaReq)
	if err != nil {
		return "", err
	}
	metaBody, _ := io.ReadAll(io.LimitReader(metaResp.Body, 1<<20))
	_ = metaResp.Body.Close()
	if metaResp.StatusCode < 200 || metaResp.StatusCode >= 300 {
		return "", parseGraphAPIError(metaResp.StatusCode, metaBody)
	}

	var metaParsed struct {
		URL      string `json:"url"`
		MimeType string `json:"mime_type"`
	}
	if err := json.Unmarshal(metaBody, &metaParsed); err != nil || strings.TrimSpace(metaParsed.URL) == "" {
		return "", errors.New("Meta 媒体元信息缺少下载链接")
	}

	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, metaParsed.URL, nil)
	if err != nil {
		return "", err
	}
	dlReq.Header.Set("Authorization", "Bearer "+token)
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return "", err
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		return "", fmt.Errorf("下载 Meta 媒体失败 (%d)", dlResp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(dlResp.Body, 105<<20))
	if err != nil || len(data) == 0 {
		return "", errors.New("下载媒体内容为空")
	}

	ext := fallbackExt
	if exts, err := mime.ExtensionsByType(metaParsed.MimeType); err == nil && len(exts) > 0 {
		ext = exts[0]
	}
	if ext == "" {
		ext = ".bin"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}

	rnd := make([]byte, 8)
	_, _ = rand.Read(rnd)
	storedName := fmt.Sprintf("in_waba_%s_%s%s", time.Now().Format("20060102"), hex.EncodeToString(rnd), ext)
	return store.Save(ctx, storedName, data, metaParsed.MimeType)
}
