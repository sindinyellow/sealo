package model

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Role constants for RBAC & DataScope.
const (
	RoleAdmin   = "admin"
	RoleManager = "manager" // Reserved for P2 multi-department tree
	RoleAgent   = "agent"
)

// Lead qualification & value tier constants (客户价值分层 / 洗单定性).
const (
	QualUnprocessed = "unprocessed" // 未定级 / 常规新进线
	QualKey         = "key"         // 重点客户
	QualValid       = "valid"       // 有效客户
	QualNurture     = "nurture"     // 待培育
	QualInvalid     = "invalid"     // 无效线索
	QualPending     = "pending"     // 历史兼容枚举（自动平滑归并至 nurture 待培育）
)

// NormalizeQualStatus normalizes lead qualification/tier status to one of the 5 supported values.
func NormalizeQualStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case QualKey:
		return QualKey
	case QualValid:
		return QualValid
	case QualNurture, QualPending:
		return QualNurture
	case QualInvalid:
		return QualInvalid
	default:
		return QualUnprocessed
	}
}

// QualStatusLabel returns the Chinese display label for a qualification/tier status.
func QualStatusLabel(raw string) string {
	switch NormalizeQualStatus(raw) {
	case QualKey:
		return "重点"
	case QualValid:
		return "有效"
	case QualNurture:
		return "待培育"
	case QualInvalid:
		return "无效"
	default:
		return "未定级"
	}
}

// Channel types & sharing modes.
const (
	ChannelTypePersonalQR = "personal_qr"
	ChannelTypeWABAAPI    = "waba_api"

	ShareModeMain    = "shared_main"   // 公司公共主号（多人共聊轮询派单）
	ShareModePrivate = "bound_private" // 员工强制绑定跟进私号

	CircuitClosed  = "closed"  // 正常连通
	CircuitTripped = "tripped" // 代理异常硬熔断（严禁回退原生机房IP）

	ChannelStatusQRWait  = "qr_wait"
	ChannelStatusOnline  = "online"
	ChannelStatusOffline = "offline"
	ChannelStatusKicked  = "kicked"
)

// User represents a company member (Admin / Manager / Agent).
type User struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	Username        string     `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash    string     `gorm:"size:255;not null" json:"-"`
	DisplayName     string     `gorm:"size:100;not null" json:"display_name"`
	Role            string     `gorm:"size:24;index;not null;default:agent" json:"role"`
	GroupName       string     `gorm:"size:64;not null;default:''" json:"group_name"`
	DeptID          *uint      `gorm:"index" json:"dept_id"`
	WeComUserID     string     `gorm:"column:wecom_userid;size:128;index" json:"wecom_userid,omitempty"`
	AvatarURL       string     `gorm:"size:512" json:"avatar_url"`
	HasCustomAvatar bool       `gorm:"-" json:"has_custom_avatar,omitempty"`
	IsActive        bool       `gorm:"not null;default:true" json:"is_active"`
	LastLoginAt     *time.Time `json:"last_login_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// WAChannel represents a connected messaging channel (WhatsApp QR or Official Cloud API).
