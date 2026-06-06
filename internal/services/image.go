package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"golang.org/x/image/draw"
)

// ImageService handles image upload, resizing, and media management.
type ImageService struct {
	DB         *sql.DB
	UploadDir  string // base upload directory (e.g., "uploads")
	ListingDir string // listing media directory (e.g., "uploads/listings")
}

// NewImageService creates a new ImageService.
func NewImageService(db *sql.DB, uploadDir string) *ImageService {
	return &ImageService{
		DB:         db,
		UploadDir:  uploadDir,
		ListingDir: filepath.Join(uploadDir, "listings"),
	}
}

// generateFilename creates a unique filename: {timestamp}_{16byte hex}_{original filename}
func generateFilename(original string) string {
	timestamp := time.Now().UnixMilli()
	hexBytes := make([]byte, 16)
	if _, err := rand.Read(hexBytes); err != nil {
		// fallback: use nanosecond timestamp
		return fmt.Sprintf("%d_%d_%s", timestamp, time.Now().UnixNano(), original)
	}
	hexStr := hex.EncodeToString(hexBytes)
	return fmt.Sprintf("%d_%s_%s", timestamp, hexStr, original)
}

// isSupportedImage checks if the file extension is a supported image type.
func isSupportedImage(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".gif":
		return true
	default:
		return false
	}
}

// isVideo checks if the file extension is a video type.
func isVideo(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".avi", ".mov", ".webm", ".mkv":
		return true
	default:
		return false
	}
}

// ensureDir creates a directory if it doesn't exist.
func ensureDir(path string) error {
	return os.MkdirAll(path, 0755)
}

