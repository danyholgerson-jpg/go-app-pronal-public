package worker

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
)

// ImageAuditPayload is the payload for an image audit job.
type ImageAuditPayload struct {
	ListingID int `json:"listing_id"`
}

// PropertySyncPayload is the payload for a property sync job.
type PropertySyncPayload struct{}

// HandleImageAudit returns a handler that audits images for a listing via Kimi Vision.
// Uses the same logic as the existing cron job and ai_handler.
func HandleImageAudit(db *sql.DB, kimiAPIKey, kimiVisionModel, imagesBasePath string) HandlerFunc {
	return func(ctx context.Context, job *Job) error {
		var p ImageAuditPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return fmt.Errorf("image audit: decode payload: %w", err)
		}

		slog.Info("worker: auditing images for listing", "listing_id", p.ListingID)

		// Fetch media rows for this listing
		rows, err := db.QueryContext(ctx,
			`SELECT id, media_url FROM media_manager
			 WHERE listing_id = $1 AND audit_status IS NULL AND to_audit = true AND avatar = false
			 AND media_url LIKE 'media/img/%'
			 AND (status IS NULL OR status != 'to_be_deleted')
			 ORDER BY id`, p.ListingID)
		if err != nil {
			return fmt.Errorf("image audit: query: %w", err)
		}
		defer rows.Close()

		type mediaItem struct {
			ID       int
			MediaURL string
		}
		var items []mediaItem
		for rows.Next() {
			var mi mediaItem
			if err := rows.Scan(&mi.ID, &mi.MediaURL); err != nil {
				slog.Error("image audit: scan error", "error", err)
				continue
			}
			items = append(items, mi)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("image audit: rows: %w", err)
		}

		if len(items) == 0 {
			db.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, p.ListingID)
			slog.Info("image audit: no images to audit", "listing_id", p.ListingID)
			return nil
		}

		basePath := imagesBasePath
		if basePath == "" {
			basePath = "/var/www/html/pronal"
		}

		allPassed := true
		for _, item := range items {
			thumbURL := strings.Replace(item.MediaURL, "media/img/original_img/", "media/img/thumb/", 1)
			filePath := filepath.Join(basePath, thumbURL)

			result, apiErr := callKimiVision(filePath, kimiAPIKey, kimiVisionModel)
			if apiErr != nil {
				slog.Error("image audit: API error", "media_id", item.ID, "error", apiErr)
				reason := fmt.Sprintf("API error: %v", apiErr)
				if len(reason) > 512 {
					reason = reason[:512]
				}
				db.ExecContext(ctx, `UPDATE media_manager SET audit_status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
					reason, item.ID)
				allPassed = false
				continue
			}

			if !result.Pass {
				reason := result.Reason
				if reason == "" {
					reason = "Content not suitable"
				}
				if len(reason) > 512 {
					reason = reason[:512]
				}
				slog.Info("image audit: media FAIL", "media_id", item.ID, "reason", reason)
				db.ExecContext(ctx, `UPDATE media_manager SET audit_status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
					reason, item.ID)
				allPassed = false
			} else {
				slog.Info("image audit: media pass", "media_id", item.ID)
				db.ExecContext(ctx, `UPDATE media_manager SET audit_status = 'approved', status = 'active', to_audit = false WHERE id = $1`, item.ID)
			}
		}

		if allPassed {
			db.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, p.ListingID)
			slog.Info("image audit: all passed", "listing_id", p.ListingID)
		} else {
			// Listing is already active — keep audit_images=true so cron re-audits failed images
			slog.Warn("image audit: some images failed, audit_images kept true for re-audit", "listing_id", p.ListingID)
		}

		return nil
	}
}

// callKimiVision sends one image to Kimi (Moonshot) for content moderation.
// Mirrors the same logic from ai_handler.go and runner.go.
func callKimiVision(imagePath, apiKey, model string) (*kimiVisionResult, error) {
	if apiKey == "" {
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
		"model": model,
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
	req.Header.Set("Authorization", "Bearer "+apiKey)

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

// kimiVisionResult holds the parsed Kimi moderation response.
type kimiVisionResult struct {
	Pass   bool   `json:"pass"`
	Reason string `json:"reason,omitempty"`
}

// min returns the smaller of a and b.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// HandlePropertySync returns a handler that exports sys_properties to a JSON file.
func HandlePropertySync(db *sql.DB, propertiesDir string) HandlerFunc {
	return func(ctx context.Context, job *Job) error {
		slog.Info("worker: syncing properties")

		rows, err := db.QueryContext(ctx, `SELECT key, value, lang, created_at FROM sys_properties`)
		if err != nil {
			return fmt.Errorf("property sync: query: %w", err)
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
				slog.Error("property sync: scan error", "error", err)
				continue
			}
			if createdAt.Valid {
				p.CreatedAt = createdAt.Time.Format(time.RFC3339)
			}
			properties = append(properties, p)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("property sync: rows: %w", err)
		}

		if len(properties) == 0 {
			slog.Info("property sync: no properties to export")
			return nil
		}

		if err := os.MkdirAll(propertiesDir, 0755); err != nil {
			return fmt.Errorf("property sync: mkdir: %w", err)
		}

		jsonFile := filepath.Join(propertiesDir, "sys_properties.json")
		data, err := json.MarshalIndent(properties, "", "  ")
		if err != nil {
			return fmt.Errorf("property sync: marshal: %w", err)
		}
		if err := os.WriteFile(jsonFile, data, 0644); err != nil {
			return fmt.Errorf("property sync: write: %w", err)
		}

		slog.Info("property sync: exported", "count", len(properties), "path", jsonFile)
		return nil
	}
}
