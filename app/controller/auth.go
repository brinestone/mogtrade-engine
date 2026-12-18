package controller

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/brinestone/mogtrade/core/contract"
	"github.com/brinestone/mogtrade/infra/db"
	"github.com/brinestone/mogtrade/services/auth"
	"github.com/brinestone/mogtrade/web/helpers"
	"github.com/brinestone/mogtrade/web/middleware"
	eventpayloads "github.com/brinestone/mogtrade/web/payloads/events"
	httppayloads "github.com/brinestone/mogtrade/web/payloads/http"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"go-slim.dev/ioc"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

type Auth struct {
	repo            *db.Queries
	logger          *slog.Logger
	pool            *pgxpool.Pool
	refreshLifetime time.Duration
	accessLifetime  time.Duration
	tokenEncoder    contract.TokenEncoder
	idg             contract.IdFactory
	googleConfig    *oauth2.Config
}

const (
	EventKeyUserCreatedV1        = "user.created.v1"
	EventKeyUserSignedInV1       = "user.login.v1"
	EventKeyUserSignedOutV1      = "user.signed_out.v1"
	EventKeyRefreshTokenRotateV1 = "tokens.refresh.rotate.v1"
)

func (a *Auth) handleGetMe(c *gin.Context) {
	userId := helpers.GetCurrentUserId(c)
	user, err := a.repo.FindUserById(c, userId)
	if err != nil {
		a.logger.Error("could not get user", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	payload := httppayloads.User{
		Name:          user.Name,
		Email:         user.Email,
		CreatedAt:     user.CreatedAt.Time,
		Id:            user.ID,
		EmailVerified: user.EmailVerified,
		UpdatedAt:     user.UpdatedAt.Time,
	}
	c.JSON(http.StatusOK, payload)
}

func (a *Auth) handleSignOut(c *gin.Context) {
	userId := helpers.GetCurrentUserId(c)
	a.logger.Info("handling user sign out request", "userId", userId)

	// Invalidate all refresh tokens and publish event via SignOutUser service
	_, err := ioc.Invoke(c.Request.Context(), func(bus contract.EventBus) error {
		return auth.SignOutUser(c.Request.Context(), a.repo, userId)
	})
	if err != nil {
		a.logger.Error("sign out failed", "err", err.Error(), "userId", userId)
		helpers.InternalServerError(c)
		return
	}

	// Clear cookies by setting them to expired
	c.SetCookie("refresh-token", "", -1, strings.Replace(c.Request.URL.Path, "/logout", "/refresh", 1), c.Request.URL.Hostname(), !helpers.IsDevelopment(), true)
	c.SetCookie("access-token", "", -1, "/api/v1", c.Request.URL.Hostname(), !helpers.IsDevelopment(), true)

	a.logger.Info("sign out successful, cookies cleared", "userId", userId)
	c.Status(http.StatusOK)
}

func (a *Auth) handleCredentialLogin(c *gin.Context) {
	a.logger.Info("handling user login request, validating request")
	var request httppayloads.CredentialLoginRequest
	if err := c.ShouldBind(&request); err != nil {
		a.logger.Warn("request validation failed, aborting")
		c.JSON(http.StatusBadRequest, gin.H{"error": strings.Split(err.Error(), "\n")})
		return
	}
	c.BindHeader(&request)

	errs := request.Validate()
	if len(errs) > 0 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": errs})
		return
	}

	a.logger.Debug("validation successful, signing in user", "email", request.Username, "type", "credential")
	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		a.logger.Error("unable to open transaction, aborting", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}
	defer tx.Commit(c.Request.Context())

	result, err := auth.SignInUserByCredentials(c.Request.Context(), a.repo.WithTx(tx), a.tokenEncoder, auth.CredentialSignInInput{
		Identifier:           request.Username,
		Password:             request.Password,
		DeviceId:             request.DeviceId,
		RefreshTokenId:       a.idg(),
		RefreshTokenLifetime: a.refreshLifetime,
	})
	if err != nil {
		tx.Rollback(c.Request.Context())
	}
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) || errors.Is(err, auth.ErrNoAuthAccountFound) {
			a.logger.Warn("sign in failed, aborting", "email", request.Username, "type", "credential", "err", err.Error())
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
			return
		}
		a.logger.Error("sign in failed, aborting", "err", err.Error(), "email", request.Username)
		helpers.InternalServerError(c)
		return
	}

	c.SetCookie("refresh-token", result.RefreshToken, int(a.refreshLifetime.Seconds()), strings.Replace(c.Request.URL.Path, "/login/credential", "/refresh", 1), c.Request.URL.Hostname(), !helpers.IsDevelopment(), true)
	c.SetCookie("access-token", result.AccessToken, int(a.accessLifetime.Seconds()), "/api/v1", c.Request.URL.Hostname(), !helpers.IsDevelopment(), true)

	a.logger.Info("sign in successful, emitting event")
	helpers.PublishEvent(c.Request.Context(), EventKeyUserSignedInV1, eventpayloads.UserSignedInEventArgs{
		Timestamp:  time.Now().UTC(),
		Identifier: request.Username,
		Provider:   db.AccountProviderCredential,
	})
}