type WAChannel struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	Name                string    `gorm:"size:100;not null" json:"name"`
	ChannelType         string    `gorm:"size:32;not null;default:personal_qr" json:"channel_type"`
	ShareMode           string    `gorm:"size:32;not null;default:shared_main" json:"share_mode"`
	OwnerUserID         *uint     `gorm:"index" json:"owner_user_id"`
	JID                 string    `gorm:"column:jid;size:128;index" json:"jid"`
	Phone               string    `gorm:"size:32;index" json:"phone"`
	ProxyURL            string    `gorm:"size:512" json:"proxy_url"`
	CircuitState        string    `gorm:"size:24;not null;default:closed" json:"circuit_state"`
	CircuitReason       string    `gorm:"size:255" json:"circuit_reason"`
	Status              string    `gorm:"size:24;not null;default:qr_wait" json:"status"`
	DeviceNote          string    `gorm:"size:255" json:"device_note"`
	AvatarURL           string    `gorm:"size:512" json:"avatar_url"`
	WABAPhoneNumberID   string    `gorm:"size:64;index" json:"waba_phone_number_id"`
	WABABusinessID      string    `gorm:"size:64" json:"waba_business_id"`
	WABAAccessToken     string    `gorm:"size:1024" json:"-"`
	WABAVerifyToken     string    `gorm:"size:128;index" json:"-"`
	WABAAppSecret       string    `gorm:"size:256" json:"-"`
	WABABaseURL         string    `gorm:"size:255" json:"waba_base_url"`
	HasWABAToken        bool      `gorm:"-" json:"has_waba_token"`
	HasWABAAppSecret    bool      `gorm:"-" json:"has_waba_app_secret"`
	WABATokenPreview    string    `gorm:"-" json:"waba_token_preview,omitempty"`
	WABAVerifyTokenView string    `gorm:"-" json:"waba_verify_token,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// AfterFind populates transient boolean flags indicating whether WABA credentials are present without leaking secrets.
func (ch *WAChannel) AfterFind(_ *gorm.DB) error {
	ch.HasWABAToken = strings.TrimSpace(ch.WABAAccessToken) != ""
	ch.HasWABAAppSecret = strings.TrimSpace(ch.WABAAppSecret) != ""
	return nil
}

// PopulateAdminWABAView populates admin-only masked token preview and verify token fields.
func (ch *WAChannel) PopulateAdminWABAView() {
	tok := strings.TrimSpace(ch.WABAAccessToken)
	ch.HasWABAToken = tok != ""
	ch.HasWABAAppSecret = strings.TrimSpace(ch.WABAAppSecret) != ""
	ch.WABAVerifyTokenView = strings.TrimSpace(ch.WABAVerifyToken)
	if tok == "" {
		ch.WABATokenPreview = ""
		return
	}
	if len(tok) > 8 {
		ch.WABATokenPreview = tok[:4] + "****" + tok[len(tok)-4:]
	} else {
		ch.WABATokenPreview = "****"
	}
}

// Contact represents a unified overseas customer profile (or WhatsApp group chat) across channels.
type Contact struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	IsGroup              bool       `gorm:"index;not null;default:false" json:"is_group"`
	GroupJID             string     `gorm:"column:group_jid;size:128;index" json:"group_jid,omitempty"`
	GroupTopic           string     `gorm:"size:512" json:"group_topic,omitempty"`
	MemberCount          int        `gorm:"not null;default:0" json:"member_count,omitempty"`
	DisplayName          string     `gorm:"size:128;not null" json:"display_name"`
	PrimaryPhone         string     `gorm:"size:32;index" json:"primary_phone"`
	Email                string     `gorm:"size:128" json:"email"`
	CountryCode          string     `gorm:"size:12" json:"country_code"`
	Timezone             string     `gorm:"size:64" json:"timezone"`
	AvatarURL            string     `gorm:"size:512" json:"avatar_url"`
	OwnerUserID          *uint      `gorm:"index" json:"owner_user_id"`
	FirstSourceChannelID *uint      `gorm:"index" json:"first_source_channel_id"`
	Stage                string     `gorm:"size:48;index;not null;default:following" json:"stage"`       // 自定义跟进阶段字典 key
	QualStatus           string     `gorm:"size:24;index;not null;default:unprocessed" json:"qual_status"` // unprocessed | key | valid | nurture | invalid
	PreferredLang        string     `gorm:"size:64" json:"preferred_lang"`                                 // 人工记忆的发送目标语言（__RAW__ 表示原文直发，空表示自动识别）
	AITakeover           bool       `gorm:"not null;default:false" json:"ai_takeover"`
	IsPinned             bool       `gorm:"index;not null;default:false" json:"is_pinned"`
	IsCRMArchived        bool       `gorm:"index;not null;default:false" json:"is_crm_archived"`
	CRMArchivedAt        *time.Time `json:"crm_archived_at,omitempty"`
	CRMArchivedBy        *uint      `gorm:"index" json:"crm_archived_by,omitempty"`
	IsPersonalIgnored    bool       `gorm:"not null;default:false" json:"is_personal_ignored"` // 历史兼容字段（企业业务号默认全量同步）
	TagsJSON             string     `gorm:"type:text" json:"-"`
	Tags                 []string   `gorm:"-" json:"tags"`
	Notes                string     `gorm:"type:text" json:"notes"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// ContactFollowUp stores manual follow-up notes, internal team whispers, and system ownership/stage transitions.
type ContactFollowUp struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ContactID    uint      `gorm:"index;not null" json:"contact_id"`
	AuthorUserID *uint     `gorm:"index" json:"author_user_id"`
	AuthorName   string    `gorm:"size:100" json:"author_name"`
	EntryType    string    `gorm:"size:24;not null;default:manual" json:"entry_type"` // manual | whisper | system
	Content      string    `gorm:"type:text;not null" json:"content"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
}

// ContactCollaborator stores explicit seat collaborators granted shared visibility & reply access to a group chat.
type ContactCollaborator struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ContactID     uint      `gorm:"uniqueIndex:idx_contact_collab_user;not null" json:"contact_id"`
	UserID        uint      `gorm:"uniqueIndex:idx_contact_collab_user;index;not null" json:"user_id"`
	AddedByUserID *uint     `gorm:"index" json:"added_by_user_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// NormalizeTags trims, deduplicates, and caps customer business tags.
