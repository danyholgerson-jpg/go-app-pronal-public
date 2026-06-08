"""Add sendPostStatusUpdateEmail to ai_handler.go and call it from AskReview"""
import sys

with open(sys.argv[1], 'r') as f:
    content = f.read()

# 1. Add call after allImagesPassed=true success (before JSON response)
old1 = """\t\t\t}
\t\t\tjson.NewEncoder(w).Encode(map[string]string{
\t\t\t\t"status":     "success",
\t\t\t\t"message":    "Postimi u rishikua dhe u aktivua.",
\t\t\t\t"new_status": "active",
\t\t\t})
\t\t} else {"""
new1 = """\t\t\t}
\t\t\th.sendPostStatusUpdateEmail(db, id, "active", "")
\t\t\tjson.NewEncoder(w).Encode(map[string]string{
\t\t\t\t"status":     "success",
\t\t\t\t"message":    "Postimi u rishikua dhe u aktivua.",
\t\t\t\t"new_status": "active",
\t\t\t})
\t\t} else {"""

if old1 in content:
    content = content.replace(old1, new1, 1)
    print("1. Added sendPostStatusUpdateEmail call in allPassed branch")
else:
    print("ERROR: Could not find pattern 1!")
    # Debug - find similar content
    idx = content.find('json.NewEncoder(w).Encode(map[string]string{')
    if idx >= 0:
        print(f"  Found at position {idx}")
        print(f"  Context: {repr(content[idx-50:idx+200])}")

# 2. Add call after image audit failed (before JSON response)
old2 = """\t\t\t\treturn
\t\t\t}

\t\t\tjson.NewEncoder(w).Encode(map[string]string{
\t\t\t\t"status":     "success",
\t\t\t\t"message":    "Postimi u aktivua. Disa imazhe u refuzuan",
\t\t\t\t"new_status": "active",
\t\t\t})"""
new2 = """\t\t\t\treturn
\t\t\t}
\t\t\th.sendPostStatusUpdateEmail(db, id, "active", "")

\t\t\tjson.NewEncoder(w).Encode(map[string]string{
\t\t\t\t"status":     "success",
\t\t\t\t"message":    "Postimi u aktivua. Disa imazhe u refuzuan",
\t\t\t\t"new_status": "active",
\t\t\t})"""

if old2 in content:
    content = content.replace(old2, new2, 1)
    print("2. Added sendPostStatusUpdateEmail call in failed branch")
else:
    print("ERROR: Could not find pattern 2!")

