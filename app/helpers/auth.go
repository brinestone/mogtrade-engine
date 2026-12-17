package helpers

import (
	"fmt"
	"os"
	"strings"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/gin-gonic/gin"
	"go-slim.dev/ioc"
)

func GetSystemUserId() string {
	return os.Getenv("SYSTEM_USER_ID")
}

func GetCurrentUserIdOrDefault(c *gin.Context, def string) string {
	uid := c.GetString("uid")
	if uid == "" {
		return def
	}
	return uid
}

func GetCurrentUserId(c *gin.Context) string {
	return c.GetString("uid")
}

func GetClaims(c *gin.Context) (contract.BearerClaims, bool) {
	v, ok := c.Get("claims")
	if !ok {
		return contract.BearerClaims{}, false
	}
	claims, ok := v.(contract.BearerClaims)
	return claims, ok
}

func GetCurrentUser(c *gin.Context) (db.User, error) {
	uid := c.GetString("uid")
	return ioc.Call2[db.User](c.Request.Context(), func(q *db.Queries) (db.User, error) {
		return q.FindUserById(c.Request.Context(), uid)
	})
}

func GetCookieDomain() string {
	host := os.Getenv("HOST")
	return strings.ReplaceAll(host, fmt.Sprintf(":%s", os.Getenv("PORT")), "")
}