func NormalizeTags(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		clean := strings.TrimSpace(item)
		if clean == "" {
			continue
		}
		runes := []rune(clean)
		if len(runes) > 28 {
			clean = string(runes[:28])
		}
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func (c *Contact) BeforeSave(_ *gorm.DB) error {
	if c.Tags != nil {
		norm := NormalizeTags(c.Tags)
		c.Tags = norm
		b, err := json.Marshal(norm)
		if err == nil {
			c.TagsJSON = string(b)
		}
	} else if strings.TrimSpace(c.TagsJSON) == "" {
		c.TagsJSON = "[]"
		c.Tags = []string{}
	}
	return nil
}

func (c *Contact) AfterFind(_ *gorm.DB) error {
	if strings.TrimSpace(c.TagsJSON) == "" {
		c.Tags = []string{}
	} else {
		var parsed []string
		if err := json.Unmarshal([]byte(c.TagsJSON), &parsed); err != nil {
			c.Tags = []string{}
		} else {
			c.Tags = NormalizeTags(parsed)
		}
	}
	return nil
}

// ContactIdentity maps multiple WhatsApp channel identifiers (Phone JID, Privacy LID, WhatsApp Group JID) to one Contact.
type ContactIdentity struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ContactID uint      `gorm:"index;not null" json:"contact_id"`
	IDType    string    `gorm:"size:24;not null" json:"id_type"` // pn_jid / lid_jid / wa_group
	IDValue   string    `gorm:"size:128;uniqueIndex;not null" json:"id_value"`
	RawPhone  string    `gorm:"size:32;index" json:"raw_phone"`
	Extra     string    `gorm:"size:128" json:"extra"`
	CreatedAt time.Time `json:"created_at"`
}

