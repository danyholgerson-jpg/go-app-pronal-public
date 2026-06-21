package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	"github.com/danyholgerson-jpg/pronal-go/internal/handlers"
	"github.com/danyholgerson-jpg/pronal-go/internal/i18n"
	"github.com/danyholgerson-jpg/pronal-go/internal/jobs"
	"github.com/danyholgerson-jpg/pronal-go/internal/logger"
	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/payment"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
	"github.com/danyholgerson-jpg/pronal-go/internal/worker"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

func main() {
	cfg := config.Load()

	// Initialise structured JSON logging
	logger.Init(cfg.AppEnv)
	slog.Info("starting PronaAL server", "env", cfg.AppEnv, "port", cfg.Port)

	// Initialise session middleware — try Redis first, fall back to in-memory
	if cfg.RedisURL == "" {
		cfg.RedisURL = "redis://localhost:6379/0"
	}
	redisStore, err := middleware.NewRedisSessionStore(cfg.RedisURL)
	if err != nil {
		slog.Warn("session store: Redis unavailable, falling back to in-memory", "error", err)
		middleware.InitSession(cfg.SessionSecret, nil)
	} else {
		middleware.InitSession(cfg.SessionSecret, redisStore)
		slog.Info("session store: Redis")
	}

	// Initialise database
	if err := models.InitDB(cfg.DatabaseURL); err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer models.CloseDB()

	db := models.GetDB()

	// Load i18n translations
	if err := i18n.Load("internal/i18n/languages.json"); err != nil {
		slog.Warn("i18n: failed to load translations", "error", err)
	}

	// Create models
	listingModel := models.NewListingModel(db)
	userModel := models.NewUserModel(db)
	agencyModel := models.NewAgencyModel(db)

	// Create services
	deepSeekService := services.NewDeepSeekService(cfg)
	emailService := services.NewEmailService(userModel, cfg)
	creditService := services.NewCreditService(db)

	// Template directory
	tmplDir := "internal/templates/pages"

	// Create handlers
	listingsHandler := &handlers.ListingsHandler{
		ListingModel:  listingModel,
		UserModel:     userModel,
		TemplateDir:   tmplDir,
		ListingsCache: middleware.NewCache(30*time.Second, 60*time.Second),
		DetailCache:   middleware.NewCache(60*time.Second, 5*time.Minute),
	}

	dashboardHandler := &handlers.DashboardHandler{
		UserModel:     userModel,
		ListingModel:  listingModel,
		AgencyModel:   agencyModel,
		CreditService: creditService,
		EmailService:  emailService,
		TemplateDir:   tmplDir,
		AppURL:        cfg.AppURL,
		MediaDir:      cfg.MediaDir,
	}

	authHandler := &handlers.AuthHandler{
		UserModel:          userModel,
		TemplateDir:        tmplDir,
		GoogleClientID:     cfg.GoogleClientID,
		GoogleClientSecret: cfg.GoogleClientSecret,
		AppURL:             cfg.AppURL,
	}

	agencyHandler := &handlers.AgencyHandler{
		AgencyModel:   agencyModel,
		UserModel:     userModel,
		ListingModel:  listingModel,
		CreditService: creditService,
		TemplateDir:   tmplDir,
		MediaDir:      cfg.MediaDir,
	}

	stripeHandler := &handlers.StripeHandler{
		UserModel:     userModel,
		CreditService: creditService,
	}
	stripeHandler.Config.StripeKey = cfg.StripeKey
	stripeHandler.Config.StripePublishable = cfg.StripePublishable
	stripeHandler.Config.AppURL = cfg.AppURL

	nexapayHandler := &payment.NexaPayHandler{
		Client: payment.NewNexaPayClient(
			cfg.NexaPayAPIKey,
			cfg.NexaPayAPIBase,
		),
		DB:            db,
		CreditService: creditService,
		WebhookSecret: cfg.NexaPayWebhookSecret,
		SettlementCur: cfg.NexaPaySettlementCur,
		WalletAddress: cfg.NexaPayWalletAddress,
		AppURL:        cfg.AppURL,
	}

	payramHandler := &payment.PayRamHandler{
		Client: payment.NewPayRamClient(
			cfg.PayRamAPIKey,
			cfg.PayRamBaseURL,
		),
		DB:            db,
		UserModel:     userModel,
		CreditService: creditService,
		AppURL:        cfg.AppURL,
		APIKey:        cfg.PayRamAPIKey,
	}

	sudoAdminHandler := &handlers.SudoAdminHandler{
		UserModel:          userModel,
		EmailService:       emailService,
		TemplateDir:        tmplDir,
		MediaDir:           cfg.MediaDir,
		AppEnv:             cfg.AppEnv,
		AppURL:             cfg.AppURL,
		GoogleClientID:     cfg.GoogleClientID,
		GoogleClientSecret: cfg.GoogleClientSecret,
		SudoAdminEmail:     cfg.SudoAdminEmail,
		SudoAdminPassword:  cfg.SudoAdminFinalPassword,
	}

	if cfg.SudoAdminEmail == "" || cfg.SudoAdminFinalPassword == "" {
		slog.Warn("sudo-admin console is DISABLED: SUDO_ADMIN_EMAIL or SUDO_ADMIN_FINAL_PASSWORD not set")
	}

	contactHandler := &handlers.ContactHandler{
		ListingModel: listingModel,
		UserModel:    userModel,
		EmailService: emailService,
		MediaDir:     cfg.MediaDir,
	}

	sitemapHandler := &handlers.SitemapHandler{
		ListingModel: listingModel,
		AgencyModel:  agencyModel,
		UserModel:    userModel,
		AppURL:       cfg.AppURL,
	}

	verifyHandler := &handlers.VerifyHandler{
		UserModel:   userModel,
		TemplateDir: tmplDir,
		AppURL:      cfg.AppURL,
	}

	// Create job runner
	jobRunner := jobs.NewRunner(db, cfg, deepSeekService, emailService, creditService, cfg.KimiAPIKey, "moonshot-v1-8k-vision-preview")

	// Initialise async job queue and worker
	redisClient, err := worker.NewRedisClient(cfg.RedisURL)
	if err != nil {
		slog.Warn("worker queue: Redis unavailable, jobs will run synchronously", "error", err)
	} else {
		queue := worker.NewQueue(redisClient)
		jobRunner.Queue = queue

		w := worker.NewWorker(queue)
		w.Register("image_audit", worker.HandleImageAudit(db, cfg.KimiAPIKey, "moonshot-v1-8k-vision-preview", "/var/www/html/pronal"))
		w.Register("property_sync", worker.HandlePropertySync(db, "static/uploads/properties"))
		w.Start(context.Background(), 3)

		// Shutdown worker on exit
		defer w.Stop()
	}

	// Create router
	geocodeHandler := &handlers.GeocodeHandler{}

	i18nHandler := &handlers.I18nHandler{}

	aiHandler := &handlers.AIHandler{
		DeepSeekAPIKey:  cfg.DeepSeekAPIKey,
		KimiAPIKey:      cfg.KimiAPIKey,
		KimiVisionModel: "moonshot-v1-8k-vision-preview",
		PhpBaseURL:      cfg.PhpBaseURL,
		ImagesBasePath:  "/var/www/html/pronal",
		AppURL:          cfg.AppURL,
		EmailService:    emailService,
	}

	favoriteHandler := &handlers.FavoritesHandler{
		FavoriteModel: models.NewFavoriteModel(db),
	}

	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.RequestIDMiddleware)
	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(chimw.RealIP)
	r.Use(middleware.GzipMiddleware)
	r.Use(middleware.SessionMiddleware)
	r.Use(middleware.CSRFMiddlewareWithCookie)

	// Start background cleanup goroutines for expired CSRF tokens and sessions
	go middleware.CleanupExpiredCSRFTokens(10 * time.Minute)
	go middleware.CleanupExpiredSessions(10 * time.Minute)

	// Static files with caching
	fileServer := http.FileServer(http.Dir("static"))
	r.Handle("/static/*", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
		fileServer.ServeHTTP(w, r)
	})))

	// Serve PHP media files (images from old app)
	phpMediaServer := http.FileServer(http.Dir("/var/www/html/pronal/media"))
	r.Handle("/media/*", http.StripPrefix("/media/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		phpMediaServer.ServeHTTP(w, r)
	})))

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	})

	// SEO routes
	r.Get("/robots.txt", sitemapHandler.RobotsTxt)
	r.Get("/sitemap.xml", sitemapHandler.SitemapXML)

	// i18n routes
	r.Get("/api/i18n", i18nHandler.APII18n)
	r.Post("/api/lang", i18nHandler.APISetLang)

	// Public routes — Listings
	r.Get("/", listingsHandler.HomePage)
	r.Get("/property/{id}", listingsHandler.PropertyDetail)
	r.Get("/api/listings", listingsHandler.APIListings)

	// Geocoding (Nominatim proxy matching PHP location_search.php)
	r.Get("/api/geocode", geocodeHandler.Geocode)

	// Features API (dynamic reload on property type change)
	r.Get("/api/features", dashboardHandler.GetFeaturesForType)

	// Auth routes
	r.Get("/auth/login", authHandler.LoginPage)
	r.With(middleware.RateLimitAuth).Post("/auth/login", authHandler.LoginSubmit)
	r.Get("/auth/register", authHandler.RegisterPage)
	r.With(middleware.RateLimitAuth).Post("/auth/register", authHandler.RegisterSubmit)
	r.Get("/auth/logout", authHandler.Logout)
	r.Get("/auth/google/login", authHandler.GoogleLogin)
	r.Get("/auth/google/callback", authHandler.GoogleCallback)

	// Email verification
	r.Get("/verify-email", verifyHandler.VerifyEmail)

	// Dashboard routes (authenticated)
	r.Get("/profile", dashboardHandler.ProfilePage)
	r.Get("/posts", dashboardHandler.MyPostsPage)
	r.Get("/my-posts", dashboardHandler.MyPostsSimplePage)
	r.Get("/new-post", dashboardHandler.NewPostPage)
	r.Get("/create-agency", dashboardHandler.CreateAgencyPage)
	r.Get("/request-agency", dashboardHandler.RequestAgencyPage)
	r.Get("/agency-profile", dashboardHandler.AgencyProfilePage)
	r.Get("/agency-members", dashboardHandler.ColleaguesPage)
	r.Get("/agency-posts", dashboardHandler.AgencyPostsPage)
	r.Get("/agency-requests", dashboardHandler.AgencyRequestsPage)
	r.Get("/manual", dashboardHandler.ManualPage)
	r.With(middleware.RateLimitAPI).Post("/api/posts/create", dashboardHandler.CreatePost)
	r.With(middleware.RateLimitAPI).Post("/api/posts/update", dashboardHandler.UpdatePost)
	r.With(middleware.RateLimitAPI).Post("/api/posts/create-simple", dashboardHandler.CreatePostSimple)
	r.With(middleware.RateLimitAPI).Post("/api/posts/update-simple", dashboardHandler.UpdatePostSimple)
	r.Get("/edit-post/{id}", dashboardHandler.EditPostPage)
	r.Get("/balance", dashboardHandler.BalancePage)
	r.Get("/favorites", dashboardHandler.FavoritesPage)
	r.With(middleware.RateLimitAPI).Post("/api/profile/update", dashboardHandler.APIUpdateProfile)
	r.With(middleware.RateLimitAPI).Post("/api/profile/send-verification-email", dashboardHandler.APISendVerificationEmail)
	r.With(middleware.RateLimitAPI).Post("/api/profile/verify-email-otp", dashboardHandler.APIVerifyEmailOTP)
	r.With(middleware.RateLimitAPI).Post("/api/posts/delete", dashboardHandler.APIDeletePost)
	r.With(middleware.RateLimitAPI).Post("/api/posts/revive", dashboardHandler.RevivePost)
	r.With(middleware.RateLimitAPI).Post("/api/posts/toggle-active", dashboardHandler.ToggleActive)
	r.With(middleware.RateLimitAPI).Post("/api/balance/transfer", dashboardHandler.APITransferCredits)
	r.Get("/api/users/search", dashboardHandler.APISearchUsers)

	// Agency routes — Public profiles
	r.Get("/agency/{id}", agencyHandler.AgencyProfile)
	r.Get("/agent/{id}", agencyHandler.AgentProfile)

	// Agency routes — API
	r.Get("/api/agencies", agencyHandler.APIListAgencies)
	r.Get("/api/agency/list", agencyHandler.APIListAgencies)
	r.Get("/api/agency/search", agencyHandler.APIAgencySearch)
	r.With(middleware.RateLimitAPI).Post("/api/agency/create", agencyHandler.APICreateAgency)
	r.With(middleware.RateLimitAPI).Put("/api/agency/{id}", agencyHandler.APIUpdateAgency)
	r.Get("/api/agency/{id}", agencyHandler.APIAgencyProfileJSON)

	// Agency routes — AI features
	r.With(middleware.RateLimitAPI).Post("/api/agency/suggest-text", agencyHandler.APIAgencySuggestText)
	r.With(middleware.RateLimitAPI).Post("/api/agency/translate-text", agencyHandler.APIAgencyTranslateText)

	// Agency routes — Logo upload
	r.With(middleware.RateLimitAPI).Post("/api/agency/{id}/logo", agencyHandler.APIAgencyUploadLogo)

	// Agency routes — Member management
	r.Get("/api/agency/{id}/members", agencyHandler.APIAgencyMembers)
	r.With(middleware.RateLimitAPI).Post("/api/agency/{id}/invite", agencyHandler.APIInviteMember)
	r.With(middleware.RateLimitAPI).Delete("/api/agency/{id}/members/{userId}", agencyHandler.APIRemoveMember)

	// Agency routes — Management
	r.With(middleware.RateLimitAPI).Post("/api/agency/approve-member", agencyHandler.APIApproveMember)
	r.Get("/api/agency/{id}/posts", agencyHandler.APIAgencyListPosts)

	// Agency routes — Membership requests
	r.With(middleware.RateLimitAPI).Post("/api/agency/request-membership", agencyHandler.APIRequestMembership)
	r.With(middleware.RateLimitAPI).Post("/api/agency/cancel-request", agencyHandler.APICancelRequest)

	// Agency routes — Listing & user management
	r.With(middleware.RateLimitAPI).Post("/api/posts/change-responsable", agencyHandler.APIChangeResponsable)
	r.With(middleware.RateLimitAPI).Post("/api/user/upgrade", agencyHandler.APIUpgradeUser)

	// Simple user profile actions
	r.With(middleware.RateLimitAPI).Post("/api/user/upgrade-simple", dashboardHandler.APIUpgradeUserSimple)
	r.With(middleware.RateLimitAPI).Post("/api/user/delete-account-simple", dashboardHandler.APIDeleteAccountSimple)
	r.With(middleware.RateLimitAPI).Post("/api/user/send-password-otp", dashboardHandler.APISendPasswordOTP)
	r.With(middleware.RateLimitAPI).Post("/api/user/change-password-with-otp", dashboardHandler.APIChangePasswordWithOTP)

	// Stripe checkout routes
	r.Get("/stripe/checkout", stripeHandler.StripeCheckout)
	r.Get("/stripe/success", stripeHandler.StripeSuccess)
	r.Get("/api/credit-packs", stripeHandler.GetCreditPacks)

	// NexaPay payment routes
	r.With(middleware.RateLimitAPI).Post("/payments/nexapay/create", nexapayHandler.HandleCreate)
	r.Post("/payments/nexapay/webhook", nexapayHandler.HandleWebhook)
	r.Get("/payments/nexapay/success", nexapayHandler.HandleSuccess)
	r.Get("/payments/nexapay/cancel", nexapayHandler.HandleCancel)

	// PayRam card-to-crypto payment routes (default gateway)
	if cfg.PayRamEnabled {
		r.With(middleware.RateLimitAPI).Post("/payments/payram/create", payramHandler.HandleCreate)
		r.Get("/payments/payram/webhook", payramHandler.HandleWebhook)
		r.Post("/payments/payram/webhook", payramHandler.HandleWebhook)
		r.Get("/payments/payram/success", payramHandler.HandleSuccess)
		r.Get("/payments/payram/cancel", payramHandler.HandleCancel)
	}

	// Contact form
	r.With(middleware.RateLimitContact).Post("/property/{id}/contact", contactHandler.HandleContactForm)

	// Sudo Admin routes
	r.Get("/sdadlg", sudoAdminHandler.LoginPage)
	r.With(middleware.RateLimitAuth).Post("/sdadlg", sudoAdminHandler.LoginSubmit)
	r.Get("/sdadotp", sudoAdminHandler.OTPPage)
	r.With(middleware.RateLimitAuth).Post("/sdadotp", sudoAdminHandler.OTPSubmit)
	r.Get("/sdadvfy", sudoAdminHandler.VerifyPage)
	r.With(middleware.RateLimitAuth).Post("/sdadvfy", sudoAdminHandler.VerifySubmit)
	r.Get("/sdaddb", sudoAdminHandler.Dashboard)
	r.Get("/sdadlgout", sudoAdminHandler.Logout)
	r.Get("/sdadtbl", sudoAdminHandler.Tables)
	r.Get("/sdadtbl/{tablename}", sudoAdminHandler.TableView)
	r.Post("/sdadstartfresh", sudoAdminHandler.HandleStartFresh)
	r.Post("/sdadkillsessions", sudoAdminHandler.HandleKillSessions)
	r.Get("/sdadgooglelogin", sudoAdminHandler.GoogleLogin)
	r.Get("/sdadgooglecallback", sudoAdminHandler.GoogleCallback)

	// AI suggestion/translation proxy
	r.With(middleware.RateLimitAPI).Post("/api/ai/suggest", aiHandler.Suggest)
	r.With(middleware.RateLimitAPI).Post("/api/ai/translate", aiHandler.Translate)

	// Ask for review proxy
	r.With(middleware.RateLimitAPI).Post("/api/posts/ask-review", aiHandler.AskReview)

	// Favorites
	r.With(middleware.RateLimitAPI).Post("/api/favorites/toggle", favoriteHandler.ToggleFavorite)
	r.Get("/api/favorites/ids", favoriteHandler.ListFavoriteIDs)
	r.Get("/api/favorites/list", favoriteHandler.ListFavoriteListings)

	// Cron job routes (protected — triggered via HTTP or internal)
	r.With(middleware.RateLimitCron).Get("/cron/run-all", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunAll()
		w.Write([]byte(`{"status":"ok","message":"All cron jobs completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/properties-sync", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunPropertiesSync()
		w.Write([]byte(`{"status":"ok","message":"Properties sync completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/pending-review", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunPendingReview()
		w.Write([]byte(`{"status":"ok","message":"Pending review completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/expire-listings", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunExpireListings()
		w.Write([]byte(`{"status":"ok","message":"Expire listings completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/to-be-deleted", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunToBeDeleted()
		w.Write([]byte(`{"status":"ok","message":"To be deleted completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/update-is-new", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunUpdateIsNew()
		w.Write([]byte(`{"status":"ok","message":"Update is new completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/media-cleaner", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunMediaCleaner()
		w.Write([]byte(`{"status":"ok","message":"Media cleaner completed"}`))
	})
	r.With(middleware.RateLimitCron).Get("/cron/audit-images", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunAuditImages()
		w.Write([]byte(`{"status":"ok","message":"Audit images completed"}`))
	})

	// Manual trigger for image audit (accessible via /api/audit-images)
	r.With(middleware.RateLimitAPI).Post("/api/audit-images", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunAuditImages()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Audit images completed"})
	})

	// Start server with graceful shutdown and timeouts
	addr := cfg.Port
	srv := &http.Server{
		Addr:         ":" + addr,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start server in a goroutine
	go func() {
		slog.Info("server starting", "addr", ":"+addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal for graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shutdown", "error", err)
		os.Exit(1)
	}

	slog.Info("server exited gracefully")
}
