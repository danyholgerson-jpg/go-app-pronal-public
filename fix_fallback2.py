"""Add legacy image fallback to sendPostStatusUpdateEmail"""
import sys

with open(sys.argv[1], 'r') as f:
    content = f.read()

# Add fallback after the if err == nil block closes
old = '\t}\n\n\tlistingURL := h.AppURL + "/property/" + fmt.Sprintf("%d", listingID)\n\tslog.Info("ai: sendPostStatusUpdateEmail: sending"'

new = '''\t}

\t// Fallback: if media_manager had no records, check legacy listings.image / listings.images columns
\tif imagesWithThumbsHtml == "No images." {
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
\t\t\tvar lines []string
\t\t\tvar thumbBlocks []string
\t\t\tfor n, f := range imgFiles {
\t\t\t\tidx := n + 1
\t\t\t\tline := fmt.Sprintf("Image %d: not_audited", idx)
\t\t\t\tlines = append(lines, line)
\t\t\t\tthumbURL := ""
\t\t\t\tif f != "" && emailBaseURL != "" {
\t\t\t\t\tthumbURL = emailBaseURL + "/media/img/thumb/" + f
\t\t\t\t}
\t\t\t\tstatusLabel := fmt.Sprintf("Image %d: not_audited", idx)
\t\t\t\tthumbBlock := `<div style="display:inline-block;margin:6px;vertical-align:top;text-align:center">`
\t\t\t\tif thumbURL != "" {
\t\t\t\t\tthumbBlock += fmt.Sprintf(`<img src="%s" width="80" height="80" style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" alt="Image %d" />`, htmlEscape(thumbURL), idx)
\t\t\t\t}
\t\t\t\tthumbBlock += fmt.Sprintf(`<span style="font-size:12px;color:#374151;display:block;margin-top:4px;max-width:100px;word-wrap:break-word">%s</span></div>`, statusLabel)
\t\t\t\tthumbBlocks = append(thumbBlocks, thumbBlock)
\t\t\t}
\t\t\tif len(lines) > 0 {
\t\t\t\timagesStatusList = strings.Join(lines, "\\n")
\t\t\t\timagesWithThumbsHtml = strings.Join(thumbBlocks, "\\n")
\t\t\t}
\t\t}
\t}

\tlistingURL := h.AppURL + "/property/" + fmt.Sprintf("%d", listingID)
\tslog.Info("ai: sendPostStatusUpdateEmail: sending"'''

if old in content:
    content = content.replace(old, new, 1)
    print("OK - added legacy fallback to sendPostStatusUpdateEmail")
else:
    print("FAIL - pattern not found")
    idx = content.find('listingURL := h.AppURL')
    if idx >= 0:
        print(f"Found at position {idx}")
        print(repr(content[idx-30:idx+80]))

with open(sys.argv[1], 'w') as f:
    f.write(content)
print("Done")
