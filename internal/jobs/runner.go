package jobs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
	"github.com/danyholgerson-jpg/pronal-go/internal/worker"
)

// Runner encapsulates all cron job dependencies.
type Runner struct {
	DB              *sql.DB
	Cfg             *config.Config
	DeepSeek        *services.DeepSeekService
	EmailService    *services.EmailService
	CreditService   *services.CreditService
	KimiAPIKey      string
	KimiVisionModel string
	PropertiesDir   string
	StaticDir       string
	ThumbsDir       string
	OriginalsDir    string
	MediaDir        string
	Queue           *worker.Queue // async job queue (nil = synchronous fallback)
}

// NewRunner creates a new job Runner.
func NewRunner(db *sql.DB, cfg *config.Config, deepSeek *services.DeepSeekService, emailSvc *services.EmailService, creditSvc *services.CreditService, kimiAPIKey, kimiVisionModel string) *Runner {
	return &Runner{
		DB:              db,
		Cfg:             cfg,
		DeepSeek:        deepSeek,
		EmailService:    emailSvc,
		CreditService:   creditSvc,
		KimiAPIKey:      kimiAPIKey,
		KimiVisionModel: kimiVisionModel,
		PropertiesDir:   "static/uploads/properties",
		StaticDir:       "static/uploads",
		ThumbsDir:       "static/uploads/thumbs",
		OriginalsDir:    "static/uploads/originals",
		MediaDir:        cfg.MediaDir,
	}
}

// RunAll executes all cron jobs sequentially, logging each step.
func (r *Runner) RunAll() {
	slog.Info("cron: starting all cron jobs")

	r.RunPropertiesSync()
	r.RunPendingReview()
	r.RunExpireListings()
	r.RunToBeDeleted()
	r.RunUpdateIsNew()
	r.RunMediaCleaner()
	r.RunAuditImages()

	slog.Info("cron: all cron jobs completed")
}

// RunPropertiesSync exports sys_properties to a JSON file (or enqueues if async queue is set).
func (r *Runner) RunPropertiesSync() {
	if r.Queue != nil {
		slog.Info("cron: PropertiesSync: enqueuing async job")
		if err := r.Queue.Enqueue(context.Background(), "property_sync", worker.PropertySyncPayload{}); err != nil {
			slog.Error("cron: PropertiesSync: enqueue error", "error", err)
		} else {
			slog.Info("cron: PropertiesSync: enqueued")
		}
		return
	}

	slog.Info("cron: PropertiesSync: exporting sys_properties to JSON (synchronous fallback)")
	rows, err := r.DB.QueryContext(context.Background(), `SELECT key, value, lang, created_at FROM sys_properties`)
	if err != nil {
		slog.Error("cron: PropertiesSync: query error", "error", err)
		return
	}
	defer rows.Close()

	type Property struct {
		Key       string `json:"key"`
		Value     string `json:"value"`
		Lang      string `json:"lang,omitempty"`
		CreatedAt string `json:"created_at,omitempty"`
	}
	var properties []Property
	for rows.Next() {
		var p Property
		var createdAt sql.NullTime
		if err := rows.Scan(&p.Key, &p.Value, &p.Lang, &createdAt); err != nil {
			slog.Error("cron: PropertiesSync: scan error", "error", err)
			continue
		}
		if createdAt.Valid {
			p.CreatedAt = createdAt.Time.Format(time.RFC3339)
		}
		properties = append(properties, p)
	}
	if err = rows.Err(); err != nil {
		slog.Error("cron: PropertiesSync: rows error", "error", err)
		return
	}

	if len(properties) == 0 {
		slog.Info("cron: PropertiesSync: no properties to export")
		return
	}

	// Write to file
	jsonFile := filepath.Join(r.PropertiesDir, "sys_properties.json")
	data, err := json.MarshalIndent(properties, "", "  ")
	if err != nil {
		slog.Error("cron: PropertiesSync: marshal error", "error", err)
		return
	}
	if err := os.MkdirAll(r.PropertiesDir, 0755); err != nil {
		slog.Error("cron: PropertiesSync: mkdir error", "error", err)
		return
	}
	if err := os.WriteFile(jsonFile, data, 0644); err != nil {
		slog.Error("cron: PropertiesSync: write error", "error", err)
		return
	}
	slog.Info("cron: PropertiesSync: exported properties", "count", len(properties), "path", jsonFile)
}

