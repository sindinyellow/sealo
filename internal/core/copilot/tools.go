package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/ai"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/knowledge"
	"github.com/sindinyellow/sealo/internal/core/masker"
	"github.com/sindinyellow/sealo/internal/core/shield"
	"github.com/sindinyellow/sealo/internal/model"
)

type toolRuntime struct {
	svc          *Service
	user         *model.User
	sessionKey   string
	entryChannel string
	pendingDraft **model.AIPendingDraft
	executedSend **model.Message
}

func buildCopilotTools(rt *toolRuntime) []ai.ToolSpec {
	return []ai.ToolSpec{
		{
			Name:        "search_contacts",
			Description: "按姓名、手机号、备注、标签、跟进阶段、线索分层、国家或 AI 托管状态检索当前员工有权查看的客户。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":        map[string]any{"type": "string", "description": "搜索关键词（客户名称、电话片段、备注或标签）"},
					"stage":        map[string]any{"type": "string", "description": "跟进阶段 key，如 following/quoted/sampling/negotiating/won/lost"},
					"qual_status":  map[string]any{"type": "string", "description": "线索价值分层：unprocessed/key/valid/nurture/invalid"},
					"country_code": map[string]any{"type": "string", "description": "两位国家 ISO 代码，如 US/BR/DE"},
					"ai_takeover":  map[string]any{"type": "boolean", "description": "是否仅筛选开启或关闭 AI 自动托管的客户"},
					"limit":        map[string]any{"type": "integer", "description": "返回条数上限，默认 10，最大 25"},
				},
			},
			Handler: rt.handleSearchContacts,
		},
		{
			Name:        "get_contact_timeline",
			Description: "读取指定客户的档案信息、可用发信通道以及最近的双语聊天记录和内部跟进笔记，用于总结上下文或核对详情。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"contact_id":     map[string]any{"type": "integer", "description": "客户 ID（优先使用）"},
					"customer_query": map[string]any{"type": "string", "description": "当不知道 contact_id 时按客户名称或号码模糊查找"},
					"message_limit":  map[string]any{"type": "integer", "description": "拉取最近多少条消息，默认 20，最大 40"},
				},
			},
			Handler: rt.handleGetContactTimeline,
		},
		{
			Name:        "get_workspace_summary",
			Description: "统计工作台核心经营数据：今日新进线、可见客户总数、各阶段/价值池分布、AI 托管会话数、未读消息数（管理员另含全局风控告警与今日收发统计）。",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Handler: rt.handleGetWorkspaceSummary,
		},
		{
			Name:        "list_risk_alerts",
			Description: "管理员查询最近的风控拦截、手机私发违规收款、设备被踢、AI 请求人工介入等告警记录（普通业务员无权查看）。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"unresolved_only": map[string]any{"type": "boolean", "description": "是否仅看未处理告警，默认 false"},
					"limit":           map[string]any{"type": "integer", "description": "返回数量上限，默认 10，最大 25"},
				},
			},
			Handler: rt.handleListRiskAlerts,
		},
		{
			Name:        "prepare_or_send_reply",
			Description: "根据中文回复意图，定位客户、优选可用 WhatsApp 通道、自动翻译成客户母语并通过 Sealo Shield 风控预检。默认生成待确认双语草稿（send_immediately=false），只有当用户明确指令“直接发/立即发/不用确认”时才可设 send_immediately=true。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"contact_id":       map[string]any{"type": "integer", "description": "目标客户 ID"},
					"customer_name":    map[string]any{"type": "string", "description": "目标客户名称或手机号片段"},
					"chinese_message":  map[string]any{"type": "string", "description": "要回复给客户的中文原意或英文/外语原文内容"},
					"channel_id":       map[string]any{"type": "integer", "description": "可选指定发送通道 ID"},
					"target_lang":      map[string]any{"type": "string", "description": "可选指定翻译目标语种，如 English/Portuguese/__RAW__"},
					"send_immediately": map[string]any{"type": "boolean", "description": "是否跳过草稿确认直接发出；默认必须为 false，仅用户明确要求直接发时传 true"},
				},
				"required": []string{"chinese_message"},
			},
			Handler: rt.handlePrepareOrSendReply,
		},
		{
			Name:        "set_contact_ai_takeover",
			Description: "开启或关闭指定客户的 AI 自动托管应答开关。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"contact_id": map[string]any{"type": "integer", "description": "客户 ID"},
					"enabled":    map[string]any{"type": "boolean", "description": "true 开启 AI 自动回复，false 切回人工接待"},
				},
				"required": []string{"contact_id", "enabled"},
			},
			Handler: rt.handleSetContactAITakeover,
		},
		{
			Name:        "search_knowledge",
			Description: "检索企业客服专属知识库中的产品型号参数、MOQ 起订量、报价口径、物流交期、质保售后与公司资质信息，用于辅助回答内部员工提问或为客户拟写专业回复。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":    map[string]any{"type": "string", "description": "检索关键词、产品型号或问题内容"},
					"category": map[string]any{"type": "string", "description": "可选分类名称筛选"},
					"limit":    map[string]any{"type": "integer", "description": "返回条数上限，默认 5，最大 10"},
				},
				"required": []string{"query"},
			},
			Handler: rt.handleSearchKnowledge,
		},
	}
}

