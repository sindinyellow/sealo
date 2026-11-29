package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

const (
	defaultOSSPrefix  = "sealo/media"
	defaultOSSSignTTL = 3600
	minOSSSignTTL     = 300
	maxOSSSignTTL     = 86400
	maxOSSReadBytes   = 110 << 20 // 110 MB guard
)

// OSSConfig defines Aliyun OSS integration parameters persisted in SystemSetting or environment variables.
type OSSConfig struct {
	Enabled          bool   `json:"enabled"`
	Endpoint         string `json:"endpoint"`          // e.g. oss-cn-hangzhou.aliyuncs.com
	InternalEndpoint string `json:"internal_endpoint"` // optional: e.g. oss-cn-hangzhou-internal.aliyuncs.com
	Bucket           string `json:"bucket"`
	AccessKeyID      string `json:"access_key_id"`
	AccessKeySecret  string `json:"access_key_secret"`
	Prefix           string `json:"prefix"`           // default "sealo/media"
	CustomDomain     string `json:"custom_domain"`    // optional CNAME / CDN domain
	SignTTLSeconds   int    `json:"sign_ttl_seconds"` // default 3600, clamped to [300, 86400]
}

// OSSConfigView is the admin-facing sanitized view of OSSConfig (never exposing AccessKeySecret in plaintext).
type OSSConfigView struct {
	Enabled                bool   `json:"enabled"`
	Active                 bool   `json:"active"`
	Endpoint               string `json:"endpoint"`
	InternalEndpoint       string `json:"internal_endpoint"`
	Bucket                 string `json:"bucket"`
	AccessKeyID            string `json:"access_key_id"`
	HasAccessKeySecret     bool   `json:"has_access_key_secret"`
	AccessKeySecretPreview string `json:"access_key_secret_preview"`
	Prefix                 string `json:"prefix"`
	CustomDomain           string `json:"custom_domain"`
	SignTTLSeconds         int    `json:"sign_ttl_seconds"`
	ConfigSource           string `json:"config_source"` // "database" | "env" | "none"
}

// IsReady reports whether the minimum required credentials for OSS requests are present.
func (c OSSConfig) IsReady() bool {
	return strings.TrimSpace(c.Endpoint) != "" &&
		strings.TrimSpace(c.Bucket) != "" &&
		strings.TrimSpace(c.AccessKeyID) != "" &&
		strings.TrimSpace(c.AccessKeySecret) != ""
}

// Normalize cleans whitespace, object prefix, and presign TTL bounds.
func (c OSSConfig) Normalize() OSSConfig {
	c.Endpoint = strings.TrimSpace(c.Endpoint)
	c.InternalEndpoint = strings.TrimSpace(c.InternalEndpoint)
	c.Bucket = strings.TrimSpace(c.Bucket)
	c.AccessKeyID = strings.TrimSpace(c.AccessKeyID)
	c.AccessKeySecret = strings.TrimSpace(c.AccessKeySecret)
	c.CustomDomain = strings.TrimSpace(c.CustomDomain)

	p := strings.ReplaceAll(strings.TrimSpace(c.Prefix), "\\", "/")
	p = strings.Trim(p, "/")
	if p == "" {
		p = defaultOSSPrefix
	}
	c.Prefix = p

	if c.SignTTLSeconds <= 0 {
		c.SignTTLSeconds = defaultOSSSignTTL
	} else if c.SignTTLSeconds < minOSSSignTTL {
		c.SignTTLSeconds = minOSSSignTTL
	} else if c.SignTTLSeconds > maxOSSSignTTL {
		c.SignTTLSeconds = maxOSSSignTTL
	}
	return c
}

