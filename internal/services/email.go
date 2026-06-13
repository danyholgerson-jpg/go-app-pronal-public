package services

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net/smtp"
	"net/url"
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

// EmbeddedImage holds data for an image embedded inline in an email via CID.
type EmbeddedImage struct {
	CID      string // content-id (e.g. "img1")
	MimeType string // e.g. "image/jpeg"
	Filename string // e.g. "image1.jpg"
	Data     []byte // raw file data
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

	// If SMTP is not enabled, skip silently
	if !cfg.SMTPEnabled {
		return nil
	}

	// Validate App Password: must be 16 chars (Gmail App Password) or >= 20 chars
	pass := cfg.SMTPPass
	if len(pass) != 16 && len(pass) < 20 {
		return fmt.Errorf("email: invalid SMTP password length (%d): use a Gmail App Password (16 characters) or a password with at least 20 characters", len(pass))
	}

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

	// Sender — extract email from SMTPFrom (supports "Name <email>" format)
	fromAddr := cfg.SMTPUser
	if cfg.SMTPFrom != "" {
		if idx := strings.Index(cfg.SMTPFrom, "<"); idx >= 0 {
			if end := strings.Index(cfg.SMTPFrom, ">"); end > idx {
				fromAddr = cfg.SMTPFrom[idx+1 : end]
			}
		} else if strings.Contains(cfg.SMTPFrom, "@") {
			fromAddr = cfg.SMTPFrom
		}
	}
	if err = client.Mail(fromAddr); err != nil {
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
	OTP          string
	Token        string
	VerifyURL    string
	ListingTitle string
	Status       string
	Reason       string
	ListingURL   string
	OwnerName    string
	FromName     string
	FromEmail    string
	Message      string
	PropertyURL  string
	AppName      string
	AppURL       string
	Year         int
}

// loadTemplate loads an email template from the email_templates table by slug and lang.
// It replaces {{Placeholder}} patterns with the provided data.
func (s *EmailService) loadTemplate(ctx context.Context, slug, lang string, data map[string]string) (subject, bodyPlain, bodyHTML string, err error) {
	row := s.DB.DB.QueryRowContext(ctx,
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
// Supports 3 languages: al, en, it. Falls back to inline text if DB template missing.
func (s *EmailService) SendEmailVerificationOTP(to, otp string) error {
	langs := []string{"al", "en", "it"}

	for _, lang := range langs {
		data := map[string]string{
			"OTP":     otp,
			"AppName": "PronaAL",
			"AppURL":  s.cfg.AppURL,
			"Year":    fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), "email_verify_otp", lang, data)
		if err != nil {
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}

	// Fallback if no DB template found — generate inline text in all 3 languages
	const expiresMin = 15
	fallbacks := map[string]struct {
		subject   string
		bodyPlain string
		bodyHTML  string
	}{
		"en": {
			subject:   "Your verification code - PronaAL",
			bodyPlain: fmt.Sprintf("Your verification code is: %s\n\nIt expires in %d minutes.\n\nIf you did not request this, you can ignore this email.\n\n— PronaAL", otp, expiresMin),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2 style='color:#0D1B2A;'>Your verification code</h2><p style='font-size:32px;font-weight:700;letter-spacing:8px;text-align:center;padding:16px;background:#f5f5f5;border-radius:8px;'>%s</p><p style='color:#666;font-size:14px;'>Expires in %d minutes.</p><hr style='border:none;border-top:1px solid #eee;'><p style='color:#999;font-size:12px;'>PronaAL</p></div>", otp, expiresMin),
		},
		"al": {
			subject:   "Kodi juaj i verifikimit - PronaAL",
			bodyPlain: fmt.Sprintf("Kodi juaj i verifikimit është: %s\n\nSkadon në %d minuta.\n\nNëse nuk e kërkuat këtë, mund ta injoroni këtë email.\n\n— PronaAL", otp, expiresMin),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2 style='color:#0D1B2A;'>Kodi juaj i verifikimit</h2><p style='font-size:32px;font-weight:700;letter-spacing:8px;text-align:center;padding:16px;background:#f5f5f5;border-radius:8px;'>%s</p><p style='color:#666;font-size:14px;'>Skadon në %d minuta.</p><hr style='border:none;border-top:1px solid #eee;'><p style='color:#999;font-size:12px;'>PronaAL</p></div>", otp, expiresMin),
		},
		"it": {
			subject:   "Il tuo codice di verifica - PronaAL",
			bodyPlain: fmt.Sprintf("Il tuo codice di verifica è: %s\n\nScade tra %d minuti.\n\nSe non hai richiesto questo codice, puoi ignorare questa email.\n\n— PronaAL", otp, expiresMin),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2 style='color:#0D1B2A;'>Il tuo codice di verifica</h2><p style='font-size:32px;font-weight:700;letter-spacing:8px;text-align:center;padding:16px;background:#f5f5f5;border-radius:8px;'>%s</p><p style='color:#666;font-size:14px;'>Scade tra %d minuti.</p><hr style='border:none;border-top:1px solid #eee;'><p style='color:#999;font-size:12px;'>PronaAL</p></div>", otp, expiresMin),
		},
	}
	// Try each language fallback
	for _, lang := range langs {
		fb, ok := fallbacks[lang]
		if !ok {
			continue
		}
		return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, fb.bodyHTML)
	}
	return nil
}

// SendEmailVerificationLink sends an email with a verification link.
func (s *EmailService) SendEmailVerificationLink(to, token, verifyURL string) error {
	langs := []string{"al", "en", "it"}

	for _, lang := range langs {
		data := map[string]string{
			"Token":     token,
			"VerifyURL": verifyURL,
			"AppName":   "PronaAL",
			"AppURL":    s.cfg.AppURL,
			"Year":      fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), "email_verify_link", lang, data)
		if err != nil {
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}

	// Fallback if no DB template found — generate inline text in all 3 languages
	fallbacks := map[string]struct {
		subject   string
		bodyPlain string
		bodyHTML  string
	}{
		"en": {
			subject:   "Verify your email - PronaAL",
			bodyPlain: fmt.Sprintf("Click the link below to verify your email address:\n\n%s\n\nThis link expires in 24 hours.\n\nIf you did not request this, you can ignore this email.\n\n— PronaAL", verifyURL),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2 style='color:#0D1B2A;'>Verify your email</h2><p style='margin:24px 0;'><a href='%s' style='display:inline-block;padding:12px 32px;background:#E85D26;color:white;text-decoration:none;border-radius:6px;font-weight:600;'>Verify Email</a></p><p style='color:#666;font-size:14px;'>Or copy this link into your browser:</p><p style='background:#f5f5f5;padding:12px;border-radius:6px;font-size:13px;word-break:break-all;'>%s</p><p style='color:#999;font-size:12px;'>This link expires in 24 hours.</p><hr style='border:none;border-top:1px solid #eee;'><p style='color:#999;font-size:12px;'>PronaAL</p></div>", verifyURL, verifyURL),
		},
		"al": {
			subject:   "Verifikoni emailin tuaj - PronaAL",
			bodyPlain: fmt.Sprintf("Klikoni linkun më poshtë për të verifikuar adresën tuaj të emailit:\n\n%s\n\nKy link skadon për 24 orë.\n\nNëse nuk e kërkuat këtë, mund ta injoroni këtë email.\n\n— PronaAL", verifyURL),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2 style='color:#0D1B2A;'>Verifikoni emailin tuaj</h2><p style='margin:24px 0;'><a href='%s' style='display:inline-block;padding:12px 32px;background:#E85D26;color:white;text-decoration:none;border-radius:6px;font-weight:600;'>Verifiko Emailin</a></p><p style='color:#666;font-size:14px;'>Ose kopjoni këtë link në shfletuesin tuaj:</p><p style='background:#f5f5f5;padding:12px;border-radius:6px;font-size:13px;word-break:break-all;'>%s</p><p style='color:#999;font-size:12px;'>Ky link skadon për 24 orë.</p><hr style='border:none;border-top:1px solid #eee;'><p style='color:#999;font-size:12px;'>PronaAL</p></div>", verifyURL, verifyURL),
		},
		"it": {
			subject:   "Verifica la tua email - PronaAL",
			bodyPlain: fmt.Sprintf("Clicca il link qui sotto per verificare il tuo indirizzo email:\n\n%s\n\nQuesto link scade tra 24 ore.\n\nSe non hai richiesto questo, puoi ignorare questa email.\n\n— PronaAL", verifyURL),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2 style='color:#0D1B2A;'>Verifica la tua email</h2><p style='margin:24px 0;'><a href='%s' style='display:inline-block;padding:12px 32px;background:#E85D26;color:white;text-decoration:none;border-radius:6px;font-weight:600;'>Verifica Email</a></p><p style='color:#666;font-size:14px;'>O copia questo link nel tuo browser:</p><p style='background:#f5f5f5;padding:12px;border-radius:6px;font-size:13px;word-break:break-all;'>%s</p><p style='color:#999;font-size:12px;'>Questo link scade tra 24 ore.</p><hr style='border:none;border-top:1px solid #eee;'><p style='color:#999;font-size:12px;'>PronaAL</p></div>", verifyURL, verifyURL),
		},
	}
	for _, lang := range langs {
		fb, ok := fallbacks[lang]
		if !ok {
			continue
		}
		return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, fb.bodyHTML)
	}
	return nil
}

// Matches PHP send_post_status_update_email logic.
func (s *EmailService) SendPostStatusUpdate(to, listingTitle, listingTitleEn, listingTitleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbs, appBaseURL string) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	for _, lang := range langs {
		// Select language-appropriate title (matches PHP logic)
		langTitle := listingTitle
		if lang == "en" && listingTitleEn != "" {
			langTitle = listingTitleEn
		} else if lang == "it" && listingTitleIt != "" {
			langTitle = listingTitleIt
		} else if lang == "al" && listingTitle != "" {
			langTitle = listingTitle
		}
		if langTitle == "" {
			langTitle = listingTitle
		}
		if langTitle == "" {
			langTitle = listingTitleEn
		}
		if langTitle == "" {
			langTitle = "Untitled"
		}

		// Determine template slug: post_status_update_with_link_$lang for accepted, post_status_update_$lang for others
		slug := "post_status_update_" + lang
		if status == "accepted" {
			slug = "post_status_update_with_link_" + lang
		}

		data := map[string]string{
			"ListingTitle":       langTitle,
			"Status":             status,
			"Reason":             reason,
			"ListingURL":         listingURL,
			"AppName":            "PronaAL",
			"AppURL":             s.cfg.AppURL,
			"Year":               fmt.Sprintf("%d", time.Now().Year()),
			"images_status_list": imagesStatusList,
			"images_with_thumbs": imagesWithThumbs,
		}
		if status == "accepted" && listingURL != "" {
			data["listing_url"] = listingURL
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), slug, lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}

	// Hardcoded fallback in 3 languages (matches PHP)
	fallbacks := map[string]struct {
		subject   string
		bodyPlain string
		bodyHTML  string
	}{
		"en": {
			subject:   "Listing Status Update - PronaAL",
			bodyPlain: fmt.Sprintf("Your listing \"%s\" has been updated.\n\nStatus: %s\n%s\n%s\n\n— PronaAL", listingTitle, status, reason, listingURL),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Listing Status Update</h2><p>Your listing <strong>%s</strong> has been updated.</p><p>Status: <strong>%s</strong></p><p>%s</p><p><a href='%s'>View Listing</a></p><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
		},
		"al": {
			subject:   "Përditësim i statusit të pronës - PronaAL",
			bodyPlain: fmt.Sprintf("Prona juaj \"%s\" është përditësuar.\n\nStatusi: %s\n%s\n%s\n\n— PronaAL", listingTitle, status, reason, listingURL),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Përditësim i statusit të pronës</h2><p>Prona juaj <strong>%s</strong> është përditësuar.</p><p>Statusi: <strong>%s</strong></p><p>%s</p><p><a href='%s'>Shiko Pronen</a></p><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
		},
		"it": {
			subject:   "Aggiornamento stato annuncio - PronaAL",
			bodyPlain: fmt.Sprintf("Il tuo annuncio \"%s\" è stato aggiornato.\n\nStato: %s\n%s\n%s\n\n— PronaAL", listingTitle, status, reason, listingURL),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Aggiornamento stato annuncio</h2><p>Il tuo annuncio <strong>%s</strong> è stato aggiornato.</p><p>Stato: <strong>%s</strong></p><p>%s</p><p><a href='%s'>Visualizza Annuncio</a></p><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
		},
	}
	for _, lang := range langs {
		fb, ok := fallbacks[lang]
		if !ok {
			continue
		}
		bodyHTML := fb.bodyHTML
		if imagesWithThumbs != "" {
			if strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
				bodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
			} else {
				if idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
					bodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
				} else { bodyHTML += imagesWithThumbs }
			}
		}
		return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, bodyHTML)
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
	if resultsStr == "" {
		resultsStr = "No images."
	}

	for _, lang := range langs {
		data := map[string]string{
			"ImageResults": resultsStr,
			"AppName":      "PronaAL",
			"AppURL":       s.cfg.AppURL,
			"Year":         fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), "image_audit_results", lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		return s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
	}

	// Hardcoded fallback in 3 languages
	fallbacks := map[string]struct {
		subject   string
		bodyPlain string
		bodyHTML  string
	}{
		"en": {
			subject:   "Image Audit Results - PronaAL",
			bodyPlain: fmt.Sprintf("Image audit results:\n\n%s\n\n— PronaAL", resultsStr),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Image Audit Results</h2><pre style='background:#f5f5f5;padding:16px;border-radius:8px;'>%s</pre><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", resultsStr),
		},
		"al": {
			subject:   "Rezultatet e auditimit të imazheve - PronaAL",
			bodyPlain: fmt.Sprintf("Rezultatet e auditimit të imazheve:\n\n%s\n\n— PronaAL", resultsStr),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Rezultatet e auditimit të imazheve</h2><pre style='background:#f5f5f5;padding:16px;border-radius:8px;'>%s</pre><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", resultsStr),
		},
		"it": {
			subject:   "Risultati audit immagini - PronaAL",
			bodyPlain: fmt.Sprintf("Risultati dell'audit delle immagini:\n\n%s\n\n— PronaAL", resultsStr),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Risultati audit immagini</h2><pre style='background:#f5f5f5;padding:16px;border-radius:8px;'>%s</pre><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", resultsStr),
		},
	}
	for _, lang := range langs {
		fb, ok := fallbacks[lang]
		if !ok {
			continue
		}
		return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, fb.bodyHTML)
	}
	return fmt.Errorf("image audit results: %w", lastErr)
}