func (rt *toolRuntime) handleSearchContacts(_ context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		Query       string `json:"query"`
		Stage       string `json:"stage"`
		QualStatus  string `json:"qual_status"`
		CountryCode string `json:"country_code"`
		AITakeover  *bool  `json:"ai_takeover"`
		Limit       int    `json:"limit"`
	}
	_ = json.Unmarshal(raw, &args)
	limit := args.Limit
	if limit <= 0 {
		limit = 10
	} else if limit > 25 {
		limit = 25
	}

	excluded := rt.svc.excludedSimChannelIDs()
	hidden := rt.svc.hiddenSimContacts(excluded)

	q := inbox.ScopeVisibleContacts(rt.svc.db.Model(&model.Contact{}), rt.user, excluded)
	if kw := strings.TrimSpace(args.Query); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(display_name LIKE ? OR primary_phone LIKE ? OR notes LIKE ? OR tags_json LIKE ? OR email LIKE ?)", like, like, like, like, like)
	}
	if st := strings.TrimSpace(args.Stage); st != "" {
		q = q.Where("stage = ?", st)
	}
	if qs := strings.TrimSpace(args.QualStatus); qs != "" {
		q = q.Where("qual_status = ?", model.NormalizeQualStatus(qs))
	}
	if cc := strings.TrimSpace(args.CountryCode); cc != "" {
		q = q.Where("UPPER(country_code) = ?", strings.ToUpper(cc))
	}
	if args.AITakeover != nil {
		q = q.Where("ai_takeover = ?", *args.AITakeover)
	}

	var rows []model.Contact
	q.Order("is_pinned desc, updated_at desc, id desc").Limit(limit * 2).Find(&rows)

	filtered := make([]model.Contact, 0, limit)
	cids := make([]uint, 0, limit)
	for _, ct := range rows {
		if hidden[ct.ID] {
			continue
		}
		filtered = append(filtered, ct)
		cids = append(cids, ct.ID)
		if len(filtered) >= limit {
			break
		}
	}

	userNames := loadUserDisplayNameMap(rt.svc.db)
	convMap := make(map[uint]model.Conversation, len(cids))
	if len(cids) > 0 {
		var convs []model.Conversation
		rt.svc.db.Where("contact_id IN ?", cids).Order("last_msg_at desc").Find(&convs)
		for _, cv := range convs {
			if _, ok := convMap[cv.ContactID]; !ok {
				convMap[cv.ContactID] = cv
			}
		}
	}

	maskEnabled := masker.IsMaskingEnabled(rt.svc.db, rt.user.Role)
	type contactSummary struct {
		ID             uint     `json:"id"`
		DisplayName    string   `json:"display_name"`
		IsGroup        bool     `json:"is_group"`
		PrimaryPhone   string   `json:"primary_phone"`
		Email          string   `json:"email,omitempty"`
		CountryCode    string   `json:"country_code"`
		Stage          string   `json:"stage"`
		QualStatus     string   `json:"qual_status"`
		AITakeover     bool     `json:"ai_takeover"`
		OwnerName      string   `json:"owner_name,omitempty"`
		Tags           []string `json:"tags,omitempty"`
		Notes          string   `json:"notes,omitempty"`
		LastMsgPreview string   `json:"last_msg_preview,omitempty"`
		UnreadCount    int      `json:"unread_count"`
	}
	out := make([]contactSummary, 0, len(filtered))
	for _, ct := range filtered {
		ownerName := ""
		if ct.OwnerUserID != nil {
			ownerName = userNames[*ct.OwnerUserID]
		}
		cv := convMap[ct.ID]
		out = append(out, contactSummary{
			ID:             ct.ID,
			DisplayName:    ct.DisplayName,
			IsGroup:        ct.IsGroup,
			PrimaryPhone:   masker.MaskPhoneWithEnabled(maskEnabled, ct.PrimaryPhone),
			Email:          masker.MaskEmailWithEnabled(maskEnabled, ct.Email),
			CountryCode:    ct.CountryCode,
			Stage:          ct.Stage,
			QualStatus:     model.NormalizeQualStatus(ct.QualStatus),
			AITakeover:     ct.AITakeover,
			OwnerName:      ownerName,
			Tags:           ct.Tags,
			Notes:          masker.MaskTextWithEnabled(maskEnabled, ct.Notes),
			LastMsgPreview: masker.MaskTextWithEnabled(maskEnabled, cv.LastMsgPreview),
			UnreadCount:    cv.UnreadCount,
		})
	}
	return toJSONString(map[string]any{
		"count":    len(out),
		"contacts": out,
	}), nil
}

