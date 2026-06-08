"""Rewrite sendPostStatusUpdateEmail in ai_handler.go to use CID-embedded images"""
import sys

with open(sys.argv[1], 'r') as f:
    content = f.read()

# Find the function start
old_func_start = '// sendPostStatusUpdateEmail sends a post status update email to the listing owner.\n// Mirrors PHP send_post_status_update_email() logic exactly.\n// Called after Kimi has completed the audit, so media_manager has audit results.\nfunc (h *AIHandler) sendPostStatusUpdateEmail(db *sql.DB, listingID int, status, reason string) {'

# Find the function end (where htmlEscape starts)
old_func_end = '\nfunc htmlEscape(s string) string {'

new_func = '''
// sendPostStatusUpdateEmail sends a post status update email to the listing owner.
// Reads thumb images from disk and embeds them inline (CID) in the email.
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

\t// Query media_manager for audit results
\tmediaRows, err := db.QueryContext(context.Background(),
\t\t`SELECT media_url, COALESCE(audit_status, 'not_audited'), COALESCE(reason_failed, '') FROM media_manager
\t\t WHERE listing_id = $1 AND avatar = false AND (status IS NULL OR status != 'to_be_deleted')
\t\t ORDER BY id`, listingID)

\tvar imagesStatusList, imagesWithThumbsHtml string
\tvar embeddedImages []services.EmbeddedImage
\tbasePath := h.ImagesBasePath
\tif basePath == "" {
\t\tbasePath = "/var/www/html/pronal"
\t}

\t// Helper: read a thumb file and build CID components
\tbuildFromMedia := func(mediaURL, auditStatus, reasonFailed string, idx int) {
\t\tline := fmt.Sprintf("Image %d: %s", idx, auditStatus)
\t\tif auditStatus != "pass" && reasonFailed != "" {
\t\t\tline += " \\u2013 " + reasonFailed
\t\t}
\t\timagesStatusList += line + "\\n"

\t\tthumbPath := ""
\t\tif mediaURL != "" {
\t\t\tthumbPath = strings.Replace(mediaURL, "media/img/original_img/", "media/img/thumb/", 1)
\t\t}
\t\tfilePath := ""
\t\tif thumbPath != "" {
\t\t\tfilePath = filepath.Join(basePath, thumbPath)
\t\t}
\t\tcid := fmt.Sprintf("img%d", idx)
\t\timgTag := ""
\t\tif filePath != "" {
\t\t\tdata, readErr := os.ReadFile(filePath)
\t\t\tif readErr == nil {
\t\t\t\text := strings.ToLower(filepath.Ext(filePath))
\t\t\t\tmimeType := "image/jpeg"
\t\t\t\tif ext == ".png" {
\t\t\t\t\tmimeType = "image/png"
\t\t\t\t} else if ext == ".gif" {
\t\t\t\t\tmimeType = "image/gif"
\t\t\t\t}
\t\t\t\tembeddedImages = append(embeddedImages, services.EmbeddedImage{
\t\t\t\t\tCID:      cid,
\t\t\t\t\tMimeType: mimeType,
\t\t\t\t\tFilename: filepath.Base(filePath),
\t\t\t\t\tData:     data,
\t\t\t\t})
\t\t\t\timgTag = fmt.Sprintf(`<img src="cid:%s" width="80" height="80" style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" alt="Image %d" />`, cid, idx)
\t\t\t}
\t\t}
\t\tstatusLabel := fmt.Sprintf("Image %d: %s", idx, auditStatus)
\t\tif auditStatus != "pass" && reasonFailed != "" {
\t\t\tstatusLabel += " \\u2013 " + htmlEscape(reasonFailed)
\t\t}
\t\tblock := `<div style="display:inline-block;margin:6px;vertical-align:top;text-align:center">`
\t\tif imgTag != "" {
\t\t\tblock += imgTag
\t\t}
\t\tblock += fmt.Sprintf(`<span style="font-size:12px;color:#374151;display:block;margin-top:4px;max-width:100px;word-wrap:break-word">%s</span></div>`, statusLabel)
\t\timagesWithThumbsHtml += block
\t}

\tif err == nil {
\t\tdefer mediaRows.Close()
\t\tn := 0
\t\tfor mediaRows.Next() {
\t\t\tvar mediaURL, auditStatus, reasonFailed string
\t\t\tif scanErr := mediaRows.Scan(&mediaURL, &auditStatus, &reasonFailed); scanErr != nil {
\t\t\t\tcontinue
\t\t\t}
\t\t\tn++
\t\t\tbuildFromMedia(mediaURL, auditStatus, reasonFailed, n)
\t\t}
\t}

\t// Fallback: check legacy columns if media_manager had no results
\tif imagesStatusList == "" {
\t\tvar dbImage, dbImages string
\t\terr := db.QueryRowContext(context.Background(),
\t\t\t`SELECT COALESCE(image, ''), COALESCE(images, '') FROM listings WHERE id = $1`, listingID,
\t\t).Scan(&dbImage, &dbImages)
\t\tif err == nil && (dbImage != "" || dbImages != "") {
\t\t\tvar imgFiles []string
\t\t\tif dbImage != "" {
\t\t\t\timgFiles = append(imgFiles, dbImage)
\t\t\t}
\t\t\tif dbImages != "" {
\t\t\t\tvar parsed []string
\t\t\t\tif jsonErr := json.Unmarshal([]byte(dbImages), &parsed); jsonErr == nil {
\t\t\t\t\tfor _, f := range parsed {
\t\t\t\t\t\tf = strings.TrimSpace(f)
\t\t\t\t\t\tif f != "" {
\t\t\t\t\t\t\timgFiles = append(imgFiles, f)
\t\t\t\t\t\t}
\t\t\t\t\t}
\t\t\t\t}
\t\t\t}
\t\t\tfor i, f := range imgFiles {
\t\t\t\tidx := i + 1
\t\t\t\tfilePath := filepath.Join(basePath, "media/img/thumb/", f)
\t\t\t\tline := fmt.Sprintf("Image %d: not_audited", idx)
\t\t\t\timagesStatusList += line + "\\n"
\t\t\t\tcid := fmt.Sprintf("img%d", idx)
\t\t\t\timgTag := ""
\t\t\t\tdata, readErr := os.ReadFile(filePath)
\t\t\t\tif readErr == nil {
\t\t\t\t\text := strings.ToLower(filepath.Ext(filePath))
\t\t\t\t\tmimeType := "image/jpeg"
\t\t\t\t\tif ext == ".png" {
\t\t\t\t\t\tmimeType = "image/png"
\t\t\t\t\t} else if ext == ".gif" {
\t\t\t\t\t\tmimeType = "image/gif"
\t\t\t\t\t}
\t\t\t\t\tembeddedImages = append(embeddedImages, services.EmbeddedImage{
\t\t\t\t\t\tCID:      cid,
\t\t\t\t\t\tMimeType: mimeType,
\t\t\t\t\t\tFilename: filepath.Base(filePath),
\t\t\t\t\t\tData:     data,
\t\t\t\t\t})
\t\t\t\t\timgTag = fmt.Sprintf(`<img src="cid:%s" width="80" height="80" style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" alt="Image %d" />`, cid, idx)
\t\t\t\t}
\t\t\t\tstatusLabel := fmt.Sprintf("Image %d: not_audited", idx)
\t\t\t\tblock := `<div style="display:inline-block;margin:6px;vertical-align:top;text-align:center">`
\t\t\t\tif imgTag != "" {
\t\t\t\t\tblock += imgTag
\t\t\t\t}
\t\t\t\tblock += fmt.Sprintf(`<span style="font-size:12px;color:#374151;display:block;margin-top:4px;max-width:100px;word-wrap:break-word">%s</span></div>`, statusLabel)
\t\t\t\timagesWithThumbsHtml += block
\t\t\t}
\t\t}
\t}
\tif imagesStatusList == "" {
\t\timagesStatusList = "No images."
\t}
\tif imagesWithThumbsHtml == "" {
\t\timagesWithThumbsHtml = "No images."
\t}

\tlistingURL := h.AppURL + "/property/" + fmt.Sprintf("%d", listingID)
\tslog.Info("ai: sendPostStatusUpdateEmail: sending", "listing_id", listingID, "to", email, "status", status, "images", len(embeddedImages))
\tif sendErr := h.EmailService.SendPostStatusUpdateEmbedded(email, title, titleEn, titleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbsHtml, h.AppURL, embeddedImages); sendErr != nil {
\t\tslog.Info("ai: sendPostStatusUpdateEmail: send error", "listing_id", listingID, "error", sendErr)
\t}
}

func htmlEscape(s string) string {'''

# Find the old function (from the start to just before htmlEscape)
start_idx = content.find(old_func_start)
if start_idx < 0:
    print("ERROR: function start not found")
    sys.exit(1)

end_idx = content.find(old_func_end)
if end_idx < 0:
    print("ERROR: function end not found")
    sys.exit(1)

new_content = content[:start_idx] + new_func + content[end_idx + len(old_func_end):]

with open(sys.argv[1], 'w') as f:
    f.write(new_content)

print("ai_handler.go rewritten with CID image embedding")
