package services

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
)

// KimiMessage represents a message in the Kimi/Moonshot API request.
type KimiMessage struct {
	Role    string        `json:"role"`
	Content []ContentPart `json:"content"`
}

// ContentPart represents either text or image content in a message.
type ContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

// KimiRequest represents the request body for Kimi/Moonshot API.
type KimiRequest struct {
	Model       string        `json:"model"`
	Messages    []KimiMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens"`
}

// KimiResponse represents the response from Kimi/Moonshot API.
type KimiResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// KimiService handles image auditing via Kimi/Moonshot vision API.
type KimiService struct {
	cfg        *config.Config
	uploadBase string // base path for uploaded files (to locate thumbnails)
}

// NewKimiService creates a new KimiService.
func NewKimiService(cfg *config.Config, uploadBase string) *KimiService {
	return &KimiService{
		cfg:        cfg,
		uploadBase: uploadBase,
	}
}

const kimiAPIURL = "https://api.moonshot.ai/v1/chat/completions"

// imageToBase64 reads an image file and returns its base64-encoded data URL.
func (s *KimiService) imageToBase64(imagePath string) (string, error) {
	data, err := os.ReadFile(imagePath)
	if err != nil {
		return "", fmt.Errorf("kimi: read image: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(imagePath))
	var mimeType string
	switch ext {
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".png":
		mimeType = "image/png"
	case ".gif":
		mimeType = "image/gif"
	case ".webp":
		mimeType = "image/webp"
	default:
		mimeType = "image/jpeg"
	}

	encoded := base64.StdEncoding.EncodeToString(data)
	return fmt.Sprintf("data:%s;base64,%s", mimeType, encoded), nil
}

// callKimi sends a request to the Kimi/Moonshot API and returns the response content.
func (s *KimiService) callKimi(messages []KimiMessage) (string, error) {
	reqBody := KimiRequest{
		Model:       "moonshot-v1-8k-vision-preview",
		Messages:    messages,
		Temperature: 0.3,
		MaxTokens:   1024,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("kimi: marshal request: %w", err)
	}

	req, err := http.NewRequest("POST", kimiAPIURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("kimi: create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.cfg.KimiAPIKey)

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("kimi: http call: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("kimi: read response: %w", err)
	}

	var apiResponse KimiResponse
	if err := json.Unmarshal(respBody, &apiResponse); err != nil {
		return "", fmt.Errorf("kimi: parse response: %w", err)
	}

	if apiResponse.Error != nil {
		return "", fmt.Errorf("kimi: API error: %s (%s)", apiResponse.Error.Message, apiResponse.Error.Type)
	}

	if len(apiResponse.Choices) == 0 {
		return "", fmt.Errorf("kimi: no choices in response")
	}

	return apiResponse.Choices[0].Message.Content, nil
}

// AuditImage audits a single image for appropriate content using Kimi vision API.
// It uses the thumbnail version of the image for cost optimization.
// imagePath is the relative path to the original image (e.g., "listings/original_img/file.jpg").
// The method will look for the thumbnail version first.
//
// Returns:
//   - (true, "", nil) if the image passes audit (is appropriate)
//   - (false, reason, nil) if the image fails audit
//   - (false, "", error) on system errors
func (s *KimiService) AuditImage(imagePath string) (bool, string, error) {
	// Determine the thumbnail path (cost optimization: use thumb instead of original)
	thumbPath := imagePath
	if strings.Contains(imagePath, "original_img") {
		thumbPath = strings.Replace(imagePath, "original_img", "thumb", 1)
	} else if !strings.Contains(imagePath, "thumb") && !strings.Contains(imagePath, "medium_img") {
		// Try building thumb path from the base name
		baseName := filepath.Base(imagePath)
		thumbPath = filepath.Join(s.uploadBase, "listings", "thumb", baseName)
	} else if strings.Contains(imagePath, "medium_img") {
		thumbPath = strings.Replace(imagePath, "medium_img", "thumb", 1)
	}

	// Try thumb first, fall back to original
	var finalPath string
	if _, err := os.Stat(filepath.Join(s.uploadBase, thumbPath)); err == nil {
		finalPath = filepath.Join(s.uploadBase, thumbPath)
	} else {
		// Fall back to the provided path
		finalPath = filepath.Join(s.uploadBase, imagePath)
		// Check if absolute path
		if filepath.IsAbs(imagePath) {
			finalPath = imagePath
		}
	}

	// Verify file exists
	if _, err := os.Stat(finalPath); os.IsNotExist(err) {
		return false, "", fmt.Errorf("kimi: image not found: %s", finalPath)
	}

	// Encode image to base64
	base64Image, err := s.imageToBase64(finalPath)
	if err != nil {
		return false, "", fmt.Errorf("kimi: encode image: %w", err)
	}

	systemPrompt := `You are an image moderation assistant for a real estate platform called PronaAL.
Your task is to check property listing images for inappropriate content.
Inappropriate content includes: nudity, explicit or adult content, violence, gore,
hate symbols, discrimination, offensive gestures, text or symbols promoting illegal activity,
or any content that would be inappropriate for a real estate platform.

A clean real estate image should show: property interiors, exteriors, rooms, building views,
neighborhoods, floor plans, or similar real estate content.

Respond ONLY with a JSON object in this exact format (no markdown, no backticks):
{"pass": true/false, "reason": "string"}

If the image is appropriate for a real estate platform, set pass to true and reason to empty string.
If the image contains inappropriate content, set pass to false and provide a clear reason.`

	messages := []KimiMessage{
		{
			Role: "system",
			Content: []ContentPart{
				{Type: "text", Text: systemPrompt},
			},
		},
		{
			Role: "user",
			Content: []ContentPart{
				{Type: "text", Text: "Please review this property image for appropriate content."},
				{
					Type: "image_url",
					ImageURL: &struct {
						URL string `json:"url"`
					}{URL: base64Image},
				},
			},
		},
	}

	response, err := s.callKimi(messages)
	if err != nil {
		return false, "", fmt.Errorf("kimi: audit image: %w", err)
	}

	// Parse the JSON response
	var result struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}

	if err := json.Unmarshal([]byte(response), &result); err != nil {
		jsonStr := extractJSON(response)
		if jsonStr == "" {
			return false, "", fmt.Errorf("kimi: parse audit result: %w (response: %s)", err, response)
		}
		if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
			return false, "", fmt.Errorf("kimi: parse extracted JSON: %w (json: %s)", err, jsonStr)
		}
	}

	return result.Pass, result.Reason, nil
}