func (rt *toolRuntime) handleGetContactTimeline(_ context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		ContactID     uint   `json:"contact_id"`
		CustomerQuery string `json:"customer_query"`
		MessageLimit  int    `json:"message_limit"`
	}
	_ = json.Unmarshal(raw, &args)

	limit := args.MessageLimit
	if limit <= 0 {
		limit = 20
	} else if limit > 40 {
		limit = 40
	}

	contact, candidates, err := rt.svc.resolveVisibleContact(rt.user, args.ContactID, args.CustomerQuery)
	if err != nil {
		return toJSONString(map[string]any{"error": err.Error()}), nil
	}
	if len(candidates) > 1 {
		return toJSONString(map[string]any{
			"ambiguous":  true,
			"candidates": candidates,
			"message":    "匹配到多个客户，请向员工确认具体客户 ID 或完整名称",
		}), nil
	}

	var msgs []model.Message
	msgQ := rt.svc.db.Where("contact_id = ?", contact.ID)
	if rt.user.Role != model.RoleAdmin {
		msgQ = msgQ.Where("is_revoked = ? AND ack_status != ?", false, "blocked")
	}
	msgQ.Order("sent_at desc, id desc").Limit(limit).Find(&msgs)
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}

	maskEnabled := masker.IsMaskingEnabled(rt.svc.db, rt.user.Role)
	type msgBrief struct {
		ID             uint   `json:"id"`
		Direction      string `json:"direction"`
		Source         string `json:"source"`
		MsgType        string `json:"msg_type"`
		Content        string `json:"content"`
		TranslatedText string `json:"translated_text,omitempty"`
		AckStatus      string `json:"ack_status"`
		SentAt         string `json:"sent_at"`
	}
	msgList := make([]msgBrief, 0, len(msgs))
	for _, m := range msgs {
		msgList = append(msgList, msgBrief{
			ID:             m.ID,
			Direction:      m.Direction,
			Source:         m.Source,
			MsgType:        m.MsgType,
			Content:        masker.MaskTextWithEnabled(maskEnabled, m.Content),
			TranslatedText: masker.MaskTextWithEnabled(maskEnabled, m.TranslatedText),
			AckStatus:      m.AckStatus,
			SentAt:         m.SentAt.Local().Format("2006-01-02 15:04"),
		})
	}

	var followUps []model.ContactFollowUp
	rt.svc.db.Where("contact_id = ?", contact.ID).Order("created_at desc, id desc").Limit(8).Find(&followUps)
	type fuBrief struct {
		AuthorName string `json:"author_name"`
		EntryType  string `json:"entry_type"`
		Content    string `json:"content"`
		CreatedAt  string `json:"created_at"`
	}
	fuList := make([]fuBrief, 0, len(followUps))
	for _, f := range followUps {
		fuList = append(fuList, fuBrief{
			AuthorName: f.AuthorName,
			EntryType:  f.EntryType,
			Content:    masker.MaskTextWithEnabled(maskEnabled, f.Content),
			CreatedAt:  f.CreatedAt.Local().Format("2006-01-02 15:04"),
		})
	}

	channels := rt.svc.listReachableChannelsForUser(rt.user, *contact)
	type chBrief struct {
		ID        uint   `json:"id"`
		Name      string `json:"name"`
		ShareMode string `json:"share_mode"`
		Type      string `json:"channel_type"`
		Status    string `json:"status"`
	}
	chList := make([]chBrief, 0, len(channels))
	for _, ch := range channels {
		chList = append(chList, chBrief{
			ID:        ch.ID,
			Name:      ch.Name,
			ShareMode: ch.ShareMode,
			Type:      ch.ChannelType,
			Status:    ch.Status,
		})
	}

	return toJSONString(map[string]any{
		"contact": map[string]any{
			"id":            contact.ID,
			"display_name":  contact.DisplayName,
			"is_group":      contact.IsGroup,
			"primary_phone": masker.MaskPhoneWithEnabled(maskEnabled, contact.PrimaryPhone),
			"email":         masker.MaskEmailWithEnabled(maskEnabled, contact.Email),
			"country_code":  contact.CountryCode,
			"stage":         contact.Stage,
			"qual_status":   model.NormalizeQualStatus(contact.QualStatus),
			"ai_takeover":   contact.AITakeover,
			"tags":          contact.Tags,
			"notes":         masker.MaskTextWithEnabled(maskEnabled, contact.Notes),
		},
		"reachable_channels": chList,
		"messages":           msgList,
		"follow_ups":         fuList,
	}), nil
}

