package controller

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/stats"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/gin-gonic/gin"
)

type Stats struct {
	logger *slog.Logger
	repo   *db.Queries
	cache  contract.Cache
}

const economyStatsCacheTTLSeconds = 45

func NewStatsController(l *slog.Logger, q *db.Queries, c contract.Cache) *Stats {
	return &Stats{
		logger: l.With("controller", "stats"),
		repo:   q,
		cache:  c,
	}
}

func (c *Stats) handleGetEconomyStats(ctx *gin.Context) {
	// Determine user ID from JWT (optional)
	userID := helpers.GetCurrentUserId(ctx)
	var userIDPtr *string
	if userID != "" {
		userIDPtr = &userID
	}

	// Build cache key
	cacheKey := "stats:economy:public"
	if userIDPtr != nil {
		cacheKey = "stats:economy:" + *userIDPtr
	}

	// Try cache first
	if c.cache != nil {
		cached, err := c.cache.Get(ctx.Request.Context(), cacheKey)
		if err == nil {
			var response stats.EconomyStatsResponse
			if json.Unmarshal([]byte(cached), &response) == nil {
				ctx.JSON(http.StatusOK, response)
				return
			}
		}
	}

	// Cache miss - fetch from DB
	response, err := stats.GetEconomyStats(ctx.Request.Context(), c.repo, userIDPtr)
	if err != nil {
		c.logger.Error("could not get economy stats", "err", err.Error())
		helpers.InternalServerError(ctx)
		return
	}

	// Populate cache
	if c.cache != nil {
		data, _ := json.Marshal(response)
		c.cache.Set(ctx.Request.Context(), cacheKey, string(data), economyStatsCacheTTLSeconds)
	}

	ctx.JSON(http.StatusOK, response)
}

func (c *Stats) handleGetUserStats(ctx *gin.Context) {
	result, err := stats.GetUserStats(ctx, c.repo)
	if err != nil {
		c.logger.Error("could not get user stats", "err", err.Error())
		helpers.InternalServerError(ctx)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

func (c *Stats) MountV1(r *gin.RouterGroup) {
	router := r.Group("/stats")
	router.GET("/users", c.handleGetUserStats)
	router.GET("/economy", c.handleGetEconomyStats)
}
