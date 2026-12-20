package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra"
	"github.com/brinestone/mogtrade/infra/adapter"
	"github.com/brinestone/mogtrade/infra/cache"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/infra/events"
	"github.com/brinestone/mogtrade/infra/feed"
	"github.com/brinestone/mogtrade/infra/mail"
	"github.com/brinestone/mogtrade/infra/sources"
	"github.com/brinestone/mogtrade/infra/storage"
	"github.com/brinestone/mogtrade/services/market"
	"github.com/brinestone/mogtrade/services/orders"
	"github.com/brinestone/mogtrade/web/api"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/brinestone/mogtrade/web/realtime"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go-slim.dev/ioc"
)

func setupServices() error {
	// Redis client for realtime pub/sub and ticket store
	redisClient := redis.NewClient(&redis.Options{
		Addr:     os.Getenv("REDIS_ADDR"),
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       0,
	})
	if err := redisClient.Ping(context.Background()).Err(); err != nil {
		return fmt.Errorf("failed to connect to Redis: %w", err)
	}

	// Register Redis client
	ioc.Bind(redisClient)

	// Register Redis cache
	cacheImpl := cache.NewRedisCache(redisClient)
	ioc.Factory(func() contract.Cache { return cacheImpl }, true)

	// Realtime bus (Redis Pub/Sub)
	realtimeBus := events.NewRedisRealtimeBus(redisClient)
	ioc.Factory(func() contract.RealtimeBus { return realtimeBus }, true)

	// Realtime ticket store (Redis)
	ticketStore := events.NewRedisTicketStore(redisClient)
	ioc.Factory(func() contract.RealtimeTicketStore { return ticketStore }, true)

	// Realtime hub
	allowedOrigins := strings.Split(os.Getenv("ALLOWED_ORIGINS"), ";")
	hub := realtime.NewRealtimeHub(
		realtime.WithTicketStore(ticketStore),
		realtime.WithBus(realtimeBus),
		realtime.WithAllowedOrigins(allowedOrigins),
		realtime.WithMaxConnectionsPerUser(5),
	)
	ioc.Factory(func() *realtime.RealtimeHub { return hub }, true)

	// Exchange poller (kept for market data polling)
	if err := ioc.Factory(func(l *slog.Logger, bus contract.RealtimeBus) *market.ExchangePoller {
		return market.NewExchangePoller(l.With("service", "exchange-poller"), bus, []contract.Datasource{
			feed.NewMassiveDatasource(os.Getenv("MASSIVE_API_KEY"), feed.MassiveConfig{RequestTimeout: 10 * time.Second}),
			feed.NewAlphaVantageDatasource(os.Getenv("ALPHAVANTAGE_API_KEY"), feed.AlphaVantageConfig{RequestTimeout: 10 * time.Second}),
		})
	}, true); err != nil {
		return err
	}

	if err := ioc.Factory(orders.NewRiskEngine, true); err != nil {
		return err
	}
	return nil
}

func logTimeFormatter(groups []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		t := a.Value.Time()
		formatted := t.Format(time.DateTime)
		return slog.String(slog.TimeKey, formatted)
	}
	return a
}

func setupDbConnection(ctx context.Context) error {
	pool, err := pgxpool.New(ctx, os.Getenv("DB_URL"))
	if err != nil {
		return err
	}
	if err = pool.Ping(ctx); err != nil {
		return err
	}

	ioc.Bind(pool)

	ioc.Factory(func(pool *pgxpool.Pool) *db.Queries {
		return db.New(pool)
	}, true)
	ioc.Factory(func(pool *pgxpool.Pool) (*pgxpool.Conn, error) {
		return pool.Acquire(ctx)
	})
	ioc.Factory(func(pool *pgxpool.Pool) infra.ConnProviderFunc {
		return func(ctx context.Context) (*pgxpool.Conn, error) {
			return pool.Acquire(ctx)
		}
	})
	return nil
}

