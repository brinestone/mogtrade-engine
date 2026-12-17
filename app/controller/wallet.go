package controller

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/auth"
	"github.com/brinestone/mogtrade/services/billing"
	"github.com/brinestone/mogtrade/services/holdings"
	"github.com/brinestone/mogtrade/services/matching"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/brinestone/mogtrade/web/middleware"
	httppayloads "github.com/brinestone/mogtrade/web/payloads/http"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

var (
	PayloadWalletNotFound = gin.H{"error": "wallet not found"}
)

type Wallets struct {
	repo             *db.Queries
	logger           *slog.Logger
	pool             *pgxpool.Pool
	vStartingBalance decimal.Decimal
	rStartingBalance decimal.Decimal
	idGenerator      contract.IdFactory
}

func (w *Wallets) handleGetBalance(c *gin.Context) {
	var req httppayloads.GetWalletSnapshotRequest
	if err := c.ShouldBindUri(&req); err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": strings.Split(err.Error(), "\n")})
		return
	}
	snapshot, err := billing.GetCurrentWalletSnapshot(c.Request.Context(), w.repo, billing.GetWalletSnapshotParams{
		Type:    req.Type,
		OwnerId: helpers.GetCurrentUserId(c),
	})
	if err != nil {
		if errors.Is(err, billing.ErrWalletNotFound) {
			w.logger.Warn("user wallet not found, checking whether user exists", "uid", helpers.GetCurrentUserId(c))
			userExists, err := auth.UserExistsWithId(c.Request.Context(), w.repo, helpers.GetCurrentUserId(c))
			if err != nil {
				w.logger.Error("could not check for user existing", "err", err.Error(), "uid", helpers.GetCurrentUserId(c))
				helpers.InternalServerError(c)
				return
			}
			if userExists {
				w.logger.Info("user exists, creating their wallets", "type", req.Type, "uid", helpers.GetCurrentUserId(c))
				err = w.createUserWallets(c)
				if err != nil {
					helpers.InternalServerError(c)
					return
				} else {
					snapshot, err = billing.GetCurrentWalletSnapshot(c.Request.Context(), w.repo, billing.GetWalletSnapshotParams{
						Type:    req.Type,
						OwnerId: helpers.GetCurrentUserId(c),
					})
					if err != nil {
						helpers.InternalServerError(c)
						return
					}
					c.JSON(http.StatusOK, httppayloads.WalletSnapshotPayload(snapshot))
					return
				}
			}
			w.logger.Warn("user wallet not found", "uid", helpers.GetCurrentUserId(c), "type", req.Type)
			c.AbortWithStatusJSON(http.StatusNotFound, PayloadWalletNotFound)
			return
		}
		c.AbortWithStatusJSON(http.StatusInternalServerError, httppayloads.ErrInternalServerErrorPayload)
		return
	}
	c.JSON(http.StatusOK, httppayloads.WalletSnapshotPayload(snapshot))
}

func (w *Wallets) createUserWallets(c *gin.Context) error {
	w.logger.Debug("opening database transaction")
	tx, err := w.pool.Begin(c.Request.Context())
	if err != nil {
		w.logger.Error("could not open database transaction", "err", err.Error())
		return err
	}
	defer tx.Rollback(c.Request.Context())

	repo := w.repo.WithTx(tx)
	realId := w.idGenerator()
	virtualId := w.idGenerator()

	err = billing.CreateUserWallet(c.Request.Context(), repo, billing.CreateWalletParams{
		OwnerId: helpers.GetCurrentUserId(c),
		Type:    db.WalletTypeReal,
		Id:      realId,
	})

	if err != nil {
		if errors.Is(err, billing.ErrWalletAlreadyExists) {
			w.logger.Warn("wallet already exists", "type", db.WalletTypeReal, "uid", helpers.GetCurrentUserId(c))
		} else {
			return err
		}
	}

	w.logger.Info("created user wallet", "uid", helpers.GetCurrentUserId(c), "type", db.WalletTypeReal)

	err = billing.CreateUserWallet(c.Request.Context(), repo, billing.CreateWalletParams{
		OwnerId: helpers.GetCurrentUserId(c),
		Type:    db.WalletTypeVirtual,
		Id:      virtualId,
	})

	if err != nil {
		if errors.Is(err, billing.ErrWalletAlreadyExists) {
			w.logger.Warn("wallet already exists", "type", db.WalletTypeVirtual, "uid", helpers.GetCurrentUserId(c))
		} else {
			return err
		}
	}

	w.logger.Info("created user wallet", "uid", helpers.GetCurrentUserId(c), "type", db.WalletTypeVirtual)

	// Get user's preferred currency from prefs
	userId := helpers.GetCurrentUserId(c)
	user, err := repo.FindUserById(c.Request.Context(), userId)
	var currency = "USD" // default
	if err == nil {
		var prefs map[string]any
		if err := json.Unmarshal(user.Prefs, &prefs); err == nil {
			if c, ok := prefs["currency"].(string); ok && c != "" {
				currency = c
			}
		}
	}

	txId := w.idGenerator()
	exr, err := helpers.GetDefaultExchangeRateDecimalFor(c, currency)
	if err != nil {
		w.logger.Warn("could not get exchange rate for currency, falling back to USD", "currency", currency, "err", err.Error())
		currency = "USD"
		exr, err = helpers.GetDefaultExchangeRateDecimalFor(c, "USD")
		if err != nil {
			return err
		}
	}
	err = billing.RecordWalletTransaction(c.Request.Context(), repo, billing.RecordWalletTransactionParams{
		Id:               txId,
		Dest:             &virtualId,
		Intent:           "Initial deposit",
		IdempotencyToken: w.idGenerator(),
		DoneBy:           userId,
		TracingId:        w.idGenerator(),
		Currency:         currency,
		ExchangeRate:     exr[0],
		Value:            w.vStartingBalance.Mul(exr[0]),
		Src:              nil,
	})
	if err != nil {
		w.logger.Error("could not create wallet transaction", "wallet-type", db.WalletTypeVirtual, "uid", helpers.GetCurrentUserId(c), "err", err.Error())
		return err
	}

	err = billing.UpdateWalletTransactionStatus(c.Request.Context(), repo, billing.UpdateTransactionStatusParams{TransactionId: txId, Status: db.TransactionStatusCompleted})
	if err != nil {
		w.logger.Error("could not update wallet transaction", "id", txId, "uid", helpers.GetCurrentUserId(c))
		return err
	}
	w.logger.Info("wallet created successfully", "type", db.WalletTypeVirtual)
	tx.Commit(c.Request.Context())
	return nil
}