// View returns a secret-masked representation suitable for admin API responses.
func (c OSSConfig) View(active bool, source string) OSSConfigView {
	norm := c.Normalize()
	if source == "" {
		source = "none"
	}
	return OSSConfigView{
		Enabled:                norm.Enabled,
		Active:                 active,
		Endpoint:               norm.Endpoint,
		InternalEndpoint:       norm.InternalEndpoint,
		Bucket:                 norm.Bucket,
		AccessKeyID:            norm.AccessKeyID,
		HasAccessKeySecret:     norm.AccessKeySecret != "",
		AccessKeySecretPreview: MaskSecret(norm.AccessKeySecret),
		Prefix:                 norm.Prefix,
		CustomDomain:           norm.CustomDomain,
		SignTTLSeconds:         norm.SignTTLSeconds,
		ConfigSource:           source,
	}
}

// MaskSecret masks sensitive keys while keeping short prefix/suffix hints for admin verification.
func MaskSecret(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 8 {
		return s[:4] + "****" + s[len(s)-4:]
	}
	return "****"
}

func loadOSSConfigFromEnv() (cfg OSSConfig, hasAny bool) {
	endpoint := strings.TrimSpace(os.Getenv("SEALO_OSS_ENDPOINT"))
	internalEndpoint := strings.TrimSpace(os.Getenv("SEALO_OSS_INTERNAL_ENDPOINT"))
	bucket := strings.TrimSpace(os.Getenv("SEALO_OSS_BUCKET"))
	akID := strings.TrimSpace(os.Getenv("SEALO_OSS_ACCESS_KEY_ID"))
	akSecret := strings.TrimSpace(os.Getenv("SEALO_OSS_ACCESS_KEY_SECRET"))
	prefix := strings.TrimSpace(os.Getenv("SEALO_OSS_PREFIX"))
	customDomain := strings.TrimSpace(os.Getenv("SEALO_OSS_CUSTOM_DOMAIN"))
	rawEnabled := strings.TrimSpace(os.Getenv("SEALO_OSS_ENABLED"))
	rawTTL := strings.TrimSpace(os.Getenv("SEALO_OSS_SIGN_TTL"))

	hasAny = endpoint != "" || internalEndpoint != "" || bucket != "" || akID != "" || akSecret != "" || prefix != "" || customDomain != "" || rawEnabled != "" || rawTTL != ""

	ttl := 0
	if rawTTL != "" {
		if parsed, err := strconv.Atoi(rawTTL); err == nil && parsed > 0 {
			ttl = parsed
		}
	}

	cfg = OSSConfig{
		Endpoint:         endpoint,
		InternalEndpoint: internalEndpoint,
		Bucket:           bucket,
		AccessKeyID:      akID,
		AccessKeySecret:  akSecret,
		Prefix:           prefix,
		CustomDomain:     customDomain,
		SignTTLSeconds:   ttl,
	}

	switch strings.ToLower(rawEnabled) {
	case "true", "1", "yes", "on":
		cfg.Enabled = true
	case "false", "0", "no", "off":
		cfg.Enabled = false
	default:
		if cfg.IsReady() {
			cfg.Enabled = true
		}
	}

	return cfg, hasAny
}

// LoadOSSConfig resolves effective OSS configuration from SystemSetting (with SEALO_OSS_* env fallback).
func LoadOSSConfig(db *gorm.DB) (OSSConfig, bool) {
	envCfg, hasEnv := loadOSSConfigFromEnv()

	var dbCfg OSSConfig
	fromDB := false
	if db != nil {
		var st model.SystemSetting
		if err := db.Where("key = ?", model.SettingOSSConfig).Limit(1).Find(&st).Error; err == nil && strings.TrimSpace(st.ValueJSON) != "" {
			if err := json.Unmarshal([]byte(st.ValueJSON), &dbCfg); err == nil {
				fromDB = true
			}
		}
	}

	if !fromDB {
		if !hasEnv {
			return OSSConfig{}.Normalize(), false
		}
		return envCfg.Normalize(), false
	}

	merged := dbCfg
	if strings.TrimSpace(merged.Endpoint) == "" {
		merged.Endpoint = envCfg.Endpoint
	}
	if strings.TrimSpace(merged.InternalEndpoint) == "" {
		merged.InternalEndpoint = envCfg.InternalEndpoint
	}
	if strings.TrimSpace(merged.Bucket) == "" {
		merged.Bucket = envCfg.Bucket
	}
	if strings.TrimSpace(merged.AccessKeyID) == "" {
		merged.AccessKeyID = envCfg.AccessKeyID
	}
	if strings.TrimSpace(merged.AccessKeySecret) == "" {
		merged.AccessKeySecret = envCfg.AccessKeySecret
	}
	if strings.TrimSpace(merged.Prefix) == "" {
		merged.Prefix = envCfg.Prefix
	}
	if strings.TrimSpace(merged.CustomDomain) == "" {
		merged.CustomDomain = envCfg.CustomDomain
	}
	if merged.SignTTLSeconds <= 0 {
		merged.SignTTLSeconds = envCfg.SignTTLSeconds
	}
	return merged.Normalize(), true
}

