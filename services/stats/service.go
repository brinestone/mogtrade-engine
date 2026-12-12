package stats

import (
	"context"

	"github.com/brinestone/mogtrade/infra/db"
)

type UserStats struct {
	TotalUsers         int64 `json:"totalUsers"`
	TotalVerifiedUsers int64 `json:"totalVerifiedUsers"`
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