func (w *Wallets) MountV1(ctx context.Context, r *gin.RouterGroup) {
	jwtMiddleware := middleware.ProvideJWTMiddleware()

	secured := r.Group("/wallet", jwtMiddleware())
	secured.GET("/status/:type", w.handleGetBalance)
	w.subscribeToEventsV1(ctx)
}

func (w *Wallets) handleOnExecutionFilled(ctx context.Context, ch <-chan contract.BusEvent) {
	for {
		select {
		case <-ctx.Done():
			return
		case raw, ok := <-ch:
			if !ok {
				return
			}
			event, ok := raw.Data.(matching.ExecutionFilledEventArgs)
			if !ok {
				continue
			}

			txId := w.idGenerator()

			err := helpers.WithTransactionRepo(ctx, func(q *db.Queries) error {
				ex, err := q.FindExecutionById(ctx, event.ExecutionId)
				if err != nil {
					return err
				}

				// Record wallet payout (funds to ask wallet)
				err = billing.RecordWalletTransaction(ctx, q, billing.RecordWalletTransactionParams{
					Id:               txId,
					Src:              new(helpers.GetSystemWalletByType(ex.WalletsType)),
					Dest:             ex.AskWallet,
					Intent:           "fill payout",
					IdempotencyToken: w.idGenerator(),
					DoneBy:           helpers.GetSystemUserId(),
					TracingId:        w.idGenerator(),
					Currency:         ex.BidCurrency,
					ExchangeRate:     ex.BidExchangeRateSnapshot,
					Value:            ex.ExecValue,
				})

				if err != nil {
					return err
				}

				err = billing.UpdateWalletTransactionStatus(ctx, q, billing.UpdateTransactionStatusParams{
					TransactionId: txId,
					Status:        db.TransactionStatusCompleted,
				})

				if err != nil {
					return err
				}

				// Update holdings for both bid (buyer) and ask (seller)
				// Parse symbol into asset and quote currency (e.g., "BTC-USD" -> asset="BTC", quote="USD")
				asset, quote := parseSymbol(ex.Symbol)

				// Update holdings for buyer (bid side) - they receive the asset
				if ex.Bid != nil {
					err = holdings.UpdateOnBuyFill(ctx, q, *ex.Bid, holdings.UpdateOnBuyFillParams{
						Symbol:        ex.Symbol,
						Asset:         asset,
						QuoteCurrency: quote,
						Quantity:      ex.MatchQuantity,
						Price:         ex.BidPrice,
						ExchangeRate:  ex.BidExchangeRateSnapshot,
					})
					if err != nil {
						w.logger.Error("could not update holdings for buyer", "execution", event.ExecutionId, "bid", *ex.Bid, "err", err.Error())
						return err
					}
				}

				// Update holdings for seller (ask side) - they sell the asset
				if ex.Ask != nil {
					err = holdings.UpdateOnSellFill(ctx, q, *ex.Ask, holdings.UpdateOnSellFillParams{
						Symbol:       ex.Symbol,
						Quantity:     ex.MatchQuantity,
						Price:        ex.AskPrice,
						ExchangeRate: ex.AskExchangeRateSnapshot,
					})
					if err != nil {
						w.logger.Error("could not update holdings for seller", "execution", event.ExecutionId, "ask", *ex.Ask, "err", err.Error())
						return err
					}
				}

				return nil
			})

			if err != nil {
				w.logger.Error("could not record wallet payout for execution", "execution", event.ExecutionId, "err", err.Error())
			} else {
				w.logger.Info("fulfilled payout", "execution", event.ExecutionId)
			}
		}
	}
}

// parseSymbol splits a symbol like "BTC-USD" into asset ("BTC") and quote currency ("USD")
func parseSymbol(symbol string) (asset, quote string) {
	parts := strings.Split(symbol, "-")
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return symbol, "USD"
}

func (w *Wallets) subscribeToEventsV1(ctx context.Context) {
	helpers.UseEventBus(ctx, func(bus contract.EventBus) {
		ch := bus.Subscribe(ctx, matching.EventKeyExecutionFilled)
		go w.handleOnExecutionFilled(ctx, ch)
	})
}

func NewWalletsController(repo *db.Queries, logger *slog.Logger, pool *pgxpool.Pool, idg contract.IdFactory) *Wallets {
	return &Wallets{
		repo:             repo,
		logger:           logger.With("controller", "wallet"),
		pool:             pool,
		vStartingBalance: decimal.NewFromInt(100000),
		rStartingBalance: decimal.Zero,
		idGenerator:      idg,
	}
}
