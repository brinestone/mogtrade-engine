package api

import (
	"context"
	"net/http"
	"time"

	_ "embed"

	"github.com/brinestone/mogtrade/web/controller"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/brinestone/mogtrade/web/middleware"
	"github.com/brinestone/mogtrade/web/validators"
	"github.com/danielkov/gin-helmet/ginhelmet"
	"github.com/gin-contrib/cors"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"go-slim.dev/ioc"
)

type ApiConfig struct {
	Host           string
	AllowedOrigins []string
	SessionStore   sessions.Store
}

func MountApiV1(ctx context.Context, r *gin.RouterGroup) error {

	router := r.Group("/v1")

	ioc.Invoke(ctx, func(c *controller.KYC) {
		c.MountV1(router)
	})
	ioc.Invoke(ctx, func(c *controller.Auth) {
		c.MountV1(router)
	})
	ioc.Invoke(ctx, func(c *controller.Orders) {
		c.MountV1(ctx, router)
	})
	ioc.Invoke(ctx, func(c *controller.Wallets) {
		c.MountV1(ctx, router)
	})
	ioc.Invoke(ctx, func(c *controller.Prefs) {
		c.MountV1(router)
	})
	// Payments controller
	ioc.Invoke(ctx, func(c *controller.Payments) {
		c.MountV1(router)
	})
	ioc.Invoke(ctx, func(c *controller.Portfolio) {
		c.MountV1(ctx, router)
	})

	ioc.Invoke(ctx, func(c *controller.Stats) {
		c.MountV1(router)
	})

	if helpers.IsDevelopment() {
		mountDocs(router)
	}
	mountHealth(router)
	return nil
}

// MountRealtimeAtRoot mounts the realtime controller at the root level (outside /v1).
func MountRealtimeAtRoot(ctx context.Context, r *gin.Engine) error {
	ioc.Invoke(ctx, func(c *controller.Realtime) {
		c.MountAtRoot(r)
	})
	return nil
}

//go:embed assets/openapi.json
var docs []byte

func mountDocs(r *gin.RouterGroup) {
	// Serve the OpenAPI JSON file for API documentation
	r.GET("/docs", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", docs)
	})
}

func mountHealth(r *gin.RouterGroup) {
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
}

func SetupControllers() error {
	ioc.Factory(controller.NewKycController, true)
	ioc.Factory(controller.NewOrdersController, true)
	ioc.Factory(controller.NewAuthController, true)
	ioc.Factory(controller.NewWalletsController, true)
	ioc.Factory(controller.NewPrefsController, true)
	ioc.Factory(controller.NewPaymentsController, true)
	ioc.Factory(controller.NewPortfolioController, true)
	ioc.Factory(controller.NewStatsController, true)
	ioc.Factory(controller.NewRealtimeController, true)
	return nil
}

func SetupMiddlewares() {
	ioc.NamedFactory("middleware.jwt", middleware.RequireAuth)
	ioc.NamedFactory("middleware.kyc", middleware.RequireKycVerified)
	ioc.NamedFactory("middleware.role", middleware.RequireRole)
}

func MountGlobalMiddlewares(e *gin.Engine, origins []string) {
	e.Use(gin.HandlerFunc(middleware.IdentifyClientType()))
	e.Use(middleware.RateLimiter())
	e.Use(ginhelmet.Default())
	e.Use(cors.New(cors.Config{
		AllowOrigins:     origins,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "PATCH"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "X-D-Id", "X-Refresh-Token"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))
}
func RegisterCustomValidators() {
	validators := validators.NewRequestValidator()
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		for tag, function := range validators.Validators() {
			if err := v.RegisterValidation(tag, function); err != nil {
				panic(err)
			}
		}
	}
}