// Conversation represents a chat session between one channel and one Contact.
type Conversation struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	ContactID      uint       `gorm:"uniqueIndex:idx_contact_channel;not null" json:"contact_id"`
	ChannelID      uint       `gorm:"uniqueIndex:idx_contact_channel;not null" json:"channel_id"`
	AssignedUserID *uint      `gorm:"index" json:"assigned_user_id"`
	UnreadCount    int        `gorm:"not null;default:0" json:"unread_count"`
	LastMsgPreview string     `gorm:"size:512" json:"last_msg_preview"`
	LastMsgAt      *time.Time `gorm:"index" json:"last_msg_at"`
	Status         string     `gorm:"size:24;not null;default:open" json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// MessageReaction represents a single emoji reaction from the team or a customer on a chat message.
type MessageReaction struct {
	ActorKey  string `json:"actor_key"`            // "self" | "customer" | "peer:<jid>"
	ActorName string `json:"actor_name,omitempty"` // 展示名称（坐席名 / 客户昵称 / 群成员名）
	FromMe    bool   `json:"from_me"`
	UserID    *uint  `json:"user_id,omitempty"`
	Emoji     string `json:"emoji"`
	UpdatedAt int64  `json:"updated_at"`
}

// UpsertMessageReaction inserts, updates, or removes (when emoji is empty) a reaction keyed by ActorKey.
func UpsertMessageReaction(existing []MessageReaction, item MessageReaction) []MessageReaction {
	actorKey := strings.TrimSpace(item.ActorKey)
	if actorKey == "" {
		return existing
	}
	emoji := strings.TrimSpace(item.Emoji)
	out := make([]MessageReaction, 0, len(existing)+1)
	replaced := false
	for _, cur := range existing {
		if strings.TrimSpace(cur.ActorKey) == actorKey {
			if emoji == "" {
				continue
			}
			cur.ActorKey = actorKey
			cur.ActorName = strings.TrimSpace(item.ActorName)
			cur.FromMe = item.FromMe
			cur.UserID = item.UserID
			cur.Emoji = emoji
			cur.UpdatedAt = item.UpdatedAt
			out = append(out, cur)
			replaced = true
			continue
		}
		out = append(out, cur)
	}
	if !replaced && emoji != "" && len(out) < 50 {
		item.ActorKey = actorKey
		item.ActorName = strings.TrimSpace(item.ActorName)
		item.Emoji = emoji
		out = append(out, item)
	}
	return out
}

// Message stores inbound/outbound chat records and serves as the anti-revoke blackbox.
type Message struct {
	ID              uint              `gorm:"primaryKey" json:"id"`
	ConversationID  uint              `gorm:"index;not null" json:"conversation_id"`
	ContactID       uint              `gorm:"index;not null" json:"contact_id"`
	ChannelID       uint              `gorm:"index;not null" json:"channel_id"`
	WAMsgID         string            `gorm:"column:wa_msg_id;size:128;index" json:"wa_msg_id"`
	Direction       string            `gorm:"size:12;not null" json:"direction"` // in / out
	Source          string            `gorm:"size:24;not null" json:"source"`    // customer / workbench / mobile_app / ai
	SenderUserID    *uint             `gorm:"index" json:"sender_user_id"`
	CopilotDraftID  *uint             `gorm:"column:copilot_draft_id;uniqueIndex" json:"copilot_draft_id,omitempty"`
	ParticipantName string            `gorm:"size:128" json:"participant_name,omitempty"`
	SenderPhone     string            `gorm:"size:32" json:"sender_phone,omitempty"`
	SenderJID       string            `gorm:"column:sender_jid;size:128" json:"sender_jid,omitempty"`
	MsgType         string            `gorm:"size:24;not null;default:text" json:"msg_type"` // text / image / video / audio / document / sticker / vcard / gap_marker
	Content         string            `gorm:"type:text" json:"content"`
	QuotePreview    string            `gorm:"size:512" json:"quote_preview,omitempty"`
	MediaURL        string            `gorm:"size:512" json:"media_url"`
	TranslatedText  string            `gorm:"type:text" json:"translated_text"`
	TargetLang      string            `gorm:"size:64" json:"target_lang"`
	AckStatus       string            `gorm:"size:24;not null;default:pending" json:"ack_status"` // pending / sent / delivered / read / blocked / failed
	UnreadCounted   bool              `gorm:"not null;default:false" json:"-"`
	IsRevoked       bool              `gorm:"index;not null;default:false" json:"is_revoked"`
	RevokedAt       *time.Time        `json:"revoked_at"`
	RiskFlag        string            `gorm:"size:64" json:"risk_flag"`
	ReactionsJSON   string            `gorm:"column:reactions_json;type:text" json:"-"`
	Reactions       []MessageReaction `gorm:"-" json:"reactions,omitempty"`
	SentAt          time.Time         `gorm:"index" json:"sent_at"`
	CreatedAt       time.Time         `json:"created_at"`
}

func (m *Message) BeforeSave(_ *gorm.DB) error {
	if m.Reactions != nil {
		b, err := json.Marshal(m.Reactions)
		if err == nil {
			m.ReactionsJSON = string(b)
		}
	} else if strings.TrimSpace(m.ReactionsJSON) == "" {
		m.ReactionsJSON = "[]"
	}
	return nil
}

func (m *Message) AfterFind(_ *gorm.DB) error {
	raw := strings.TrimSpace(m.ReactionsJSON)
	if raw == "" || raw == "[]" {
		m.Reactions = nil
		return nil
	}
	var parsed []MessageReaction
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || len(parsed) == 0 {
		m.Reactions = nil
		return nil
	}
	m.Reactions = parsed
	return nil
}

// PaymentWhitelist defines official corporate payment accounts and handles allowed in outbound chats.
type PaymentWhitelist struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Category  string    `gorm:"size:32;index;not null" json:"category"` // paypal_email / bank_account / domain / crypto_addr
	Pattern   string    `gorm:"size:255;not null" json:"pattern"`
	Label     string    `gorm:"size:100;not null" json:"label"`
	Enabled   bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RiskAlert records anti-poaching interceptions, mobile violations, and device disconnects.
type RiskAlert struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	Severity         string     `gorm:"size:16;index;not null" json:"severity"`   // critical / high / warn
	EventType        string     `gorm:"size:48;index;not null" json:"event_type"` // rogue_payment_blocked / mobile_rogue_payment / device_kicked / proxy_tripped / msg_revoked
	ChannelID        *uint      `gorm:"index" json:"channel_id"`
	ActorUserID      *uint      `gorm:"index" json:"actor_user_id"`
	ContactID        *uint      `gorm:"index" json:"contact_id"`
	MessageID        *uint      `gorm:"index" json:"message_id"`
	Summary          string     `gorm:"size:255;not null" json:"summary"`
	DetailJSON       string     `gorm:"type:text" json:"detail_json"`
	IsResolved       bool       `gorm:"index;not null;default:false" json:"is_resolved"`
	ResolvedByUserID *uint      `json:"resolved_by_user_id"`
	ResolvedAt       *time.Time `json:"resolved_at"`
	CreatedAt        time.Time  `gorm:"index" json:"created_at"`
}

// External real-time alert notifier provider constants.
const (
	NotifierWeCom    = "wecom"
	NotifierFeishu   = "feishu"
	NotifierDingTalk = "dingtalk"
	NotifierWebhook  = "webhook"
)

// AlertNotifier stores external real-time notification destinations for RiskAlerts.
type AlertNotifier struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	Name              string     `gorm:"size:100;not null" json:"name"`
	Provider          string     `gorm:"size:24;index;not null" json:"provider"`
	WebhookURL        string     `gorm:"size:1024" json:"-"`
	Secret            string     `gorm:"size:256" json:"-"`
	ProxyURL          string     `gorm:"size:512" json:"proxy_url"`
	MinSeverity       string     `gorm:"size:16;not null;default:high" json:"min_severity"` // critical | high | all
	Enabled           bool       `gorm:"not null;default:true" json:"enabled"`
	LastSentAt        *time.Time `json:"last_sent_at,omitempty"`
	LastStatus        string     `gorm:"size:24" json:"last_status,omitempty"` // ok | error | ""
	LastError         string     `gorm:"size:255" json:"last_error,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	HasWebhookURL     bool       `gorm:"-" json:"has_webhook_url"`
	WebhookURLPreview string     `gorm:"-" json:"webhook_url_preview,omitempty"`
	HasSecret         bool       `gorm:"-" json:"has_secret"`
	SecretPreview     string     `gorm:"-" json:"secret_preview,omitempty"`
}

