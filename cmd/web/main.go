package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	"github.com/danyholgerson-jpg/pronal-go/internal/handlers"
	"github.com/danyholgerson-jpg/pronal-go/internal/jobs"
	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/payment"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

func main() {
	cfg := config.Load()

	// Initialise session middleware
	middleware.InitSession(cfg.SessionSecret)

	// Initialise database
	if err := models.InitDB(cfg.DatabaseURL); err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer models.CloseDB()

	db := models.GetDB()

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
	}

	dashboardHandler := &handlers.DashboardHandler{
		UserModel:     userModel,
		ListingModel:  listingModel,
		AgencyModel:   agencyModel,
		CreditService: creditService,
		EmailService:  emailService,
		TemplateDir:   tmplDir,
		AppURL:        cfg.AppURL,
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

	sudoAdminHandler := &handlers.SudoAdminHandler{
		UserModel:    userModel,
		EmailService: emailService,
		TemplateDir:  tmplDir,
	}

	contactHandler := &handlers.ContactHandler{
		ListingModel: listingModel,
		UserModel:    userModel,
		EmailService: emailService,
	}

	verifyHandler := &handlers.VerifyHandler{
		UserModel:   userModel,
		TemplateDir: tmplDir,
		AppURL:      cfg.AppURL,
	}

	// Create job runner
	jobRunner := jobs.NewRunner(db, cfg, deepSeekService, emailService, creditService, cfg.KimiAPIKey, "moonshot-v1-8k-vision-preview")

	// Create router
	geocodeHandler := &handlers.GeocodeHandler{}

	aiHandler := &handlers.AIHandler{
		DeepSeekAPIKey:  cfg.DeepSeekAPIKey,
		KimiAPIKey:      cfg.KimiAPIKey,
		KimiVisionModel: "moonshot-v1-8k-vision-preview",
		PhpBaseURL:      cfg.PhpBaseURL,
		ImagesBasePath:  "/var/www/html/pronal",
	}

	favoriteHandler := &handlers.FavoritesHandler{
		FavoriteModel: models.NewFavoriteModel(db),
	}

	r := chi.NewRouter()

	// Middleware
	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(chimw.RealIP)
	r.Use(middleware.GzipMiddleware)
	r.Use(middleware.SessionMiddleware)
	r.Use(middleware.CSRFMiddlewareWithCookie)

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

	// Public routes — Listings
	r.Get("/", listingsHandler.HomePage)
	r.Get("/property/{id}", listingsHandler.PropertyDetail)
	r.Get("/api/listings", listingsHandler.APIListings)

	// Geocoding (Nominatim proxy matching PHP location_search.php)
	r.Get("/api/geocode", geocodeHandler.Geocode)

	// Auth routes
	r.Get("/auth/login", authHandler.LoginPage)
	r.Post("/auth/login", authHandler.LoginSubmit)
	r.Get("/auth/register", authHandler.RegisterPage)
	r.Post("/auth/register", authHandler.RegisterSubmit)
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
	r.Post("/api/posts/create", dashboardHandler.CreatePost)
	r.Post("/api/posts/update", dashboardHandler.UpdatePost)
	r.Post("/api/posts/create-simple", dashboardHandler.CreatePostSimple)
	r.Post("/api/posts/update-simple", dashboardHandler.UpdatePostSimple)
	r.Get("/edit-post/{id}", dashboardHandler.EditPostPage)
	r.Get("/balance", dashboardHandler.BalancePage)
	r.Get("/favorites", dashboardHandler.FavoritesPage)
	r.Post("/api/profile/update", dashboardHandler.APIUpdateProfile)
	r.Post("/api/profile/send-verification-email", dashboardHandler.APISendVerificationEmail)
	r.Post("/api/profile/verify-email-otp", dashboardHandler.APIVerifyEmailOTP)
	r.Post("/api/posts/delete", dashboardHandler.APIDeletePost)
	r.Post("/api/posts/revive", dashboardHandler.RevivePost)
	r.Post("/api/posts/toggle-active", dashboardHandler.ToggleActive)
	r.Post("/api/balance/transfer", dashboardHandler.APITransferCredits)

	// Agency routes — Public profiles
	r.Get("/agency/{id}", agencyHandler.AgencyProfile)
	r.Get("/agent/{id}", agencyHandler.AgentProfile)

	// Agency routes — API
	r.Get("/api/agencies", agencyHandler.APIListAgencies)
	r.Post("/api/agency/create", agencyHandler.APICreateAgency)
	r.Put("/api/agency/{id}", agencyHandler.APIUpdateAgency)
	r.Get("/api/agency/{id}", agencyHandler.APIAgencyProfileJSON)

	// Agency routes — AI features
	r.Post("/api/agency/suggest-text", agencyHandler.APIAgencySuggestText)
	r.Post("/api/agency/translate-text", agencyHandler.APIAgencyTranslateText)

	// Agency routes — Logo upload
	r.Post("/api/agency/{id}/logo", agencyHandler.APIAgencyUploadLogo)

	// Agency routes — Member management
	r.Get("/api/agency/{id}/members", agencyHandler.APIAgencyMembers)
	r.Post("/api/agency/{id}/invite", agencyHandler.APIInviteMember)
	r.Delete("/api/agency/{id}/members/{userId}", agencyHandler.APIRemoveMember)

	// Agency routes — Management
	r.Post("/api/agency/approve-member", agencyHandler.APIApproveMember)
	r.Get("/api/agency/{id}/posts", agencyHandler.APIAgencyListPosts)

	// Agency routes — Membership requests
	r.Post("/api/agency/request-membership", agencyHandler.APIRequestMembership)
	r.Post("/api/agency/cancel-request", agencyHandler.APICancelRequest)

	// Agency routes — Listing & user management
	r.Post("/api/posts/change-responsable", agencyHandler.APIChangeResponsable)
	r.Post("/api/user/upgrade", agencyHandler.APIUpgradeUser)

	// Simple user profile actions
	r.Post("/api/user/upgrade-simple", dashboardHandler.APIUpgradeUserSimple)
	r.Post("/api/user/delete-account-simple", dashboardHandler.APIDeleteAccountSimple)
	r.Post("/api/user/send-password-otp", dashboardHandler.APISendPasswordOTP)
	r.Post("/api/user/change-password-with-otp", dashboardHandler.APIChangePasswordWithOTP)

	// Stripe checkout routes
	r.Get("/stripe/checkout", stripeHandler.StripeCheckout)
	r.Get("/stripe/success", stripeHandler.StripeSuccess)
	r.Get("/api/credit-packs", stripeHandler.GetCreditPacks)

	// NexaPay payment routes
	r.Post("/payments/nexapay/create", nexapayHandler.HandleCreate)
	r.Post("/payments/nexapay/webhook", nexapayHandler.HandleWebhook)
	r.Get("/payments/nexapay/success", nexapayHandler.HandleSuccess)
	r.Get("/payments/nexapay/cancel", nexapayHandler.HandleCancel)

	// Contact form
	r.Post("/property/{id}/contact", contactHandler.HandleContactForm)

	// Sudo Admin routes
	r.Get("/sdadlg", sudoAdminHandler.LoginPage)
	r.Post("/sdadlg", sudoAdminHandler.LoginSubmit)
	r.Get("/sdadotp", sudoAdminHandler.OTPPage)
	r.Post("/sdadotp", sudoAdminHandler.OTPSubmit)
	r.Get("/sdadvfy", sudoAdminHandler.VerifyPage)
	r.Post("/sdadvfy", sudoAdminHandler.VerifySubmit)
	r.Get("/sdaddb", sudoAdminHandler.Dashboard)
	r.Get("/sdadlgout", sudoAdminHandler.Logout)
	r.Get("/sdadtbl", sudoAdminHandler.Tables)
	r.Get("/sdadtbl/{tablename}", sudoAdminHandler.TableView)

	// Debug: test post creation with file upload (TEMP - REMOVE LATER)
	r.Post("/api/debug/test-upload", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			fmt.Fprintf(w, "ParseMultipartForm error: %v\n", err)
			return
		}
		multipartNil := "false"
		if r.MultipartForm == nil {
			multipartNil = "true"
		}
		fmt.Fprintf(w, "MultipartForm nil: %s\n", multipartNil)
		files := r.MultipartForm.File["media[]"]
		fmt.Fprintf(w, "Files count: %d\n", len(files))
		for i, fh := range files {
			fmt.Fprintf(w, "File %d: %s (%d bytes)\n", i+1, fh.Filename, fh.Size)
		}
		fmt.Fprintf(w, "Form fields:\n")
		for k, vs := range r.Form {
			for _, v := range vs {
				fmt.Fprintf(w, "  %s = %s\n", k, v)
			}
		}
	})

	// AI suggestion/translation proxy
	r.Post("/api/ai/suggest", aiHandler.Suggest)
	r.Post("/api/ai/translate", aiHandler.Translate)

	// Ask for review proxy
	r.Post("/api/posts/ask-review", aiHandler.AskReview)

	// Favorites
	r.Post("/api/favorites/toggle", favoriteHandler.ToggleFavorite)
	r.Get("/api/favorites/ids", favoriteHandler.ListFavoriteIDs)
	r.Get("/api/favorites/list", favoriteHandler.ListFavoriteListings)

	// Cron job routes (protected — triggered via HTTP or internal)
	r.Get("/cron/run-all", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunAll()
		w.Write([]byte(`{"status":"ok","message":"All cron jobs completed"}`))
	})
	r.Get("/cron/properties-sync", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunPropertiesSync()
		w.Write([]byte(`{"status":"ok","message":"Properties sync completed"}`))
	})
	r.Get("/cron/pending-review", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunPendingReview()
		w.Write([]byte(`{"status":"ok","message":"Pending review completed"}`))
	})
	r.Get("/cron/expire-listings", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunExpireListings()
		w.Write([]byte(`{"status":"ok","message":"Expire listings completed"}`))
	})
	r.Get("/cron/to-be-deleted", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunToBeDeleted()
		w.Write([]byte(`{"status":"ok","message":"To be deleted completed"}`))
	})
	r.Get("/cron/update-is-new", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunUpdateIsNew()
		w.Write([]byte(`{"status":"ok","message":"Update is new completed"}`))
	})
	r.Get("/cron/media-cleaner", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunMediaCleaner()
		w.Write([]byte(`{"status":"ok","message":"Media cleaner completed"}`))
	})
	r.Get("/cron/audit-images", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunAuditImages()
		w.Write([]byte(`{"status":"ok","message":"Audit images completed"}`))
	})

	// Manual trigger for image audit (accessible via /api/audit-images)
	r.Post("/api/audit-images", func(w http.ResponseWriter, r *http.Request) {
		jobRunner.RunAuditImages()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Audit images completed"})
	})

	// Start server
	addr := cfg.Port
	log.Printf("PronaAL server starting on :%s", addr)
	log.Fatal(http.ListenAndServe(":"+addr, r))
}
