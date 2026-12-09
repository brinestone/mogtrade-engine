package controller

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/preferences"
	"github.com/brinestone/mogtrade/web/helpers"
	httppayloads "github.com/brinestone/mogtrade/web/payloads/http"
	"github.com/gin-gonic/gin"
)

type Preferences struct {
	repo   *db.Queries
	logger *slog.Logger
}

func (p *Preferences) handleGetPreferences(c *gin.Context) {
	userID := helpers.GetCurrentUserId(c)
	prefs, err := preferences.GetPreferences(c.Request.Context(), p.repo, preferences.GetPreferencesParams{UserID: userID})
	if err != nil {
		p.logger.Error("could not get preferences", "user", userID, "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	c.JSON(http.StatusOK, httppayloads.GetUserPreferencesResponse{
		Preferences: httppayloads.UserPreferences{
			Language:   prefs.Language,
			Theme:      prefs.Theme,
			Timezone:   prefs.Timezone,
			DateFormat: prefs.DateFormat,
			Currency:   prefs.Currency,
		},
	})
}

func (p *Preferences) handleUpdatePreferences(c *gin.Context) {
	userID := helpers.GetCurrentUserId(c)
	var req httppayloads.UpdateUserPreferencesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	prefs, err := preferences.UpdatePreferences(c.Request.Context(), p.repo, preferences.UpdatePreferencesParams{
		UserID:     userID,
		Language:   req.Language,
		Theme:      req.Theme,
		Timezone:   req.Timezone,
		DateFormat: req.DateFormat,
		Currency:   req.Currency,
	})
	if err != nil {
		p.logger.Error("could not update preferences", "user", userID, "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	c.JSON(http.StatusOK, httppayloads.UpdateUserPreferencesResponse{
		Preferences: httppayloads.UserPreferences{
			Language:   prefs.Language,
			Theme:      prefs.Theme,
			Timezone:   prefs.Timezone,
			DateFormat: prefs.DateFormat,
			Currency:   prefs.Currency,
		},
	})
}

func (p *Preferences) MountV1(ctx context.Context, r *gin.RouterGroup) {
	jwtMiddleware := helpers.ProvideJWTMiddleware()

	secured := r.Group("/user/preferences", jwtMiddleware())
	secured.GET("", p.handleGetPreferences)
	secured.PUT("", p.handleUpdatePreferences)
}

func NewPreferencesController(repo *db.Queries, logger *slog.Logger) *Preferences {
	return &Preferences{
		repo:   repo,
		logger: logger.With("controller", "preferences"),
	}
}