// SendContactNotification notifies a listing owner about a contact inquiry.
func (s *EmailService) SendContactNotification(to, fromName, fromEmail, message, propertyURL, listingTitle, listingDesc, listingImage string, listingID int) error {
	langs := []string{"al", "en", "it"}

	for _, lang := range langs {
		data := map[string]string{
			"FromName":     fromName,
			"FromEmail":    fromEmail,
			"Message":      message,
			"PropertyURL":  propertyURL,
			"ListingTitle": listingTitle,
			"ListingDesc":  listingDesc,
			"ListingImage": listingImage,
			"AppName":      "PronaAL",
			"AppURL":       s.cfg.AppURL,
			"Year":         fmt.Sprintf("%d", time.Now().Year()),
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), "contact_notification", lang, data)
		if err != nil {
			continue
		}
		return s.sendContactEmailSMTP(to, fromEmail, subject, bodyPlain, bodyHTML)
	}

	// Fallback if no DB template found
	subject := "Keni një pyetje të re për pronën tuaj - PronaAL"

	// Compute initials from sender name
	initials := ""
	nameParts := strings.Fields(fromName)
	for _, p := range nameParts {
		if len(p) > 0 {
			initials += strings.ToUpper(string(p[0]))
		}
	}
	if initials == "" {
		initials = "?"
	}
	if len(initials) > 2 {
		initials = initials[:2]
	}

	// Build reply mailto with pre-filled subject and quoted message
	replySubject := url.QueryEscape("Re: Inquiry about property #" + fmt.Sprintf("%d", listingID) + " - PronaAL")
	replyBody := url.QueryEscape("\n\n--- Original message ---\nFrom: " + fromName + " (" + fromEmail + ")\nMessage: " + message)

	bodyPlain := fmt.Sprintf(
		"Keni nje pyetje te re per prone tuaj ne PronaAL.\n\n"+
			"Titulli: %s\n\n"+
			"Nga: %s (%s)\n\n"+
			"Mesazhi:\n%s\n\n"+
			"Shiko pronen: %s\n",
		listingTitle, fromName, fromEmail, message, propertyURL)

	bodyHTML := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0">
