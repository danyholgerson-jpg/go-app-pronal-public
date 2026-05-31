package jobs

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// Runner encapsulates all cron job dependencies.
type Runner struct {
	DB               *sql.DB
	Cfg              *config.Config
	DeepSeek         *services.DeepSeekService
	EmailService     *services.EmailService
	CreditService    *services.CreditService
	PropertiesDir    string
	StaticDir        string
	ThumbsDir        string
	OriginalsDir     string
}

// NewRunner creates a new job Runner.
func NewRunner(db *sql.DB, cfg *config.Config, deepSeek *services.DeepSeekService, emailSvc *services.EmailService, creditSvc *services.CreditService) *Runner {
	return &Runner{
		DB:            db,
		Cfg:           cfg,
		DeepSeek:      deepSeek,
		EmailService:  emailSvc,
		CreditService: creditSvc,
		PropertiesDir: "static/uploads/properties",
		StaticDir:     "static/uploads",
		ThumbsDir:     "static/uploads/thumbs",
		OriginalsDir:  "static/uploads/originals",
	}
}

// RunAll executes all cron jobs sequentially, logging each step.
func (r *Runner) RunAll() {
	log.Println("[cron] Starting all cron jobs...")

	r.RunPropertiesSync()
	r.RunPendingReview()
	r.RunExpireListings()
	r.RunToBeDeleted()
	r.RunUpdateIsNew()
	r.RunMediaCleaner()
	r.RunAuditImages()

	log.Println("[cron] All cron jobs completed.")
}

// RunPropertiesSync exports sys_properties to a JSON file.
func (r *Runner) RunPropertiesSync() {
	log.Println("[cron] PropertiesSync: exporting sys_properties to JSON...")
	rows, err := r.DB.Query(`SELECT key, value, lang, created_at FROM sys_properties`)
	if err != nil {
		log.Printf("[cron] PropertiesSync: query error: %v", err)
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
			log.Printf("[cron] PropertiesSync: scan error: %v", err)
			continue
		}
		if createdAt.Valid {
			p.CreatedAt = createdAt.Time.Format(time.RFC3339)
		}
		properties = append(properties, p)
	}
	if err = rows.Err(); err != nil {
		log.Printf("[cron] PropertiesSync: rows error: %v", err)
		return
	}

	if len(properties) == 0 {
		log.Println("[cron] PropertiesSync: no properties to export")
		return
	}

	// Write to file
	jsonFile := filepath.Join(r.PropertiesDir, "sys_properties.json")
	data, err := json.MarshalIndent(properties, "", "  ")
	if err != nil {
		log.Printf("[cron] PropertiesSync: marshal error: %v", err)
		return
	}
	if err := os.MkdirAll(r.PropertiesDir, 0755); err != nil {
		log.Printf("[cron] PropertiesSync: mkdir error: %v", err)
		return
	}
	if err := os.WriteFile(jsonFile, data, 0644); err != nil {
		log.Printf("[cron] PropertiesSync: write error: %v", err)
		return
	}
	log.Printf("[cron] PropertiesSync: exported %d properties to %s", len(properties), jsonFile)
}

