package server

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

func (s *Server) isSandboxSimEnabled() bool {
	return s.getSetting(model.SettingEnableSandboxSim, "false") == "true"
}

func (s *Server) excludedSimChannelIDs() map[uint]bool {
	if s.isSandboxSimEnabled() {
		return nil
	}
	return s.sandboxSimChannelIDSet()
}

func (s *Server) sandboxSimChannelIDSet() map[uint]bool {
	var simCandidates []model.WAChannel
	s.db.Where("device_note = ?", model.DeviceNoteSandboxLab).Find(&simCandidates)
	ids := make(map[uint]bool)
	for _, ch := range simCandidates {
		if model.IsSandboxSimChannel(ch) {
			ids[ch.ID] = true
		}
	}
	return ids
}

func (s *Server) pureSandboxSimContactIDSet(simChIDs map[uint]bool) map[uint]bool {
	res := make(map[uint]bool)
	if len(simChIDs) == 0 {
		return res
	}
	simIDSlice := make([]uint, 0, len(simChIDs))
	for id := range simChIDs {
		simIDSlice = append(simIDSlice, id)
	}

	candidateIDs := make(map[uint]bool)
	var srcContacts []uint
	s.db.Model(&model.Contact{}).
		Where("first_source_channel_id IN ?", simIDSlice).
		Pluck("id", &srcContacts)
	for _, cid := range srcContacts {
		candidateIDs[cid] = true
	}

	var simConvContacts []uint
	s.db.Model(&model.Conversation{}).
		Where("channel_id IN ?", simIDSlice).
		Pluck("contact_id", &simConvContacts)
	for _, cid := range simConvContacts {
		candidateIDs[cid] = true
	}

	if len(candidateIDs) == 0 {
		return res
	}

	candSlice := make([]uint, 0, len(candidateIDs))
	for cid := range candidateIDs {
		candSlice = append(candSlice, cid)
	}

	// Exclude any contact that has conversations or messages on real / non-sandbox channels.
	hasNonSim := make(map[uint]bool)
	var nonSimConvContacts []uint
	s.db.Model(&model.Conversation{}).
		Where("contact_id IN ? AND channel_id NOT IN ?", candSlice, simIDSlice).
		Pluck("contact_id", &nonSimConvContacts)
	for _, cid := range nonSimConvContacts {
		hasNonSim[cid] = true
	}

	var nonSimMsgContacts []uint
	s.db.Model(&model.Message{}).
		Where("contact_id IN ? AND channel_id NOT IN ?", candSlice, simIDSlice).
		Pluck("contact_id", &nonSimMsgContacts)
	for _, cid := range nonSimMsgContacts {
		hasNonSim[cid] = true
	}

	for cid := range candidateIDs {
		if !hasNonSim[cid] {
			res[cid] = true
		}
	}
	return res
}

func (s *Server) filterVisibleChannels(channels []model.WAChannel) []model.WAChannel {
	if s.isSandboxSimEnabled() {
		return channels
	}
	out := make([]model.WAChannel, 0, len(channels))
	for _, ch := range channels {
		if model.IsSandboxSimChannel(ch) {
			continue
		}
		out = append(out, ch)
	}
	return out
}

func mapKeysToSlice(m map[uint]bool) []uint {
	out := make([]uint, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	return out
}

func (s *Server) handlePurgeSimulationData(c *gin.Context) {
	simChIDs := s.sandboxSimChannelIDSet()
	simContactIDs := s.pureSandboxSimContactIDSet(simChIDs)

	simChSlice := mapKeysToSlice(simChIDs)
	simContactSlice := mapKeysToSlice(simContactIDs)

	if s.waMgr != nil {
		for _, id := range simChSlice {
			s.waMgr.StopChannel(id)
		}
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if len(simContactSlice) > 0 {
			if err := tx.Where("contact_id IN ?", simContactSlice).Delete(&model.ContactIdentity{}).Error; err != nil {
				return err
			}
			if err := tx.Where("contact_id IN ?", simContactSlice).Delete(&model.ContactFollowUp{}).Error; err != nil {
				return err
			}
			if err := tx.Where("contact_id IN ?", simContactSlice).Delete(&model.ContactCollaborator{}).Error; err != nil {
				return err
			}
			if err := tx.Where("contact_id IN ?", simContactSlice).Delete(&model.Message{}).Error; err != nil {
				return err
			}
			if err := tx.Where("contact_id IN ?", simContactSlice).Delete(&model.Conversation{}).Error; err != nil {
				return err
			}
			if err := tx.Where("contact_id IN ?", simContactSlice).Delete(&model.RiskAlert{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", simContactSlice).Delete(&model.Contact{}).Error; err != nil {
				return err
			}
		}

		if len(simChSlice) > 0 {
			if err := tx.Model(&model.Contact{}).
				Where("first_source_channel_id IN ?", simChSlice).
				Update("first_source_channel_id", nil).Error; err != nil {
				return err
			}
			if err := tx.Where("channel_id IN ?", simChSlice).Delete(&model.Message{}).Error; err != nil {
				return err
			}
			if err := tx.Where("channel_id IN ?", simChSlice).Delete(&model.Conversation{}).Error; err != nil {
				return err
			}
			if err := tx.Where("channel_id IN ?", simChSlice).Delete(&model.RiskAlert{}).Error; err != nil {
				return err
			}
			if err := tx.Where("channel_id IN ?", simChSlice).Delete(&model.RoutingRule{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", simChSlice).Delete(&model.WAChannel{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清理模拟数据失败: " + err.Error()})
		return
	}

	s.hub.BroadcastAll("channel.updated", map[string]any{"purged": true})

	c.JSON(http.StatusOK, gin.H{
		"purged_channels": len(simChSlice),
		"purged_contacts": len(simContactSlice),
		"message":         fmt.Sprintf("已彻底清理 %d 个模拟通道及 %d 个模拟测试客户会话", len(simChSlice), len(simContactSlice)),
	})
}
