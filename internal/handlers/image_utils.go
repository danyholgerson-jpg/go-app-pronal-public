package handlers

import (
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

// resizeAndSave resizes an image to fit within maxWidth while maintaining aspect ratio,
// then saves to targetPath. Supports JPEG, PNG, and GIF.
func resizeAndSave(srcPath, targetPath string, maxWidth int) error {
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer srcFile.Close()

	srcImg, format, err := image.Decode(srcFile)
	if err != nil {
		return fmt.Errorf("decode: %w", err)
	}

	bounds := srcImg.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	newWidth := width
	newHeight := height
	if width > maxWidth {
		ratio := float64(maxWidth) / float64(width)
		newWidth = maxWidth
		newHeight = int(float64(height) * ratio)
	}

	dstImg := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
	draw.CatmullRom.Scale(dstImg, dstImg.Bounds(), srcImg, bounds, draw.Over, nil)

	os.MkdirAll(filepath.Dir(targetPath), 0755)
	dstFile, err := os.Create(targetPath)
	if err != nil {
		return fmt.Errorf("create target: %w", err)
	}
	defer dstFile.Close()

	ext := strings.ToLower(filepath.Ext(targetPath))
	switch {
	case format == "jpeg" || ext == ".jpg" || ext == ".jpeg":
		return jpeg.Encode(dstFile, dstImg, &jpeg.Options{Quality: 85})
	case format == "png" || ext == ".png":
		return png.Encode(dstFile, dstImg)
	case format == "gif" || ext == ".gif":
		return gif.Encode(dstFile, dstImg, nil)
	default:
		return jpeg.Encode(dstFile, dstImg, &jpeg.Options{Quality: 85})
	}
}

// copyFile copies a file from src to dst. Used as fallback when resize fails.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
