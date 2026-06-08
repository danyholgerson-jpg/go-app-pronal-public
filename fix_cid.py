"""Add CID image embedding support to email.go and ai_handler.go"""
import sys, os

# --- Step 1: Fix email.go ---
with open('/home/dany/pronal-go/internal/services/email.go', 'r') as f:
    email_content = f.read()

# Add EmbeddedImage struct after the ImageStatus struct
old_struct = '// EmailService handles all email sending operations.'
new_struct = '''// EmbeddedImage holds data for an image embedded inline in an email via CID.
type EmbeddedImage struct {
\tCID      string // content-id (e.g. "img1")
\tMimeType string // e.g. "image/jpeg"
\tFilename string // e.g. "image1.jpg"
\tData     []byte // raw file data
}

// EmailService handles all email sending operations.'''

email_content = email_content.replace(old_struct, new_struct, 1)

# Add sendEmailSMTPWithCidImages function after sendContactEmailSMTP
old_end_func = '''\treturn client.Quit()
}

// compile-time interface check'''

new_func = '''\treturn client.Quit()
}

// sendEmailSMTPWithCidImages sends an email with inline embedded images (CID references).
// Uses multipart/related MIME structure so images display in the email body directly.
func (s *EmailService) sendEmailSMTPWithCidImages(to, subject, bodyPlain, bodyHTML string, images []EmbeddedImage) error {
\tcfg := s.cfg
\tif !cfg.SMTPEnabled {
\t\treturn nil
\t}
\tpass := cfg.SMTPPass
\tif len(pass) != 16 && len(pass) < 20 {
\t\treturn fmt.Errorf("email: invalid SMTP password length (%d): use a Gmail App Password (16 characters) or a password with at least 20 characters", len(pass))
\t}

\trelBoundary := fmt.Sprintf("pronal-related-%d", time.Now().UnixNano())
\taltBoundary := fmt.Sprintf("pronal-alt-%d", time.Now().UnixNano())

\tvar msg bytes.Buffer
\t// Outer multipart/related header
\theaders := fmt.Sprintf("From: %s\\r\\nTo: %s\\r\\nSubject: %s\\r\\nMIME-Version: 1.0\\r\\nContent-Type: multipart/related; boundary=\\"%s\\"; type=\\"multipart/alternative\\"\\r\\n\\r\\n",
\t\tcfg.SMTPFrom, to, subject, relBoundary)
\tmsg.WriteString(headers)

\t// multipart/alternative part (plain + html)
\tmsg.WriteString(fmt.Sprintf("--%s\\r\\n", relBoundary))
\tmsg.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\\"%s\\"\\r\\n\\r\\n", altBoundary))

\tmsg.WriteString(fmt.Sprintf("--%s\\r\\n", altBoundary))
\tmsg.WriteString("Content-Type: text/plain; charset=\\"UTF-8\\"\\r\\n\\r\\n")
\tmsg.WriteString(bodyPlain)
\tmsg.WriteString("\\r\\n")

\tif bodyHTML != "" {
\t\tmsg.WriteString(fmt.Sprintf("--%s\\r\\n", altBoundary))
\t\tmsg.WriteString("Content-Type: text/html; charset=\\"UTF-8\\"\\r\\n\\r\\n")
\t\tmsg.WriteString(bodyHTML)
\t\tmsg.WriteString("\\r\\n")
\t}
\tmsg.WriteString(fmt.Sprintf("--%s--\\r\\n", altBoundary))

\t// Inline image attachments
\tfor _, img := range images {
\t\tif len(img.Data) == 0 {
\t\t\tcontinue
\t\t}
\t\tencoded := base64.StdEncoding.EncodeToString(img.Data)
\t\tmsg.WriteString(fmt.Sprintf("\\r\\n--%s\\r\\n", relBoundary))
\t\tmsg.WriteString(fmt.Sprintf("Content-Type: %s; name=\\"%s\\"\\r\\n", img.MimeType, img.Filename))
\t\tmsg.WriteString("Content-Transfer-Encoding: base64\\r\\n")
\t\tmsg.WriteString(fmt.Sprintf("Content-ID: <%s>\\r\\n", img.CID))
\t\tmsg.WriteString(fmt.Sprintf("Content-Disposition: inline; filename=\\"%s\\"\\r\\n\\r\\n", img.Filename))
\t\t// Write base64 in lines of 76 chars
\t\tfor i := 0; i < len(encoded); i += 76 {
\t\t\tend := i + 76
\t\t\tif end > len(encoded) {
\t\t\t\tend = len(encoded)
\t\t\t}
\t\t\tmsg.WriteString(encoded[i:end])
\t\t\tmsg.WriteString("\\r\\n")
\t\t}
\t}
\tmsg.WriteString(fmt.Sprintf("\\r\\n--%s--\\r\\n", relBoundary))

\t// SMTP connection (same as sendEmailSMTP)
\taddr := cfg.SMTPHost + ":" + cfg.SMTPPort
\tvar client *smtp.Client
\tvar err error
\tif cfg.SMTPPort == "465" {
\t\ttlsConfig := &tls.Config{ServerName: cfg.SMTPHost}
\t\tconn, tlsErr := tls.Dial("tcp", addr, tlsConfig)
\t\tif tlsErr != nil {
\t\t\treturn fmt.Errorf("email: tls dial: %w", tlsErr)
\t\t}
\t\tclient, err = smtp.NewClient(conn, cfg.SMTPHost)
\t\tif err != nil {
\t\t\tconn.Close()
\t\t\treturn fmt.Errorf("email: new client: %w", err)
\t\t}
\t} else {
\t\tclient, err = smtp.Dial(addr)
\t\tif err != nil {
\t\t\treturn fmt.Errorf("email: dial: %w", err)
\t\t}
\t\ttlsConfig := &tls.Config{ServerName: cfg.SMTPHost}
\t\tif err = client.StartTLS(tlsConfig); err != nil {
\t\t\tclient.Close()
\t\t\treturn fmt.Errorf("email: starttls: %w", err)
\t\t}
\t}
\tdefer client.Close()
\tif cfg.SMTPUser != "" {
\t\tauth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
\t\tif err = client.Auth(auth); err != nil {
\t\t\treturn fmt.Errorf("email: auth: %w", err)
\t\t}
\t}
\tfromAddr := cfg.SMTPUser
\tif cfg.SMTPFrom != "" {
\t\tif idx := strings.Index(cfg.SMTPFrom, "<"); idx >= 0 {
\t\t\tif end := strings.Index(cfg.SMTPFrom, ">"); end > idx {
\t\t\t\tfromAddr = cfg.SMTPFrom[idx+1 : end]
\t\t\t}
\t\t} else if strings.Contains(cfg.SMTPFrom, "@") {
\t\t\tfromAddr = cfg.SMTPFrom
\t\t}
\t}
\tif err = client.Mail(fromAddr); err != nil {
\t\treturn fmt.Errorf("email: mail from: %w", err)
\t}
\tif err = client.Rcpt(to); err != nil {
\t\treturn fmt.Errorf("email: rcpt to: %w", err)
\t}
\tw, err := client.Data()
\tif err != nil {
\t\treturn fmt.Errorf("email: data: %w", err)
\t}
\tif _, err = w.Write(msg.Bytes()); err != nil {
\t\treturn fmt.Errorf("email: write body: %w", err)
\t}
\tif err = w.Close(); err != nil {
\t\treturn fmt.Errorf("email: close body: %w", err)
\t}
\treturn client.Quit()
}

// SendPostStatusUpdateEmbedded sends a post status update email with images embedded inline (CID).
// Takes the same params as SendPostStatusUpdate plus a list of EmbeddedImage for inline display.
func (s *EmailService) SendPostStatusUpdateEmbedded(to, listingTitle, listingTitleEn, listingTitleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbs string, appBaseURL string, embeddedImages []EmbeddedImage) error {
\tlangs := []string{"al", "en", "it"}
\tlastErr := fmt.Errorf("no templates found for any language")

\tfor _, lang := range langs {
\t\tlangTitle := listingTitle
\t\tif lang == "en" && listingTitleEn != "" {
\t\t\tlangTitle = listingTitleEn
\t\t} else if lang == "it" && listingTitleIt != "" {
\t\t\tlangTitle = listingTitleIt
\t\t} else if lang == "al" && listingTitle != "" {
\t\t\tlangTitle = listingTitle
\t\t}
\t\tif langTitle == "" {
\t\t\tlangTitle = listingTitle
\t\t}
\t\tif langTitle == "" {
\t\t\tlangTitle = listingTitleEn
\t\t}
\t\tif langTitle == "" {
\t\t\tlangTitle = "Untitled"
\t\t}

\t\tslug := "post_status_update_" + lang
\t\tif status == "accepted" {
\t\t\tslug = "post_status_update_with_link_" + lang
\t\t}

\t\tbaseURL := s.cfg.AppURL
\t\tif appBaseURL != "" {
\t\t\tbaseURL = appBaseURL
\t\t}
\t\tdata := map[string]string{
\t\t\t"ListingTitle":       langTitle,
\t\t\t"Status":             status,
\t\t\t"Reason":             reason,
\t\t\t"ListingURL":         listingURL,
\t\t\t"AppName":            "PronaAL",
\t\t\t"AppURL":             baseURL,
\t\t\t"Year":               fmt.Sprintf("%d", time.Now().Year()),
\t\t\t"images_status_list": imagesStatusList,
\t\t\t"images_with_thumbs": imagesWithThumbs,
\t\t}
\t\tif status == "accepted" && listingURL != "" {
\t\t\tdata["listing_url"] = listingURL
\t\t}
\t\tsubject, bodyPlain, bodyHTML, err := s.loadTemplate(context.Background(), slug, lang, data)
\t\tif err != nil {
\t\t\tlastErr = err
\t\t\tcontinue
\t\t}
\t\t// Inject images with CID refs
\t\tif imagesWithThumbs != "" {
\t\t\tif strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
\t\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
\t\t\t} else {
\t\t\t\tif idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
\t\t\t\t\tbodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
\t\t\t\t} else {
\t\t\t\t\tbodyHTML += imagesWithThumbs
\t\t\t\t}
\t\t\t}
\t\t}
\t\treturn s.sendEmailSMTPWithCidImages(to, subject, bodyPlain, bodyHTML, embeddedImages)
\t}

\t// Fallback templates (same as SendPostStatusUpdate)
\tfallbacks := map[string]struct {
\t\tsubject   string
\t\tbodyPlain string
\t\tbodyHTML  string
\t}{
\t\t"en": {
\t\t\tsubject:   "Listing Status Update - PronaAL",
\t\t\tbodyPlain: fmt.Sprintf("Your listing \\"%s\\" has been updated.\\n\\nStatus: %s\\n%s\\n%s\\n\\nImages:\\n%s\\n\\n\\u2014 PronaAL", listingTitle, status, reason, listingURL, imagesStatusList),
\t\t\tbodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Listing Status Update</h2><p>Your listing <strong>%s</strong> has been updated.</p><p>Status: <strong>%s</strong></p><p>%s</p><p><a href='%s'>View Listing</a></p><div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
\t\t},
\t\t"al": {
\t\t\tsubject:   "P\\u00ebrdit\\u00ebsim i statusit t\\u00eb pron\\u00ebs - PronaAL",
\t\t\tbodyPlain: fmt.Sprintf("Prona juaj \\"%s\\" \\u00ebsht\\u00eb p\\u00ebrdit\\u00ebsuar.\\n\\nStatusi: %s\\n%s\\n%s\\n\\nImages:\\n%s\\n\\n\\u2014 PronaAL", listingTitle, status, reason, listingURL, imagesStatusList),
\t\t\tbodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>P\\u00ebrdit\\u00ebsim i statusit t\\u00eb pron\\u00ebs</h2><p>Prona juaj <strong>%s</strong> \\u00ebsht\\u00eb p\\u00ebrdit\\u00ebsuar.</p><p>Statusi: <strong>%s</strong></p><p>%s</p><p><a href='%s'>Shiko Pronen</a></p><div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
\t\t},
\t\t"it": {
\t\t\tsubject:   "Aggiornamento stato annuncio - PronaAL",
\t\t\tbodyPlain: fmt.Sprintf("Il tuo annuncio \\"%s\\" \\u00e8 stato aggiornato.\\n\\nStato: %s\\n%s\\n%s\\n\\nImages:\\n%s\\n\\n\\u2014 PronaAL", listingTitle, status, reason, listingURL, imagesStatusList),
\t\t\tbodyHTML:  fmt.Sprintf("<div style='font-family:sans-serif;max-width:480px;margin:0 auto;padding:24px;'><h2>Aggiornamento stato annuncio</h2><p>Il tuo annuncio <strong>%s</strong> \\u00e8 stato aggiornato.</p><p>Stato: <strong>%s</strong></p><p>%s</p><p><a href='%s'>Visualizza Annuncio</a></p><div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr><p style='color:#999;font-size:12px;'>PronaAL</p></div>", listingTitle, status, reason, listingURL),
\t\t},
\t}
\tfor _, lang := range langs {
\t\tfb, ok := fallbacks[lang]
\t\tif !ok {
\t\t\tcontinue
\t\t}
\t\tbodyHTML := fb.bodyHTML
\t\tif imagesWithThumbs != "" {
\t\t\tif strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
\t\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
\t\t\t} else {
\t\t\t\tif idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
\t\t\t\t\tbodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
\t\t\t\t} else {
\t\t\t\t\tbodyHTML += imagesWithThumbs
\t\t\t\t}
\t\t\t}
\t\t}
\t\treturn s.sendEmailSMTPWithCidImages(to, fb.subject, fb.bodyPlain, bodyHTML, embeddedImages)
\t}
\treturn fmt.Errorf("post status update: %w", lastErr)
}

// compile-time interface check'''

email_content = email_content.replace(old_end_func, new_func, 1)

with open('/home/dany/pronal-go/internal/services/email.go', 'w') as f:
    f.write(email_content)
print("email.go updated")