# 3. Add the sendPostStatusUpdateEmail function before kimiVisionResult
old3 = """}

// kimiVisionResult holds the parsed Kimi moderation response."""
new3 = """}

// sendPostStatusUpdateEmail sends a post status update email to the listing owner.
// Mirrors PHP send_post_status_update_email() logic exactly.
// Called after Kimi has completed the audit, so media_manager has audit results.
func (h *AIHandler) sendPostStatusUpdateEmail(db *sql.DB, listingID int, status, reason string) {
\tif h.EmailService == nil {
\t\treturn
\t}
\tvar email, title, titleEn, titleIt string
\terr := db.QueryRowContext(context.Background(),
\t\t`SELECT u.email, COALESCE(l.title, ''), COALESCE(l.title_english, ''), COALESCE(l.title_italian, '') FROM listings l
\t\t JOIN users u ON u.id = l.responsable_id
\t\t WHERE l.id = $1`, listingID,
\t).Scan(&email, &title, &titleEn, &titleIt)
\tif err != nil {
\t\tslog.Info("ai: sendPostStatusUpdateEmail: query error", "listing_id", listingID, "error", err)
\t\treturn
\t}

\t// Query media_manager for audit results (mirrors PHP)
\tmediaRows, err := db.QueryContext(context.Background(),
\t\t`SELECT media_url, COALESCE(audit_status, 'not_audited'), COALESCE(reason_failed, '') FROM media_manager
\t\t WHERE listing_id = $1 AND avatar = false AND (status IS NULL OR status != 'to_be_deleted')
\t\t ORDER BY id`, listingID)

\tvar imagesStatusList, imagesWithThumbsHtml string
\t// Use AppURL as base for image URLs
\temailBaseURL := ""
\tif h.Config != nil {
\t\temailBaseURL = strings.TrimRight(h.Config.AppURL, "/")
\t}

\tif err == nil {
\t\tdefer mediaRows.Close()
\t\tvar lines []string
\t\tvar thumbBlocks []string
\t\tn := 0
\t\tfor mediaRows.Next() {
\t\t\tvar mediaURL, auditStatus, reasonFailed string
\t\t\tif scanErr := mediaRows.Scan(&mediaURL, &auditStatus, &reasonFailed); scanErr != nil {
\t\t\t\tcontinue
\t\t\t}
\t\t\tn++
\t\t\t// Build images_status_list line (matches PHP)
\t\t\tline := fmt.Sprintf("Image %d: %s", n, auditStatus)
\t\t\tif auditStatus != "pass" && reasonFailed != "" {
\t\t\t\tline += " \\u2013 " + reasonFailed
\t\t\t}
\t\t\tlines = append(lines, line)

\t\t\t// Build images_with_thumbs HTML block (matches PHP)
\t\t\tthumbPath := ""
\t\t\tif mediaURL != "" {
\t\t\t\tthumbPath = strings.Replace(mediaURL, "media/img/original_img/", "media/img/thumb/", 1)
\t\t\t}
\t\t\tthumbURL := ""
\t\t\tif thumbPath != "" && emailBaseURL != "" {
\t\t\t\tthumbURL = emailBaseURL + "/" + thumbPath
\t\t\t}
\t\t\tstatusLabel := fmt.Sprintf("Image %d: %s", n, auditStatus)
\t\t\tif auditStatus != "pass" && reasonFailed != "" {
\t\t\t\tstatusLabel += " \\u2013 " + htmlEscape(reasonFailed)
\t\t\t}
\t\t\tthumbBlock := `<div style="display:inline-block;margin:6px;vertical-align:top;text-align:center">`
\t\t\tif thumbURL != "" {
\t\t\t\tthumbBlock += fmt.Sprintf(`<img src="%s" width="80" height="80" style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" alt="Image %d" />`, htmlEscape(thumbURL), n)
\t\t\t}
\t\t\tthumbBlock += fmt.Sprintf(`<span style="font-size:12px;color:#374151;display:block;margin-top:4px;max-width:100px;word-wrap:break-word">%s</span></div>`, statusLabel)
\t\t\tthumbBlocks = append(thumbBlocks, thumbBlock)
\t\t}
\t\tif len(lines) > 0 {
\t\t\timagesStatusList = strings.Join(lines, "\\n")
\t\t} else {
\t\t\timagesStatusList = "No images."
\t\t}
\t\tif len(thumbBlocks) > 0 {
\t\t\timagesWithThumbsHtml = strings.Join(thumbBlocks, "\\n")
\t\t} else {
\t\t\timagesWithThumbsHtml = "No images."
\t\t}
\t}

\tlistingURL := ""
\tif h.Config != nil {
\t\tlistingURL = h.Config.AppURL + "/property/" + fmt.Sprintf("%d", listingID)
\t}
\tslog.Info("ai: sendPostStatusUpdateEmail: sending", "listing_id", listingID, "to", email, "status", status)
\tif sendErr := h.EmailService.SendPostStatusUpdate(email, title, titleEn, titleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbsHtml, emailBaseURL); sendErr != nil {
\t\tslog.Info("ai: sendPostStatusUpdateEmail: send error", "listing_id", listingID, "error", sendErr)
\t}
}

// kimiVisionResult holds the parsed Kimi moderation response."""

if old3 in content:
    content = content.replace(old3, new3, 1)
    print("3. Added sendPostStatusUpdateEmail function")
else:
    print("ERROR: Could not find pattern 3!")
    idx = content.find('kimiVisionResult')
    if idx >= 0:
        print(f"  Found kimiVisionResult at position {idx}")
        print(f"  Context around it: {repr(content[idx-50:idx+50])}")

with open(sys.argv[1], 'w') as f:
    f.write(content)

print("Done")
