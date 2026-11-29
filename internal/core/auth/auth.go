package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/model"
)

const ContextUserKey = "sealo_current_user"

// Claims represents JWT payload for authenticated workspace members.
type Claims struct {
	UserID   uint   `json:"uid"`
	Username string `json:"uname"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

func HashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

func IssueToken(secret string, user *model.User, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			Issuer:    "sealo",
		},
	}
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return t.SignedString([]byte(secret))
}

func ParseToken(secret, tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token claims")
	}
	return claims, nil
}

// Middleware authenticates requests via Authorization Bearer header or ?token= query param (only on WebSocket and media endpoints).
func Middleware(secret string, db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawToken := ""
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			rawToken = strings.TrimSpace(authHeader[7:])
		}
		if rawToken == "" && isQueryTokenAllowedPath(c.Request.URL.Path) {
			rawToken = strings.TrimSpace(c.Query("token"))
		}
		if rawToken == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录或凭证已缺失"})
			return
		}

		claims, err := ParseToken(secret, rawToken)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "登录状态已过期，请重新登录"})
			return
		}

		var user model.User
		if err := db.First(&user, claims.UserID).Error; err != nil || !user.IsActive {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "账号不存在或已被管理员停用"})
			return
		}

		c.Set(ContextUserKey, &user)
		c.Next()
	}
}

// RequireAdmin restricts access to Admin role only.
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := CurrentUser(c)
		if u == nil || u.Role != model.RoleAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "权限不足：仅管理员可执行此操作"})
			return
		}
		c.Next()
	}
}

// CurrentUser extracts the authenticated user from Gin context.
func CurrentUser(c *gin.Context) *model.User {
	val, exists := c.Get(ContextUserKey)
	if !exists {
		return nil
	}
	u, _ := val.(*model.User)
	return u
}

// ApplyConversationDataScope enforces row-level visibility (Admin: ALL, Agent: SELF).
func ApplyConversationDataScope(db *gorm.DB, user *model.User) *gorm.DB {
	if user.Role == model.RoleAdmin {
		return db
	}
	return db.Where("assigned_user_id = ?", user.ID)
}

func isQueryTokenAllowedPath(path string) bool {
	return path == "/api/v1/ws" || strings.HasPrefix(path, "/api/v1/media/")
}
