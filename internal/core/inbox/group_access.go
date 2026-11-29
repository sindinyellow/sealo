package inbox

import (
	"sort"
	"strings"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

// GroupCollaboratorView represents a seat that has shared visibility & reply access to a WhatsApp group.
type GroupCollaboratorView struct {
	UserID      uint   `json:"user_id"`
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	AvatarURL   string `json:"avatar_url,omitempty"`
	IsManual    bool   `json:"is_manual"`
	IsPrivateIn bool   `json:"is_private_in"`
}

// GroupAccessMeta aggregates manual collaborators and private-channel-joined members for a group contact.
type GroupAccessMeta struct {
	ContactID            uint
	OwnerUserID          *uint
	Collaborators        []GroupCollaboratorView
	ManualUserIDs        []uint
	PrivateJoinedUserIDs []uint
}

// ParticipantUserIDs returns a deduplicated slice of all seat IDs participating in the group
// (primary owner + manual collaborators + private-channel-joined members).
func (m GroupAccessMeta) ParticipantUserIDs(ownerID *uint) []uint {
	effectiveOwner := ownerID
	if effectiveOwner == nil {
		effectiveOwner = m.OwnerUserID
	}
	seen := make(map[uint]struct{}, 1+len(m.ManualUserIDs)+len(m.PrivateJoinedUserIDs))
	out := make([]uint, 0, 1+len(m.ManualUserIDs)+len(m.PrivateJoinedUserIDs))
	add := func(uid uint) {
		if uid == 0 {
			return
		}
		if _, ok := seen[uid]; !ok {
			seen[uid] = struct{}{}
			out = append(out, uid)
		}
	}
	if effectiveOwner != nil {
		add(*effectiveOwner)
	}
	for _, uid := range m.ManualUserIDs {
		add(uid)
	}
	for _, uid := range m.PrivateJoinedUserIDs {
		add(uid)
	}
	return out
}

func mapExcludedChannelIDs(excludedChIDs map[uint]bool) []uint {
	if len(excludedChIDs) == 0 {
		return nil
	}
	out := make([]uint, 0, len(excludedChIDs))
	for id, excluded := range excludedChIDs {
		if excluded && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// ScopeVisibleContacts restricts a Contact query according to RBAC and group collaboration rules.
func ScopeVisibleContacts(q *gorm.DB, user *model.User, excludedChIDs map[uint]bool) *gorm.DB {
	if user == nil {
		return q.Where("1 = 0")
	}
	if user.Role == model.RoleAdmin {
		return q
	}
	excludedSlice := mapExcludedChannelIDs(excludedChIDs)
	if len(excludedSlice) > 0 {
		return q.Where(
			"(owner_user_id = ? OR owner_user_id IS NULL OR (is_group = ? AND ("+
				"id IN (SELECT contact_id FROM contact_collaborators WHERE user_id = ?) "+
				"OR first_source_channel_id IN (SELECT id FROM wa_channels WHERE share_mode = ? AND owner_user_id = ? AND id NOT IN ?) "+
				"OR id IN (SELECT cv.contact_id FROM conversations cv INNER JOIN wa_channels ch ON ch.id = cv.channel_id WHERE ch.share_mode = ? AND ch.owner_user_id = ? AND ch.id NOT IN ?)"+
				")))",
			user.ID, true,
			user.ID,
			model.ShareModePrivate, user.ID, excludedSlice,
			model.ShareModePrivate, user.ID, excludedSlice,
		)
	}
	return q.Where(
		"(owner_user_id = ? OR owner_user_id IS NULL OR (is_group = ? AND ("+
			"id IN (SELECT contact_id FROM contact_collaborators WHERE user_id = ?) "+
			"OR first_source_channel_id IN (SELECT id FROM wa_channels WHERE share_mode = ? AND owner_user_id = ?) "+
			"OR id IN (SELECT cv.contact_id FROM conversations cv INNER JOIN wa_channels ch ON ch.id = cv.channel_id WHERE ch.share_mode = ? AND ch.owner_user_id = ?)"+
			")))",
		user.ID, true,
		user.ID,
		model.ShareModePrivate, user.ID,
		model.ShareModePrivate, user.ID,
	)
}

// CheckContactAccess verifies whether the user may view/interact with a specific contact or group chat.
func CheckContactAccess(db *gorm.DB, user *model.User, contact model.Contact, excludedChIDs map[uint]bool) (canView bool, isOwner bool, isCollaborator bool) {
	if user == nil || contact.ID == 0 {
		return false, false, false
	}
	isOwner = contact.OwnerUserID != nil && *contact.OwnerUserID == user.ID
	if user.Role == model.RoleAdmin {
		return true, isOwner, false
	}
	if isOwner {
		return true, true, false
	}
	if contact.OwnerUserID == nil {
		return true, false, false
	}
	if !contact.IsGroup {
		return false, false, false
	}

	var collabCnt int64
	db.Model(&model.ContactCollaborator{}).
		Where("contact_id = ? AND user_id = ?", contact.ID, user.ID).
		Count(&collabCnt)
	if collabCnt > 0 {
		return true, false, true
	}

	excludedSlice := mapExcludedChannelIDs(excludedChIDs)
	if contact.FirstSourceChannelID != nil && *contact.FirstSourceChannelID > 0 && !excludedChIDs[*contact.FirstSourceChannelID] {
		var chCnt int64
		db.Model(&model.WAChannel{}).
			Where("id = ? AND share_mode = ? AND owner_user_id = ?", *contact.FirstSourceChannelID, model.ShareModePrivate, user.ID).
			Count(&chCnt)
		if chCnt > 0 {
			return true, false, true
		}
	}

	convQ := db.Table("conversations AS cv").
		Joins("INNER JOIN wa_channels AS ch ON ch.id = cv.channel_id").
		Where("cv.contact_id = ? AND ch.share_mode = ? AND ch.owner_user_id = ?", contact.ID, model.ShareModePrivate, user.ID)
	if len(excludedSlice) > 0 {
		convQ = convQ.Where("ch.id NOT IN ?", excludedSlice)
	}
	var privConvCnt int64
	convQ.Count(&privConvCnt)
	if privConvCnt > 0 {
		return true, false, true
	}

	return false, false, false
}

// LoadGroupAccessMap batch-loads explicit collaborators and private-channel-joined members for a list of group IDs.
func LoadGroupAccessMap(db *gorm.DB, groupIDs []uint, excludedChIDs map[uint]bool) map[uint]GroupAccessMeta {
	result := make(map[uint]GroupAccessMeta)
	if db == nil || len(groupIDs) == 0 {
		return result
	}

	seenGID := make(map[uint]struct{}, len(groupIDs))
	uniqGIDs := make([]uint, 0, len(groupIDs))
	for _, gid := range groupIDs {
		if gid == 0 {
			continue
		}
		if _, ok := seenGID[gid]; !ok {
			seenGID[gid] = struct{}{}
			uniqGIDs = append(uniqGIDs, gid)
		}
	}
	if len(uniqGIDs) == 0 {
		return result
	}

	var groups []model.Contact
	db.Select("id", "owner_user_id", "first_source_channel_id").
		Where("id IN ? AND is_group = ?", uniqGIDs, true).
		Find(&groups)
	if len(groups) == 0 {
		return result
	}

	groupByID := make(map[uint]model.Contact, len(groups))
	validGIDs := make([]uint, 0, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
		validGIDs = append(validGIDs, g.ID)
	}

	var users []model.User
	db.Select("id", "username", "display_name", "role", "avatar_url", "is_active").
		Where("is_active = ?", true).
		Order("id asc").
		Find(&users)
	userMap := make(map[uint]model.User, len(users))
	for _, u := range users {
		userMap[u.ID] = u
	}

	var privChannels []model.WAChannel
	db.Select("id", "owner_user_id", "status", "avatar_url").
		Where("share_mode = ? AND owner_user_id IS NOT NULL", model.ShareModePrivate).
		Order("id asc").
		Find(&privChannels)

	privChOwner := make(map[uint]uint, len(privChannels))
	type avatarCandidate struct {
		url    string
		online bool
	}
	privAvatarBest := make(map[uint]avatarCandidate)
	for _, ch := range privChannels {
		if excludedChIDs[ch.ID] || ch.OwnerUserID == nil || *ch.OwnerUserID == 0 {
			continue
		}
		uid := *ch.OwnerUserID
		privChOwner[ch.ID] = uid
		if av := strings.TrimSpace(ch.AvatarURL); av != "" {
			online := ch.Status == model.ChannelStatusOnline
			prev, exists := privAvatarBest[uid]
			if !exists || (!prev.online && online) {
				privAvatarBest[uid] = avatarCandidate{url: av, online: online}
			}
		}
	}

	var collabs []model.ContactCollaborator
	db.Where("contact_id IN ?", validGIDs).Order("id asc").Find(&collabs)
	manualByGroup := make(map[uint]map[uint]bool, len(validGIDs))
	for _, cl := range collabs {
		u, ok := userMap[cl.UserID]
		if !ok || u.Role == model.RoleAdmin {
			continue
		}
		if manualByGroup[cl.ContactID] == nil {
			manualByGroup[cl.ContactID] = make(map[uint]bool)
		}
		manualByGroup[cl.ContactID][cl.UserID] = true
	}

	var convs []model.Conversation
	db.Select("contact_id", "channel_id").
		Where("contact_id IN ?", validGIDs).
		Find(&convs)
	privJoinedByGroup := make(map[uint]map[uint]bool, len(validGIDs))
	addPrivJoined := func(gid, uid uint) {
		u, ok := userMap[uid]
		if !ok || u.Role == model.RoleAdmin {
			return
		}
		if privJoinedByGroup[gid] == nil {
			privJoinedByGroup[gid] = make(map[uint]bool)
		}
		privJoinedByGroup[gid][uid] = true
	}
	for _, g := range groups {
		if g.FirstSourceChannelID != nil {
			if uid, ok := privChOwner[*g.FirstSourceChannelID]; ok {
				addPrivJoined(g.ID, uid)
			}
		}
	}
	for _, cv := range convs {
		if uid, ok := privChOwner[cv.ChannelID]; ok {
			addPrivJoined(cv.ContactID, uid)
		}
	}

	for _, gid := range validGIDs {
		g := groupByID[gid]
		ownerUID := uint(0)
		if g.OwnerUserID != nil {
			ownerUID = *g.OwnerUserID
		}
		manualSet := manualByGroup[gid]
		privSet := privJoinedByGroup[gid]

		manualIDs := make([]uint, 0, len(manualSet))
		for uid := range manualSet {
			if uid != ownerUID {
				manualIDs = append(manualIDs, uid)
			}
		}
		sort.Slice(manualIDs, func(i, j int) bool { return manualIDs[i] < manualIDs[j] })

		privIDs := make([]uint, 0, len(privSet))
		for uid := range privSet {
			privIDs = append(privIDs, uid)
		}
		sort.Slice(privIDs, func(i, j int) bool { return privIDs[i] < privIDs[j] })

		collabSet := make(map[uint]struct{}, len(manualIDs)+len(privIDs))
		for _, uid := range manualIDs {
			collabSet[uid] = struct{}{}
		}
		for _, uid := range privIDs {
			if uid != ownerUID {
				collabSet[uid] = struct{}{}
			}
		}

		collabIDs := make([]uint, 0, len(collabSet))
		for uid := range collabSet {
			collabIDs = append(collabIDs, uid)
		}
		sort.Slice(collabIDs, func(i, j int) bool { return collabIDs[i] < collabIDs[j] })

		views := make([]GroupCollaboratorView, 0, len(collabIDs))
		for _, uid := range collabIDs {
			u := userMap[uid]
			av := strings.TrimSpace(u.AvatarURL)
			if av == "" {
				av = privAvatarBest[uid].url
			}
			views = append(views, GroupCollaboratorView{
				UserID:      u.ID,
				DisplayName: u.DisplayName,
				Username:    u.Username,
				Role:        u.Role,
				AvatarURL:   av,
				IsManual:    manualSet[uid],
				IsPrivateIn: privSet[uid],
			})
		}

		result[gid] = GroupAccessMeta{
			ContactID:            gid,
			OwnerUserID:          g.OwnerUserID,
			Collaborators:        views,
			ManualUserIDs:        manualIDs,
			PrivateJoinedUserIDs: privIDs,
		}
	}

	return result
}
