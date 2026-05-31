package services

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"net/smtp"
	"strings"
	"text/template"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

// ImageStatus holds the audit result for a single image.
type ImageStatus struct {
	FileName string
	Status   string
	Reason   string
}

// EmailService handles all email sending operations.
type EmailService struct {
	DB  *models.UserModel // for loading email templates
	cfg *config.Config
}

// NewEmailService creates a new EmailService.
func NewEmailService(db *models.UserModel, cfg *config.Config) *EmailService {
	return &EmailService{DB: db, cfg: cfg}
}

// sendEmailSMTP sends an email using SMTP configuration from config.
func (s *EmailService) sendEmailSMTP(to, subject, bodyPlain, bodyHTML string) error {
	cfg := s.cfg

	// Build MIME message with both plain text and HTML parts
	var msg bytes.Buffer
	boundary := fmt.Sprintf("pronal-boundary-%d", time.Now().UnixNano())

	headers := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n",
		cfg.SMTPFrom, to, subject, boundary)

	msg.WriteString(headers)
	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n\r\n")
	msg.WriteString(bodyPlain)
	msg.WriteString("\r\n")

	if bodyHTML != "" {
		msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
		msg.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n\r\n")
		msg.WriteString(bodyHTML)
		msg.WriteString("\r\n")
	}

	msg.WriteString(fmt.Sprintf("--%s--\r\n", boundary))

	// SMTP connection
	addr := cfg.SMTPHost + ":" + cfg.SMTPPort

	var client *smtp.Client
	var err error

	// Try TLS first (port 465), then STARTTLS (port 587)
	if cfg.SMTPPort == "465" {
		tlsConfig := &tls.Config{
			ServerName: cfg.SMTPHost,
		}
		conn, tlsErr := tls.Dial("tcp", addr, tlsConfig)
		if tlsErr != nil {
			return fmt.Errorf("email: tls dial: %w", tlsErr)
		}
		client, err = smtp.NewClient(conn, cfg.SMTPHost)
		if err != nil {
			conn.Close()
			return fmt.Errorf("email: new client: %w", err)
		}
	} else {
		client, err = smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("email: dial: %w", err)
		}
		// Start TLS
		tlsConfig := &tls.Config{
			ServerName: cfg.SMTPHost,
		}
		if err = client.StartTLS(tlsConfig); err != nil {
			client.Close()
			return fmt.Errorf("email: starttls: %w", err)
		}
	}

	defer client.Close()

	// Auth
	if cfg.SMTPUser != "" {
		auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("email: auth: %w", err)
		}
	}

	// Sender
	if err = client.Mail(cfg.SMTPUser); err != nil {
		return fmt.Errorf("email: mail from: %w", err)
	}

	// Recipient
	if err = client.Rcpt(to); err != nil {
		return fmt.Errorf("email: rcpt to: %w", err)
	}

	// Body
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("email: data: %w", err)
	}
	if _, err = w.Write(msg.Bytes()); err != nil {
		return fmt.Errorf("email: write body: %w", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("email: close body: %w", err)
	}

	return client.Quit()
}

// EmailTemplateData holds the placeholder values for template replacement.
type EmailTemplateData struct {
	OTP         string
	Token       string
	VerifyURL   string
	ListingTitle string
	Status      string
	Reason      string
	ListingURL  string
	OwnerName   string
	FromName    string
	FromEmail   string
	Message     string
	PropertyURL string
	AppName     string
	AppURL      string
	Year        int
}

// loadTemplate loads an email template from the email_templates table by slug and lang.
// It replaces {{Placeholder}} patterns with the provided data.
func (s *EmailService) loadTemplate(slug, lang string, data map[string]string) (subject, bodyPlain, bodyHTML string, err error) {
	row := s.DB.DB.QueryRow(
		`SELECT subject, body_plain, body_html FROM email_templates WHERE slug = $1 AND lang = $2`,
		slug, lang,
	)

	var subjectDB, bodyPlainDB, bodyHTMLDB string
	if scanErr := row.Scan(&subjectDB, &bodyPlainDB, &bodyHTMLDB); scanErr != nil {
		return "", "", "", fmt.Errorf("email: template '%s' lang '%s': %w", slug, lang, scanErr)
	}

	// Replace placeholders
	replacerArgs := make([]string, 0, len(data)*2)
	for k, v := range data {
		replacerArgs = append(replacerArgs, "{{"+k+"}}", v)
	}
	replacer := strings.NewReplacer(replacerArgs...)

	subject = replacer.Replace(subjectDB)
	bodyPlain = replacer.Replace(bodyPlainDB)
	bodyHTML = replacer.Replace(bodyHTMLDB)
	return
}