// RunPendingReview processes pending listings: moderation + translation via DeepSeek (batch 50).
func (r *Runner) RunPendingReview() {
	slog.Info("cron: PendingReview: processing pending listings")

	rows, err := r.DB.QueryContext(context.Background(),
		`SELECT id, title, description, title_english, description_english,
			title_italian, description_italian,
			title_albanian, description_albanian, primary_lang,
			responsable_id, pending_credits FROM listings
		 WHERE status = 'pending' AND active = true
		 ORDER BY id ASC LIMIT 50`,
	)
	if err != nil {
		slog.Error("cron: PendingReview: query error", "error", err)
		return
	}
	defer rows.Close()

	type pendingItem struct {
		ID                int
		Title             string
		Description       string
		TitleEnglish      string
		DescriptionEnglish string
		TitleItalian      string
		DescriptionItalian string
		TitleAlbanian     string
		DescriptionAlbanian string
		PrimaryLang       string
		ResponsableID     int
		PendingCredits    int
	}
	var items []pendingItem
	for rows.Next() {
		var item pendingItem
		var desc, titleEn, descEn, titleIta, descIta, titleAlb, descAlb sql.NullString
		var respID sql.NullInt64
		if err := rows.Scan(&item.ID, &item.Title, &desc, &titleEn, &descEn, &titleIta, &descIta, &titleAlb, &descAlb, &item.PrimaryLang, &respID, &item.PendingCredits); err != nil {
			slog.Error("cron: PendingReview: scan error", "error", err)
			continue
		}
		if desc.Valid {
			item.Description = desc.String
		}
		if titleEn.Valid {
			item.TitleEnglish = titleEn.String
		}
		if descEn.Valid {
			item.DescriptionEnglish = descEn.String
		}
		if titleIta.Valid {
			item.TitleItalian = titleIta.String
		}
		if descIta.Valid {
			item.DescriptionItalian = descIta.String
		}
		if titleAlb.Valid {
			item.TitleAlbanian = titleAlb.String
		}
		if descAlb.Valid {
			item.DescriptionAlbanian = descAlb.String
		}
		if respID.Valid {
			item.ResponsableID = int(respID.Int64)
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		slog.Error("cron: PendingReview: rows error", "error", err)
		return
	}

	if len(items) == 0 {
		slog.Info("cron: PendingReview: no pending listings to process")
		return
	}

	slog.Info("cron: PendingReview: processing listings", "count", len(items))

	for _, item := range items {
		// Step 1: Moderate content
		pass, reason, modErr := r.DeepSeek.ModerateContent(item.Title, item.Description)
		if modErr != nil {
			slog.Error("cron: PendingReview: moderation error", "listing_id", item.ID, "error", modErr)
			continue
		}

		if !pass {
			// Content failed moderation — refund pending credits
			if item.PendingCredits > 0 && item.ResponsableID > 0 {
				// Determine if the listing owner is in an agency
				var ownerAgencyID *int
				var ownerAgencyIdVal int
				err := r.DB.QueryRowContext(context.Background(),
					`SELECT g.agency_id FROM group_members gm
					 JOIN "groups" g ON g.id = gm.group_id
					 WHERE gm.user_id = $1 AND g.is_agency = true AND (gm.status = 'active')
					 LIMIT 1`, item.ResponsableID,
				).Scan(&ownerAgencyIdVal)
				if err == nil {
					ownerAgencyID = &ownerAgencyIdVal
				}

				if ownerAgencyID != nil {
					r.CreditService.AddCredits(&item.ResponsableID, ownerAgencyID, item.PendingCredits, "refund_non_accepted", &item.ID)
				} else {
					r.CreditService.AddCredits(&item.ResponsableID, nil, item.PendingCredits, "refund_non_accepted", &item.ID)
				}
			}

			_, updateErr := r.DB.ExecContext(context.Background(),
				`UPDATE listings SET status = 'rejected', pending_credits = 0, reason_not_accepted = $1, updated_at = NOW() WHERE id = $2`,
				reason, item.ID,
			)
			if updateErr != nil {
				slog.Error("cron: PendingReview: reject update error", "listing_id", item.ID, "error", updateErr)
			} else {
				slog.Info("cron: PendingReview: listing rejected", "listing_id", item.ID, "reason", reason)

				// Notify the listing owner
				r.notifyListingOwner(item.ID, "rejected", reason)
			}
			continue
		}

		// Step 2: Translate content based on primary language
		needTranslation := false
		var translateSrc string
		switch item.PrimaryLang {
		case "en":
			needTranslation = item.TitleAlbanian == "" || item.TitleItalian == ""
			translateSrc = "en"
		case "it":
			needTranslation = item.TitleAlbanian == "" || item.TitleEnglish == ""
			translateSrc = "it"
		default: // "sq" or empty
			needTranslation = item.TitleEnglish == "" && item.DescriptionEnglish == ""
			translateSrc = "sq"
		}
		var titleEn, descEn, titleIt, descIt string
		if needTranslation {
			var tErr error
			titleEn, descEn, titleIt, descIt, tErr = r.DeepSeek.TranslateContent(item.Title, item.Description, translateSrc)
			if tErr != nil {
				slog.Error("cron: PendingReview: translation error", "listing_id", item.ID, "error", tErr)
				// Continue without translation — just accept (PHP also continues)
			}
		}

		// Step 3: Accept the listing with dates and translations (matches PHP)
		validFrom := time.Now().Format("2006-01-02")
		validUntil := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
		_, updateErr := r.DB.ExecContext(context.Background(),
			`UPDATE listings SET
				status = 'accepted',  /* ref: migration 014_fix_status_check_constraints */
				pending_credits = 0,
				title_english = COALESCE(NULLIF($1, ''), title_english),
				description_english = COALESCE(NULLIF($2, ''), description_english),
				title_italian = COALESCE(NULLIF($3, ''), title_italian),
				description_italian = COALESCE(NULLIF($4, ''), description_italian),
				title_albanian = COALESCE(NULLIF($5, ''), title_albanian),
				description_albanian = COALESCE(NULLIF($6, ''), description_albanian),
				valid_from = $7,
				valid_until = $8,
				subscription_valid_until = $8,
				updated_at = NOW()
			 WHERE id = $9`,
			titleEn, descEn, titleIt, descIt, "", "", validFrom, validUntil, item.ID,
		)
		if updateErr != nil {
			slog.Error("cron: PendingReview: accept update error", "listing_id", item.ID, "error", updateErr)
			continue
		}
		slog.Info("cron: PendingReview: listing accepted", "listing_id", item.ID)

		// Notify the listing owner
		r.notifyListingOwner(item.ID, "accepted", "")
	}
}

// notifyListingOwner sends a status update notification to the listing owner.
func (r *Runner) notifyListingOwner(listingID int, status, reason string) {
	var email, title, titleEn, titleIt string
	err := r.DB.QueryRowContext(context.Background(),
		`SELECT u.email, COALESCE(l.title, ''), COALESCE(l.title_english, ''), COALESCE(l.title_italian, '') FROM listings l
		 JOIN users u ON u.id = l.responsable_id
		 WHERE l.id = $1`, listingID,
	).Scan(&email, &title, &titleEn, &titleIt)
	if err != nil {
		slog.Info("cron: notifyListingOwner: query error for listing %d: %v", "a", listingID, "b", err)
		return
	}

	listingURL := r.Cfg.AppURL + "/property/" + fmt.Sprintf("%d", listingID)
	if sendErr := r.EmailService.SendPostStatusUpdate(email, title, titleEn, titleIt, status, reason, listingURL, "", "", ""); sendErr != nil {
		slog.Info("cron: notifyListingOwner: send error for listing %d: %v", "a", listingID, "b", sendErr)
	}
}

// RunExpireListings marks listings as expired where valid_until < CURRENT_DATE.
func (r *Runner) RunExpireListings() {
	slog.Info("cron: ExpireListings: expiring listings")
	result, err := r.DB.ExecContext(context.Background(),
		`UPDATE listings SET status = 'expired', updated_at = NOW()
		 WHERE status != 'expired' AND status != 'rejected' AND valid_until IS NOT NULL
		 AND valid_until < CURRENT_DATE`,
	)
	if err != nil {
		slog.Error("cron: ExpireListings: error: %v", "error", err)
		return
	}
	affected, _ := result.RowsAffected()
	slog.Info("cron: ExpireListings: expired {count}", "count", affected)
}

// RunToBeDeleted marks old expired listings as to_be_deleted.
func (r *Runner) RunToBeDeleted() {
	slog.Info("cron: ToBeDeleted: marking old expired listings")
	result, err := r.DB.ExecContext(context.Background(),
		`UPDATE listings SET status = 'to_be_deleted', updated_at = NOW()  /* ref: migration 014_fix_status_check_constraints */
		 WHERE status = 'expired'
		 AND valid_until IS NOT NULL
		 AND valid_until < CURRENT_DATE - INTERVAL '30 days'`,
	)
	if err != nil {
		slog.Error("cron: ToBeDeleted: error: %v", "error", err)
		return
	}
	affected, _ := result.RowsAffected()
	slog.Error("cron: ToBeDeleted: marked %d listings as to_be_deleted", "error", affected)
}

// RunUpdateIsNew sets is_new=false for listings older than 2 days.
func (r *Runner) RunUpdateIsNew() {
	slog.Info("cron: UpdateIsNew: clearing is_new flag")
	result, err := r.DB.ExecContext(context.Background(),
		`UPDATE listings SET is_new = false, updated_at = NOW()
		 WHERE is_new = true AND created_at < NOW() - INTERVAL '2 days'`,
	)
	if err != nil {
		slog.Error("cron: UpdateIsNew: error: %v", "error", err)
		return
	}
	affected, _ := result.RowsAffected()
	slog.Info("cron: UpdateIsNew: cleared is_new for {count}", "count", affected)
}

// RunMediaCleaner deletes orphan files from static/uploads, static/uploads/thumbs,
// and static/uploads/originals folders.
func (r *Runner) RunMediaCleaner() {
	slog.Info("cron: MediaCleaner: cleaning orphan media files")

	// Collect all referenced files from the database
	referenced := make(map[string]bool)

	// Collect from listings.image
	rows, err := r.DB.QueryContext(context.Background(), `SELECT image FROM listings WHERE image IS NOT NULL`)
	if err != nil {
		slog.Error("cron: MediaCleaner: query listings.image error", "error", err)
	} else {
		for rows.Next() {
			var img string
			if err := rows.Scan(&img); err == nil {
				referenced[filepath.Base(img)] = true
			}
		}
		rows.Close()
	}

	// Collect from listings.images (comma-separated)
	rows2, err := r.DB.QueryContext(context.Background(), `SELECT images FROM listings WHERE images IS NOT NULL`)
	if err != nil {
		slog.Error("cron: MediaCleaner: query listings.images error", "error", err)
	} else {
		for rows2.Next() {
			var imgs string
			if err := rows2.Scan(&imgs); err == nil {
				for _, f := range strings.Split(imgs, ",") {
					f = strings.TrimSpace(f)
					if f != "" {
						referenced[filepath.Base(f)] = true
					}
				}
			}
		}
		rows2.Close()
	}

	// Collect from users.avatar_link
	rows3, err := r.DB.QueryContext(context.Background(), `SELECT avatar_link FROM users WHERE avatar_link IS NOT NULL`)
	if err != nil {
		slog.Error("cron: MediaCleaner: query users.avatar_link error", "error", err)
	} else {
		for rows3.Next() {
			var av string
			if err := rows3.Scan(&av); err == nil {
				referenced[filepath.Base(av)] = true
			}
		}
		rows3.Close()
	}

	// Collect from agencies.agency_profile_image_id (no cover column exists — see P1-3)
	rows4, err := r.DB.QueryContext(context.Background(), `SELECT agency_profile_image_id FROM agencies WHERE agency_profile_image_id IS NOT NULL`)
	if err != nil {
		slog.Error("cron: MediaCleaner: query agencies.agency_profile_image_id error", "error", err)
	} else {
		for rows4.Next() {
			var img string
			if err := rows4.Scan(&img); err == nil {
				referenced[filepath.Base(img)] = true
			}
		}
		rows4.Close()
	}

	// Now clean each folder
	orphanCount := 0
	folders := []string{r.StaticDir, r.ThumbsDir, r.OriginalsDir}
	for _, folder := range folders {
		count := r.cleanOrphanFolder(folder, referenced)
		orphanCount += count
	}

	slog.Info("cron: MediaCleaner: removed {count} orphan files", "count", orphanCount)

	// Clean up media_manager records marked as to_be_deleted
	r.cleanMediaManagerDeleted()
}

// cleanMediaManagerDeleted deletes media_manager records with status='to_be_deleted' and their files.
func (r *Runner) cleanMediaManagerDeleted() {
	rows, err := r.DB.QueryContext(context.Background(),
		`SELECT id, media_url FROM media_manager WHERE status = 'to_be_deleted'`)  /* ref: migration 014_fix_status_check_constraints */
	if err != nil {
		slog.Error("cron: MediaCleaner: query to_be_deleted error", "error", err)
		return
	}
	defer rows.Close()

	var deletedCount int
	for rows.Next() {
		var id int
		var mediaURL string
		if err := rows.Scan(&id, &mediaURL); err != nil {
			slog.Error("cron: MediaCleaner: scan error", "error", err)
			continue
		}

		// media_url looks like "media/img/original_img/2026/06/file.jpg"
		// Strip "media/img/" prefix to get the relative path
		relPath := strings.TrimPrefix(mediaURL, "media/img/")
		// relPath is like "original_img/2026/06/file.jpg"

		// Delete all variants: original_img, medium_img, thumb
		base := r.MediaDir
		for _, variant := range []string{"original_img", "medium_img", "thumb"} {
			subPath := strings.Replace(relPath, "original_img/", variant+"/", 1)
			fullPath := filepath.Join(base, subPath)
			if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
				slog.Error("cron: MediaCleaner: remove file error", "path", fullPath, "error", err)
			}
		}

		// Delete the DB record
		if _, err := r.DB.ExecContext(context.Background(),
			`DELETE FROM media_manager WHERE id = $1`, id); err != nil {
			slog.Error("cron: MediaCleaner: delete media_manager record error", "id", id, "error", err)
			continue
		}
		deletedCount++
	}

	if deletedCount > 0 {
		slog.Info("cron: MediaCleaner: deleted {count} to_be_deleted media_manager records", "count", deletedCount)
	}
}