func (a *Auth) handleCredentialRegister(c *gin.Context) {
	a.logger.Info("handling user sign-up request, validating request")
	var request httppayloads.CredentialSignUpRequest
	if err := c.ShouldBind(&request); err != nil {
		a.logger.Warn("request validation failed, aborting")
		c.JSON(http.StatusBadRequest, gin.H{"error": strings.Split(err.Error(), "\n")})
		return
	}
	result, err := ioc.Call2[auth.SignUpResult](c.Request.Context(), func(p *pgxpool.Pool, q *db.Queries, idg contract.IdFactory) (auth.SignUpResult, error) {
		a.logger.Debug("validation successful, creating user", "email", request.Email, "type", "credential")
		tx, err := p.Begin(c.Request.Context())
		if err != nil {
			a.logger.Error("unable to open transaction", "err", err.Error())
			return auth.SignUpResult{}, err
		}
		defer tx.Commit(c.Request.Context())

		result, err := auth.SignUpUserByCredentials(c.Request.Context(), q.WithTx(tx), idg, auth.CredentialSignUpInput{
			Name:       request.Names,
			Identifier: request.Email,
			Password:   request.Password,
			Email:      request.Email,
			Photo:      fmt.Sprintf("https://api.dicebear.com/10.x/initials/svg?seed=%s", request.Initials()),
		})
		if err != nil {
			tx.Rollback(c.Request.Context())
		}
		return result, err
	})
	if err != nil {
		if errors.Is(err, auth.ErrAccountAlreadyExists) {
			a.logger.Warn("account already exists", "email", request.Email, "type", "credential")
			c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		a.logger.Error("user creation failed, aborting", "err", err.Error(), "email", request.Email)
		helpers.InternalServerError(c)
		return
	}

	_, err = ioc.Invoke(c.Request.Context(), func(bus contract.EventBus) {
		go bus.Publish(EventKeyUserCreatedV1, eventpayloads.UserCreatedEventArgs{
			UserId:    result.UserId,
			Timestamp: result.Timestamp,
		})
	})
	if err != nil {
		a.logger.Error("error while sending event", "event", "user.created", "err", err.Error())
	}
	c.Status(http.StatusCreated)
}

func (a *Auth) handleAccessTokenRefresh(c *gin.Context) {
	a.logger.Info("handling token refresh request, validating payload")
	var req httppayloads.RotateRefreshTokenRequest
	err := c.ShouldBindHeader(&req)
	if err != nil {
		a.logger.Warn("validation failed, aborting")
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": strings.Split(err.Error(), "\n")})
		return
	}
	refreshToken, err := c.Cookie("refresh-token")
	if err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		a.logger.Error("could not open database transaction", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}
	defer tx.Rollback(c.Request.Context())

	sResult, err := auth.RotateAccessToken(c.Request.Context(), a.repo.WithTx(tx), a.tokenEncoder, auth.RotateAccessTokenInput{
		RefreshTokenId: a.idg(),
		Lifetime:       a.refreshLifetime,
		DeviceId:       req.DeviceId,
		Hash:           refreshToken,
	})

	if err != nil {
		if errors.Is(err, auth.ErrRefreshTokenUnusable) || errors.Is(err, auth.ErrUserNotFound) || errors.Is(err, auth.ErrRefreshTokenNotFound) {
			a.logger.Warn("token error", "err", err.Error())
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "refresh token not found or expired"})
			return
		}
		a.logger.Error("error while rotating access token", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}
	tx.Commit(c.Request.Context())
	c.SetCookie("refresh-token", sResult.RefreshToken, int(a.refreshLifetime.Seconds()), c.Request.URL.Path, c.Request.URL.Hostname(), !helpers.IsDevelopment(), true)
	c.SetCookie("access-token", sResult.AccessToken, int(a.accessLifetime.Seconds()), "/api/v1", c.Request.URL.Hostname(), !helpers.IsDevelopment(), true)

	helpers.PublishEvent(c.Request.Context(), EventKeyRefreshTokenRotateV1, nil) // TODO: make an event arg for this
	a.logger.Info("refresh token rotated successfully!")
}