// SendEmail sends a plain email using SMTP.
func (s *EmailService) SendEmail(to, subject, bodyPlain, bodyHTML string) error {
	return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
}

// SendEmailVerificationOTP sends an OTP email for email verification.
// Supports 3 languages: al, en, it.
func (s *EmailService) SendEmailVerificationOTP(to, otp string) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	for _, lang := range langs {
		data := map[string]string{
			"OTP":     otp,
			"AppName": "PronaAL",
			"AppURL":  s.cfg.AppURL,
			"Year":    fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate("email_verify_otp", lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}
	return fmt.Errorf("email verification OTP: %w", lastErr)
}

// SendEmailVerificationLink sends an email with a verification link.
func (s *EmailService) SendEmailVerificationLink(to, token, verifyURL string) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	for _, lang := range langs {
		data := map[string]string{
			"Token":     token,
			"VerifyURL": verifyURL,
			"AppName":   "PronaAL",
			"AppURL":    s.cfg.AppURL,
			"Year":      fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate("email_verify_link", lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}
	return fmt.Errorf("email verification link: %w", lastErr)
}

// SendPostStatusUpdate sends a notification about a listing status change.
func (s *EmailService) SendPostStatusUpdate(to, listingTitle, status, reason string, listingURL string) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	for _, lang := range langs {
		data := map[string]string{
			"ListingTitle": listingTitle,
			"Status":       status,
			"Reason":       reason,
			"ListingURL":   listingURL,
			"AppName":      "PronaAL",
			"AppURL":       s.cfg.AppURL,
			"Year":         fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate("post_status_update", lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}
	return fmt.Errorf("post status update: %w", lastErr)
}

// SendImageAuditResults sends the results of image auditing to the user.
func (s *EmailService) SendImageAuditResults(to string, imagesStatus []ImageStatus) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	// Build a string representation of the image audit results
	var resultsBuilder strings.Builder
	for _, img := range imagesStatus {
		resultsBuilder.WriteString(fmt.Sprintf("- %s: %s", img.FileName, img.Status))
		if img.Reason != "" {
			resultsBuilder.WriteString(fmt.Sprintf(" (%s)", img.Reason))
		}
		resultsBuilder.WriteString("\n")
	}
	resultsStr := resultsBuilder.String()

	for _, lang := range langs {
		data := map[string]string{
			"ImageResults": resultsStr,
			"AppName":      "PronaAL",
			"AppURL":       s.cfg.AppURL,
			"Year":         fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate("image_audit_results", lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}
	return fmt.Errorf("image audit results: %w", lastErr)
}

// SendContactNotification notifies a listing owner about a contact inquiry.
func (s *EmailService) SendContactNotification(to, fromName, fromEmail, message, propertyURL string) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	for _, lang := range langs {
		data := map[string]string{
			"FromName":    fromName,
			"FromEmail":   fromEmail,
			"Message":     message,
			"PropertyURL": propertyURL,
			"AppName":     "PronaAL",
			"AppURL":      s.cfg.AppURL,
			"Year":        fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate("contact_notification", lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}
	return fmt.Errorf("contact notification: %w", lastErr)
}

// compile-time interface check
var _ interface {
	SendEmail(to, subject, bodyPlain, bodyHTML string) error
	SendEmailVerificationOTP(to, otp string) error
	SendEmailVerificationLink(to, token, verifyURL string) error
	SendPostStatusUpdate(to, listingTitle, status, reason string, listingURL string) error
	SendImageAuditResults(to string, imagesStatus []ImageStatus) error
	SendContactNotification(to, fromName, fromEmail, message, propertyURL string) error
} = &EmailService{}

// Helper to parse and execute Go templates (used as fallback if DB template missing)
func executeTemplate(tmplStr string, data interface{}) (string, error) {
	tmpl, err := template.New("email").Option("missingkey=zero").Parse(tmplStr)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