// cleanOrphanFolder removes files in a folder that are not in the referenced set.
func (r *Runner) cleanOrphanFolder(folder string, referenced map[string]bool) int {
	if _, err := os.Stat(folder); os.IsNotExist(err) {
		return 0
	}

	entries, err := os.ReadDir(folder)
	if err != nil {
		slog.Error("cron: MediaCleaner: read dir %s error", folder, err)
		return 0
	}

	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if referenced[name] {
			continue
		}
		// Skip common non-media files
		if strings.HasPrefix(name, ".") {
			continue
		}
		// Delete orphan file
		path := filepath.Join(folder, name)
		if err := os.Remove(path); err != nil {
			slog.Error("cron: MediaCleaner: remove %s error", path, err)
			continue
		}
		count++
	}
	if count > 0 {
		slog.Info("cron: MediaCleaner: removed {count} orphan files", "count", count, "folder", folder)
	}
	return count
}

// RunAuditImages runs Kimi vision audit on listings with audit_images=true.
// If Queue is set, it enqueues individual image audit jobs instead of running synchronously.
// Mirrors PHP cron_job_audit_images.php logic — iterates listings, audits each image
// via Kimi (Moonshot) Vision API, updates media_manager and listings, sends email.
func (r *Runner) RunAuditImages() {
	// If async queue is available, enqueue jobs for each listing that needs audit
	if r.Queue != nil {
		slog.Info("cron: AuditImages: enqueuing async image audit jobs")
		rows, err := r.DB.QueryContext(context.Background(),
			`SELECT id FROM listings WHERE audit_images = true ORDER BY id`)
		if err != nil {
			slog.Error("cron: AuditImages: query error", "error", err)
			return
		}
		defer rows.Close()

		var listingIDs []int
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				slog.Error("cron: AuditImages: scan error", "error", err)
				continue
			}
			listingIDs = append(listingIDs, id)
		}
		if err := rows.Err(); err != nil {
			slog.Error("cron: AuditImages: rows error", "error", err)
			return
		}

		if len(listingIDs) == 0 {
			slog.Info("cron: AuditImages: no listings with audit_images=true")
			// Still audit avatars/logos even when no listings
			r.auditAvatars()
			return
		}

		for _, lid := range listingIDs {
			if err := r.Queue.Enqueue(context.Background(), "image_audit", worker.ImageAuditPayload{ListingID: lid}); err != nil {
				slog.Error("cron: AuditImages: enqueue error", "listing_id", lid, "error", err)
			}
		}
		slog.Info("cron: AuditImages: enqueued {count} image audit job(s)", "count", len(listingIDs))

		// Also audit avatars/logos (always runs synchronously)
		r.auditAvatars()
		return
	}

	slog.Info("cron: AuditImages: auditing listings with audit_images=true (synchronous fallback)")

	if r.KimiAPIKey == "" {
		slog.Info("cron: AuditImages: KimiAPIKey not set, skipping")
		return
	}

	// Query listings that need image audit
	rows, err := r.DB.QueryContext(context.Background(),
		`SELECT id FROM listings WHERE audit_images = true ORDER BY id`,
	)
	if err != nil {
		slog.Error("cron: AuditImages: query error", "error", err)
		return
	}
	defer rows.Close()

	var listingIDs []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			slog.Error("cron: AuditImages: scan error", "error", err)
			continue
		}
		listingIDs = append(listingIDs, id)
	}
	if err = rows.Err(); err != nil {
		slog.Error("cron: AuditImages: rows error", "error", err)
		return
	}

	if len(listingIDs) == 0 {
		slog.Info("cron: AuditImages: no listings with audit_images=true")
		r.auditAvatars()
		return
	}

	basePath := "/var/www/html/pronal"
	maxReasonLen := 512
	totalAudited := 0

	slog.Info("cron: AuditImages: found {count} listing(s)", "count", len(listingIDs))

	for _, listingID := range listingIDs {
		slog.Info("cron: AuditImages: auditing listing", "listing_id", listingID)

		// Fetch media rows for this listing (same query as auditImagesForListing in ai_handler)
		mediaRows, err := r.DB.QueryContext(context.Background(),
			`SELECT id, media_url FROM media_manager
			 WHERE listing_id = $1 AND audit_status IS NULL AND to_audit = true AND avatar = false
			 AND media_url LIKE 'media/img/%'
			 AND (status IS NULL OR status != 'to_be_deleted')
			 ORDER BY id`, listingID)
		if err != nil {
			slog.Info("cron: AuditImages: media query error for listing %d: %v", "a", listingID, "b", err)
			continue
		}

		type mediaItem struct {
			ID       int
			MediaURL string
		}
		var items []mediaItem
		for mediaRows.Next() {
			var mi mediaItem
			if err := mediaRows.Scan(&mi.ID, &mi.MediaURL); err != nil {
				slog.Error("cron: AuditImages: media scan error", "error", err)
				continue
			}
			items = append(items, mi)
		}
		mediaRows.Close()

		if len(items) == 0 {
			// No images to audit — mark listing as done
			r.DB.ExecContext(context.Background(), `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
			slog.Error("cron: AuditImages: listing %d: no images to audit, set audit_images=false", "error", listingID)
			r.notifyImageAuditResults(listingID, true, "No images to audit")
			continue
		}

		slog.Info("cron: AuditImages: listing has images", "listing_id", listingID, "count", len(items))
		allPassed := true

		for _, item := range items {
			// Use thumb instead of original (same as PHP)
			thumbURL := strings.Replace(item.MediaURL, "media/img/original_img/", "media/img/thumb/", 1)
			thumbURL = strings.Replace(thumbURL, "media/img/medium_img/", "media/img/thumb/", 1)
			filePath := filepath.Join(basePath, thumbURL)

			result, apiErr := r.callKimiVision(filePath)
			if apiErr != nil {
				slog.Error("cron: AuditImages: media API error", "media_id", item.ID, "error", apiErr)
				r.DB.ExecContext(context.Background(), `UPDATE media_manager SET audit_status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
					fmt.Sprintf("API error: %v", apiErr)[:min(len(fmt.Sprintf("API error: %v", apiErr)), maxReasonLen)], item.ID)
				allPassed = false
				totalAudited++
				continue
			}

			if !result.Pass {
				reason := result.Reason
				if reason == "" {
					reason = "Content not suitable"
				}
				if len(reason) > maxReasonLen {
					reason = reason[:maxReasonLen]
				}
				slog.Info("cron: AuditImages: media FAIL", "media_id", item.ID, "reason", reason)
				r.DB.ExecContext(context.Background(), `UPDATE media_manager SET audit_status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
					reason, item.ID)
				allPassed = false
			} else {
				slog.Info("cron: AuditImages: media pass", "media_id", item.ID)
				r.DB.ExecContext(context.Background(), `UPDATE media_manager SET audit_status = 'approved', status = 'active', to_audit = false WHERE id = $1`, item.ID)
			}
			totalAudited++
		}

		if allPassed {
			r.DB.ExecContext(context.Background(), `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
			slog.Error("cron: AuditImages: listing %d: all passed, set audit_images=false", "error", listingID)
		} else {
			// Listing is already active — keep audit_images=true so cron re-audits failed images
			slog.Error("cron: AuditImages: listing %d: some images failed, audit_images kept true for re-audit", "error", listingID)
		}

		// Send email notification (mirrors PHP send_post_status_update_email)
		r.notifyImageAuditResults(listingID, allPassed, "")
	}

	slog.Error("cron: AuditImages: done, audited %d media file(s)", "error", totalAudited)

	// Also audit avatars that haven't been reviewed yet
	r.auditAvatars()
}

