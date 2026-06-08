"""Add legacy image fallback to auditImagesForListing in ai_handler.go"""
import sys

with open(sys.argv[1], 'r') as f:
    content = f.read()

# Find and replace the empty media_manager check block
old = '\tif len(mediaRows) == 0 {\n\t\tdb.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)\n\t\treturn true\n\t}'

new = '''\tif len(mediaRows) == 0 {
\t\t// No records in media_manager — check legacy listings.image / listings.images columns
\t\tvar dbImage, dbImages string
\t\timgErr := db.QueryRowContext(ctx,
\t\t\t`SELECT COALESCE(image, ''), COALESCE(images, '') FROM listings WHERE id = $1`, listingID,
\t\t).Scan(&dbImage, &dbImages)
\t\tif imgErr != nil || (dbImage == "" && dbImages == "") {
\t\t\tdb.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
\t\t\treturn true
\t\t}
\t\tvar imgFiles []string
\t\tif dbImage != "" {
\t\t\timgFiles = append(imgFiles, dbImage)
\t\t}
\t\tif dbImages != "" {
\t\t\tvar parsed []string
\t\t\tif jsonErr := json.Unmarshal([]byte(dbImages), &parsed); jsonErr == nil {
\t\t\t\tfor _, f := range parsed {
\t\t\t\t\tf = strings.TrimSpace(f)
\t\t\t\t\tif f != "" {
\t\t\t\t\t\timgFiles = append(imgFiles, f)
\t\t\t\t\t}
\t\t\t\t}
\t\t\t}
\t\t}
\t\tif len(imgFiles) == 0 {
\t\t\tdb.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
\t\t\treturn true
\t\t}
\t\t// Insert into media_manager so they get audited
\t\tfor _, f := range imgFiles {
\t\t\tmediaURL := "media/img/original_img/" + f
\t\t\tdb.ExecContext(ctx,
\t\t\t\t`INSERT INTO media_manager (media_url, listing_id, user_id, avatar, to_audit, audit_status)
\t\t\t\t VALUES ($1, $2, 0, false, true, NULL)`,
\t\t\t\tmediaURL, listingID,
\t\t\t)
\t\t}
\t\t// Re-query media_manager for the newly inserted records
\t\trows.Close()
\t\trows, err = db.QueryContext(ctx,
\t\t\t`SELECT id, media_url FROM media_manager
\t\t\t WHERE listing_id = $1 AND audit_status IS NULL AND to_audit = true AND avatar = false
\t\t\t AND (status IS NULL OR status != 'to_be_deleted')
\t\t\t ORDER BY id`, listingID)
\t\tif err != nil {
\t\t\tslog.Error("audit images: re-query error", "error", err)
\t\t\treturn false
\t\t}
\t\tmediaRows = nil
\t\tfor rows.Next() {
\t\t\tvar mr mediaRow
\t\t\tif err := rows.Scan(&mr.ID, &mr.MediaURL); err != nil {
\t\t\t\tslog.Error("audit images: re-scan error", "error", err)
\t\t\t\tcontinue
\t\t\t}
\t\t\tmediaRows = append(mediaRows, mr)
\t\t}
\t\tif len(mediaRows) == 0 {
\t\t\tdb.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
\t\t\treturn true
\t\t}
\t}'''

if old in content:
    content = content.replace(old, new, 1)
    print("OK - added legacy fallback to auditImagesForListing")
else:
    print("FAIL - pattern not found")
    # Show what's at that position
    idx = content.find('len(mediaRows) == 0')
    if idx >= 0:
        print(f"Found at position {idx}")
        print(repr(content[idx:idx+100]))

with open(sys.argv[1], 'w') as f:
    f.write(content)
print("Done")