type parsedEndpoint struct {
	scheme    string
	host      string
	pathStyle bool
}

// OSSClient is a lightweight zero-dependency Aliyun OSS REST client using OSS V1 HMAC-SHA1 signatures.
type OSSClient struct {
	cfg        OSSConfig
	apiEP      parsedEndpoint
	publicEP   parsedEndpoint
	useCNAME   bool
	httpClient *http.Client
}

// NewOSSClient validates config and constructs an OSSClient ready for uploads, reads, deletes, and presigning.
func NewOSSClient(rawCfg OSSConfig) (*OSSClient, error) {
	cfg := rawCfg.Normalize()
	if cfg.Endpoint == "" {
		return nil, errors.New("请填写 OSS Endpoint（例如 oss-cn-hangzhou.aliyuncs.com）")
	}
	if cfg.Bucket == "" {
		return nil, errors.New("请填写 OSS Bucket 名称")
	}
	if cfg.AccessKeyID == "" {
		return nil, errors.New("请填写 OSS AccessKey ID")
	}
	if cfg.AccessKeySecret == "" {
		return nil, errors.New("请填写 OSS AccessKey Secret")
	}

	rawAPI := cfg.Endpoint
	if cfg.InternalEndpoint != "" {
		rawAPI = cfg.InternalEndpoint
	}
	apiEP, err := parseEndpoint(rawAPI, cfg.Bucket, false)
	if err != nil {
		return nil, fmt.Errorf("无效的 OSS API Endpoint: %w", err)
	}

	var publicEP parsedEndpoint
	useCNAME := false
	if cfg.CustomDomain != "" {
		publicEP, err = parseEndpoint(cfg.CustomDomain, cfg.Bucket, true)
		if err != nil {
			return nil, fmt.Errorf("无效的自定义域名: %w", err)
		}
		useCNAME = true
	} else {
		pubRaw := normalizePublicEndpoint(cfg.Endpoint)
		publicEP, err = parseEndpoint(pubRaw, cfg.Bucket, false)
		if err != nil {
			return nil, fmt.Errorf("无效的 OSS 公网 Endpoint: %w", err)
		}
	}

	return &OSSClient{
		cfg:      cfg,
		apiEP:    apiEP,
		publicEP: publicEP,
		useCNAME: useCNAME,
		httpClient: &http.Client{
			Timeout: 45 * time.Second,
		},
	}, nil
}

func normalizePublicEndpoint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if idx := strings.Index(lower, "-internal.aliyuncs.com"); idx >= 0 {
		return trimmed[:idx] + trimmed[idx+len("-internal"):]
	}
	return trimmed
}

func parseEndpoint(raw string, bucket string, isCNAME bool) (parsedEndpoint, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return parsedEndpoint{}, errors.New("地址不能为空")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return parsedEndpoint{}, errors.New("地址格式无效")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return parsedEndpoint{}, fmt.Errorf("不支持的协议 %q", scheme)
	}
	host := strings.TrimSpace(u.Host)
	if !isCNAME && bucket != "" {
		prefix := strings.ToLower(bucket) + "."
		if strings.HasPrefix(strings.ToLower(host), prefix) {
			host = host[len(prefix):]
		}
	}
	hostname := u.Hostname()
	if !isCNAME && bucket != "" {
		prefix := strings.ToLower(bucket) + "."
		if strings.HasPrefix(strings.ToLower(hostname), prefix) {
			hostname = hostname[len(prefix):]
		}
	}
	pathStyle := strings.EqualFold(hostname, "localhost") || net.ParseIP(hostname) != nil
	return parsedEndpoint{
		scheme:    scheme,
		host:      host,
		pathStyle: pathStyle,
	}, nil
}