// AfterFind populates transient existence flags without exposing raw credentials.
func (n *AlertNotifier) AfterFind(_ *gorm.DB) error {
	n.HasWebhookURL = strings.TrimSpace(n.WebhookURL) != ""
	n.HasSecret = strings.TrimSpace(n.Secret) != ""
	return nil
}

// PopulateAdminView populates admin-only masked previews of webhook URLs and secrets.
func (n *AlertNotifier) PopulateAdminView() {
	n.HasWebhookURL = strings.TrimSpace(n.WebhookURL) != ""
	n.HasSecret = strings.TrimSpace(n.Secret) != ""
	n.WebhookURLPreview = maskWebhookURLPreview(n.WebhookURL)
	n.SecretPreview = maskTokenPreview(n.Secret)
}

func maskTokenPreview(raw string) string {
	tok := strings.TrimSpace(raw)
	if tok == "" {
		return ""
	}
	if len(tok) > 8 {
		return tok[:4] + "****" + tok[len(tok)-4:]
	}
	return "****"
}

func maskWebhookURLPreview(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return maskTokenPreview(trimmed)
	}
	if strings.Trim(u.Path, "/") == "" && u.RawQuery == "" {
		return u.Scheme + "://" + u.Host
	}
	clean := strings.TrimRight(trimmed, "/")
	tail := ""
	if len(clean) >= 4 {
		tail = clean[len(clean)-4:]
	}
	return u.Scheme + "://" + u.Host + "/.../****" + tail
}

// RoutingRule configures inbound lead assignment for shared main channels.
type RoutingRule struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	ChannelID         uint      `gorm:"uniqueIndex;not null" json:"channel_id"`
	Strategy          string    `gorm:"size:32;not null;default:round_robin" json:"strategy"`
	MemberUserIDsJSON string    `gorm:"type:text;not null" json:"member_user_ids_json"`
	CursorIndex       int       `gorm:"not null;default:0" json:"cursor_index"`
	Enabled           bool      `gorm:"not null;default:true" json:"enabled"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// SystemSetting stores key-value global settings (company name, masking toggle, AI keys).
type SystemSetting struct {
	Key       string    `gorm:"primaryKey;size:128" json:"key"`
	ValueJSON string    `gorm:"type:text;not null" json:"value_json"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Well-known SystemSetting keys.
const (
	SettingCompanyName       = "company_name"
	SettingInitialized       = "system_initialized"
	SettingMaskContactAgent  = "mask_contact_for_agent"
	SettingOutboundTranslate = "outbound_translate_mode" // "preview" | "direct"
	SettingAIConfig          = "ai_config"
	SettingStageDictionary   = "stage_dictionary_json"
	SettingTagDictionary     = "tag_dictionary_json"
	SettingLangDictionary    = "lang_dictionary_json"
	SettingEnableSandboxSim     = "enable_sandbox_sim"          // "true" | "false" (default false)
	SettingOSSConfig            = "oss_config"                  // JSON: Aliyun OSS storage configuration
	SettingMigrationValuePoolsV2 = "migration_v2_value_pools_done"
	SettingMigrationKnowledgeV1  = "migration_v1_knowledge_items_done"

	// OutboundLangRaw marks sending message text verbatim without AI translation.
	OutboundLangRaw = "__RAW__"
)

const DeviceNoteSandboxLab = "SIMULATED"

// IsSandboxSimChannel returns true ONLY for channels generated by the built-in Simulation Lab
// (e.g. "🏢 模拟·官网总机主号" / "📱 模拟·业务员绑定私号"), preserving generic unit-test mock channels.
func IsSandboxSimChannel(ch WAChannel) bool {
	if ch.DeviceNote != DeviceNoteSandboxLab {
		return false
	}
	return strings.Contains(ch.Name, "模拟·") ||
		ch.JID == "8613800000001@s.whatsapp.net" ||
		ch.JID == "8613900000002@s.whatsapp.net" ||
		ch.Phone == "+8613800000001" ||
		ch.Phone == "+8613900000002"
}

// StageDictItem defines a customizable customer follow-up funnel stage.
type StageDictItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Color     string `json:"color"`    // blue | indigo | cyan | emerald | amber | rose | violet | slate
	Category  string `json:"category"` // active | won | lost
	SortOrder int    `json:"sort_order"`
	IsDefault bool   `json:"is_default"`
}

// TagDictItem defines a customizable quick customer preset tag.
type TagDictItem struct {
	Label     string `json:"label"`
	Color     string `json:"color"` // blue | indigo | cyan | emerald | amber | rose | violet | slate
	SortOrder int    `json:"sort_order"`
}

// NormalizeDictColor ensures color belongs to the 8 supported semantic tokens.
func NormalizeDictColor(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "blue", "indigo", "cyan", "emerald", "amber", "rose", "violet", "slate":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "blue"
	}
}

