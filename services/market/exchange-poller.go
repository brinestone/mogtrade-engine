package market

import (
	"context"
	"log/slog"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
)

type ExchangePoller struct {
	logger    *slog.Logger
	exchanges []contract.Datasource
	publisher contract.RealtimeBus // Use RealtimeBus for cross-process pub/sub
}

func NewExchangePoller(l *slog.Logger, publisher contract.RealtimeBus, sources []contract.Datasource) *ExchangePoller {
	return &ExchangePoller{logger: l, publisher: publisher, exchanges: sources}
}

func (p *ExchangePoller) Start(ctx context.Context) {
	p.logger.Info("pulling from exchanges", "exchange-count", len(p.exchanges))
	ticker := time.NewTicker(50 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, exchange := range p.exchanges {
				res, err := exchange.Pull(contract.DatasourceQueryRequest{
					Interval: contract.IVDay,
					Symbol:   "NSQ",
				})
				if err != nil {
					p.logger.Error("failed to pull from datasource", "name", exchange.Name(), "err", err.Error())
					continue
				}

				for _, entry := range res {
					// Publish ticker event via RealtimeBus
					envelope := contract.NewRealtimeEnvelope().
						WithType("event").
						WithChannel("ticker:" + entry.Symbol).
						WithEvent("ticker.updated").
						WithTimestamp(time.Now().Format(time.RFC3339)).
						WithData(map[string]any{
							"symbol":    entry.Symbol,
							"price":     entry.Close,
							"volume":    entry.Volume,
							"timestamp": time.Now().Unix(),
						}).
						Build()

					if err := p.publisher.Publish(ctx, "ticker:"+entry.Symbol, envelope); err != nil {
						p.logger.Error("failed to publish ticker event", "error", err)
					}
				}
			}
		}
	}
}