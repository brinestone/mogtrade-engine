package controller

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/holdings"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/brinestone/mogtrade/web/middleware"
	httppayloads "github.com/brinestone/mogtrade/web/payloads/http"
	"github.com/gin-gonic/gin"
)

type Portfolio struct {
	repo   *db.Queries
	logger *slog.Logger
}

func (p *Portfolio) handleGetPortfolio(c *gin.Context) {
	userID := helpers.GetCurrentUserId(c)
	portfolio, err := holdings.GetPortfolio(c.Request.Context(), p.repo, userID)
	if err != nil {
		p.logger.Error("could not get portfolio", "user", userID, "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	// Convert to response payload
	response := make([]httppayloads.PortfolioHoldingPayload, len(portfolio))
	for i, h := range portfolio {
		response[i] = httppayloads.PortfolioHoldingPayload{
			Symbol:           h.Symbol,
			Asset:            h.Asset,
			QuoteCurrency:    h.QuoteCurrency,
			Quantity:         h.Quantity.String(),
			AverageCostBasis: h.AverageCostBasis.String(),
			TotalCostBasis:   h.TotalCostBasis.String(),
			RealizedPnl:      h.RealizedPnl.String(),
			CurrentPrice:     h.CurrentPrice.String(),
			CurrentValue:     h.CurrentValue.String(),
			UnrealizedPnl:    h.UnrealizedPnl.String(),
			TotalPnl:         h.TotalPnl.String(),
			ReturnPct:        h.ReturnPct.String(),
		}
	}

	c.JSON(http.StatusOK, response)
}

func (p *Portfolio) MountV1(ctx context.Context, r *gin.RouterGroup) {
	jwtMiddleware := middleware.ProvideJWTMiddleware()

	secured := r.Group("/portfolio", jwtMiddleware())
	secured.GET("", p.handleGetPortfolio)
}

func NewPortfolioController(repo *db.Queries, logger *slog.Logger) *Portfolio {
	return &Portfolio{
		repo:   repo,
		logger: logger.With("controller", "portfolio"),
	}
}