func (rt *toolRuntime) handleGetWorkspaceSummary(_ context.Context, _ json.RawMessage) (string, error) {
	excluded := rt.svc.excludedSimChannelIDs()
	hidden := rt.svc.hiddenSimContacts(excluded)

	var contacts []model.Contact
	inbox.ScopeVisibleContacts(rt.svc.db.Model(&model.Contact{}), rt.user, excluded).Find(&contacts)

	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	stageDict := model.LoadStageDictionary(rt.svc.db)
	stageLabelMap := make(map[string]string, len(stageDict))
	for _, st := range stageDict {
		stageLabelMap[st.Key] = st.Label
	}
	stageCounts := make(map[string]int64)
	qualCounts := map[string]int64{
		model.QualKey:         0,
		model.QualValid:       0,
		model.QualNurture:     0,
		model.QualUnprocessed: 0,
		model.QualInvalid:     0,
	}

	var totalContacts, todayNew, aiTakeoverCount, unassignedCount int64
	visibleIDs := make([]uint, 0, len(contacts))
	for _, ct := range contacts {
		if hidden[ct.ID] {
			continue
		}
		visibleIDs = append(visibleIDs, ct.ID)
		if !ct.IsGroup {
			totalContacts++
			if !ct.CreatedAt.Before(todayStart) {
				todayNew++
			}
			if ct.OwnerUserID == nil {
				unassignedCount++
			}
			qs := model.NormalizeQualStatus(ct.QualStatus)
			qualCounts[qs]++
			label := stageLabelMap[ct.Stage]
			if label == "" {
				label = ct.Stage
			}
			stageCounts[label]++
		}
		if ct.AITakeover {
			aiTakeoverCount++
		}
	}

	var unreadMessages int64
	if len(visibleIDs) > 0 {
		var convs []model.Conversation
		rt.svc.db.Where("contact_id IN ?", visibleIDs).Find(&convs)
		for _, cv := range convs {
			if excluded[cv.ChannelID] {
				continue
			}
			unreadMessages += int64(cv.UnreadCount)
		}
	}

	summary := map[string]any{
		"scope":                 rt.user.Role,
		"total_contacts":        totalContacts,
		"today_new_contacts":    todayNew,
		"ai_takeover_contacts":  aiTakeoverCount,
		"unassigned_pool_count": unassignedCount,
		"unread_messages":       unreadMessages,
		"qual_breakdown":        qualCounts,
		"stage_breakdown":       stageCounts,
	}

	if rt.user.Role == model.RoleAdmin {
		var openAlerts int64
		rt.svc.db.Model(&model.RiskAlert{}).Where("is_resolved = ?", false).Count(&openAlerts)

		var channels []model.WAChannel
		rt.svc.db.Find(&channels)
		var totalCh, onlineCh int64
		for _, ch := range channels {
			if excluded[ch.ID] {
				continue
			}
			totalCh++
			if ch.Status == model.ChannelStatusOnline {
				onlineCh++
			}
		}

		var todayIn, todayOut int64
		rt.svc.db.Model(&model.Message{}).Where("sent_at >= ? AND direction = ?", todayStart, "in").Count(&todayIn)
		rt.svc.db.Model(&model.Message{}).Where("sent_at >= ? AND direction = ? AND ack_status != ?", todayStart, "out", "blocked").Count(&todayOut)

		summary["open_risk_alerts"] = openAlerts
		summary["online_channels"] = onlineCh
		summary["total_channels"] = totalCh
		summary["today_inbound_msgs"] = todayIn
		summary["today_outbound_msgs"] = todayOut
	}

	return toJSONString(summary), nil
}

