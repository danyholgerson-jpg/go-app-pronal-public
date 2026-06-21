package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
)

// DeepSeekMessage represents a chat message in the DeepSeek API request.
type DeepSeekMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// DeepSeekRequest represents the request body for DeepSeek API.
type DeepSeekRequest struct {
	Model       string            `json:"model"`
	Messages    []DeepSeekMessage `json:"messages"`
	Temperature float64           `json:"temperature"`
	MaxTokens   int               `json:"max_tokens"`
}

// DeepSeekResponse represents the response from DeepSeek API.
type DeepSeekResponse struct {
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

// DeepSeekService handles AI-powered content moderation and translation.
type DeepSeekService struct {
	cfg *config.Config
}

// NewDeepSeekService creates a new DeepSeekService.
func NewDeepSeekService(cfg *config.Config) *DeepSeekService {
	return &DeepSeekService{cfg: cfg}
}

const deepseekAPIURL = "https://api.deepseek.com/chat/completions"

// callDeepSeek sends a request to the DeepSeek API and returns the response content.
func (s *DeepSeekService) callDeepSeek(systemPrompt, userPrompt string) (string, error) {
	reqBody := DeepSeekRequest{
		Model: "deepseek-chat",
		Messages: []DeepSeekMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0.3,
		MaxTokens:   2048,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("deepseek: marshal request: %w", err)
	}

	req, err := http.NewRequest("POST", deepseekAPIURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("deepseek: create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.cfg.DeepSeekAPIKey)

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("deepseek: http call: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("deepseek: read response: %w", err)
	}

	var apiResponse DeepSeekResponse
	if err := json.Unmarshal(respBody, &apiResponse); err != nil {
		return "", fmt.Errorf("deepseek: parse response: %w", err)
	}

	if apiResponse.Error != nil {
		return "", fmt.Errorf("deepseek: API error: %s (%s)", apiResponse.Error.Message, apiResponse.Error.Type)
	}

	if len(apiResponse.Choices) == 0 {
		return "", fmt.Errorf("deepseek: no choices in response")
	}

	return apiResponse.Choices[0].Message.Content, nil
}

// ModerateContent checks if the title and description contain inappropriate content.
// Returns (true, "", nil) if content passes moderation (is safe).
// Returns (false, reason, nil) if content fails moderation.
// Returns (false, "", error) on system errors.
func (s *DeepSeekService) ModerateContent(title, description string) (bool, string, error) {
	systemPrompt := `You are a content moderation assistant for a real estate platform called PronaAL. 
Your task is to check property listings for inappropriate content.
Inappropriate content includes: hate speech, profanity, explicit or adult content, 
discrimination, misleading information, spam, scams, or any illegal activity.

Respond ONLY with a JSON object in this exact format (no markdown, no backticks):
{"pass": true/false, "reason": "string"}

If the content is clean, set pass to true and reason to an empty string.
If the content is inappropriate, set pass to false and provide a clear reason in the language of the content.`

	userPrompt := fmt.Sprintf("Title: %s\n\nDescription: %s", title, description)

	response, err := s.callDeepSeek(systemPrompt, userPrompt)
	if err != nil {
		return false, "", fmt.Errorf("deepseek: moderate content: %w", err)
	}

	// Parse the JSON response
	var result struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}

	if err := json.Unmarshal([]byte(response), &result); err != nil {
		// Try to find JSON object in the response (in case of extra text)
		jsonStr := extractJSON(response)
		if jsonStr == "" {
			return false, "", fmt.Errorf("deepseek: parse moderation result: %w (response: %s)", err, response)
		}
		if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
			return false, "", fmt.Errorf("deepseek: parse extracted JSON: %w (json: %s)", err, jsonStr)
		}
	}

	return result.Pass, result.Reason, nil
}

// TranslateContent translates a listing title and description from the
// source language to the other two supported languages (Albanian, English, Italian).
func (s *DeepSeekService) TranslateContent(title, description, sourceLang string) (titleEn, descEn, titleIt, descIt string, err error) {
	langName := "Albanian"
	if sourceLang == "en" {
		langName = "English"
	} else if sourceLang == "it" {
		langName = "Italian"
	}

	systemPrompt := fmt.Sprintf(`You are a translator for a real estate platform called PronaAL.
Translate the given real estate listing title and description from %s to the other two languages (Albanian, English, Italian).
Do NOT translate into %[1]s — just echo the original for that language.
Keep the translations natural and appropriate for a real estate context.

Respond ONLY with a JSON object in this exact format (no markdown, no backticks):
{
  "title_en": "...",
  "description_en": "...",
  "title_it": "...",
  "description_it": "..."
}

If the input is already in English, translate to Albanian and Italian.
If the input is already in Italian, translate to Albanian and English.`, langName)

	userPrompt := fmt.Sprintf("Title: %s\n\nDescription: %s", title, description)

	response, err := s.callDeepSeek(systemPrompt, userPrompt)
	if err != nil {
		return "", "", "", "", fmt.Errorf("deepseek: translate content: %w", err)
	}

	var result struct {
		TitleEn       string `json:"title_en"`
		DescriptionEn string `json:"description_en"`
		TitleIt       string `json:"title_it"`
		DescriptionIt string `json:"description_it"`
	}

	if err := json.Unmarshal([]byte(response), &result); err != nil {
		jsonStr := extractJSON(response)
		if jsonStr == "" {
			return "", "", "", "", fmt.Errorf("deepseek: parse translation: %w (response: %s)", err, response)
		}
		if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
			return "", "", "", "", fmt.Errorf("deepseek: parse extracted JSON: %w (json: %s)", err, jsonStr)
		}
	}

	return result.TitleEn, result.DescriptionEn, result.TitleIt, result.DescriptionIt, nil
}

// extractJSON attempts to find a JSON object ({...}) in a string that may
// contain extra text (markdown, backticks, etc.).
func extractJSON(s string) string {
	startIdx := -1
	depth := 0
	for i, ch := range s {
		if ch == '{' {
			if startIdx == -1 {
				startIdx = i
			}
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 && startIdx != -1 {
				return s[startIdx : i+1]
			}
		}
	}
	return ""
}