// RunPendingReview processes pending listings: moderation + translation via DeepSeek (batch 50).
func (r *Runner) RunPendingReview() {
	log.Println("[cron] PendingReview: processing pending listings...")

	rows, err := r.DB.Query(
		`SELECT id, title, description FROM listings
		 WHERE status = 'pending' AND active = true
		 ORDER BY id ASC LIMIT 50`,
	)
	if err != nil {
		log.Printf("[cron] PendingReview: query error: %v", err)
		return
	}
	defer rows.Close()

	type pendingItem struct {
		ID          int
		Title       string
		Description string
	}
	var items []pendingItem
	for rows.Next() {
		var item pendingItem
		var desc sql.NullString
		if err := rows.Scan(&item.ID, &item.Title, &desc); err != nil {
			log.Printf("[cron] PendingReview: scan error: %v", err)
			continue
		}
		if desc.Valid {
			item.Description = desc.String
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		log.Printf("[cron] PendingReview: rows error: %v", err)
		return
	}

	if len(items) == 0 {
		log.Println("[cron] PendingReview: no pending listings to process")
		return
	}

	log.Printf("[cron] PendingReview: processing %d listings...", len(items))

	for _, item := range items {
		// Step 1: Moderate content
		pass, reason, modErr := r.DeepSeek.ModerateContent(item.Title, item.Description)
		if modErr != nil {
			log.Printf("[cron] PendingReview: moderation error for listing %d: %v", item.ID, modErr)
			continue
		}

		if !pass {
			// Content failed moderation
			_, updateErr := r.DB.Exec(
				`UPDATE listings SET status = 'rejected', reason_not_accepted = $1, updated_at = NOW() WHERE id = $2`,
				reason, item.ID,
			)
			if updateErr != nil {
				log.Printf("[cron] PendingReview: reject update error for listing %d: %v", item.ID, updateErr)
			} else {
				log.Printf("[cron] PendingReview: listing %d rejected: %s", item.ID, reason)

				// Notify the listing owner
				r.notifyListingOwner(item.ID, "rejected", reason)
			}
			continue
		}

		// Step 2: Translate content (Albanian to English/Italian)
		titleEn, descEn, titleIt, descIt, transErr := r.DeepSeek.TranslateContent(item.Title, item.Description)
		if transErr != nil {
			log.Printf("[cron] PendingReview: translation error for listing %d: %v", item.ID, transErr)
			// Continue without translation — just accept
		}

		// Step 3: Accept the listing with translations
		_, updateErr := r.DB.Exec(
			`UPDATE listings SET
				status = 'accepted',
				title_english = $1, description_english = $2,
				title_italian = $3, description_italian = $4,
				updated_at = NOW()
			 WHERE id = $5`,
			titleEn, descEn, titleIt, descIt, item.ID,
		)
		if updateErr != nil {
			log.Printf("[cron] PendingReview: accept update error for listing %d: %v", item.ID, updateErr)
			continue
		}
		log.Printf("[cron] PendingReview: listing %d accepted", item.ID)

		// Notify the listing owner
		r.notifyListingOwner(item.ID, "accepted", "")
	}
}

// notifyListingOwner sends a status update notification to the listing owner.
func (r *Runner) notifyListingOwner(listingID int, status, reason string) {
	var email, title string
	err := r.DB.QueryRow(
		`SELECT u.email, l.title FROM listings l
		 JOIN users u ON u.id = l.responsable_id
		 WHERE l.id = $1`, listingID,
	).Scan(&email, &title)
	if err != nil {
		log.Printf("[cron] notifyListingOwner: query error for listing %d: %v", listingID, err)
		return
	}

	listingURL := r.Cfg.AppURL + "/property/" + fmt.Sprintf("%d", listingID)
	if sendErr := r.EmailService.SendPostStatusUpdate(email, title, status, reason, listingURL); sendErr != nil {
		log.Printf("[cron] notifyListingOwner: send error for listing %d: %v", listingID, sendErr)
	}
}

// RunExpireListings marks listings as expired where valid_until < CURRENT_DATE.
func (r *Runner) RunExpireListings() {
	log.Println("[cron] ExpireListings: expiring listings...")
	result, err := r.DB.Exec(
		`UPDATE listings SET status = 'expired', updated_at = NOW()
		 WHERE status != 'expired' AND status != 'rejected' AND valid_until IS NOT NULL
		 AND valid_until < CURRENT_DATE`,
	)
	if err != nil {
		log.Printf("[cron] ExpireListings: error: %v", err)
		return
	}
	affected, _ := result.RowsAffected()
	log.Printf("[cron] ExpireListings: expired %d listings", affected)
}

// RunToBeDeleted marks old expired listings as to_be_deleted.
func (r *Runner) RunToBeDeleted() {
	log.Println("[cron] ToBeDeleted: marking old expired listings...")
	result, err := r.DB.Exec(
		`UPDATE listings SET status = 'to_be_deleted', updated_at = NOW()
		 WHERE status = 'expired'
		 AND valid_until IS NOT NULL
		 AND valid_until < CURRENT_DATE - INTERVAL '30 days'`,
	)
	if err != nil {
		log.Printf("[cron] ToBeDeleted: error: %v", err)
		return
	}
	affected, _ := result.RowsAffected()
	log.Printf("[cron] ToBeDeleted: marked %d listings as to_be_deleted", affected)
}

// RunUpdateIsNew sets is_new=false for listings older than 2 days.
func (r *Runner) RunUpdateIsNew() {
	log.Println("[cron] UpdateIsNew: clearing is_new flag...")
	result, err := r.DB.Exec(
		`UPDATE listings SET is_new = false, updated_at = NOW()
		 WHERE is_new = true AND created_at < NOW() - INTERVAL '2 days'`,
	)
	if err != nil {
		log.Printf("[cron] UpdateIsNew: error: %v", err)
		return
	}
	affected, _ := result.RowsAffected()
	log.Printf("[cron] UpdateIsNew: cleared is_new for %d listings", affected)
}

// RunMediaCleaner deletes orphan files from static/uploads, static/uploads/thumbs,
// and static/uploads/originals folders.
func (r *Runner) RunMediaCleaner() {
	log.Println("[cron] MediaCleaner: cleaning orphan media files...")

	// Collect all referenced files from the database
	referenced := make(map[string]bool)

	// Collect from listings.image
	rows, err := r.DB.Query(`SELECT image FROM listings WHERE image IS NOT NULL`)
	if err != nil {
		log.Printf("[cron] MediaCleaner: query listings.image error: %v", err)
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
	rows2, err := r.DB.Query(`SELECT images FROM listings WHERE images IS NOT NULL`)
	if err != nil {
		log.Printf("[cron] MediaCleaner: query listings.images error: %v", err)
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
	rows3, err := r.DB.Query(`SELECT avatar_link FROM users WHERE avatar_link IS NOT NULL`)
	if err != nil {
		log.Printf("[cron] MediaCleaner: query users.avatar_link error: %v", err)
	} else {
		for rows3.Next() {
			var av string
			if err := rows3.Scan(&av); err == nil {
				referenced[filepath.Base(av)] = true
			}
		}
		rows3.Close()
	}

	// Collect from agencies.logo and agencies.cover
	rows4, err := r.DB.Query(`SELECT logo FROM agencies WHERE logo IS NOT NULL`)
	if err != nil {
		log.Printf("[cron] MediaCleaner: query agencies.logo error: %v", err)
	} else {
		for rows4.Next() {
			var logo string
			if err := rows4.Scan(&logo); err == nil {
				referenced[filepath.Base(logo)] = true
			}
		}
		rows4.Close()
	}

	rows5, err := r.DB.Query(`SELECT cover FROM agencies WHERE cover IS NOT NULL`)
	if err != nil {
		log.Printf("[cron] MediaCleaner: query agencies.cover error: %v", err)
	} else {
		for rows5.Next() {
			var cover string
			if err := rows5.Scan(&cover); err == nil {
				referenced[filepath.Base(cover)] = true
			}
		}
		rows5.Close()
	}

	// Now clean each folder
	orphanCount := 0
	folders := []string{r.StaticDir, r.ThumbsDir, r.OriginalsDir}
	for _, folder := range folders {
		count := r.cleanOrphanFolder(folder, referenced)
		orphanCount += count
	}

	log.Printf("[cron] MediaCleaner: removed %d orphan files total", orphanCount)
}

// cleanOrphanFolder removes files in a folder that are not in the referenced set.
func (r *Runner) cleanOrphanFolder(folder string, referenced map[string]bool) int {
	if _, err := os.Stat(folder); os.IsNotExist(err) {
		return 0
	}

	entries, err := os.ReadDir(folder)
	if err != nil {
		log.Printf("[cron] MediaCleaner: read dir %s error: %v", folder, err)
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
			log.Printf("[cron] MediaCleaner: remove %s error: %v", path, err)
			continue
		}
		count++
	}
	if count > 0 {
		log.Printf("[cron] MediaCleaner: removed %d orphan files from %s", count, folder)
	}
	return count
}

// RunAuditImages runs Kimi vision audit on images that haven't been audited yet.
func (r *Runner) RunAuditImages() {
	log.Println("[cron] AuditImages: auditing un-audited media...")

	// Use kimi service via command-line or direct call
	// For now, we check if kimi binary exists in PATH
	kimiPath, err := exec.LookPath("kimi")
	if err != nil {
		log.Printf("[cron] AuditImages: kimi binary not found in PATH, skipping")
		return
	}

	// Get listings that have images and need auditing
	rows, err := r.DB.Query(
		`SELECT id, sys_id, image, images FROM listings
		 WHERE (image IS NOT NULL OR images IS NOT NULL)
		 AND audit_images = false
		 AND status = 'accepted'
		 AND active = true
		 ORDER BY id ASC`,
	)
	if err != nil {
		log.Printf("[cron] AuditImages: query error: %v", err)
		return
	}
	defer rows.Close()

	type auditItem struct {
		ID     int
		SysID  string
		Image  string
		Images string
	}
	var items []auditItem
	for rows.Next() {
		var item auditItem
		var img, imgs sql.NullString
		if err := rows.Scan(&item.ID, &item.SysID, &img, &imgs); err != nil {
			log.Printf("[cron] AuditImages: scan error: %v", err)
			continue
		}
		if img.Valid {
			item.Image = img.String
		}
		if imgs.Valid {
			item.Images = imgs.String
		}
		if item.Image != "" || item.Images != "" {
			items = append(items, item)
		}
	}
	if err = rows.Err(); err != nil {
		log.Printf("[cron] AuditImages: rows error: %v", err)
		return
	}

	if len(items) == 0 {
		log.Println("[cron] AuditImages: no un-audited listings found")
		return
	}

	log.Printf("[cron] AuditImages: auditing %d listings...", len(items))

	for _, item := range items {
		// Build list of image files
		var images []string
		if item.Image != "" {
			images = append(images, item.Image)
		}
		if item.Images != "" {
			for _, f := range strings.Split(item.Images, ",") {
				f = strings.TrimSpace(f)
				if f != "" {
					images = append(images, f)
				}
			}
		}

		// Run kimi audit on each image
		allPassed := true
		for _, imgFile := range images {
			imgPath := filepath.Join(r.StaticDir, imgFile)
			if _, statErr := os.Stat(imgPath); os.IsNotExist(statErr) {
				log.Printf("[cron] AuditImages: image not found: %s", imgPath)
				continue
			}

			cmd := exec.Command(kimiPath, "audit", imgPath)
			output, runErr := cmd.CombinedOutput()
			if runErr != nil {
				log.Printf("[cron] AuditImages: kimi audit failed for %s: %v (output: %s)", imgPath, runErr, string(output))
				allPassed = false
				continue
			}

			result := strings.TrimSpace(string(output))
			if result != "pass" && result != "approved" {
				log.Printf("[cron] AuditImages: image %s failed audit: %s", imgFile, result)
				allPassed = false
			}
		}

		// Update audit_images flag
		_, updateErr := r.DB.Exec(
			`UPDATE listings SET audit_images = true, updated_at = NOW() WHERE id = $1`,
			item.ID,
		)
		if updateErr != nil {
			log.Printf("[cron] AuditImages: update error for listing %d: %v", item.ID, updateErr)
			continue
		}

		if allPassed {
			log.Printf("[cron] AuditImages: listing %d all images passed", item.ID)
		} else {
			log.Printf("[cron] AuditImages: listing %d some images failed audit (flagged)", item.ID)
		}
	}
}