func (rt *toolRuntime) handleListRiskAlerts(_ context.Context, raw json.RawMessage) (string, error) {
	if rt.user.Role != model.RoleAdmin {
		return toJSONString(map[string]any{
			"error": "权限不足：仅超级管理员可查看团队风控拦截与告警日志。",
		}), nil
	}
	var args struct {
		UnresolvedOnly bool `json:"unresolved_only"`
		Limit          int  `json:"limit"`
	}
	_ = json.Unmarshal(raw, &args)
	limit := args.Limit
	if limit <= 0 {
		limit = 10
	} else if limit > 25 {
		limit = 25
	}

	q := rt.svc.db.Model(&model.RiskAlert{})
	if args.UnresolvedOnly {
		q = q.Where("is_resolved = ?", false)
	}
	var alerts []model.RiskAlert
	q.Order("id desc").Limit(limit).Find(&alerts)

	type alertItem struct {
		ID         uint   `json:"id"`
		Severity   string `json:"severity"`
		EventType  string `json:"event_type"`
		Summary    string `json:"summary"`
		IsResolved bool   `json:"is_resolved"`
		CreatedAt  string `json:"created_at"`
	}
	out := make([]alertItem, 0, len(alerts))
	for _, a := range alerts {
		out = append(out, alertItem{
			ID:         a.ID,
			Severity:   a.Severity,
			EventType:  a.EventType,
			Summary:    a.Summary,
			IsResolved: a.IsResolved,
			CreatedAt:  a.CreatedAt.Local().Format("2006-01-02 15:04"),
		})
	}
	return toJSONString(map[string]any{
		"count":  len(out),
		"alerts": out,
	}), nil
}

