package identity

import (
	"strings"
	"unicode"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

const (
	TypePNJID   = "pn_jid"
	TypeLIDJID  = "lid_jid"
	TypeWAGroup = "wa_group"
)

// ResolveInput carries known identifiers from an inbound/outbound messaging event.
type ResolveInput struct {
	PNJID       string // e.g. "5511987651042@s.whatsapp.net"
	LIDJID      string // e.g. "10293847561029@lid"
	GroupJID    string // e.g. "120363012345678901@g.us"
	GroupName   string
	GroupTopic  string
	MemberCount int
	RawPhone    string // e.g. "+5511987651042"
	PushName    string
	ChannelID   uint
	OwnerID     *uint
}

type countryMeta struct {
	Prefix   string
	ISO      string
	Timezone string
}

// Comprehensive ITU-T E.164 international dialing prefixes (longest prefix first) for timezone compass enrichment.
var prefixTable = []countryMeta{
	// 3-digit prefixes
	{"998", "UZ", "Asia/Tashkent"},
	{"996", "KG", "Asia/Bishkek"},
	{"995", "GE", "Asia/Tbilisi"},
	{"994", "AZ", "Asia/Baku"},
	{"992", "TJ", "Asia/Dushanbe"},
	{"977", "NP", "Asia/Kathmandu"},
	{"976", "MN", "Asia/Ulaanbaatar"},
	{"975", "BT", "Asia/Thimphu"},
	{"974", "QA", "Asia/Qatar"},
	{"973", "BH", "Asia/Bahrain"},
	{"972", "IL", "Asia/Jerusalem"},
	{"971", "AE", "Asia/Dubai"},
	{"968", "OM", "Asia/Muscat"},
	{"967", "YE", "Asia/Aden"},
	{"966", "SA", "Asia/Riyadh"},
	{"965", "KW", "Asia/Kuwait"},
	{"964", "IQ", "Asia/Baghdad"},
	{"963", "SY", "Asia/Damascus"},
	{"962", "JO", "Asia/Amman"},
	{"961", "LB", "Asia/Beirut"},
	{"886", "TW", "Asia/Taipei"},
	{"880", "BD", "Asia/Dhaka"},
	{"856", "LA", "Asia/Vientiane"},
	{"855", "KH", "Asia/Phnom_Penh"},
	{"853", "MO", "Asia/Macau"},
	{"852", "HK", "Asia/Hong_Kong"},
	{"673", "BN", "Asia/Brunei"},
	{"598", "UY", "America/Montevideo"},
	{"595", "PY", "America/Asuncion"},
	{"593", "EC", "America/Guayaquil"},
	{"591", "BO", "America/La_Paz"},
	{"507", "PA", "America/Panama"},
	{"506", "CR", "America/Costa_Rica"},
	{"505", "NI", "America/Managua"},
	{"504", "HN", "America/Tegucigalpa"},
	{"503", "SV", "America/El_Salvador"},
	{"502", "GT", "America/Guatemala"},
	{"421", "SK", "Europe/Bratislava"},
	{"420", "CZ", "Europe/Prague"},
	{"386", "SI", "Europe/Ljubljana"},
	{"385", "HR", "Europe/Zagreb"},
	{"381", "RS", "Europe/Belgrade"},
	{"380", "UA", "Europe/Kyiv"},
	{"375", "BY", "Europe/Minsk"},
	{"372", "EE", "Europe/Tallinn"},
	{"371", "LV", "Europe/Riga"},
	{"370", "LT", "Europe/Vilnius"},
	{"359", "BG", "Europe/Sofia"},
	{"358", "FI", "Europe/Helsinki"},
	{"357", "CY", "Asia/Nicosia"},
	{"356", "MT", "Europe/Malta"},
	{"354", "IS", "Atlantic/Reykjavik"},
	{"353", "IE", "Europe/Dublin"},
	{"352", "LU", "Europe/Luxembourg"},
	{"351", "PT", "Europe/Lisbon"},
	{"263", "ZW", "Africa/Harare"},
	{"260", "ZM", "Africa/Lusaka"},
	{"256", "UG", "Africa/Kampala"},
	{"255", "TZ", "Africa/Dar_es_Salaam"},
	{"254", "KE", "Africa/Nairobi"},
	{"251", "ET", "Africa/Addis_Ababa"},
	{"250", "RW", "Africa/Kigali"},
	{"237", "CM", "Africa/Douala"},
	{"234", "NG", "Africa/Lagos"},
	{"233", "GH", "Africa/Accra"},
	{"225", "CI", "Africa/Abidjan"},
	{"221", "SN", "Africa/Dakar"},
	{"216", "TN", "Africa/Tunis"},
	{"213", "DZ", "Africa/Algiers"},
	{"212", "MA", "Africa/Casablanca"},

	// 2-digit prefixes
	{"98", "IR", "Asia/Tehran"},
	{"95", "MM", "Asia/Yangon"},
	{"94", "LK", "Asia/Colombo"},
	{"93", "AF", "Asia/Kabul"},
	{"92", "PK", "Asia/Karachi"},
	{"91", "IN", "Asia/Kolkata"},
	{"90", "TR", "Europe/Istanbul"},
	{"86", "CN", "Asia/Shanghai"},
	{"84", "VN", "Asia/Ho_Chi_Minh"},
	{"82", "KR", "Asia/Seoul"},
	{"81", "JP", "Asia/Tokyo"},
	{"66", "TH", "Asia/Bangkok"},
	{"65", "SG", "Asia/Singapore"},
	{"64", "NZ", "Pacific/Auckland"},
	{"63", "PH", "Asia/Manila"},
	{"62", "ID", "Asia/Jakarta"},
	{"61", "AU", "Australia/Sydney"},
	{"60", "MY", "Asia/Kuala_Lumpur"},
	{"58", "VE", "America/Caracas"},
	{"57", "CO", "America/Bogota"},
	{"56", "CL", "America/Santiago"},
	{"55", "BR", "America/Sao_Paulo"},
	{"54", "AR", "America/Argentina/Buenos_Aires"},
	{"53", "CU", "America/Havana"},
	{"52", "MX", "America/Mexico_City"},
	{"51", "PE", "America/Lima"},
	{"49", "DE", "Europe/Berlin"},
	{"48", "PL", "Europe/Warsaw"},
	{"47", "NO", "Europe/Oslo"},
	{"46", "SE", "Europe/Stockholm"},
	{"45", "DK", "Europe/Copenhagen"},
	{"44", "GB", "Europe/London"},
	{"43", "AT", "Europe/Vienna"},
	{"41", "CH", "Europe/Zurich"},
	{"40", "RO", "Europe/Bucharest"},
	{"39", "IT", "Europe/Rome"},
	{"36", "HU", "Europe/Budapest"},
	{"34", "ES", "Europe/Madrid"},
	{"33", "FR", "Europe/Paris"},
	{"32", "BE", "Europe/Brussels"},
	{"31", "NL", "Europe/Amsterdam"},
	{"30", "GR", "Europe/Athens"},
	{"27", "ZA", "Africa/Johannesburg"},
	{"20", "EG", "Africa/Cairo"},

	// 1-digit prefixes (+7 Kazakhstan starts with 76/77, Russia 7; +1 NANP)
	{"77", "KZ", "Asia/Almaty"},
	{"76", "KZ", "Asia/Almaty"},
	{"7", "RU", "Europe/Moscow"},
	{"1", "US", "America/New_York"},
}

func ExtractDigits(jidOrPhone string) string {
	userPart := strings.Split(jidOrPhone, "@")[0]
	userPart = strings.Split(userPart, ":")[0] // Strip device suffix like 5511999:12@s.whatsapp.net
	var b strings.Builder
	for _, r := range userPart {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func NormalizeJID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := strings.SplitN(raw, "@", 2)
	userPart := strings.Split(parts[0], ":")[0]
	if len(parts) == 2 {
		return userPart + "@" + parts[1]
	}
	return userPart
}

var canadianAreaCodes = map[string]string{
	"204": "America/Winnipeg", "431": "America/Winnipeg", "584": "America/Winnipeg",
	"226": "America/Toronto", "249": "America/Toronto", "289": "America/Toronto",
	"343": "America/Toronto", "365": "America/Toronto", "382": "America/Toronto",
	"416": "America/Toronto", "437": "America/Toronto", "519": "America/Toronto",
	"548": "America/Toronto", "613": "America/Toronto", "647": "America/Toronto",
	"683": "America/Toronto", "705": "America/Toronto", "742": "America/Toronto",
	"753": "America/Toronto", "807": "America/Toronto", "905": "America/Toronto",
	"236": "America/Vancouver", "250": "America/Vancouver", "604": "America/Vancouver",
	"672": "America/Vancouver", "778": "America/Vancouver",
	"263": "America/Toronto", "354": "America/Toronto", "367": "America/Toronto",
	"418": "America/Toronto", "438": "America/Toronto", "450": "America/Toronto",
	"468": "America/Toronto", "514": "America/Toronto", "579": "America/Toronto",
	"581": "America/Toronto", "819": "America/Toronto", "873": "America/Toronto",
	"306": "America/Regina", "474": "America/Regina", "639": "America/Regina",
	"368": "America/Edmonton", "403": "America/Edmonton", "587": "America/Edmonton",
	"780": "America/Edmonton", "825": "America/Edmonton",
	"428": "America/Halifax", "506": "America/Halifax", "782": "America/Halifax", "902": "America/Halifax",
	"709": "America/St_Johns", "879": "America/St_Johns",
	"867": "America/Whitehorse",
}

func InferCountry(digits string) (iso, tz string) {
	if strings.HasPrefix(digits, "1") && len(digits) >= 4 {
		npa := digits[1:4]
		if caTZ, ok := canadianAreaCodes[npa]; ok {
			return "CA", caTZ
		}
	}
	for _, m := range prefixTable {
		if strings.HasPrefix(digits, m.Prefix) {
			return m.ISO, m.Timezone
		}
	}
	return "", ""
}

// ResolveOrMerge resolves a unified Contact across WhatsApp (PN/LID/Group),
// automatically merging split records when a matching phone number or linked identity is discovered.
func ResolveOrMerge(db *gorm.DB, in ResolveInput) (*model.Contact, error) {
	groupJID := NormalizeJID(in.GroupJID)
	pnJID := NormalizeJID(in.PNJID)
	if groupJID == "" && strings.HasSuffix(pnJID, "@g.us") {
		groupJID = pnJID
		pnJID = ""
	}
	if strings.HasSuffix(groupJID, "@g.us") {
		return resolveGroupContact(db, in, groupJID)
	}

	lidJID := NormalizeJID(in.LIDJID)

	// Auto-classify if caller passed a single JID into PNJID
	if strings.HasSuffix(pnJID, "@lid") && lidJID == "" {
		lidJID = pnJID
		pnJID = ""
	}

	rawDigits := ""
	if pnJID != "" {
		rawDigits = ExtractDigits(pnJID)
	}
	if rawDigits == "" && strings.TrimSpace(in.RawPhone) != "" {
		rawDigits = ExtractDigits(in.RawPhone)
	}
	formattedPhone := ""
	if rawDigits != "" {
		formattedPhone = "+" + rawDigits
	}

	var result model.Contact
	err := db.Transaction(func(tx *gorm.DB) error {
		var pnIdent, lidIdent model.ContactIdentity
		hasPN, hasLID := false, false
		matchedSet := make(map[uint]struct{})
		matchedIDs := make([]uint, 0, 4)
		addMatch := func(cid uint) {
			if cid == 0 {
				return
			}
			if _, ok := matchedSet[cid]; !ok {
				matchedSet[cid] = struct{}{}
				matchedIDs = append(matchedIDs, cid)
			}
		}

		if pnJID != "" {
			if err := tx.Where("id_value = ?", pnJID).Limit(1).Find(&pnIdent).Error; err != nil {
				return err
			}
			if pnIdent.ID != 0 {
				hasPN = true
				addMatch(pnIdent.ContactID)
			}
		}
		if lidJID != "" {
			if err := tx.Where("id_value = ?", lidJID).Limit(1).Find(&lidIdent).Error; err != nil {
				return err
			}
			if lidIdent.ID != 0 {
				hasLID = true
				addMatch(lidIdent.ContactID)
			}
		}
		if formattedPhone != "" {
			var phoneIdents []model.ContactIdentity
			if err := tx.Where("raw_phone = ?", formattedPhone).Order("contact_id ASC").Find(&phoneIdents).Error; err != nil {
				return err
			}
			for _, pi := range phoneIdents {
				addMatch(pi.ContactID)
			}
			var phoneContacts []model.Contact
			if err := tx.Where("primary_phone = ?", formattedPhone).Order("id ASC").Find(&phoneContacts).Error; err != nil {
				return err
			}
			for _, pc := range phoneContacts {
				addMatch(pc.ID)
			}
		}

		if len(matchedIDs) == 0 {
			// Brand new overseas customer! Lock source channel immediately.
			displayName := strings.TrimSpace(in.PushName)
			if displayName == "" {
				if formattedPhone != "" {
					displayName = formattedPhone
				} else if lidJID != "" {
					displayName = "WA-" + strings.Split(lidJID, "@")[0]
				} else {
					displayName = "Unknown Contact"
				}
			}
			iso, tz := InferCountry(rawDigits)
			var srcCh *uint
			if in.ChannelID > 0 {
				chCopy := in.ChannelID
				srcCh = &chCopy
			}
			result = model.Contact{
				DisplayName:          displayName,
				PrimaryPhone:         formattedPhone,
				CountryCode:          iso,
				Timezone:             tz,
				OwnerUserID:          in.OwnerID,
				FirstSourceChannelID: srcCh,
				Stage:                model.DefaultStageKey(tx),
			}
			if err := tx.Create(&result).Error; err != nil {
				return err
			}
			if pnJID != "" {
				if err := tx.Create(&model.ContactIdentity{
					ContactID: result.ID,
					IDType:    TypePNJID,
					IDValue:   pnJID,
					RawPhone:  formattedPhone,
				}).Error; err != nil {
					return err
				}
			}
			if lidJID != "" {
				if err := tx.Create(&model.ContactIdentity{
					ContactID: result.ID,
					IDType:    TypeLIDJID,
					IDValue:   lidJID,
				}).Error; err != nil {
					return err
				}
			}
			return nil
		}

		// Keep oldest contact ID as canonical record and merge any duplicates discovered.
		keepID := matchedIDs[0]
		for _, id := range matchedIDs[1:] {
			if id < keepID {
				keepID = id
			}
		}
		for _, id := range matchedIDs {
			if id != keepID {
				if err := mergeContacts(tx, keepID, id); err != nil {
					return err
				}
			}
		}

		if err := tx.First(&result, keepID).Error; err != nil {
			return err
		}

		if !hasPN && pnJID != "" {
			if err := tx.Create(&model.ContactIdentity{
				ContactID: result.ID,
				IDType:    TypePNJID,
				IDValue:   pnJID,
				RawPhone:  formattedPhone,
			}).Error; err != nil {
				return err
			}
		}
		if !hasLID && lidJID != "" {
			if err := tx.Create(&model.ContactIdentity{
				ContactID: result.ID,
				IDType:    TypeLIDJID,
				IDValue:   lidJID,
			}).Error; err != nil {
				return err
			}
		}

		// Enrich missing fields on existing contact if newly discovered
		updates := map[string]any{}
		if result.PrimaryPhone == "" && formattedPhone != "" {
			updates["primary_phone"] = formattedPhone
		}
		checkDigits := rawDigits
		if checkDigits == "" && result.PrimaryPhone != "" {
			checkDigits = ExtractDigits(result.PrimaryPhone)
		}
		if checkDigits != "" && (result.CountryCode == "" || result.Timezone == "") {
			iso, tz := InferCountry(checkDigits)
			if iso != "" {
				updates["country_code"] = iso
				updates["timezone"] = tz
			}
		}
		if push := strings.TrimSpace(in.PushName); push != "" && isFallbackDisplayName(result.DisplayName) {
			updates["display_name"] = push
		}
		if len(updates) > 0 {
			if err := tx.Model(&result).Updates(updates).Error; err != nil {
				return err
			}
			if err := tx.First(&result, keepID).Error; err != nil {
				return err
			}
		}
		return nil
	})

	if err != nil {
		return nil, err
	}
	return &result, nil
}

func truncateStrRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func isFallbackGroupDisplayName(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed == "" ||
		strings.HasPrefix(trimmed, "WhatsApp 群组") ||
		strings.HasSuffix(trimmed, "@g.us")
}

func defaultGroupDisplayName(groupJID string) string {
	userPart := strings.Split(groupJID, "@")[0]
	if userPart == "" {
		return "WhatsApp 群组"
	}
	tail := userPart
	if len(tail) > 6 {
		tail = tail[len(tail)-6:]
	}
	return "WhatsApp 群组 · " + tail
}

// resolveGroupContact keeps WhatsApp group chats strictly isolated from 1-on-1 customer merging.
func resolveGroupContact(db *gorm.DB, in ResolveInput, groupJID string) (*model.Contact, error) {
	groupName := truncateStrRunes(strings.TrimSpace(in.GroupName), 128)
	groupTopic := truncateStrRunes(strings.TrimSpace(in.GroupTopic), 512)

	var result model.Contact
	err := db.Transaction(func(tx *gorm.DB) error {
		var ident model.ContactIdentity
		hasIdent := false
		if err := tx.Where("id_value = ?", groupJID).Limit(1).Find(&ident).Error; err != nil {
			return err
		}
		if ident.ID != 0 {
			hasIdent = true
			if err := tx.Where("id = ?", ident.ContactID).Limit(1).Find(&result).Error; err != nil {
				return err
			}
		}
		if result.ID == 0 {
			if err := tx.Where("is_group = ? AND group_jid = ?", true, groupJID).Limit(1).Find(&result).Error; err != nil {
				return err
			}
		}

		if result.ID == 0 {
			displayName := groupName
			if displayName == "" {
				displayName = defaultGroupDisplayName(groupJID)
			}
			var srcCh *uint
			if in.ChannelID > 0 {
				chCopy := in.ChannelID
				srcCh = &chCopy
			}
			result = model.Contact{
				IsGroup:              true,
				GroupJID:             groupJID,
				GroupTopic:           groupTopic,
				MemberCount:          in.MemberCount,
				DisplayName:          displayName,
				OwnerUserID:          in.OwnerID,
				FirstSourceChannelID: srcCh,
				Stage:                model.DefaultStageKey(tx),
			}
			if err := tx.Create(&result).Error; err != nil {
				return err
			}
			if !hasIdent {
				if err := tx.Create(&model.ContactIdentity{
					ContactID: result.ID,
					IDType:    TypeWAGroup,
					IDValue:   groupJID,
				}).Error; err != nil {
					return err
				}
			}
			return nil
		}

		if !hasIdent {
			if err := tx.Create(&model.ContactIdentity{
				ContactID: result.ID,
				IDType:    TypeWAGroup,
				IDValue:   groupJID,
			}).Error; err != nil {
				return err
			}
		}

		updates := map[string]any{}
		if !result.IsGroup {
			updates["is_group"] = true
		}
		if result.GroupJID != groupJID {
			updates["group_jid"] = groupJID
		}
		if groupName != "" && isFallbackGroupDisplayName(result.DisplayName) {
			updates["display_name"] = groupName
		}
		if groupTopic != "" && result.GroupTopic != groupTopic {
			updates["group_topic"] = groupTopic
		}
		if in.MemberCount > 0 && result.MemberCount != in.MemberCount {
			updates["member_count"] = in.MemberCount
		}
		if len(updates) > 0 {
			if err := tx.Model(&result).Updates(updates).Error; err != nil {
				return err
			}
			if err := tx.First(&result, result.ID).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func isFallbackDisplayName(name string) bool {
	return name == "" ||
		name == "Unknown Contact" ||
		strings.HasPrefix(name, "+") ||
		strings.HasPrefix(name, "WA-")
}

func mergeContacts(tx *gorm.DB, keepID, dropID uint) error {
	var keep, drop model.Contact
	if err := tx.First(&keep, keepID).Error; err != nil {
		return err
	}
	if err := tx.First(&drop, dropID).Error; err != nil {
		return err
	}

	if isFallbackDisplayName(keep.DisplayName) && !isFallbackDisplayName(drop.DisplayName) {
		keep.DisplayName = drop.DisplayName
	}
	if keep.PrimaryPhone == "" && drop.PrimaryPhone != "" {
		keep.PrimaryPhone = drop.PrimaryPhone
		keep.CountryCode = drop.CountryCode
		keep.Timezone = drop.Timezone
	}
	if keep.OwnerUserID == nil && drop.OwnerUserID != nil {
		keep.OwnerUserID = drop.OwnerUserID
	}
	if !keep.IsCRMArchived && drop.IsCRMArchived {
		keep.IsCRMArchived = true
		keep.CRMArchivedAt = drop.CRMArchivedAt
		keep.CRMArchivedBy = drop.CRMArchivedBy
		if drop.Stage != "" {
			keep.Stage = drop.Stage
		}
	}
	if keep.Email == "" && drop.Email != "" {
		keep.Email = drop.Email
	}
	if keep.Notes == "" && drop.Notes != "" {
		keep.Notes = drop.Notes
	}
	if len(keep.Tags) == 0 && len(drop.Tags) > 0 {
		keep.Tags = drop.Tags
	}
	if err := tx.Save(&keep).Error; err != nil {
		return err
	}

	if err := tx.Model(&model.ContactIdentity{}).Where("contact_id = ?", dropID).Update("contact_id", keepID).Error; err != nil {
		return err
	}
	if err := tx.Model(&model.Message{}).Where("contact_id = ?", dropID).Update("contact_id", keepID).Error; err != nil {
		return err
	}
	if err := tx.Model(&model.RiskAlert{}).Where("contact_id = ?", dropID).Update("contact_id", keepID).Error; err != nil {
		return err
	}
	if err := tx.Model(&model.ContactFollowUp{}).Where("contact_id = ?", dropID).Update("contact_id", keepID).Error; err != nil {
		return err
	}
	draftUpdates := map[string]any{"contact_id": keepID}
	if strings.TrimSpace(keep.DisplayName) != "" {
		draftUpdates["contact_name"] = keep.DisplayName
	}
	if err := tx.Model(&model.AIPendingDraft{}).Where("contact_id = ?", dropID).Updates(draftUpdates).Error; err != nil {
		return err
	}
	if err := tx.Model(&model.AIRunLog{}).Where("contact_id = ?", dropID).Update("contact_id", keepID).Error; err != nil {
		return err
	}

	var dropCollabs []model.ContactCollaborator
	if err := tx.Where("contact_id = ?", dropID).Find(&dropCollabs).Error; err != nil {
		return err
	}
	for _, dc := range dropCollabs {
		var exists int64
		if err := tx.Model(&model.ContactCollaborator{}).
			Where("contact_id = ? AND user_id = ?", keepID, dc.UserID).
			Count(&exists).Error; err != nil {
			return err
		}
		if exists > 0 {
			if err := tx.Delete(&model.ContactCollaborator{}, dc.ID).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&model.ContactCollaborator{}).Where("id = ?", dc.ID).Update("contact_id", keepID).Error; err != nil {
				return err
			}
		}
	}

	// Reassign or merge conversations on same channel while preserving unread counts, latest summary, and assignee.
	var dropConvs []model.Conversation
	if err := tx.Where("contact_id = ?", dropID).Find(&dropConvs).Error; err != nil {
		return err
	}
	for _, dc := range dropConvs {
		var existing model.Conversation
		if err := tx.Where("contact_id = ? AND channel_id = ?", keepID, dc.ChannelID).Limit(1).Find(&existing).Error; err != nil {
			return err
		}
		if existing.ID != 0 {
			if err := tx.Model(&model.Message{}).Where("conversation_id = ?", dc.ID).Update("conversation_id", existing.ID).Error; err != nil {
				return err
			}

			bestAt := existing.LastMsgAt
			bestPreview := existing.LastMsgPreview
			if dc.LastMsgAt != nil {
				if existing.LastMsgAt == nil || dc.LastMsgAt.After(*existing.LastMsgAt) {
					bestAt = dc.LastMsgAt
					bestPreview = dc.LastMsgPreview
				} else if dc.LastMsgAt.Equal(*existing.LastMsgAt) && strings.TrimSpace(existing.LastMsgPreview) == "" && strings.TrimSpace(dc.LastMsgPreview) != "" {
					bestPreview = dc.LastMsgPreview
				}
			} else if existing.LastMsgAt == nil && strings.TrimSpace(existing.LastMsgPreview) == "" && strings.TrimSpace(dc.LastMsgPreview) != "" {
				bestPreview = dc.LastMsgPreview
			}

			convUpdates := map[string]any{
				"unread_count":     gorm.Expr("unread_count + ?", dc.UnreadCount),
				"last_msg_preview": bestPreview,
				"last_msg_at":      bestAt,
			}
			if existing.AssignedUserID == nil && dc.AssignedUserID != nil {
				convUpdates["assigned_user_id"] = *dc.AssignedUserID
			}
			if err := tx.Model(&model.Conversation{}).Where("id = ?", existing.ID).Updates(convUpdates).Error; err != nil {
				return err
			}
			if err := tx.Delete(&model.Conversation{}, dc.ID).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&model.Conversation{}).Where("id = ?", dc.ID).Update("contact_id", keepID).Error; err != nil {
				return err
			}
		}
	}

	return tx.Delete(&model.Contact{}, dropID).Error
}

// BackfillMissingTimezones enriches existing contacts that have a PrimaryPhone (or pn_jid identity)
// so CountryCode and Timezone always reflect the latest ITU / NANP prefix table.
func BackfillMissingTimezones(db *gorm.DB) {
	var contacts []model.Contact
	db.Find(&contacts)
	for _, ct := range contacts {
		if ct.IsGroup {
			continue
		}
		digits := ExtractDigits(ct.PrimaryPhone)
		if digits == "" {
			var pnIdent model.ContactIdentity
			if db.Where("contact_id = ? AND id_type = ?", ct.ID, TypePNJID).Limit(1).Find(&pnIdent).Error == nil && pnIdent.IDValue != "" {
				digits = ExtractDigits(pnIdent.IDValue)
			}
		}
		if digits == "" {
			continue
		}
		iso, tz := InferCountry(digits)
		if iso == "" || tz == "" {
			continue
		}
		if ct.CountryCode == iso && ct.Timezone == tz && ct.PrimaryPhone != "" {
			continue
		}
		updates := map[string]any{
			"country_code": iso,
			"timezone":     tz,
		}
		if ct.PrimaryPhone == "" {
			updates["primary_phone"] = "+" + digits
		}
		_ = db.Model(&model.Contact{}).Where("id = ?", ct.ID).Updates(updates).Error
	}
}