<style>
.ew{background:#F4F5F7;padding:28px 14px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;}
.ec{max-width:540px;margin:0 auto;}
.lg{text-align:center;margin-bottom:20px;font-size:19px;font-weight:800;color:#111;}
.card{background:#fff;border-radius:16px;overflow:hidden;}
.hr{background:linear-gradient(135deg,#1a2e4a,#0e3d6b);padding:30px 32px 26px;}
.hb{display:inline-block;background:rgba(255,107,53,0.18);border:1px solid rgba(255,107,53,0.35);border-radius:20px;padding:4px 12px;margin-bottom:13px;font-size:10.5px;font-weight:600;color:#FF8F5E;text-transform:uppercase;}
.ht{font-size:21px;font-weight:800;color:#fff;margin-bottom:6px;}
.hs{font-size:13px;color:rgba(255,255,255,0.5);}
.sd{font-size:10px;font-weight:600;color:#bbb;text-transform:uppercase;text-align:center;margin:20px 0 14px;}
.sd:before,.sd:after{content:'';display:inline-block;width:35%%;height:1px;background:#E2E5EA;vertical-align:middle;margin:0 8px;}
.sc{background:#F7F8FA;border-radius:12px;padding:14px 16px;margin-bottom:14px;display:flex;align-items:center;gap:13px;}
.av{width:42px;height:42px;border-radius:50%%;background:#FFF1EC;border:2px solid #FFCDB8;display:flex;align-items:center;justify-content:center;font-size:14px;font-weight:700;color:#C84A10;flex-shrink:0;}
.sn{font-size:14px;font-weight:600;color:#111;}
.se{font-size:12.5px;color:#FF6B35;}
.mb{background:#F7F8FA;border-radius:12px;padding:15px 18px;border-left:3px solid #FF6B35;font-size:14px;color:#333;font-style:italic;line-height:1.75;}
.pw{border:1px solid #E2E5EA;border-radius:13px;overflow:hidden;}
.pb{background:#F7F8FA;padding:18px 20px 20px;}
.pi{display:inline-block;background:#FFF1EC;border:1px solid #FFCDB8;border-radius:6px;padding:3px 9px;margin-bottom:10px;font-size:11px;font-weight:600;color:#C84A10;}
.pt{font-size:15.5px;font-weight:700;color:#111;margin-bottom:9px;}
.pd{font-size:13px;color:#666;margin-bottom:16px;line-height:1.7;}
.bv{display:inline-block;background:#FF6B35;color:#fff;font-size:13px;font-weight:600;text-decoration:none;padding:9px 20px;border-radius:9px;}
.pu{font-size:11.5px;color:#bbb;margin-top:7px;}
.ct{text-align:center;padding:24px 32px 30px;}
.ch{font-size:13px;color:#999;margin-bottom:6px;}
.cto{font-size:13px;color:#555;font-weight:500;margin-bottom:20px;}
.cto span{background:#F7F8FA;border:1px solid #E2E5EA;border-radius:6px;padding:3px 10px;}
.bc{display:inline-block;background:#FF6B35;color:#fff;font-size:15px;font-weight:700;text-decoration:none;padding:12px 40px;border-radius:11px;}
.cn{font-size:12px;color:#bbb;margin-top:12px;}
.ft{text-align:center;padding:18px 32px 10px;font-size:12px;color:#aaa;}
.ft a{color:#FF6B35;text-decoration:none;}
</style></head>
<body style="margin:0;padding:0;background:#F4F5F7;">
<div class="ew"><div class="ec">
<div class="lg">PronaAL</div>
<div class="card">
<div class="hr">
<div class="hb">Kerkese e re</div>
<div class="ht">Keni nje kerkese te re!</div>
<div class="hs">Dikush u interesua per prone tuaj ne PronaAL</div>
</div>
<div style="padding:24px 32px 22px;">
<div class="sd">Derguar nga</div>
<div class="sc">
<div class="av">%s</div>
<div><div class="sn">%s</div></div>
</div>
<div class="mb">%s</div>
</div>
<div style="padding:0 32px 24px;">
<div class="sd">Prona</div>
<div class="pb">
<div class="pi">ID #%d &middot; PronaAL</div>
<div class="pt">%s</div>
<div class="pd">%s</div>
<a href="%s" class="bv">Shiko pronen ></a>
</div>
</div>
<div class="ct">
	<a href="mailto:%s?subject=%s&amp;body=%s" class="bc">Permgjigju ></a>
</div>
</div>
<div class="ft">
<p>Ky email u dergua automatikisht nga sistemi i <strong style="color:#888;">PronaAL</strong></p>
<p><a href="https://pronaal.al">pronaal.al</a></p>
<p style="font-size:11px;color:#ccc;">(c) %s PronaAL. Te gjitha te drejtat e rezervuara.</p>
</div>
</div></div>
</body></html>`,

		initials, fromName,
		message,
		listingID, listingTitle, listingDesc, propertyURL,
		fromEmail, replySubject, replyBody,
		fmt.Sprintf("%d", time.Now().Year()))

	return s.sendContactEmailSMTP(to, fromEmail, subject, bodyPlain, bodyHTML)
}

// sendContactEmailSMTP sends an email with Reply-To set to the sender's email.
func (s *EmailService) sendContactEmailSMTP(to, replyTo, subject, bodyPlain, bodyHTML string) error {
	cfg := s.cfg

	var msg bytes.Buffer
	boundary := fmt.Sprintf("pronal-boundary-%d", time.Now().UnixNano())

	headers := fmt.Sprintf("From: %s\r\nTo: %s\r\nReply-To: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n",
		cfg.SMTPFrom, to, replyTo, subject, boundary)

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

	addr := cfg.SMTPHost + ":" + cfg.SMTPPort

	var client *smtp.Client
	var err error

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
			return fmt.Errorf("email: smtp client: %w", err)
		}
	} else {
		client, err = smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("email: smtp dial: %w", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			tlsConfig := &tls.Config{
				ServerName: cfg.SMTPHost,
			}
			if err = client.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("email: starttls: %w", err)
			}
		}
	}

	if cfg.SMTPUser != "" {
		auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("email: auth: %w", err)
		}
	}

	// Sender — extract email from SMTPFrom (supports "Name <email>" format)
	fromAddr := cfg.SMTPUser
	if cfg.SMTPFrom != "" {
		if idx := strings.Index(cfg.SMTPFrom, "<"); idx >= 0 {
			if end := strings.Index(cfg.SMTPFrom, ">"); end > idx {
				fromAddr = cfg.SMTPFrom[idx+1 : end]
			}
		} else if strings.Contains(cfg.SMTPFrom, "@") {
			fromAddr = cfg.SMTPFrom
		}
	}

	if err = client.Mail(fromAddr); err != nil {
		return fmt.Errorf("email: mail from: %w", err)
	}
	if err = client.Rcpt(to); err != nil {
		return fmt.Errorf("email: rcpt to: %w", err)
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("email: data: %w", err)
	}
	_, err = w.Write(msg.Bytes())
	if err != nil {
		return fmt.Errorf("email: write: %w", err)
	}
	err = w.Close()
	if err != nil {
		return fmt.Errorf("email: close: %w", err)
	}

	return client.Quit()
}

// sendEmailSMTPWithCidImages sends an email with inline embedded images (CID references).
// Uses multipart/related MIME structure so images display in the email body directly.
func (s *EmailService) sendEmailSMTPWithCidImages(to, subject, bodyPlain, bodyHTML string, images []EmbeddedImage) error {
	cfg := s.cfg
	if !cfg.SMTPEnabled {
		return nil
	}
	pass := cfg.SMTPPass
	if len(pass) != 16 && len(pass) < 20 {
		return fmt.Errorf("email: invalid SMTP password length (%d): use a Gmail App Password (16 characters) or a password with at least 20 characters", len(pass))
	}

	relBoundary := fmt.Sprintf("pronal-related-%d", time.Now().UnixNano())
	altBoundary := fmt.Sprintf("pronal-alt-%d", time.Now().UnixNano())

	var msg bytes.Buffer
	headers := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/related; boundary=\"%s\"; type=\"multipart/alternative\"\r\n\r\n",
		cfg.SMTPFrom, to, subject, relBoundary)
	msg.WriteString(headers)

	// multipart/alternative part (plain + html)
	msg.WriteString(fmt.Sprintf("--%s\r\n", relBoundary))
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n", altBoundary))

	msg.WriteString(fmt.Sprintf("--%s\r\n", altBoundary))
	msg.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n\r\n")
	msg.WriteString(bodyPlain)
	msg.WriteString("\r\n")

	if bodyHTML != "" {
		msg.WriteString(fmt.Sprintf("--%s\r\n", altBoundary))
		msg.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n\r\n")
		msg.WriteString(bodyHTML)
		msg.WriteString("\r\n")
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", altBoundary))

	// Inline image attachments
	for i, img := range images {
		if len(img.Data) == 0 {
			continue
		}
		cid := img.CID
		if cid == "" {
			cid = fmt.Sprintf("img%d", i+1)
		}
		mimeType := img.MimeType
		if mimeType == "" {
			mimeType = "image/jpeg"
		}
		encoded := base64.StdEncoding.EncodeToString(img.Data)
		msg.WriteString(fmt.Sprintf("\r\n--%s\r\n", relBoundary))
		msg.WriteString(fmt.Sprintf("Content-Type: %s\r\n", mimeType))
		msg.WriteString("Content-Transfer-Encoding: base64\r\n")
		msg.WriteString(fmt.Sprintf("Content-ID: <%s>\r\n", cid))
		msg.WriteString(fmt.Sprintf("Content-Disposition: inline\r\n\r\n"))
		// Write base64 in lines of 76 chars
		for i := 0; i < len(encoded); i += 76 {
			end := i + 76
			if end > len(encoded) {
				end = len(encoded)
			}
			msg.WriteString(encoded[i:end])
			msg.WriteString("\r\n")
		}
	}
	msg.WriteString(fmt.Sprintf("\r\n--%s--\r\n", relBoundary))

	// SMTP connection (same as sendEmailSMTP)
	addr := cfg.SMTPHost + ":" + cfg.SMTPPort
	var client *smtp.Client
	var err error
	if cfg.SMTPPort == "465" {
		tlsConfig := &tls.Config{ServerName: cfg.SMTPHost}
		conn, tlsErr := tls.Dial("tcp", addr, tlsConfig)
		if tlsErr != nil {
			return fmt.Errorf("email: tls dial: %w", tlsErr)
		}
		client, err = smtp.NewClient(conn, cfg.SMTPHost)
		if err != nil {
			conn.Close()
			return fmt.Errorf("email: smtp client: %w", err)
		}
	} else {
		client, err = smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("email: smtp dial: %w", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			tlsConfig := &tls.Config{ServerName: cfg.SMTPHost}
			if err = client.StartTLS(tlsConfig); err != nil {
				client.Close()
				return fmt.Errorf("email: starttls: %w", err)
			}
		}
	}
	defer client.Close()
	if cfg.SMTPUser != "" {
		auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("email: auth: %w", err)
		}
	}
	fromAddr := cfg.SMTPUser
	if cfg.SMTPFrom != "" {
		if idx := strings.Index(cfg.SMTPFrom, "<"); idx >= 0 {
			if end := strings.Index(cfg.SMTPFrom, ">"); end > idx {
				fromAddr = cfg.SMTPFrom[idx+1 : end]
			}
		} else if strings.Contains(cfg.SMTPFrom, "@") {
			fromAddr = cfg.SMTPFrom
		}
	}
	if err = client.Mail(fromAddr); err != nil {
		return fmt.Errorf("email: mail from: %w", err)
	}
	if err = client.Rcpt(to); err != nil {
		return fmt.Errorf("email: rcpt to: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("email: data: %w", err)
	}
	_, err = w.Write(msg.Bytes())
	if err != nil {
		return fmt.Errorf("email: write body: %w", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("email: close body: %w", err)
	}
	return client.Quit()
}

// SendPostStatusUpdateEmbedded sends a post status update email with images embedded inline (CID).
// Same as SendPostStatusUpdate but embeds image data as inline attachments instead of hotlinking.
// The imagesWithThumbs HTML should reference images via <img src=\"cid:img1\"> etc.
func (s *EmailService) SendPostStatusUpdateEmbedded(to, listingTitle, listingTitleEn, listingTitleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbs string, embeddedImages []EmbeddedImage) error {
	langs := []string{"al", "en", "it"}
	lastErr := fmt.Errorf("no templates found for any language")

	for _, lang := range langs {
		langTitle := listingTitle
		if lang == "en" && listingTitleEn != "" {
			langTitle = listingTitleEn
		} else if lang == "it" && listingTitleIt != "" {
			langTitle = listingTitleIt
		} else if lang == "al" && listingTitle != "" {
			langTitle = listingTitle
		}
		if langTitle == "" {
			langTitle = listingTitle
		}
		if langTitle == "" {
			langTitle = listingTitleEn
		}
		if langTitle == "" {
			langTitle = "Untitled"
		}

		slug := "post_status_update_" + lang
		if status == "accepted" {
			slug = "post_status_update_with_link_" + lang
		}

		data := map[string]string{
			"ListingTitle":       langTitle,
			"Status":             status,
			"Reason":             reason,
			"ListingURL":         listingURL,
			"AppName":            "PronaAL",
			"AppURL":             s.cfg.AppURL,
			"Year":               fmt.Sprintf("%d", time.Now().Year()),
			"images_status_list": imagesStatusList,
			"images_with_thumbs": imagesWithThumbs,
		}
		if status == "accepted" && listingURL != "" {
			data["listing_url"] = listingURL
		}
		subject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), slug, lang, data)
		if err != nil {
			lastErr = err
			continue
		}
		// Inject images with CID refs into fallback templates (DB templates already have {{images_with_thumbs}})
		if imagesWithThumbs != "" {
			if strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
				bodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
			} else {
				if idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
					bodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
				} else {
					bodyHTML += imagesWithThumbs
				}
			}
		}
		return s.sendEmailSMTPWithCidImages(to, subject, bodyPlain, bodyHTML, embeddedImages)
	}

	// Fallback templates
	fallbacks := map[string]struct {
		subject   string
		bodyPlain string
		bodyHTML  string
	}{
		"en": {
			subject:   "Listing Status Update - PronaAL",
			bodyPlain: fmt.Sprintf("Your listing \"%s\" has been updated.\n\nStatus: %s\n%s\n%s\n\nImages:\n%s\n\n— PronaAL", listingTitle, status, reason, listingURL, imagesStatusList),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Listing Status Update</h2><p>Your listing <strong>%s</strong> has been updated.</p><p>Status: <strong>%s</strong></p><p>%s</p><p><a href='%s'>View Listing</a></p><div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
		},
		"al": {
			subject:   "Përditësim i statusit të pronës - PronaAL",
			bodyPlain: fmt.Sprintf("Prona juaj \"%s\" është përditësuar.\n\nStatusi: %s\n%s\n%s\n\nImages:\n%s\n\n— PronaAL", listingTitle, status, reason, listingURL, imagesStatusList),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Përditësim i statusit të pronës</h2><p>Prona juaj <strong>%s</strong> është përditësuar.</p><p>Statusi: <strong>%s</strong></p><p>%s</p><p><a href='%s'>Shiko Pronen</a></p><div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
		},
		"it": {
			subject:   "Aggiornamento stato annuncio - PronaAL",
			bodyPlain: fmt.Sprintf("Il tuo annuncio \"%s\" è stato aggiornato.\n\nStato: %s\n%s\n%s\n\nImages:\n%s\n\n— PronaAL", listingTitle, status, reason, listingURL, imagesStatusList),
			bodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Aggiornamento stato annuncio</h2><p>Il tuo annuncio <strong>%s</strong> è stato aggiornato.</p><p>Stato: <strong>%s</strong></p><p>%s</p><p><a href='%s'>Visualizza Annuncio</a></p><div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
		},
	}
	for _, lang := range langs {
		fb, ok := fallbacks[lang]
		if !ok {
			continue
		}
		bodyHTML := fb.bodyHTML
		if imagesWithThumbs != "" {
			if strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
				bodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
			} else {
				if idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
					bodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
				} else {
					bodyHTML += imagesWithThumbs
				}
			}
		}
		return s.sendEmailSMTPWithCidImages(to, fb.subject, fb.bodyPlain, bodyHTML, embeddedImages)
	}
	return fmt.Errorf("post status update: %w", lastErr)
}

// compile-time interface check
var _ interface {
	SendEmail(to, subject, bodyPlain, bodyHTML string) error
	SendEmailVerificationOTP(to, otp string) error
	SendEmailVerificationLink(to, token, verifyURL string) error
	SendPostStatusUpdate(to, listingTitle, listingTitleEn, listingTitleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbs, appBaseURL string) error
	SendImageAuditResults(to string, imagesStatus []ImageStatus) error
	SendContactNotification(to, fromName, fromEmail, message, propertyURL, listingTitle, listingDesc, listingImage string, listingID int) error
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
