package stats

import (
	"context"

	"github.com/brinestone/mogtrade/infra/db"
	decimal "github.com/shopspring/decimal"
)

type UserStats struct {
	TotalUsers         int64  `json:"totalUsers"`
	TotalVerifiedUsers int64  `json:"totalVerifiedUsers"`
}

type PublicStats struct {
	TotalTradeVolume  decimal.Decimal `json:"totalTradeVolume"`
	TotalOrdersCount  int64           `json:"totalOrdersCount"`
	ActiveMarketsCount int64          `json:"activeMarketsCount"`
}

type UserEconomyStats struct {
	WalletBalance  decimal.Decimal `json:"walletBalance"`
	PortfolioValue decimal.Decimal `json:"portfolioValue"`
}

type EconomyStatsResponse struct {
	Public PublicStats        `json:"public"`
	User   *UserEconomyStats  `json:"user"`
}

func GetUserStats(ctx context.Context, q *db.Queries) (UserStats, error) {
	totalVerifiedUsers, err := q.CountTotalVerifiedUsers(ctx)
	if err != nil {
		return UserStats{}, err
	}

	totalUsers, err := q.CountTotalUsers(ctx)
	if err != nil {
		return UserStats{}, err
	}

	return UserStats{
		TotalUsers:         totalUsers,
		TotalVerifiedUsers: totalVerifiedUsers,
	}, nil
}

func GetEconomyStats(ctx context.Context, q *db.Queries, userID *string) (*EconomyStatsResponse, error) {
	// Public stats
	totalTradeVolume, err := q.GetTotalTradeVolume(ctx)
	if err != nil {
		return nil, err
	}

	totalOrdersCount, err := q.GetTotalOrdersCount(ctx)
	if err != nil {
		return nil, err
	}

	activeMarketsCount, err := q.GetActiveMarketsCount(ctx)
	if err != nil {
		return nil, err
	}

	public := PublicStats{
		TotalTradeVolume:  totalTradeVolume,
		TotalOrdersCount:  totalOrdersCount,
		ActiveMarketsCount: activeMarketsCount,
	}

	response := &EconomyStatsResponse{
		Public: public,
		User:   nil,
	}

	// User-specific stats (only if authenticated)
	if userID != nil && *userID != "" {
		walletBalance, err := q.GetWalletBalanceByOwnerId(ctx, userID)
		if err != nil {
			// Wallet may not exist - return zero balance instead of error
			walletBalance = decimal.Zero
		}

		portfolioValue, err := q.GetPortfolioValueByUserId(ctx, *userID)
		if err != nil {
			// No holdings - return zero value
			portfolioValue = decimal.Zero
		}

		response.User = &UserEconomyStats{
			WalletBalance:  walletBalance,
			PortfolioValue: portfolioValue,
		}
	}

	return response, nil
}