func (c *OSSClient) rawObjectKey(filename string) (string, error) {
	safe, ok := sanitizeMediaFilename(filename)
	if !ok {
		return "", fmt.Errorf("无效的对象文件名: %q", filename)
	}
	if c.cfg.Prefix == "" {
		return safe, nil
	}
	return c.cfg.Prefix + "/" + safe, nil
}

func escapeObjectKey(rawKey string) string {
	parts := strings.Split(rawKey, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func (c *OSSClient) buildRequestURL(ep parsedEndpoint, rawKey string, cname bool) string {
	escaped := escapeObjectKey(rawKey)
	if cname && !ep.pathStyle {
		if escaped == "" {
			return fmt.Sprintf("%s://%s/", ep.scheme, ep.host)
		}
		return fmt.Sprintf("%s://%s/%s", ep.scheme, ep.host, escaped)
	}
	if ep.pathStyle {
		if escaped == "" {
			return fmt.Sprintf("%s://%s/%s/", ep.scheme, ep.host, url.PathEscape(c.cfg.Bucket))
		}
		return fmt.Sprintf("%s://%s/%s/%s", ep.scheme, ep.host, url.PathEscape(c.cfg.Bucket), escaped)
	}
	if escaped == "" {
		return fmt.Sprintf("%s://%s.%s/", ep.scheme, c.cfg.Bucket, ep.host)
	}
	return fmt.Sprintf("%s://%s.%s/%s", ep.scheme, c.cfg.Bucket, ep.host, escaped)
}

func signHMACSHA1(secret, stringToSign string) string {
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (c *OSSClient) signRequest(req *http.Request, contentType string, canonicalResource string) {
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	var ossKeys []string
	ossHeaderMap := make(map[string]string)
	for k, vals := range req.Header {
		lk := strings.ToLower(strings.TrimSpace(k))
		if strings.HasPrefix(lk, "x-oss-") {
			ossKeys = append(ossKeys, lk)
			cleaned := make([]string, len(vals))
			for i, v := range vals {
				cleaned[i] = strings.TrimSpace(v)
			}
			ossHeaderMap[lk] = strings.Join(cleaned, ",")
		}
	}
	sort.Strings(ossKeys)
	var canonicalOSSHeaders strings.Builder
	for _, k := range ossKeys {
		canonicalOSSHeaders.WriteString(k)
		canonicalOSSHeaders.WriteByte(':')
		canonicalOSSHeaders.WriteString(ossHeaderMap[k])
		canonicalOSSHeaders.WriteByte('\n')
	}

	contentMD5 := req.Header.Get("Content-MD5")
	stringToSign := req.Method + "\n" +
		contentMD5 + "\n" +
		contentType + "\n" +
		date + "\n" +
		canonicalOSSHeaders.String() +
		canonicalResource

	sig := signHMACSHA1(c.cfg.AccessKeySecret, stringToSign)
	req.Header.Set("Authorization", "OSS "+c.cfg.AccessKeyID+":"+sig)
}

// PutObject uploads media bytes into the configured Aliyun OSS bucket.
func (c *OSSClient) PutObject(ctx context.Context, filename string, data []byte, contentType string) error {
	rawKey, err := c.rawObjectKey(filename)
	if err != nil {
		return err
	}
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	targetURL := c.buildRequestURL(c.apiEP, rawKey, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Cache-Control", "private, max-age=86400")
	c.signRequest(req, ct, "/"+c.cfg.Bucket+"/"+rawKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return parseOSSError(resp.StatusCode, body)
	}
	return nil
}

// HeadObject checks whether an object exists in the configured OSS bucket.
func (c *OSSClient) HeadObject(ctx context.Context, filename string) (bool, error) {
	rawKey, err := c.rawObjectKey(filename)
	if err != nil {
		return false, err
	}
	targetURL := c.buildRequestURL(c.apiEP, rawKey, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return false, err
	}
	c.signRequest(req, "", "/"+c.cfg.Bucket+"/"+rawKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return false, parseOSSError(resp.StatusCode, body)
}

// GetObject fetches an object's bytes from Aliyun OSS.
func (c *OSSClient) GetObject(ctx context.Context, filename string) ([]byte, error) {
	rawKey, err := c.rawObjectKey(filename)
	if err != nil {
		return nil, err
	}
	targetURL := c.buildRequestURL(c.apiEP, rawKey, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	c.signRequest(req, "", "/"+c.cfg.Bucket+"/"+rawKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, parseOSSError(resp.StatusCode, body)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOSSReadBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxOSSReadBytes {
		return nil, errors.New("OSS 对象大小超出系统读取限制")
	}
	return data, nil
}

// DeleteObject removes an object from Aliyun OSS (404 is treated as already absent).
func (c *OSSClient) DeleteObject(ctx context.Context, filename string) error {
	rawKey, err := c.rawObjectKey(filename)
	if err != nil {
		return err
	}
	targetURL := c.buildRequestURL(c.apiEP, rawKey, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, targetURL, nil)
	if err != nil {
		return err
	}
	c.signRequest(req, "", "/"+c.cfg.Bucket+"/"+rawKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return parseOSSError(resp.StatusCode, body)
}

type listBucketResult struct {
	Contents []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
	IsTruncated bool   `xml:"IsTruncated"`
	NextMarker  string `xml:"NextMarker"`
}

// ListObjectsByPrefix lists object basenames matching a filename prefix under the configured OSS Prefix.
func (c *OSSClient) ListObjectsByPrefix(ctx context.Context, namePrefix string) ([]string, error) {
	cleanPrefix := strings.TrimSpace(namePrefix)
	if cleanPrefix == "" || strings.ContainsAny(cleanPrefix, `/\`) {
		return nil, fmt.Errorf("无效的对象前缀: %q", namePrefix)
	}
	fullPrefix := cleanPrefix
	if c.cfg.Prefix != "" {
		fullPrefix = c.cfg.Prefix + "/" + cleanPrefix
	}

	baseBucketURL := c.buildRequestURL(c.apiEP, "", false)
	marker := ""
	var out []string
	seen := make(map[string]struct{})

	for page := 0; page < 5; page++ {
		q := url.Values{}
		q.Set("prefix", fullPrefix)
		q.Set("max-keys", "200")
		if marker != "" {
			q.Set("marker", marker)
		}
		targetURL := baseBucketURL + "?" + q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		// OSS V1 canonicalized resource for ListObjects excludes query params like prefix/marker/max-keys.
		c.signRequest(req, "", "/"+c.cfg.Bucket+"/")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, parseOSSError(resp.StatusCode, body)
		}

		var parsed listBucketResult
		if err := xml.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("解析 OSS 对象列表响应失败: %w", err)
		}
		for _, item := range parsed.Contents {
			base := path.Base(strings.TrimSpace(item.Key))
			if base != "" && base != "." && base != ".." && strings.HasPrefix(base, cleanPrefix) {
				if _, exists := seen[base]; !exists {
					seen[base] = struct{}{}
					out = append(out, base)
				}
			}
		}
		if !parsed.IsTruncated || strings.TrimSpace(parsed.NextMarker) == "" {
			break
		}
		marker = strings.TrimSpace(parsed.NextMarker)
	}
	return out, nil
}

// SignGetURL generates a time-limited V1 presigned GET URL for browser media access.
func (c *OSSClient) SignGetURL(filename string) (signedURL string, ttlSeconds int, err error) {
	rawKey, err := c.rawObjectKey(filename)
	if err != nil {
		return "", 0, err
	}
	ttlSeconds = c.cfg.SignTTLSeconds
	expires := time.Now().Unix() + int64(ttlSeconds)
	canonicalResource := "/" + c.cfg.Bucket + "/" + rawKey
	stringToSign := "GET\n\n\n" + strconv.FormatInt(expires, 10) + "\n" + canonicalResource
	sig := signHMACSHA1(c.cfg.AccessKeySecret, stringToSign)

	baseObjURL := c.buildRequestURL(c.publicEP, rawKey, c.useCNAME)
	q := url.Values{}
	q.Set("OSSAccessKeyId", c.cfg.AccessKeyID)
	q.Set("Expires", strconv.FormatInt(expires, 10))
	q.Set("Signature", sig)
	return baseObjURL + "?" + q.Encode(), ttlSeconds, nil
}

// TestConnection performs a round-trip write -> head -> presign -> delete check against the configured Bucket.
func (c *OSSClient) TestConnection(ctx context.Context) (string, error) {
	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	probeName := fmt.Sprintf("_sealo_probe_%d_%s.txt", time.Now().Unix(), hex.EncodeToString(rnd))
	payload := []byte("sealo-oss-health-probe")

	if err := c.PutObject(ctx, probeName, payload, "text/plain; charset=utf-8"); err != nil {
		return "", fmt.Errorf("写入测试文件失败：%w", err)
	}
	defer func() {
		delCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.DeleteObject(delCtx, probeName)
	}()

	exists, err := c.HeadObject(ctx, probeName)
	if err != nil {
		return "", fmt.Errorf("校验测试文件失败：%w", err)
	}
	if !exists {
		return "", errors.New("上传后未检索到测试文件，请检查 Bucket 权限设置")
	}

	signedURL, ttl, err := c.SignGetURL(probeName)
	if err != nil || signedURL == "" {
		return "", fmt.Errorf("生成预签名访问链接失败：%w", err)
	}

	return fmt.Sprintf("阿里云 OSS 连通性校验通过（Bucket: %s，目录前缀: %s/，预签名有效期: %ds）", c.cfg.Bucket, c.cfg.Prefix, ttl), nil
}

type ossErrorResponse struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func parseOSSError(status int, body []byte) error {
	var parsed ossErrorResponse
	if len(body) > 0 && xml.Unmarshal(body, &parsed) == nil && strings.TrimSpace(parsed.Code) != "" {
		code := strings.TrimSpace(parsed.Code)
		msg := strings.TrimSpace(parsed.Message)
		switch code {
		case "InvalidAccessKeyId":
			return fmt.Errorf("AccessKey ID 不存在或已被禁用（%s）", code)
		case "SignatureDoesNotMatch":
			return fmt.Errorf("AccessKey Secret 签名校验失败，请检查密钥是否填写正确（%s）", code)
		case "NoSuchBucket":
			return fmt.Errorf("指定的 Bucket 不存在，或与 Endpoint 所在地域不匹配（%s）", code)
		case "AccessDenied":
			return fmt.Errorf("当前 AccessKey 无权读写该 Bucket，请核对 RAM 授权策略（%s）", code)
		case "RequestTimeTooSkewed":
			return fmt.Errorf("服务器系统时间与阿里云 OSS 偏差过大，请校准系统时钟（%s）", code)
		case "InvalidBucketName":
			return fmt.Errorf("Bucket 名称格式无效（%s）", code)
		default:
			if msg != "" {
				return fmt.Errorf("OSS 请求失败 HTTP %d [%s]: %s", status, code, msg)
			}
			return fmt.Errorf("OSS 请求失败 HTTP %d [%s]", status, code)
		}
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 180 {
		snippet = snippet[:180] + "..."
	}
	if snippet != "" {
		return fmt.Errorf("OSS 请求失败 HTTP %d: %s", status, snippet)
	}
	return fmt.Errorf("OSS 请求失败 HTTP %d", status)
}
