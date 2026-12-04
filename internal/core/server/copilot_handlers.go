package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/auth"
	"github.com/sindinyellow/sealo/internal/core/copilot"
	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/model"
)

func (s *Server) handleCopilotListMessages(c *gin.Context) {
	user := auth.CurrentUser(c)
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	msgs, draft, err := s.copilot.ListMessages(user, copilot.DefaultWorkbenchSessionKey(user.ID), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"messages":      msgs,
		"pending_draft": draft,
	})
}

type copilotChatReq struct {
	Message         string `json:"message" binding:"required"`
	ActiveContactID *uint  `json:"active_contact_id"`
}

func (s *Server) handleCopilotChat(c *gin.Context) {
	user := auth.CurrentUser(c)
	var req copilotChatReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Message) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入要咨询或执行的指令"})
		return
	}

	out, err := s.copilot.Chat(c.Request.Context(), copilot.ChatInput{
		SessionKey:      copilot.DefaultWorkbenchSessionKey(user.ID),
		EntryChannel:    model.AIEntryWorkbench,
		User:            user,
		Message:         req.Message,
		ActiveContactID: req.ActiveContactID,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) handleCopilotConfirmDraft(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的草稿 ID"})
		return
	}
	user := auth.CurrentUser(c)

	draft, sentMsg, assistantMsg, confirmErr := s.copilot.ConfirmDraft(c.Request.Context(), user, uint(id))
	if confirmErr != nil {
		if errors.Is(confirmErr, copilot.ErrDraftConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": confirmErr.Error()})
			return
		}
		if sentMsg != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":           confirmErr.Error(),
				"sent_message_id": sentMsg.ID,
			})
			return
		}
		var outErr *inbox.OutboundError
		if errors.As(confirmErr, &outErr) {
			resp := gin.H{"error": outErr.Message}
			if outErr.Code != "" {
				resp["code"] = outErr.Code
			}
			if outErr.MatchedToken != "" {
				resp["matched_token"] = outErr.MatchedToken
			}
			c.JSON(outErr.HTTPStatus, resp)
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": confirmErr.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"draft":             draft,
		"message":           sentMsg,
		"assistant_message": assistantMsg,
	})
}

func (s *Server) handleCopilotCancelDraft(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的草稿 ID"})
		return
	}
	user := auth.CurrentUser(c)

	draft, assistantMsg, cancelErr := s.copilot.CancelDraft(user, uint(id))
	if cancelErr != nil {
		if errors.Is(cancelErr, copilot.ErrDraftConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": cancelErr.Error(), "draft": draft})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": cancelErr.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"draft":             draft,
		"assistant_message": assistantMsg,
	})
}

func (s *Server) handleCopilotReconcileDraft(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的草稿 ID"})
		return
	}
	user := auth.CurrentUser(c)

	draft, changed, recErr := s.copilot.ReconcileDraft(user, uint(id))
	if recErr != nil {
		if errors.Is(recErr, copilot.ErrDraftConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": recErr.Error(), "draft": draft})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": recErr.Error(), "draft": draft})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"draft":   draft,
		"changed": changed,
	})
}

func (s *Server) handleCopilotClearMessages(c *gin.Context) {
	user := auth.CurrentUser(c)
	if err := s.copilot.ClearSession(user, copilot.DefaultWorkbenchSessionKey(user.ID)); err != nil {
		if errors.Is(err, copilot.ErrDraftConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清空助理会话失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"cleared": true})
}

func (s *Server) handleListAIRuns(c *gin.Context) {
	profile := strings.TrimSpace(c.Query("profile"))
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	if limit <= 0 {
		limit = 30
	} else if limit > 100 {
		limit = 100
	}

	q := s.db.Model(&model.AIRunLog{})
	if profile != "" {
		q = q.Where("profile = ?", profile)
	}
	var runs []model.AIRunLog
	q.Order("id desc").Limit(limit).Find(&runs)

	c.JSON(http.StatusOK, gin.H{"runs": runs})
}
