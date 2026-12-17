package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/brinestone/mogtrade/core/contract"
	httppayloads "github.com/brinestone/mogtrade/web/payloads/http"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"go-slim.dev/ioc"
)

type JWTMiddleware func(optional ...bool) gin.HandlerFunc

func RequireAuth(logger *slog.Logger, v contract.TokenVerifier) JWTMiddleware {
	l := logger.With("midddleware", "auth-jwt")
	return func(optional ...bool) gin.HandlerFunc {
		shouldAbort := !(len(optional) > 0 && optional[0])
		return func(c *gin.Context) {
			clientSource := GetClientSource(c)
			var token string
			if clientSource == ClientSourceBrowser {
				tk, err := c.Cookie("access-token")
				if err != nil && shouldAbort {
					c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "access token cookie not found"})
					return
				} else if !shouldAbort {
					c.Next()
					return
				}

				token = tk
			} else {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "device type not supported. Please use a web browser"})
				return
			}

			valid, err := v.VerifyToken(token, func(id string) {
				c.Set("uid", id)
			})
			v.VerifyWithClaims(token, func(claims contract.BearerClaims) {
				c.Set("claims", claims)
			})
			if err != nil {
				if errors.Is(err, jwt.ErrTokenMalformed) || errors.Is(err, jwt.ErrTokenSignatureInvalid) || errors.Is(err, jwt.ErrTokenInvalidClaims) {
					l.Warn("invalid bearer token", "err", err.Error())
					if shouldAbort {
						c.AbortWithStatus(http.StatusUnauthorized)
					} else {
						c.Next()
					}
					return
				}
				l.Error("error while verifying token", "err", err.Error())
				if shouldAbort {
					c.AbortWithStatusJSON(http.StatusInternalServerError, httppayloads.ErrInternalServerErrorPayload)
				} else {
					c.Next()
				}
				return
			}
			if !valid {
				l.Warn("invalid bearer token")
				if shouldAbort {
					c.AbortWithStatus(http.StatusUnauthorized)
				} else {
					c.Next()
				}
				return
			}
			c.Next()
		}
	}
}
func ProvideJWTMiddleware() JWTMiddleware {
	ptr, _ := ioc.NamedGet[JWTMiddleware](context.TODO(), "middleware.jwt")
	return *ptr
}
