package controller

import (
	"log/slog"
	"net/http"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/stats"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/gin-gonic/gin"
)

type Stats struct {
	logger *slog.Logger
	repo   *db.Queries
}

func NewStatsController(l *slog.Logger, q *db.Queries) *Stats {
	return &Stats{
		logger: l.With("controller", "stats"),
		repo:   q,
	}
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
}