// NormalizeStageCategory ensures category belongs to active / won / lost for accurate funnel analytics.
func NormalizeStageCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "won":
		return "won"
	case "lost":
		return "lost"
	default:
		return "active"
	}
}

// DefaultStageDictionary returns the out-of-the-box B2B foreign-trade pipeline dictionary.
// Keys "following", "won", "lost" preserve 100% compatibility with existing contact rows.
func DefaultStageDictionary() []StageDictItem {
	return []StageDictItem{
		{Key: "following", Label: "新询盘沟通", Color: "blue", Category: "active", SortOrder: 1, IsDefault: true},
		{Key: "quoted", Label: "已报价 / 发PI", Color: "indigo", Category: "active", SortOrder: 2, IsDefault: false},
		{Key: "sampling", Label: "寄样测试中", Color: "amber", Category: "active", SortOrder: 3, IsDefault: false},
		{Key: "negotiating", Label: "高意向逼单", Color: "violet", Category: "active", SortOrder: 4, IsDefault: false},
		{Key: "won", Label: "已成交锁单", Color: "emerald", Category: "won", SortOrder: 5, IsDefault: false},
		{Key: "lost", Label: "暂缓 / 待培育", Color: "slate", Category: "lost", SortOrder: 6, IsDefault: false},
	}
}

// DefaultTagDictionary returns the out-of-the-box universal customer value & attribute tags.
func DefaultTagDictionary() []TagDictItem {
	return []TagDictItem{
		{Label: "重点客户", Color: "rose", SortOrder: 1},
		{Label: "高意向", Color: "amber", SortOrder: 2},
		{Label: "老客复购", Color: "emerald", SortOrder: 3},
		{Label: "大额采购", Color: "violet", SortOrder: 4},
		{Label: "定制需求", Color: "blue", SortOrder: 5},
		{Label: "代理分销", Color: "cyan", SortOrder: 6},
		{Label: "价格敏感", Color: "indigo", SortOrder: 7},
		{Label: "待回访", Color: "slate", SortOrder: 8},
	}
}

// LoadStageDictionary reads the custom stage dictionary from SystemSetting or falls back to defaults.
func LoadStageDictionary(db *gorm.DB) []StageDictItem {
	if db == nil {
		return DefaultStageDictionary()
	}
	var st SystemSetting
	if err := db.Where("key = ?", SettingStageDictionary).Limit(1).Find(&st).Error; err != nil || strings.TrimSpace(st.ValueJSON) == "" {
		return DefaultStageDictionary()
	}
	var items []StageDictItem
	if err := json.Unmarshal([]byte(st.ValueJSON), &items); err != nil || len(items) == 0 {
		return DefaultStageDictionary()
	}
	hasDefault := false
	for i := range items {
		items[i].Color = NormalizeDictColor(items[i].Color)
		items[i].Category = NormalizeStageCategory(items[i].Category)
		if items[i].SortOrder == 0 {
			items[i].SortOrder = i + 1
		}
		if items[i].IsDefault {
			if hasDefault {
				items[i].IsDefault = false
			} else {
				hasDefault = true
			}
		}
	}
	if !hasDefault {
		items[0].IsDefault = true
	}
	return items
}

// DefaultStageKey returns the configured default stage key for newly created inbound contacts.
func DefaultStageKey(db *gorm.DB) string {
	stages := LoadStageDictionary(db)
	for _, s := range stages {
		if s.IsDefault && strings.TrimSpace(s.Key) != "" {
			return s.Key
		}
	}
	if len(stages) > 0 && strings.TrimSpace(stages[0].Key) != "" {
		return stages[0].Key
	}
	return "following"
}

// LoadTagDictionary reads the custom quick tag dictionary from SystemSetting or falls back to defaults.
func LoadTagDictionary(db *gorm.DB) []TagDictItem {
	if db == nil {
		return DefaultTagDictionary()
	}
	var st SystemSetting
	if err := db.Where("key = ?", SettingTagDictionary).Limit(1).Find(&st).Error; err != nil || strings.TrimSpace(st.ValueJSON) == "" {
		return DefaultTagDictionary()
	}
	var items []TagDictItem
	if err := json.Unmarshal([]byte(st.ValueJSON), &items); err != nil {
		return DefaultTagDictionary()
	}
	// Auto-upgrade untouched legacy 6-item preset template to the universal 8-item dictionary
	if len(items) == 6 && items[0].Label == "A类·C端" && items[5].Label == "工程定制" {
		_ = db.Delete(&SystemSetting{}, "key = ?", SettingTagDictionary).Error
		return DefaultTagDictionary()
	}
	for i := range items {
		items[i].Color = NormalizeDictColor(items[i].Color)
		if items[i].SortOrder == 0 {
			items[i].SortOrder = i + 1
		}
	}
	return items
}