func setupAdapters() error {
	ioc.Factory(func() contract.RoleAuthorizer {
		return &contract.DefaultRoleAuthorizer{}
	})
	err := ioc.Factory(func() (contract.ObjectStorage, error) {
		p, accessKey, secret, endpoint, region := os.Getenv("S3_PLATFORM"), os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET"), os.Getenv("S3_ORIGIN"), os.Getenv("S3_REGION")

		platform := storage.StoragePlatform(p)

		switch platform {
		case storage.StoragePlatformMinio:
			return storage.NewMinIOObjectStorage(accessKey, secret, storage.StorageConfig{
				Endpoint: endpoint,
				UseSsl:   strings.HasPrefix(endpoint, "https"),
				Bucket:   "mogtrade",
				Region:   region,
			})
		case storage.StoragePlatformS3:
			return storage.NewS3Storage(accessKey, secret, storage.StorageConfig{
				Endpoint: endpoint,
				UseSsl:   strings.HasPrefix(endpoint, "https"),
				Region:   region,
				Bucket:   "mogtrade",
			})
		default:
			return nil, fmt.Errorf("the S3_PLATFORM variable is not defined and must be either s3 or minio")
		}
	})
	if err != nil {
		return err
	}
	ioc.Factory(func(l *slog.Logger) contract.CurrencyConverter {
		cc := sources.NewCachedCurrencyConverter(sources.CurrencyConverterConfig{
			TTLSeconds:  int64((time.Minute * 5).Seconds()),
			DefaultBase: "XAF",
			Logger:      l,
		}, sources.UsingExchangeRateApi(os.Getenv("EXCHANGE_RATE_API_KEY")))
		return cc
	})
	ioc.Factory(func() *sources.MassiveMarketInfoProvider {
		return sources.NewMassiveMarketInfoProvider(os.Getenv("MASSIVE_API_KEY"))
	}, true)
	ioc.Factory(func(m *sources.MassiveMarketInfoProvider) contract.TickerInfoProvider { return m })
	ioc.Factory(func(m *sources.MassiveMarketInfoProvider) contract.ExchangeInfoProvider { return m })
	err = ioc.Factory(func() (contract.Mailer, error) {
		sender := os.Getenv("MAILTRAP_API_KEY")
		senderName := "MogTrade"
		mailer, err := mail.NewMailtrapMailer(sender, senderName, func() string {
			return sender
		})
		if err != nil {
			return nil, err
		}
		return mailer, nil
	}, true)
	if err != nil {
		return err
	}
	ioc.Factory(func() contract.EventBus {
		return events.UseInMemoryEventBus()
	}, true)
	ioc.Bind(adapter.UlidIdGenerator)
	ioc.Factory(func() *adapter.JwtAdapter {
		lifetime, err := time.ParseDuration(os.Getenv("JWT_LIFETIME"))
		if err != nil {
			panic(err)
		}
		origins := strings.Split(os.Getenv("ALLOWED_ORIGINS"), ";")
		hosts := make([]string, 0)
		for _, origin := range origins {
			u, err := url.Parse(origin)
			if err == nil && len(u.Host) > 0 {
				hosts = append(hosts, u.Host)
			}
		}
		return adapter.NewJwtTokenEncoder(os.Getenv("JWT_SECRET"), lifetime, hosts, os.Getenv("HOST"))
	})
	ioc.Factory(func(j *adapter.JwtAdapter) contract.TokenEncoder {
		return j
	})
	ioc.Factory(func(j *adapter.JwtAdapter) contract.TokenVerifier { return j })
	return nil
}

func parseVars() error {
	_port, err := strconv.ParseInt(os.Getenv("PORT"), 10, 32)
	if err != nil {
		return err
	}
	port = int(_port)
	return nil
}

func pullMarketFeed(ctx context.Context) {
	ioc.Invoke(ctx, func(e *market.ExchangePoller) {
		e.Start(ctx)
	})
}

func setupLogging(ctx context.Context) error {
	var logger *slog.Logger
	gin.DisableConsoleColor()
	err := os.MkdirAll("logs", 0755) // Changed to MkdirAll for Windows safety
	if err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	accessHandle, err := os.OpenFile(filepath.Join("logs", "access.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	errHandler, err := os.OpenFile(filepath.Join("logs", "errors.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	// Open app log handle safely here
	appLogsHandle, err := os.OpenFile(filepath.Join("logs", "app.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	// Clean up all hooks at once when context drops
	go func() {
		defer accessHandle.Close()
		defer errHandler.Close()
		defer appLogsHandle.Close()
		<-ctx.Done()
	}()

	gin.DefaultWriter = io.MultiWriter(accessHandle, os.Stdout)
	gin.DefaultErrorWriter = io.MultiWriter(errHandler, os.Stderr)

	var handlers []slog.Handler

	if gin.Mode() == gin.ReleaseMode {
		handlers = append(handlers, slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{AddSource: os.Getenv("GIN_MODE") == "release", Level: slog.LevelInfo, ReplaceAttr: logTimeFormatter}))
	} else {
		handlers = append(handlers, slog.NewJSONHandler(appLogsHandle, &slog.HandlerOptions{AddSource: os.Getenv("GIN_MODE") == "release", Level: slog.LevelDebug, ReplaceAttr: logTimeFormatter}),
			slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: logTimeFormatter}),
			slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError, ReplaceAttr: logTimeFormatter}),
		)
	}
	// Build the slog logger inside the setup function
	logger = slog.New(slog.NewMultiHandler(handlers...))

	environment := "production"
	if helpers.IsDevelopment() {
		environment = "development"
	}
	logger = logger.With("app", "mogtrade", "env", environment)

	// Register it to the DI container right here
	if err := ioc.Factory(func() *slog.Logger {
		return logger
	}, true); err != nil {
		return err
	}
	return nil
}

func bootstrapApplication(ctx context.Context) {
	// 1. Set up logging first and let it inject dependencies
	if err := setupLogging(ctx); err != nil {
		panic(err)
	}

	if err := parseVars(); err != nil {
		panic(err)
	}
	if err := setupDbConnection(ctx); err != nil {
		panic(err)
	}
	if err := setupServices(); err != nil {
		panic(err)
	}
	if err := setupAdapters(); err != nil {
		panic(err)
	}
	if err := api.SetupControllers(); err != nil {
		panic(err)
	}
	api.SetupMiddlewares()
}
func startAsyncTasks(ctx context.Context) {
	pool, err := ioc.Get[*pgxpool.Pool](ctx)
	if err != nil {
		panic(err)
	}
	l, err := ioc.Get[*slog.Logger](ctx)
	if err != nil {
		panic(err)
	}
	idg, err := ioc.Get[contract.IdFactory](ctx)
	if err != nil {
		panic(err)
	}

	// Start the realtime hub
	ioc.Invoke(ctx, func(hub *realtime.RealtimeHub) {
		go hub.Run(ctx)
	})

	performSeeding(ctx, *pool, *l, *idg)
	go pullMarketFeed(ctx)
}