// handleEmailExistsCheck checks whether a user exists with the specified email address
func (a *Auth) handleEmailExistsCheck(c *gin.Context) {
	queries := make(map[string]string)
	if err := c.BindQuery(&queries); err != nil {
		a.logger.Error("could not parse query parameters", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	email, found := queries["email"]
	if !found {
		a.logger.Warn("no email provided in query")
		c.JSON(http.StatusOK, gin.H{"available": false})
		return
	}

	available, err := a.repo.IsEmailAvailable(c.Request.Context(), email)
	if err != nil {
		a.logger.Error("could not check for email availability", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"available": available})
}

func (a *Auth) handleGoogleSignInCallback(c *gin.Context) {
	state := c.Query("state")
	code := c.Query("code")
	if state == "" || code == "" {
		a.logger.Warn("missing state or code in callback request")
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing state or code"})
		return
	}

	exists, err := a.repo.ValidOauthVerificationExistsById(c.Request.Context(), db.ValidOauthVerificationExistsByIdParams{
		ID:       state,
		Provider: db.OauthProvidersGoogle,
	})

	if err != nil {
		a.logger.Error("could not check oauth verification state", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	if !exists {
		c.JSON(http.StatusForbidden, gin.H{"error": "missing state token"})
		return
	}

	token, err := a.googleConfig.Exchange(c.Request.Context(), code)
	if err != nil {
		a.logger.Error("could not exchange code for token", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	client := a.googleConfig.Client(c.Request.Context(), token)
	res, err := client.Get("https://googleapis.com")
	if err != nil {
		helpers.InternalServerError(c)
		return
	}
	defer res.Body.Close()

	body, _ := io.ReadAll(res.Body)
	println(string(body))
	var userInfo map[string]any
	json.Unmarshal(body, &userInfo)

}

func (a *Auth) handleGoogleSignIn(c *gin.Context) {
	state := generateGoogleState()
	redirectUrlQuery := c.Query("redirect")
	var redirect *string

	if redirectUrlQuery != "" {
		decoded, err := url.PathUnescape(redirectUrlQuery)
		if err != nil {
			a.logger.Warn("could not decode redirect url", "err", err.Error())
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid redirect url"})
			return
		}
		redirect = &decoded
	}
	err := helpers.WithTransactionRepo(c, func(q *db.Queries) error {
		return auth.BeginOauthSignIn(c, q, auth.BeginOauthSignInParams{
			Lifetime:    time.Minute * 5,
			Provider:    db.OauthProvidersGoogle,
			State:       state,
			RedirectUrl: redirect,
		})
	})

	if err != nil {
		a.logger.Error("could not create oauth verification", "err", err.Error())
		helpers.InternalServerError(c)
		return
	}

	u := a.googleConfig.AuthCodeURL(state, oauth2.AccessTypeOffline)
	c.JSON(http.StatusOK, gin.H{"redirect": u})
}

func (a *Auth) MountV1(r *gin.RouterGroup) {
	public := r.Group("/auth")
	public.POST("/login/credential", a.handleCredentialLogin)
	public.POST("/register/credential", a.handleCredentialRegister)
	public.GET("/refresh", a.handleAccessTokenRefresh)
	public.GET("/email-available", a.handleEmailExistsCheck)
	public.GET("/password-reset/confirm", a.handlePasswordResetConfirm)
	public.POST("/password-reset/submit", a.handlePasswordResetSubmit)
	public.POST("/password-reset/request", a.handlePasswordReset)
	public.GET("/login/google", a.handleGoogleSignIn)
	public.GET("/login/google/callback", a.handleGoogleSignInCallback)

	middleware := middleware.ProvideJWTMiddleware()
	secured := public.Group("/", middleware())
	secured.GET("/me", a.handleGetMe)
	secured.POST("/logout", a.handleSignOut)
}

func NewAuthController(idg contract.IdFactory, l *slog.Logger, q *db.Queries, p *pgxpool.Pool, te contract.TokenEncoder) *Auth {
	var lifetime time.Duration
	lifetime, err := time.ParseDuration(os.Getenv("REFRESH_LIFETIME"))
	if err != nil {
		l.Warn("error while parsing refresh token lifetime environment variable, falling back to default", "var", "REFRESH_LIFETIME")
		lifetime = 7 * 24 * time.Hour
	}
	var accessLifetime time.Duration
	accessLifetime, err = time.ParseDuration(os.Getenv("ACCESS_LIFETIME"))
	if err != nil {
		l.Warn("error while parsing access token lifetime environment variable, falling back to default", "var", "ACCESS_LIFETIME")
		accessLifetime = 1 * time.Hour
	}
	return &Auth{
		idg:             idg,
		repo:            q,
		logger:          l.With("controller", "auth"),
		pool:            p,
		refreshLifetime: lifetime,
		tokenEncoder:    te,
		accessLifetime:  accessLifetime,
		googleConfig: &oauth2.Config{
			ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
			ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
			RedirectURL:  fmt.Sprintf("%s/api/v1/auth/oauth/callback/google", os.Getenv("ORIGIN")),
			Scopes: []string{
				"https://www.googleapis.com/auth/userinfo.email",   // Email scope
				"https://www.googleapis.com/auth/userinfo.profile", // User profile scope
				"openid",
			},
			Endpoint: google.Endpoint,
		},
	}
}

func generateGoogleState() string {
	buf := make([]byte, 16)
	rand.Read(buf)
	return base64.URLEncoding.EncodeToString(buf)
}