func (rt *toolRuntime) handlePrepareOrSendReply(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		ContactID       uint   `json:"contact_id"`
		CustomerName    string `json:"customer_name"`
		ChineseMessage  string `json:"chinese_message"`
		ChannelID       uint   `json:"channel_id"`
		TargetLang      string `json:"target_lang"`
		SendImmediately bool   `json:"send_immediately"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return toJSONString(map[string]any{"error": "参数解析失败"}), nil
	}
	rawMsg := strings.TrimSpace(args.ChineseMessage)
	if rawMsg == "" {
		return toJSONString(map[string]any{"error": "回复内容不能为空"}), nil
	}

	contact, candidates, err := rt.svc.resolveVisibleContact(rt.user, args.ContactID, args.CustomerName)
	if err != nil {
		return toJSONString(map[string]any{
			"status": "not_found",
			"error":  err.Error(),
		}), nil
	}
	if len(candidates) > 1 {
		return toJSONString(map[string]any{
			"status":     "ambiguous",
			"candidates": candidates,
			"message":    "找到多个匹配客户，请先确认具体发给哪一位（告知客户 ID 或全名）",
		}), nil
	}

	ch, chErr := rt.svc.pickBestSendableChannel(rt.user, *contact, args.ChannelID)
	if chErr != nil {
		return toJSONString(map[string]any{
			"status": "channel_unavailable",
			"error":  chErr.Error(),
		}), nil
	}

	targetLang := strings.TrimSpace(args.TargetLang)
	if targetLang == "" {
		targetLang = ai.ResolveContactOutboundLang(rt.svc.db, *contact)
	}
	finalText := rawMsg
	origNote := ""
	if targetLang != model.OutboundLangRaw && ai.ContainsCJK(rawMsg) {
		translated, _, tErr := ai.TranslateOutbound(ctx, rt.svc.db, rawMsg, targetLang)
		if tErr != nil {
			return toJSONString(map[string]any{
				"status": "translate_failed",
				"error":  tErr.Error(),
			}), nil
		}
		finalText = translated
		origNote = "中文原稿：" + rawMsg
	} else if targetLang == model.OutboundLangRaw {
		finalText = rawMsg
	}

	// Pre-check Sealo Shield BEFORE creating any draft or sending
	if decision := shield.Inspect(rt.svc.db, finalText); decision != nil && decision.Blocked {
		return toJSONString(map[string]any{
			"status":        "blocked_by_shield",
			"matched_token": decision.MatchedToken,
			"error":         fmt.Sprintf("Sealo Shield 风控拦截：%s（命中违规项：%s），禁止生成或发出此回复。", decision.Reason, decision.MatchedToken),
		}), nil
	}

	if args.SendImmediately {
		sentMsg, _, sendErr := rt.svc.pipeline.SendOutboundText(ctx, inbox.SendTextRequest{
			ContactID:     contact.ID,
			ChannelID:     ch.ID,
			ActorUser:     rt.user,
			Source:        "ai",
			Content:       finalText,
			OriginalNote:  origNote,
			TargetLang:    targetLang,
			AutoTranslate: false,
		})
		if sendErr != nil {
			return toJSONString(map[string]any{
				"status": "send_failed",
				"error":  sendErr.Error(),
			}), nil
		}
		if rt.executedSend != nil {
			*rt.executedSend = sentMsg
		}
		return toJSONString(map[string]any{
			"status":        "sent",
			"message_id":    sentMsg.ID,
			"contact_id":    contact.ID,
			"contact_name":  contact.DisplayName,
			"channel_id":    ch.ID,
			"channel_name":  ch.Name,
			"target_lang":   targetLang,
			"chinese_draft": rawMsg,
			"final_text":    finalText,
		}), nil
	}

	// Expire older pending drafts for this user+session before storing the new draft (leaving sending drafts untouched)
	if err := rt.svc.db.Model(&model.AIPendingDraft{}).
		Where("session_key = ? AND user_id = ? AND status = ?", rt.sessionKey, rt.user.ID, model.DraftStatusPending).
		Updates(map[string]any{
			"status":     model.DraftStatusExpired,
			"updated_at": time.Now(),
		}).Error; err != nil {
		return toJSONString(map[string]any{"error": "更新历史待确认草稿状态失败"}), nil
	}

	draft := model.AIPendingDraft{
		SessionKey:   rt.sessionKey,
		UserID:       rt.user.ID,
		ContactID:    contact.ID,
		ContactName:  contact.DisplayName,
		ChannelID:    ch.ID,
		ChannelName:  ch.Name,
		TargetLang:   targetLang,
		ChineseDraft: rawMsg,
		FinalText:    finalText,
		Status:       model.DraftStatusPending,
		ExpiresAt:    time.Now().Add(30 * time.Minute),
	}
	if err := rt.svc.db.Create(&draft).Error; err != nil {
		return toJSONString(map[string]any{"error": "保存待确认草稿失败"}), nil
	}
	if rt.pendingDraft != nil {
		*rt.pendingDraft = &draft
	}

	return toJSONString(map[string]any{
		"status":        "draft_pending",
		"draft_id":      draft.ID,
		"contact_id":    contact.ID,
		"contact_name":  contact.DisplayName,
		"channel_id":    ch.ID,
		"channel_name":  ch.Name,
		"target_lang":   targetLang,
		"chinese_draft": rawMsg,
		"final_text":    finalText,
		"hint":          "草稿已就绪，请向用户展示中文原意与外语译文，并提醒回复“确认”或点击按钮立即发出。",
	}), nil
}

func (rt *toolRuntime) handleSetContactAITakeover(_ context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		ContactID uint `json:"contact_id"`
		Enabled   bool `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || args.ContactID == 0 {
		return toJSONString(map[string]any{"error": "请提供有效的 contact_id"}), nil
	}

	var contact model.Contact
	if err := rt.svc.db.First(&contact, args.ContactID).Error; err != nil {
		return toJSONString(map[string]any{"error": "客户不存在"}), nil
	}
	canView, _, _ := inbox.CheckContactAccess(rt.svc.db, rt.user, contact, rt.svc.excludedSimChannelIDs())
	if !canView {
		return toJSONString(map[string]any{"error": "无权操作他人名下客户"}), nil
	}
	if contact.IsGroup {
		return toJSONString(map[string]any{"error": "群聊暂不支持自动托管应答，仅支持 1v1 客户会话"}), nil
	}

	if err := rt.svc.db.Model(&model.Contact{}).Where("id = ?", contact.ID).Updates(map[string]any{
		"ai_takeover": args.Enabled,
		"updated_at":  time.Now(),
	}).Error; err != nil {
		return toJSONString(map[string]any{"error": "更新 AI 托管状态失败"}), nil
	}

	actionText := "关闭 AI 自动托管"
	if args.Enabled {
		actionText = "开启 AI 自动托管应答"
	}
	_ = rt.svc.db.Create(&model.ContactFollowUp{
		ContactID:    contact.ID,
		AuthorUserID: &rt.user.ID,
		AuthorName:   rt.user.DisplayName,
		EntryType:    "system",
		Content:      fmt.Sprintf("「%s」通过 AI 助理%s", rt.user.DisplayName, actionText),
		CreatedAt:    time.Now(),
	}).Error

	if rt.svc.hub != nil {
		rt.svc.hub.BroadcastAll("contact.updated", map[string]any{
			"contact_id":  contact.ID,
			"ai_takeover": args.Enabled,
		})
	}

	return toJSONString(map[string]any{
		"ok":           true,
		"contact_id":   contact.ID,
		"contact_name": contact.DisplayName,
		"ai_takeover":  args.Enabled,
	}), nil
}