// LangDictItem defines a configurable outbound translation language item stored as JSON in SystemSetting.
type LangDictItem struct {
	Code      string `json:"code"`       // 语言标识/指令名，例如 "English" / "Portuguese" / "波兰语"
	Label     string `json:"label"`      // 简短显示名，例如 "英语" / "葡语"
	IsDefault bool   `json:"is_default"` // 无法自动识别客户国家时的兜底默认翻译语言
	SortOrder int    `json:"sort_order"`
}

// DefaultLangDictionary provides common international trade outbound languages.
func DefaultLangDictionary() []LangDictItem {
	return []LangDictItem{
		{Code: "English", Label: "英语", IsDefault: true, SortOrder: 1},
		{Code: "Portuguese", Label: "葡语", SortOrder: 2},
		{Code: "Spanish", Label: "西语", SortOrder: 3},
		{Code: "Arabic", Label: "阿语", SortOrder: 4},
		{Code: "French", Label: "法语", SortOrder: 5},
		{Code: "German", Label: "德语", SortOrder: 6},
		{Code: "Russian", Label: "俄语", SortOrder: 7},
		{Code: "Japanese", Label: "日语", SortOrder: 8},
		{Code: "Korean", Label: "韩语", SortOrder: 9},
		{Code: "Italian", Label: "意语", SortOrder: 10},
		{Code: "Vietnamese", Label: "越语", SortOrder: 11},
		{Code: "Thai", Label: "泰语", SortOrder: 12},
		{Code: "Indonesian", Label: "印尼语", SortOrder: 13},
		{Code: "Turkish", Label: "土耳其语", SortOrder: 14},
	}
}

// LoadLangDictionary loads the customizable translation language dictionary from SystemSetting.
func LoadLangDictionary(db *gorm.DB) []LangDictItem {
	if db == nil {
		return DefaultLangDictionary()
	}
	var st SystemSetting
	if err := db.Where("key = ?", SettingLangDictionary).Limit(1).Find(&st).Error; err != nil || strings.TrimSpace(st.ValueJSON) == "" {
		return DefaultLangDictionary()
	}
	var items []LangDictItem
	if err := json.Unmarshal([]byte(st.ValueJSON), &items); err != nil || len(items) == 0 {
		return DefaultLangDictionary()
	}
	hasDefault := false
	for i := range items {
		items[i].Code = strings.TrimSpace(items[i].Code)
		items[i].Label = strings.TrimSpace(items[i].Label)
		if items[i].Code == "" {
			items[i].Code = items[i].Label
		}
		if items[i].Label == "" {
			items[i].Label = items[i].Code
		}
		if items[i].SortOrder == 0 {
			items[i].SortOrder = i + 1
		}
		if items[i].IsDefault {
			if hasDefault {
				items[i].IsDefault = false
			}
			hasDefault = true
		}
	}
	if !hasDefault && len(items) > 0 {
		items[0].IsDefault = true
	}
	return items
}

// DefaultLangCode returns the default target translation language code from the dictionary.
func DefaultLangCode(db *gorm.DB) string {
	for _, it := range LoadLangDictionary(db) {
		if it.IsDefault && strings.TrimSpace(it.Code) != "" {
			return it.Code
		}
	}
	return "English"
}

// AI Harness profile, entry channel, and draft status constants.
const (
	AIProfileCustomerAutoReply = "customer_auto_reply"
	AIProfileInternalCopilot   = "internal_copilot"

	AIEntryWhatsApp  = "whatsapp"
	AIEntryWorkbench = "workbench"
	AIEntryWeCom     = "wecom"
	AIEntryMCP       = "mcp"

	DraftStatusPending         = "pending"
	DraftStatusSending         = "sending"
	DraftStatusSent            = "sent"
	DraftStatusCancelled       = "cancelled"
	DraftStatusExpired         = "expired"
	DraftStatusFailed          = "failed"
	DraftStatusDeliveryUnknown = "delivery_unknown"
)

// AIRunLog stores an append-only audit trail of AI auto-reply and internal Copilot executions.
type AIRunLog struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	SessionKey    string    `gorm:"size:128;index;not null" json:"session_key"`
	Profile       string    `gorm:"size:32;index;not null" json:"profile"`
	EntryChannel  string    `gorm:"size:24;not null" json:"entry_channel"`
	ActorUserID   *uint     `gorm:"index" json:"actor_user_id,omitempty"`
	ContactID     *uint     `gorm:"index" json:"contact_id,omitempty"`
	ModelName     string    `gorm:"size:64" json:"model_name"`
	InputSummary  string    `gorm:"type:text" json:"input_summary"`
	SystemPrompt  string    `gorm:"type:text" json:"system_prompt,omitempty"`
	UserPrompt    string    `gorm:"type:text" json:"user_prompt,omitempty"`
	ToolCallsJSON string    `gorm:"type:text" json:"tool_calls_json,omitempty"`
	OutputSummary string    `gorm:"type:text" json:"output_summary"`
	Status        string    `gorm:"size:24;index;not null" json:"status"` // ok | handoff | blocked | draft_pending | error | demo_fallback
	DurationMs    int64     `json:"duration_ms"`
	CreatedAt     time.Time `gorm:"index" json:"created_at"`
}

