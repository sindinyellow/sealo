package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sindinyellow/sealo/internal/core/storage"
	"github.com/sindinyellow/sealo/internal/model"
)

type ossConfigReq struct {
	Enabled          *bool   `json:"enabled"`
	Endpoint         *string `json:"endpoint"`
	InternalEndpoint *string `json:"internal_endpoint"`
	Bucket           *string `json:"bucket"`
	AccessKeyID      *string `json:"access_key_id"`
	AccessKeySecret  *string `json:"access_key_secret"`
	Prefix           *string `json:"prefix"`
	CustomDomain     *string `json:"custom_domain"`
	SignTTLSeconds   *int    `json:"sign_ttl_seconds"`
}

func (s *Server) handleGetOSSConfig(c *gin.Context) {
	if s.mediaStore == nil {
		c.JSON(http.StatusOK, gin.H{"oss_config": storage.OSSConfig{}.View(false, "none")})
		return
	}
	c.JSON(http.StatusOK, gin.H{"oss_config": s.mediaStore.CurrentView()})
}

func mergeOSSConfig(existing storage.OSSConfig, req ossConfigReq) storage.OSSConfig {
	next := existing
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
	if req.Endpoint != nil {
		next.Endpoint = *req.Endpoint
	}
	if req.InternalEndpoint != nil {
		next.InternalEndpoint = *req.InternalEndpoint
	}
	if req.Bucket != nil {
		next.Bucket = *req.Bucket
	}
	if req.AccessKeyID != nil {
		next.AccessKeyID = *req.AccessKeyID
	}
	if req.Prefix != nil {
		next.Prefix = *req.Prefix
	}
	if req.CustomDomain != nil {
		next.CustomDomain = *req.CustomDomain
	}
	if req.SignTTLSeconds != nil {
		next.SignTTLSeconds = *req.SignTTLSeconds
	}
	if req.AccessKeySecret != nil {
		sec := strings.TrimSpace(*req.AccessKeySecret)
		if sec == "__CLEAR__" {
			next.AccessKeySecret = ""
			if req.Enabled == nil {
				next.Enabled = false
			}
		} else if sec != "" && !strings.Contains(sec, "****") {
			next.AccessKeySecret = sec
		}
	}
	return next.Normalize()
}

func (s *Server) handleUpdateOSSConfig(c *gin.Context) {
	var req ossConfigReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "OSS 配置参数格式错误"})
		return
	}

	existing, _ := storage.LoadOSSConfig(s.db)
	nextCfg := mergeOSSConfig(existing, req)

	if nextCfg.Enabled {
		if !nextCfg.IsReady() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "启用阿里云 OSS 必须完整填写 Endpoint、Bucket、AccessKey ID 与 AccessKey Secret"})
			return
		}
		if _, err := storage.NewOSSClient(nextCfg); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	raw, _ := json.Marshal(nextCfg)
	if err := s.saveSetting(s.db, model.SettingOSSConfig, string(raw)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存阿里云 OSS 配置失败"})
		return
	}

	var view storage.OSSConfigView
	if s.mediaStore != nil {
		view = s.mediaStore.Reload()
	} else {
		view = nextCfg.View(false, "database")
	}

	msg := "阿里云 OSS 存储配置已保存（当前使用本地磁盘归档）"
	if view.Active {
		msg = "阿里云 OSS 存储配置已保存并即时生效"
	}
	c.JSON(http.StatusOK, gin.H{
		"oss_config": view,
		"message":    msg,
	})
}

func (s *Server) handleTestOSSConfig(c *gin.Context) {
	existing, _ := storage.LoadOSSConfig(s.db)
	testCfg := existing

	if c.Request.ContentLength != 0 {
		var req ossConfigReq
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "OSS 测试参数格式错误"})
			return
		}
		testCfg = mergeOSSConfig(existing, req)
	}

	cli, err := storage.NewOSSClient(testCfg)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	detail, err := cli.TestConnection(ctx)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":      true,
		"message": detail,
	})
}