func (rt *toolRuntime) handleSearchKnowledge(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		Query    string `json:"query"`
		Category string `json:"category"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return toJSONString(map[string]any{"error": "参数解析失败"}), nil
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return toJSONString(map[string]any{"error": "请提供知识库检索关键词"}), nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 5
	} else if limit > 10 {
		limit = 10
	}

	aiCfg := ai.LoadConfig(rt.svc.db)
	results, mode, err := knowledge.Search(ctx, rt.svc.db, aiCfg.ToEmbedConfig(), knowledge.SearchRequest{
		Query:     query,
		Category:  strings.TrimSpace(args.Category),
		TopK:      limit,
		MinScore:  aiCfg.KnowledgeMinScore,
		RecordHit: false,
	})
	if err != nil {
		return toJSONString(map[string]any{"error": err.Error()}), nil
	}

	type kbHitView struct {
		ItemID       uint    `json:"item_id"`
		ItemType     string  `json:"item_type"`
		Category     string  `json:"category"`
		Title        string  `json:"title"`
		Keywords     string  `json:"keywords,omitempty"`
		MatchedChunk string  `json:"matched_chunk"`
		FullContent  string  `json:"full_content"`
		Score        float64 `json:"score"`
	}
	items := make([]kbHitView, 0, len(results))
	for _, r := range results {
		items = append(items, kbHitView{
			ItemID:       r.ItemID,
			ItemType:     r.ItemType,
			Category:     r.Category,
			Title:        r.Title,
			Keywords:     r.Keywords,
			MatchedChunk: r.MatchedChunk,
			FullContent:  r.FullContent,
			Score:        r.FinalScore,
		})
	}

	resp := map[string]any{
		"retrieval_mode": mode,
		"count":          len(items),
		"items":          items,
	}
	if len(items) == 0 && strings.TrimSpace(aiCfg.KnowledgeBase) != "" {
		resp["legacy_knowledge_note"] = strings.TrimSpace(aiCfg.KnowledgeBase)
	}
	return toJSONString(resp), nil
}

type contactCandidate struct {
	ID           uint   `json:"id"`
	DisplayName  string `json:"display_name"`
	PrimaryPhone string `json:"primary_phone"`
	CountryCode  string `json:"country_code"`
}

func (s *Service) resolveVisibleContact(user *model.User, contactID uint, query string) (*model.Contact, []contactCandidate, error) {
	excluded := s.excludedSimChannelIDs()
	hidden := s.hiddenSimContacts(excluded)

	if contactID > 0 {
		var ct model.Contact
		if err := s.db.First(&ct, contactID).Error; err != nil || hidden[ct.ID] {
			return nil, nil, errors.New("未找到该客户")
		}
		canView, _, _ := inbox.CheckContactAccess(s.db, user, ct, excluded)
		if !canView {
			return nil, nil, errors.New("无权访问未分配给您的客户")
		}
		return &ct, nil, nil
	}

	clean := strings.TrimSpace(query)
	if clean == "" {
		return nil, nil, errors.New("请提供客户 ID、客户姓名或手机号关键词")
	}

	like := "%" + clean + "%"
	var rows []model.Contact
	inbox.ScopeVisibleContacts(s.db.Model(&model.Contact{}), user, excluded).
		Where("(display_name LIKE ? OR primary_phone LIKE ?)", like, like).
		Order("updated_at desc, id desc").
		Limit(10).
		Find(&rows)

	visible := make([]model.Contact, 0, len(rows))
	for _, r := range rows {
		if !hidden[r.ID] {
			visible = append(visible, r)
		}
	}
	if len(visible) == 0 {
		return nil, nil, fmt.Errorf("未找到名称或号码匹配「%s」的可见客户", clean)
	}
	if len(visible) == 1 {
		return &visible[0], nil, nil
	}

	// Exact case-insensitive match takes precedence when multiple partial matches exist
	for i := range visible {
		if strings.EqualFold(strings.TrimSpace(visible[i].DisplayName), clean) || strings.TrimSpace(visible[i].PrimaryPhone) == clean {
			return &visible[i], nil, nil
		}
	}

	maskEnabled := masker.IsMaskingEnabled(s.db, user.Role)
	candidates := make([]contactCandidate, 0, len(visible))
	for _, r := range visible {
		candidates = append(candidates, contactCandidate{
			ID:           r.ID,
			DisplayName:  r.DisplayName,
			PrimaryPhone: masker.MaskPhoneWithEnabled(maskEnabled, r.PrimaryPhone),
			CountryCode:  r.CountryCode,
		})
	}
	return nil, candidates, nil
}

func (s *Service) listReachableChannelsForUser(user *model.User, contact model.Contact) []model.WAChannel {
	var channels []model.WAChannel
	s.db.Order("id asc").Find(&channels)

	simEnabled := s.isSandboxSimEnabled()
	var idents []model.ContactIdentity
	s.db.Where("contact_id = ?", contact.ID).Find(&idents)
	var convs []model.Conversation
	s.db.Where("contact_id = ?", contact.ID).Find(&convs)
	convMap := make(map[uint]model.Conversation, len(convs))
	for _, cv := range convs {
		convMap[cv.ChannelID] = cv
	}
	var msgs []model.Message
	s.db.Select("channel_id").Where("contact_id = ? AND ack_status != ?", contact.ID, "blocked").Find(&msgs)
	msgCnt := map[uint]int{}
	for _, m := range msgs {
		msgCnt[m.ChannelID]++
	}

	out := make([]model.WAChannel, 0, len(channels))
	for _, ch := range channels {
		if !simEnabled && model.IsSandboxSimChannel(ch) {
			continue
		}
		if user.Role != model.RoleAdmin && ch.ShareMode == model.ShareModePrivate && (ch.OwnerUserID == nil || *ch.OwnerUserID != user.ID) {
			continue
		}
		if ok, _ := inbox.CanChannelReachContact(contact, idents, convMap, msgCnt, ch); !ok {
			continue
		}
		if !contact.IsGroup {
			if winOpen, _, _ := inbox.CheckWABA24hWindow(s.db, contact.ID, ch); !winOpen {
				continue
			}
		}
		out = append(out, ch)
	}
	return out
}

func (s *Service) pickBestSendableChannel(user *model.User, contact model.Contact, preferredChannelID uint) (*model.WAChannel, error) {
	simEnabled := s.isSandboxSimEnabled()
	var idents []model.ContactIdentity
	s.db.Where("contact_id = ?", contact.ID).Find(&idents)
	var convs []model.Conversation
	s.db.Where("contact_id = ?", contact.ID).Find(&convs)
	convMap := make(map[uint]model.Conversation, len(convs))
	for _, cv := range convs {
		convMap[cv.ChannelID] = cv
	}
	var msgs []model.Message
	s.db.Select("channel_id").Where("contact_id = ? AND ack_status != ?", contact.ID, "blocked").Find(&msgs)
	msgCnt := map[uint]int{}
	for _, m := range msgs {
		msgCnt[m.ChannelID]++
	}

	validateChannel := func(ch model.WAChannel) (bool, string) {
		if !simEnabled && model.IsSandboxSimChannel(ch) {
			return false, "模拟通道未启用"
		}
		if user.Role != model.RoleAdmin && ch.ShareMode == model.ShareModePrivate && (ch.OwnerUserID == nil || *ch.OwnerUserID != user.ID) {
			return false, "无权操作他人专属绑定私号"
		}
		if ok, reason := inbox.CanChannelReachContact(contact, idents, convMap, msgCnt, ch); !ok {
			return false, reason
		}
		if !contact.IsGroup {
			if winOpen, _, _ := inbox.CheckWABA24hWindow(s.db, contact.ID, ch); !winOpen {
				return false, "官方 WABA API 通道已超出 24h 会话窗口"
			}
		}
		if ch.CircuitState == model.CircuitTripped {
			return false, "通道代理已熔断"
		}
		if ch.DeviceNote != model.DeviceNoteSandboxLab && ch.Status != model.ChannelStatusOnline {
			return false, "通道当前未在线"
		}
		return true, ""
	}

	if preferredChannelID > 0 {
		var ch model.WAChannel
		if err := s.db.First(&ch, preferredChannelID).Error; err != nil {
			return nil, errors.New("指定的发送通道不存在")
		}
		if ok, reason := validateChannel(ch); !ok {
			return nil, fmt.Errorf("通道「%s」不可用：%s", ch.Name, reason)
		}
		return &ch, nil
	}

	var channels []model.WAChannel
	s.db.Order("id asc").Find(&channels)
	chByID := make(map[uint]model.WAChannel, len(channels))
	for _, ch := range channels {
		chByID[ch.ID] = ch
	}

	var lastMsg model.Message
	if s.db.Select("channel_id").Where("contact_id = ? AND ack_status != ?", contact.ID, "blocked").
		Order("sent_at desc, id desc").Limit(1).Find(&lastMsg).Error == nil && lastMsg.ChannelID > 0 {
		if ch, ok := chByID[lastMsg.ChannelID]; ok {
			if usable, _ := validateChannel(ch); usable {
				return &ch, nil
			}
		}
	}

	for _, ch := range channels {
		if ch.ShareMode == model.ShareModePrivate && ch.OwnerUserID != nil && *ch.OwnerUserID == user.ID {
			if usable, _ := validateChannel(ch); usable {
				return &ch, nil
			}
		}
	}
	for _, ch := range channels {
		if ch.ShareMode == model.ShareModeMain {
			if usable, _ := validateChannel(ch); usable {
				return &ch, nil
			}
		}
	}
	for _, ch := range channels {
		if usable, _ := validateChannel(ch); usable {
			return &ch, nil
		}
	}

	return nil, errors.New("当前没有可用于向该客户发送消息的在线 WhatsApp 通道")
}

func loadUserDisplayNameMap(db *gorm.DB) map[uint]string {
	var users []model.User
	db.Select("id, display_name").Find(&users)
	out := make(map[uint]string, len(users))
	for _, u := range users {
		out[u.ID] = u.DisplayName
	}
	return out
}

func toJSONString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