// AIPendingDraft stores a bilingual outbound reply draft awaiting confirmation from an internal operator.
type AIPendingDraft struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	SessionKey    string    `gorm:"size:128;index;not null" json:"session_key"`
	UserID        uint      `gorm:"index;not null" json:"user_id"`
	ContactID     uint      `gorm:"index;not null" json:"contact_id"`
	ContactName   string    `gorm:"size:128" json:"contact_name"`
	ChannelID     uint      `gorm:"not null" json:"channel_id"`
	ChannelName   string    `gorm:"size:100" json:"channel_name"`
	TargetLang    string    `gorm:"size:64" json:"target_lang"`
	ChineseDraft  string    `gorm:"type:text;not null" json:"chinese_draft"`
	FinalText     string    `gorm:"type:text;not null" json:"final_text"`
	Status           string     `gorm:"size:24;index;not null;default:pending" json:"status"`
	SentMessageID    *uint      `json:"sent_message_id,omitempty"`
	SendingStartedAt *time.Time `json:"sending_started_at,omitempty"`
	DeliveryError    string     `gorm:"size:255" json:"delivery_error,omitempty"`
	ExpiresAt        time.Time  `gorm:"index" json:"expires_at"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// AICopilotMessage stores persistent multi-turn conversation items for the internal Copilot across workbench and WeCom.
type AICopilotMessage struct {
	ID            uint            `gorm:"primaryKey" json:"id"`
	SessionKey    string          `gorm:"size:128;index;not null" json:"session_key"`
	UserID        uint            `gorm:"index;not null" json:"user_id"`
	Role          string          `gorm:"size:16;not null" json:"role"` // user | assistant
	Content       string          `gorm:"type:text;not null" json:"content"`
	ToolCallsJSON string          `gorm:"type:text" json:"tool_calls_json,omitempty"`
	DraftID       *uint           `gorm:"index" json:"draft_id,omitempty"`
	Draft         *AIPendingDraft `gorm:"-" json:"draft,omitempty"`
	CreatedAt     time.Time       `gorm:"index" json:"created_at"`
}

// Knowledge Base constants for custom customer-service RAG.
const (
	KnowledgeTypeFAQ     = "faq"
	KnowledgeTypeArticle = "article"

	KnowledgeEmbedNone    = "none"
	KnowledgeEmbedPending = "pending"
	KnowledgeEmbedReady   = "ready"
	KnowledgeEmbedFailed  = "failed"
)

// KnowledgeCategory organizes enterprise customer-service knowledge items.
type KnowledgeCategory struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Color     string    `gorm:"size:24;not null;default:blue" json:"color"`
	SortOrder int       `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// KnowledgeItem stores an enterprise FAQ pair or knowledge article for hybrid RAG retrieval.
type KnowledgeItem struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	ItemType        string     `gorm:"size:24;index;not null;default:faq" json:"item_type"`
	Category        string     `gorm:"size:64;index;not null;default:产品与规格" json:"category"`
	Title           string     `gorm:"size:255;not null" json:"title"`
	Aliases         string     `gorm:"type:text" json:"aliases"`
	Keywords        string     `gorm:"size:512" json:"keywords"`
	Content         string     `gorm:"type:text;not null" json:"content"`
	SourceName      string     `gorm:"size:255" json:"source_name,omitempty"`
	Enabled         bool       `gorm:"index;not null;default:true" json:"enabled"`
	ChunkCount      int        `gorm:"not null;default:0" json:"chunk_count"`
	EmbedStatus     string     `gorm:"size:24;index;not null;default:none" json:"embed_status"`
	EmbedModel      string     `gorm:"size:100" json:"embed_model,omitempty"`
	EmbedError      string     `gorm:"size:255" json:"embed_error,omitempty"`
	HitCount        int64      `gorm:"not null;default:0" json:"hit_count"`
	LastHitAt       *time.Time `json:"last_hit_at,omitempty"`
	Version         int64      `gorm:"not null;default:0" json:"-"`
	UpdatedByUserID *uint      `gorm:"index" json:"updated_by_user_id,omitempty"`
	CreatedAt       time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"index" json:"updated_at"`
}

// KnowledgeChunk stores sliced text segments and L2-normalized float32 embeddings for a KnowledgeItem.
type KnowledgeChunk struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ItemID        uint      `gorm:"index;not null" json:"item_id"`
	ChunkIndex    int       `gorm:"not null;default:0" json:"chunk_index"`
	ChunkText     string    `gorm:"type:text;not null" json:"chunk_text"`
	TokenEstimate int       `gorm:"not null;default:0" json:"token_estimate"`
	EmbeddingBlob []byte    `json:"-"`
	EmbeddingDim  int       `gorm:"not null;default:0" json:"embedding_dim"`
	EmbedModel    string    `gorm:"size:100" json:"embed_model,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