// ProcessUploadedFile handles the main upload process for a listing image.
// It saves the original, creates resized versions (medium and thumb), and
// records the media in the media_manager table.
// Returns the relative path to the saved file.
func (s *ImageService) ProcessUploadedFile(ctx context.Context, file multipart.File, header *multipart.FileHeader, listingID int) (string, error) {
	// Read file extension
	ext := strings.ToLower(filepath.Ext(header.Filename))
	filename := generateFilename(header.Filename)

	// Determine target folders
	origDir := filepath.Join(s.ListingDir, "original_img")
	mediumDir := filepath.Join(s.ListingDir, "medium_img")
	thumbDir := filepath.Join(s.ListingDir, "thumb")
	videoDir := filepath.Join(s.ListingDir, "video")

	// Ensure directories exist
	for _, dir := range []string{origDir, mediumDir, thumbDir, videoDir} {
		if err := ensureDir(dir); err != nil {
			return "", fmt.Errorf("image: create dir %s: %w", dir, err)
		}
	}

	origPath := filepath.Join(origDir, filename)

	// Check if it's a video
	if isVideo(ext) {
		videoPath := filepath.Join(videoDir, filename)
		if err := s.saveVideo(file, videoPath); err != nil {
			return "", fmt.Errorf("image: save video: %w", err)
		}

		// Record in media_manager
		mediaURL := filepath.Join("listings", "video", filename)

		listingModel := models.NewListingModel(s.DB)
		listing, err := listingModel.GetByID(ctx, listingID)
		if err != nil {
			return mediaURL, fmt.Errorf("image: get listing: %w (media saved anyway)", err)
		}

		var responsableID *int
		if listing.ResponsableID != nil {
			responsableID = listing.ResponsableID
		}

		_, err = s.DB.ExecContext(ctx,
			`INSERT INTO media_manager (media_url, listing_id, user_id, status, to_audit)
			 VALUES ($1, $2, $3, 'active', false)`,
			mediaURL, listingID, responsableID,
		)
		if err != nil {
			slog.Error("image: record video media", "error", err)
		}

		return mediaURL, nil
	}

	// Save original
	if err := s.saveOriginal(file, origPath); err != nil {
		return "", fmt.Errorf("image: save original: %w", err)
	}

	// Resize to medium (1000px max width)
	mediumPath := filepath.Join(mediumDir, filename)
	if err := s.resizeTo(origPath, mediumPath, 1000); err != nil {
		slog.Error("image: medium resize warning", "error", err)
		// Copy original as fallback
		if copyErr := copyFile(origPath, mediumPath); copyErr != nil {
			return "", fmt.Errorf("image: medium fallback: %w", copyErr)
		}
	}

	// Resize to thumb (500px max width)
	thumbPath := filepath.Join(thumbDir, filename)
	if err := s.resizeTo(origPath, thumbPath, 500); err != nil {
		slog.Error("image: thumb resize warning", "error", err)
		if copyErr := copyFile(origPath, thumbPath); copyErr != nil {
			return "", fmt.Errorf("image: thumb fallback: %w", copyErr)
		}
	}

	// Record in media_manager
	mediaURL := filepath.Join("listings", "thumb", filename)
	listingModel := models.NewListingModel(s.DB)
	listing, err := listingModel.GetByID(ctx, listingID)
	if err != nil {
		return mediaURL, fmt.Errorf("image: get listing: %w (media saved anyway)", err)
	}

	var responsableID *int
	if listing.ResponsableID != nil {
		responsableID = listing.ResponsableID
	}

	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO media_manager (media_url, listing_id, user_id, status, to_audit)
		 VALUES ($1, $2, $3, 'pending', true)`,
		mediaURL, listingID, responsableID,
	)
	if err != nil {
		slog.Error("image: record media", "error", err)
	}

	return mediaURL, nil
}

// saveOriginal saves the uploaded file to the specified path.
func (s *ImageService) saveOriginal(file multipart.File, path string) error {
	dst, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	defer dst.Close()

	// Seek to beginning if the file was read before
	if seeker, ok := file.(io.Seeker); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			// Ignore seek errors
		}
	}

	if _, err := io.Copy(dst, file); err != nil {
		return fmt.Errorf("copy file: %w", err)
	}
	return nil
}

// saveVideo saves a video file to the specified path.
func (s *ImageService) saveVideo(file multipart.File, path string) error {
	dst, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create video file: %w", err)
	}
	defer dst.Close()

	if seeker, ok := file.(io.Seeker); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			// ignored
		}
	}

	if _, err := io.Copy(dst, file); err != nil {
		return fmt.Errorf("copy video: %w", err)
	}
	return nil
}

// resizeTo resizes an image file to fit within the given max width while
// maintaining aspect ratio. It saves the result to targetPath.
func (s *ImageService) resizeTo(srcPath, targetPath string, maxWidth int) error {
	// Open the source image
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer srcFile.Close()

	srcImg, format, err := image.Decode(srcFile)
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}

	bounds := srcImg.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	// Calculate new dimensions
	newWidth := width
	newHeight := height

	if width > maxWidth {
		ratio := float64(maxWidth) / float64(width)
		newWidth = maxWidth
		newHeight = int(float64(height) * ratio)
	}

	// Create a new RGBA image with the new dimensions
	dstImg := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))

	// Use the draw.CatmullRom interpolator for high-quality scaling
	draw.CatmullRom.Scale(dstImg, dstImg.Bounds(), srcImg, bounds, draw.Over, nil)

	// Create target file
	dstFile, err := os.Create(targetPath)
	if err != nil {
		return fmt.Errorf("create target: %w", err)
	}
	defer dstFile.Close()

	// Encode based on original format
	switch format {
	case "jpeg":
		return jpeg.Encode(dstFile, dstImg, &jpeg.Options{Quality: 85})
	case "png":
		return png.Encode(dstFile, dstImg)
	case "gif":
		return gif.Encode(dstFile, dstImg, nil)
	default:
		// Default to JPEG
		return jpeg.Encode(dstFile, dstImg, &jpeg.Options{Quality: 85})
	}
}

// DeleteListingMedia deletes all media files associated with a listing
// from the filesystem and the media_manager table.
func (s *ImageService) DeleteListingMedia(ctx context.Context, listingID int) error {
	// Fetch all media records for this listing
	rows, err := s.DB.QueryContext(ctx,
		`SELECT media_url FROM media_manager WHERE listing_id = $1`, listingID,
	)
	if err != nil {
		return fmt.Errorf("image: query media: %w", err)
	}
	defer rows.Close()

	var mediaURLs []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			slog.Error("image: scan media URL", "error", err)
			continue
		}
		mediaURLs = append(mediaURLs, url)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("image: iterate media: %w", err)
	}

	// Delete files from all 3 folders (original, medium, thumb)
	for _, mediaURL := range mediaURLs {
		// Determine paths for all variants
		baseName := filepath.Base(mediaURL)

		origPath := filepath.Join(s.ListingDir, "original_img", baseName)
		mediumPath := filepath.Join(s.ListingDir, "medium_img", baseName)
		thumbPath := filepath.Join(s.ListingDir, "thumb", baseName)
		videoPath := filepath.Join(s.ListingDir, "video", baseName)

		for _, path := range []string{origPath, mediumPath, thumbPath, videoPath} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				slog.Error("image: delete file error", "path", path, "error", err)
			}
		}
	}

	// Delete from media_manager
	_, err = s.DB.ExecContext(ctx, `DELETE FROM media_manager WHERE listing_id = $1`, listingID)
	if err != nil {
		return fmt.Errorf("image: delete media records: %w", err)
	}

	return nil
}

// DeleteOrphanMedia implements the Space Cleaning Manager logic.
// It removes media_manager records that are no longer referenced by any listing
// and deletes their associated files from disk.
func (s *ImageService) DeleteOrphanMedia(ctx context.Context) error {
	// Find media records belonging to deleted listings or with no listing reference
	rows, err := s.DB.QueryContext(ctx,
		`SELECT mm.id, mm.media_url FROM media_manager mm
		 LEFT JOIN listings l ON l.id = mm.listing_id
		 WHERE mm.listing_id IS NULL OR l.id IS NULL`,
	)
	if err != nil {
		return fmt.Errorf("image: query orphan media: %w", err)
	}
	defer rows.Close()

	type orphanRecord struct {
		ID       int
		MediaURL string
	}

	var orphans []orphanRecord
	for rows.Next() {
		var o orphanRecord
		if err := rows.Scan(&o.ID, &o.MediaURL); err != nil {
			slog.Error("image: scan orphan", "error", err)
			continue
		}
		orphans = append(orphans, o)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("image: iterate orphans: %w", err)
	}

	if len(orphans) == 0 {
		return nil
	}

	// Delete files from disk
	for _, o := range orphans {
		baseName := filepath.Base(o.MediaURL)

		origPath := filepath.Join(s.ListingDir, "original_img", baseName)
		mediumPath := filepath.Join(s.ListingDir, "medium_img", baseName)
		thumbPath := filepath.Join(s.ListingDir, "thumb", baseName)
		videoPath := filepath.Join(s.ListingDir, "video", baseName)

		for _, path := range []string{origPath, mediumPath, thumbPath, videoPath} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				slog.Error("image: delete orphan file error", "path", path, "error", err)
			}
		}
	}

	// Delete from media_manager
	ids := make([]interface{}, len(orphans))
	for i, o := range orphans {
		ids[i] = o.ID
	}

	placeholders := make([]string, len(orphans))
	for i := range orphans {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}

	_, err = s.DB.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM media_manager WHERE id IN (%s)`, strings.Join(placeholders, ",")),
		ids...,
	)
	if err != nil {
		return fmt.Errorf("image: delete orphan records: %w", err)
	}

	return nil
}

// copyFile copies a file from src to dst.
func copyFile(src, dst string) error {
	s, err := os.Open(src)
	if err != nil {
		return err
	}
	defer s.Close()

	d, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer d.Close()

	_, err = io.Copy(d, s)
	return err
}
