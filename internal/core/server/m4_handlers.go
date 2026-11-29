package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/model"
)

func (s *Server) handleListWhitelists(c *gin.Context) {
	var items []model.PaymentWhitelist
	s.db.Order("id desc").Find(&items)
	c.JSON(http.StatusOK, gin.H{"whitelists": items})
}

type createWhitelistReq struct {
	Category string `json:"category" binding:"required"` // paypal_email / bank_account / domain / crypto_addr
	Pattern  string `json:"pattern" binding:"required"`
	Label    string `json:"label" binding:"required"`
}

func (s *Server) handleCreateWhitelist(c *gin.Context) {
	var req createWhitelistReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请完整填写白名单类型、匹配值与备注名称"})
		return
	}

	cat := strings.TrimSpace(req.Category)
	switch cat {
	case "paypal_email", "bank_account", "domain", "crypto_addr":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的白名单类型"})
		return
	}

	item := model.PaymentWhitelist{
		Category: cat,
		Pattern:  strings.TrimSpace(req.Pattern),
		Label:    strings.TrimSpace(req.Label),
		Enabled:  true,
	}
	if err := s.db.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存收款白名单失败"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"whitelist": item})
}

type toggleWhitelistReq struct {
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleUpdateWhitelist(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的白名单 ID"})
		return
	}
	var req toggleWhitelistReq
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数错误"})
		return
	}
	s.db.Model(&model.PaymentWhitelist{}).Where("id = ?", id).Update("enabled", *req.Enabled)
	c.JSON(http.StatusOK, gin.H{"updated": true})
}

func (s *Server) handleDeleteWhitelist(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的白名单 ID"})
		return
	}
	s.db.Delete(&model.PaymentWhitelist{}, id)
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