// auditAvatars audits media_manager records where avatar=true and audit_status IS NULL.
// Handles both user avatars (user_id set) and agency logos (agency_id set) with specific prompts.
func (r *Runner) auditAvatars() {
	rows, err := r.DB.QueryContext(context.Background(),
		`SELECT id, media_url, user_id, agency_id FROM media_manager WHERE avatar = true AND audit_status IS NULL AND to_audit = true`)
	if err != nil {
		slog.Error("cron: AuditImages: avatar query error", "error", err)
		return
	}
	defer rows.Close()

	basePath := "/var/www/html/pronal"
	var audited int
	for rows.Next() {
		var id int
		var mediaURL string
		var userID, agencyID sql.NullInt64
		if err := rows.Scan(&id, &mediaURL, &userID, &agencyID); err != nil {
			slog.Error("cron: AuditImages: avatar scan error", "error", err)
			continue
		}

		thumbURL := strings.Replace(mediaURL, "media/img/original_img/", "media/img/thumb/", 1)
		thumbURL = strings.Replace(thumbURL, "media/img/medium_img/", "media/img/thumb/", 1)
		filePath := filepath.Join(basePath, thumbURL)

		// Choose prompt based on type
		var prompt string
		if agencyID.Valid && agencyID.Int64 > 0 {
			prompt = `Check this image. FAIL only if it contains adult content, nudity, explicit material, or photos of public figures/celebrities. Otherwise PASS. Reply with ONLY JSON: {"pass": true/false, "reason": "string"}.`
		} else {
			prompt = `Check this image. FAIL only if it contains adult content, nudity, explicit material, or photos of public figures/celebrities. Otherwise PASS. Reply with ONLY JSON: {"pass": true/false, "reason": "string"}.`
		}

		result, apiErr := r.callKimiVisionWithPrompt(filePath, prompt)
		if apiErr != nil {
			slog.Error("cron: AuditImages: avatar API error", "media_id", id, "error", apiErr)
			r.DB.ExecContext(context.Background(),
				`UPDATE media_manager SET audit_status = 'rejected', to_audit = false WHERE id = $1`, id)
			audited++
			continue
		}

		if !result.Pass {
			reason := result.Reason
			if reason == "" {
				reason = "Content not suitable"
			}
			r.DB.ExecContext(context.Background(),
				`UPDATE media_manager SET audit_status = 'rejected', status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
				reason, id)
		} else {
			r.DB.ExecContext(context.Background(),
				`UPDATE media_manager SET audit_status = 'approved', status = 'active', to_audit = false WHERE id = $1`, id)
		}
		audited++
	}

	if audited > 0 {
		slog.Info("cron: AuditImages: audited {count} avatar(s)/logo(s)", "count", audited)
	}
}

// callKimiVision sends one image to Kimi (Moonshot) for content moderation.
// Copied pattern from AIHandler.callKimiVision for self-contained runner use.
func (r *Runner) callKimiVision(imagePath string) (*kimiVisionResult, error) {
	if r.KimiAPIKey == "" {
		return &kimiVisionResult{Pass: true}, nil
	}

	mimeType := "image/jpeg"
	ext := strings.ToLower(filepath.Ext(imagePath))
	if ext == ".png" {
		mimeType = "image/png"
	} else if ext == ".gif" {
		mimeType = "image/gif"
	}

	data, err := os.ReadFile(imagePath)
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	b64 := base64.StdEncoding.EncodeToString(data)

	payload := map[string]interface{}{
		"model": r.KimiVisionModel,
		"messages": []map[string]interface{}{
			{
				"role":    "system",
				"content": "You are a content moderator. Reply with ONLY a valid JSON object with keys \"pass\" (boolean) and \"reason\" (string, required when pass is false). No other text.",
			},
			{
				"role": "user",
				"content": []interface{}{
					map[string]interface{}{
						"type":      "image_url",
						"image_url": map[string]string{"url": "data:" + mimeType + ";base64," + b64},
					},
					map[string]interface{}{
						"type": "text",
						"text": "You are a strict content moderator for a real estate listings website. This image is attached to a property listing (sale or rent). CRITICAL: PASS ONLY if the image shows an actual real estate property: house, apartment, condo, villa, land/plot, room, building facade, interior, garden, or comparable real estate asset. FAIL if the image shows: animal houses (dog houses, chicken coops, stables as main subject), vehicles (cars, boats, RVs as main subject), people as the main subject, pets/animals, memes, screenshots, text-only images, unrelated objects, or anything that is NOT a proper real estate property image. Be strict — if in doubt, FAIL. Reply with ONLY a JSON object. Use exactly these keys: \"pass\" (boolean) and \"reason\" (string, required when pass is false). Example pass: {\"pass\": true}. Example fail: {\"pass\": false, \"reason\": \"image shows a dog house, not a real estate property\"}.",
					},
				},
			},
		},
		"stream":          false,
		"max_tokens":      256,
		"response_format": map[string]string{"type": "json_object"},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	apiURL := "https://api.moonshot.ai/v1/chat/completions"
	req, err := http.NewRequest("POST", apiURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.KimiAPIKey)

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody[:min(len(respBody), 300)]))
	}

	var apiResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(apiResp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}

	content := strings.TrimSpace(apiResp.Choices[0].Message.Content)
	var result kimiVisionResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return nil, fmt.Errorf("parse moderation result: %w, raw: %s", err, content[:min(len(content), 150)])
	}

	return &result, nil
}

// callKimiVisionWithPrompt sends one image to Kimi (Moonshot) with a custom prompt.
func (r *Runner) callKimiVisionWithPrompt(imagePath, userPrompt string) (*kimiVisionResult, error) {
	if r.KimiAPIKey == "" {
		return &kimiVisionResult{Pass: true}, nil
	}

	mimeType := "image/jpeg"
	ext := strings.ToLower(filepath.Ext(imagePath))
	if ext == ".png" {
		mimeType = "image/png"
	} else if ext == ".gif" {
		mimeType = "image/gif"
	}

	data, err := os.ReadFile(imagePath)
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	b64 := base64.StdEncoding.EncodeToString(data)

	payload := map[string]interface{}{
		"model": r.KimiVisionModel,
		"messages": []map[string]interface{}{
			{
				"role":    "system",
				"content": "You are a content moderator. Reply with ONLY a valid JSON object with keys \"pass\" (boolean) and \"reason\" (string, required when pass is false). No other text.",
			},
			{
				"role": "user",
				"content": []interface{}{
					map[string]interface{}{
						"type":      "image_url",
						"image_url": map[string]string{"url": "data:" + mimeType + ";base64," + b64},
					},
					map[string]interface{}{
						"type": "text",
						"text": userPrompt,
					},
				},
			},
		},
		"stream":          false,
		"max_tokens":      256,
		"response_format": map[string]string{"type": "json_object"},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	req, err := http.NewRequest("POST", "https://api.moonshot.ai/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.KimiAPIKey)

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http call: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody[:min(len(respBody), 300)]))
	}

	var apiResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(apiResp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}

	content := strings.TrimSpace(apiResp.Choices[0].Message.Content)
	var result kimiVisionResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return nil, fmt.Errorf("parse moderation result: %w, raw: %s", err, content[:min(len(content), 150)])
	}

	return &result, nil
}

// kimiVisionResult holds the parsed Kimi moderation response.
type kimiVisionResult struct {
	Pass   bool   `json:"pass"`
	Reason string `json:"reason,omitempty"`
}

// notifyImageAuditResults sends an email notification about image audit results
// to the listing owner. Mirrors PHP send_post_status_update_email().
func (r *Runner) notifyImageAuditResults(listingID int, allPassed bool, message string) {
	var email, title, titleEn, titleIt string
	err := r.DB.QueryRowContext(context.Background(),
		`SELECT u.email, COALESCE(l.title, ''), COALESCE(l.title_english, ''), COALESCE(l.title_italian, '') FROM listings l
		 JOIN users u ON u.id = l.responsable_id
		 WHERE l.id = $1`, listingID,
	).Scan(&email, &title, &titleEn, &titleIt)
	if err != nil {
		slog.Info("cron: notifyImageAuditResults: query error for listing %d: %v", "a", listingID, "b", err)
		return
	}
	if email == "" {
		slog.Error("cron: notifyImageAuditResults: listing %d: no email for owner", "error", listingID)
		return
	}

	// Fetch image audit results for the email
	rows, err := r.DB.QueryContext(context.Background(),
		`SELECT id, media_url, audit_status, COALESCE(reason_failed, '') FROM media_manager
		 WHERE listing_id = $1 AND avatar = false AND (status IS NULL OR status != 'to_be_deleted')
		 ORDER BY id`, listingID)
	if err != nil {
		slog.Error("cron: notifyImageAuditResults: media query error", "error", err)
		return
	}
	defer rows.Close()

	var imagesStatus []services.ImageStatus
	var lines []string
	var thumbBlocks []string
	n := 0
	baseURL := strings.TrimRight(r.Cfg.AppURL, "/")
	for rows.Next() {
		var id int
		var mediaURL, auditStatus, reason string
		if err := rows.Scan(&id, &mediaURL, &auditStatus, &reason); err != nil {
			slog.Error("cron: notifyImageAuditResults: scan error", "error", err)
			continue
		}
		n++
		// ── Fix 1: use the correct DB values ('approved' / 'rejected') ──────────────
		statusLabel := "not_audited"
		switch auditStatus {
		case "approved":
			statusLabel = "approved"
		case "rejected":
			statusLabel = "rejected"
		}

		fName := ""
		if idx := strings.LastIndex(mediaURL, "/"); idx >= 0 {
			fName = mediaURL[idx+1:]
		}
		imagesStatus = append(imagesStatus, services.ImageStatus{
			FileName: fName,
			Status:   statusLabel,
			Reason:   reason,
		})

		// Build images_status_list line
		line := fmt.Sprintf("Image %d: %s", n, statusLabel)
		if statusLabel == "rejected" && reason != "" {
			line += " – " + reason
		}
		lines = append(lines, line)

		// ── Fix 2: handle all three path variants when deriving the thumb path ───────
		thumbPath := mediaURL
		thumbPath = strings.Replace(thumbPath, "media/img/original_img/", "media/img/thumb/", 1)
		thumbPath = strings.Replace(thumbPath, "media/img/medium_img/", "media/img/thumb/", 1)
		// If mediaURL was already a thumb path the replacements are no-ops — correct behaviour.

		// ── Fix 3: use server URL for thumb image (avoids SMTP line-length corruption of base64) ────
		baseURL := strings.TrimRight(r.Cfg.AppURL, "/")
		imgURL := baseURL + "/" + thumbPath
		imgURL = strings.ReplaceAll(imgURL, "&", "&amp;")
		imgURL = strings.ReplaceAll(imgURL, "<", "&lt;")
		imgURL = strings.ReplaceAll(imgURL, ">", "&gt;")
		imgTag := `<img src="` + imgURL + `" width="80" height="80" ` +
			`style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" ` +
			`alt="Image ` + fmt.Sprintf("%d", n) + `" />`

		// Build label text (safe HTML escaping)
		esc := func(s string) string {
			s = strings.ReplaceAll(s, "&", "&amp;")
			s = strings.ReplaceAll(s, "<", "&lt;")
			s = strings.ReplaceAll(s, ">", "&gt;")
			s = strings.ReplaceAll(s, `"`, "&quot;")
			return s
		}
		labelText := fmt.Sprintf("Image %d: %s", n, esc(statusLabel))
		if statusLabel == "rejected" && reason != "" {
			labelText += " – " + esc(reason)
		}

		// Status border colour: green = approved, red = rejected, grey = not_audited
		borderColor := "#9ca3af"
		if statusLabel == "approved" {
			borderColor = "#10b981"
		} else if statusLabel == "rejected" {
			borderColor = "#ef4444"
		}

		thumbBlock := `<div style="display:inline-block;margin:8px;vertical-align:top;text-align:center;` +
			`border:2px solid ` + borderColor + `;border-radius:8px;padding:4px;">` +
			imgTag +
			`<span style="font-size:11px;color:#374151;display:block;margin-top:4px;` +
			`max-width:88px;word-wrap:break-word;">` + labelText + `</span></div>`

		thumbBlocks = append(thumbBlocks, thumbBlock)
	}

	imagesStatusList := "No images."
	if len(lines) > 0 {
		imagesStatusList = strings.Join(lines, "\n")
	}
	imagesWithThumbsHtml := "No images."
	if len(thumbBlocks) > 0 {
		imagesWithThumbsHtml = strings.Join(thumbBlocks, "\n")
	}

	// Send the image audit results email
	if sendErr := r.EmailService.SendImageAuditResults(email, imagesStatus); sendErr != nil {
		slog.Info("cron: notifyImageAuditResults: send error for listing %d: %v", "a", listingID, "b", sendErr)
	}

	// Also send post status update if applicable
	status := "accepted"
	reason := ""
	if !allPassed {
		status = "rejected"
		reason = message
		if reason == "" {
			reason = "Image(s) failed content moderation"
		}
	}
	listingURL := r.Cfg.AppURL + "/property/" + fmt.Sprintf("%d", listingID)
	if sendErr := r.EmailService.SendPostStatusUpdate(email, title, titleEn, titleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbsHtml, baseURL); sendErr != nil {
		slog.Info("cron: notifyImageAuditResults: status update send error for listing %d: %v", "a", listingID, "b", sendErr)
	}

	slog.Info("cron: notifyImageAuditResults: email sent for listing %d (status=%s)", "a", listingID, "b", status)
}
