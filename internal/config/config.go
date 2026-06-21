package config

import (
	"bufio"
	"os"
	"strings"
)

// Config holds all application configuration from environment variables.
type Config struct {
	Port                 string
	DatabaseURL          string
	SessionSecret        string
	RedisURL             string
	GoogleClientID       string
	GoogleClientSecret   string
	DeepSeekAPIKey       string
	KimiAPIKey           string
	StripeKey            string
	StripePublishable    string
	TwilioSID            string
	TwilioToken          string
	TwilioVerifySID      string
	SMTPHost             string
	SMTPPort             string
	SMTPUser             string
	SMTPPass             string
	SMTPFrom             string
	AppEnv               string
	AppURL               string
	PhpBaseURL           string
	NexaPayAPIKey        string
	NexaPayWebhookSecret string
	NexaPayAPIBase       string
	NexaPaySettlementCur string
	NexaPayWalletAddress string
	PayRamAPIKey         string
	PayRamBaseURL        string
	PayRamEnabled        bool
	NexaPayEnabled       bool
	StripeEnabled        bool
	SMTPEnabled          bool
	MediaDir             string
	SudoAdminEmail       string
	SudoAdminFinalPassword string
}

// Load reads configuration from .env file and environment variables.
func Load() *Config {
	// Try to load .env file
	loadDotEnv()

	return &Config{
		Port:                 getEnv("PORT", "5051"),
		DatabaseURL:          getEnv("DATABASE_URL", ""),
		SessionSecret:        getEnv("SESSION_SECRET", "change-me-in-production"),
		RedisURL:             getEnv("REDIS_URL", ""),
		GoogleClientID:       getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:   getEnv("GOOGLE_CLIENT_SECRET", ""),
		DeepSeekAPIKey:       getEnv("DEEPSEEK_API_KEY", ""),
		KimiAPIKey:           getEnv("KIMI_API_KEY", ""),
		StripeKey:            getEnv("STRIPE_SECRET_KEY", ""),
		StripePublishable:    getEnv("STRIPE_PUBLISHABLE_KEY", ""),
		TwilioSID:            getEnv("TWILIO_ACCOUNT_SID", ""),
		TwilioToken:          getEnv("TWILIO_AUTH_TOKEN", ""),
		TwilioVerifySID:      getEnv("TWILIO_VERIFY_SERVICE_SID", ""),
		SMTPHost:             getEnv("SMTP_HOST", "smtp.gmail.com"),
		SMTPPort:             getEnv("SMTP_PORT", "587"),
		SMTPUser:             getEnv("SMTP_USER", ""),
		SMTPPass:             getEnv("SMTP_PASS", ""),
		SMTPFrom:             getEnv("SMTP_FROM", "PronaAL <noreply@pronal.al>"),
		AppEnv:               getEnv("APP_ENV", "development"),
		AppURL:               getEnv("APP_URL", ""),
		PhpBaseURL:           getEnv("PHP_BASE_URL", "http://localhost:9090/pronal"),
		PayRamAPIKey:         getEnv("PAYRAM_API_KEY", ""),
		PayRamBaseURL:        getEnv("PAYRAM_BASE_URL", ""),
		PayRamEnabled:        getEnv("PAYRAM_ENABLED", "true") == "true",   // DEFAULT TRUE — PayRam is the default gateway
		NexaPayAPIKey:        getEnv("NEXAPAY_API_KEY", ""),
		NexaPayWebhookSecret: getEnv("NEXAPAY_WEBHOOK_SECRET", ""),
		NexaPayAPIBase:       getEnv("NEXAPAY_API_BASE", "https://nexapay.one/api/v1"),
		NexaPaySettlementCur: getEnv("NEXAPAY_SETTLEMENT_CURRENCY", "USDC"),
		NexaPayWalletAddress: getEnv("NEXAPAY_WALLET_ADDRESS", ""),
		NexaPayEnabled:       getEnv("NEXAPAY_ENABLED", "false") == "true",
		StripeEnabled:        getEnv("STRIPE_ENABLED", "true") == "true",
		SMTPEnabled:          getEnv("SMTP_ENABLED", "false") == "true",
		MediaDir:             getEnv("MEDIA_DIR", "/var/www/html/pronal/media/img"),
		SudoAdminEmail:       getEnv("SUDO_ADMIN_EMAIL", ""),
		SudoAdminFinalPassword: getEnv("SUDO_ADMIN_FINAL_PASSWORD", ""),
	}
}

func loadDotEnv() {
	f, err := os.Open(".env")
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		// Only set if not already set in environment
		if os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
