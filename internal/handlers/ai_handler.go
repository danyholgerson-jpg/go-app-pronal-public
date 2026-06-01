package handlers

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

// AIHandler handles AI suggestion and translation requests.
type AIHandler struct {
	DeepSeekAPIKey string
	PhpBaseURL     string
}

// SuggestResponse mirrors the PHP suggest_text.php JSON shape.
type SuggestResponse struct {
	Status      string `json:"status"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Message     string `json:"message,omitempty"`
}

// TranslateResponse mirrors the PHP translate_text.php JSON shape.
type TranslateResponse struct {
	Status             string `json:"status"`
	TitleEnglish       string `json:"title_english,omitempty"`
	DescriptionEnglish string `json:"description_english,omitempty"`
	TitleItalian       string `json:"title_italian,omitempty"`
	DescriptionItalian string `json:"description_italian,omitempty"`
	Message            string `json:"message,omitempty"`
}

// deepSeekMessage is a chat message for the DeepSeek API.
type deepSeekMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type deepSeekRequest struct {
	Model       string            `json:"model"`
	Messages    []deepSeekMessage `json:"messages"`
	MaxTokens   int               `json:"max_tokens"`
}

type deepSeekResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

const deepSeekEndpoint = "https://api.deepseek.com/chat/completions"

// Suggest generates an improved title and description via DeepSeek.
func (h *AIHandler) Suggest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if h.DeepSeekAPIKey == "" {
		json.NewEncoder(w).Encode(SuggestResponse{
			Status:  "error",
			Message: "AI service is not configured on the server.",
		})
		return
	}

	// Accept both multipart and url-encoded form data
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			json.NewEncoder(w).Encode(SuggestResponse{Status: "error", Message: "Bad request"})
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			json.NewEncoder(w).Encode(SuggestResponse{Status: "error", Message: "Bad request"})
			return
		}
	}

	title := strings.TrimSpace(r.FormValue("title"))
	description := strings.TrimSpace(r.FormValue("description"))

	if title == "" && description == "" {
		json.NewEncoder(w).Encode(SuggestResponse{
			Status:  "error",
			Message: "Please write a title and/or description first.",
		})
		return
	}

	titleLabel := "Original title:\n" + title
	if title == "" {
		titleLabel = "Original title: (not provided)"
	}
	descLabel := "Original description:\n" + description
	if description == "" {
		descLabel = "Original description: (not provided)"
	}

	systemPrompt := `You are an expert real estate copywriter for the Albanian market. The user provides a TITLE and DESCRIPTION of a property listing that may be in Albanian, English, or mixed. Your job is to improve the text — make the title more attractive and descriptive, and improve the description to be more compelling while keeping it factual and accurate. Preserve all factual information (price, rooms, area, location, features). Reply ONLY with a valid JSON object with exactly these keys: "improved_title" and "improved_description" (both strings). Do not include any other text before or after the JSON.`

	userPrompt := titleLabel + "\n\n" + descLabel + "\n\nRemember: respond only with JSON: {\"improved_title\": \"...\", \"improved_description\": \"...\"}"

	resp, err := h.callDeepSeek(systemPrompt, userPrompt, 1024)
	if err != nil {
		log.Printf("ai suggest: deepseek error: %v", err)
		json.NewEncoder(w).Encode(SuggestResponse{
			Status:  "error",
			Message: "Could not get a suggestion right now.",
		})
		return
	}

	// Parse JSON from response
	var result struct {
		ImprovedTitle       string `json:"improved_title"`
		ImprovedDescription string `json:"improved_description"`
	}
	if err := json.Unmarshal([]byte(resp), &result); err != nil {
		log.Printf("ai suggest: parse error: %v, raw: %s", err, resp)
		json.NewEncoder(w).Encode(SuggestResponse{
			Status:  "error",
			Message: "Could not understand suggestion response.",
		})
		return
	}

	json.NewEncoder(w).Encode(SuggestResponse{
		Status:      "success",
		Title:       result.ImprovedTitle,
		Description: result.ImprovedDescription,
	})
}

// Translate translates the Albanian title/description into English and Italian.
func (h *AIHandler) Translate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if h.DeepSeekAPIKey == "" {
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: "AI service is not configured on the server.",
		})
		return
	}

	// Accept both multipart and url-encoded form data
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			json.NewEncoder(w).Encode(TranslateResponse{Status: "error", Message: "Bad request"})
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			json.NewEncoder(w).Encode(TranslateResponse{Status: "error", Message: "Bad request"})
			return
		}
	}

	title := strings.TrimSpace(r.FormValue("title"))
	description := strings.TrimSpace(r.FormValue("description"))

	if title == "" && description == "" {
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: "Please write a title and/or description in Albanian first.",
		})
		return
	}

	systemPrompt := `You are a precise translator for real estate listings. The user provides the TITLE and DESCRIPTION of a property listing in Albanian. Your job is to translate them into clear, natural English and into Italian, preserving the meaning but NOT adding new information. Do NOT try to rewrite or improve marketing style; just provide good, faithful translations. IMPORTANT: Reply ONLY with a valid JSON object with exactly these keys: "title_english", "description_english", "title_italian", "description_italian" (all strings). Do not include any other text before or after the JSON. Preserve line breaks in descriptions.`

	userPrompt := "Translate the following Albanian listing into English and into Italian.\n\nTitle (Albanian):\n" + title + "\n\nDescription (Albanian):\n" + description + "\n\nRemember: respond only with JSON: {\"title_english\": \"...\", \"description_english\": \"...\", \"title_italian\": \"...\", \"description_italian\": \"...\"}"

	resp, err := h.callDeepSeek(systemPrompt, userPrompt, 1024)
	if err != nil {
		log.Printf("ai translate: deepseek error: %v", err)
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: "Could not get a translation right now.",
		})
		return
	}

	var result struct {
		TitleEnglish       string `json:"title_english"`
		DescriptionEnglish string `json:"description_english"`
		TitleItalian       string `json:"title_italian"`
		DescriptionItalian string `json:"description_italian"`
	}
	if err := json.Unmarshal([]byte(resp), &result); err != nil {
		log.Printf("ai translate: parse error: %v, raw: %s", err, resp)
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: "Could not understand translation response.",
		})
		return
	}

	json.NewEncoder(w).Encode(TranslateResponse{
		Status:             "success",
		TitleEnglish:       result.TitleEnglish,
		DescriptionEnglish: result.DescriptionEnglish,
		TitleItalian:       result.TitleItalian,
		DescriptionItalian: result.DescriptionItalian,
	})
}

// callDeepSeek sends a request to the DeepSeek API and returns the response content.
func (h *AIHandler) callDeepSeek(system, user string, maxTokens int) (string, error) {
	payload := deepSeekRequest{
		Model: "deepseek-chat",
		Messages: []deepSeekMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		MaxTokens: maxTokens,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", deepSeekEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.DeepSeekAPIKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var dsResp deepSeekResponse
	if err := json.Unmarshal(respBody, &dsResp); err != nil {
		return "", err
	}

	if len(dsResp.Choices) == 0 {
		return "", nil
	}

	return strings.TrimSpace(dsResp.Choices[0].Message.Content), nil
}

// AskReview reviews a pending listing via DeepSeek and updates its status.
func (h *AIHandler) AskReview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if h.DeepSeekAPIKey == "" {
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "AI review service is not configured."})
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		r.ParseForm()
	}

	listingID := r.FormValue("listing_id")
	if listingID == "" {
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Missing listing ID."})
		return
	}

	id, err := strconv.Atoi(listingID)
	if err != nil || id <= 0 {
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Invalid listing ID."})
		return
	}

	// Fetch listing data for review
	db := models.GetDB()
	var title, description, titleEn, descEn sql.NullString
	err = db.QueryRow(
		`SELECT title, description, title_english, description_english FROM listings WHERE id = $1 AND status = 'pending'`,
		id,
	).Scan(&title, &description, &titleEn, &descEn)
	if err != nil {
		log.Printf("ask review: fetch error: %v", err)
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Listing not found or not pending."})
		return
	}

	titleStr := ""
	if title.Valid {
		titleStr = title.String
	}
	descStr := ""
	if description.Valid {
		descStr = description.String
	}

	// Call DeepSeek for content moderation
	systemPrompt := `You are a content moderator. Reply with ONLY a valid JSON object with keys "pass" (boolean) and "reason" (string, required when pass is false). No other text.`

	userContent := `You are a content moderator for a real estate listings website. The following title and description may be in Albanian or English.

Rules: PASS only if the content is suitable for a real estate listing (sale/rent of property, apartments, houses, land). FAIL if it contains adult content, is offensive, or is clearly not related to real estate (e.g. spam, unrelated ads, illegal).

Title: ` + titleStr + `

Description: ` + descStr + `

Reply with ONLY a JSON object. Use exactly these keys: "pass" (boolean) and "reason" (short string, required when pass is false). Example pass: {"pass": true}. Example fail: {"pass": false, "reason": "offensive language"}.`

	resp, err := h.callDeepSeek(systemPrompt, userContent, 512)
	if err != nil {
		log.Printf("ask review: deepseek error: %v", err)
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Review service error."})
		return
	}

	var modResult struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason,omitempty"`
	}
	if err := json.Unmarshal([]byte(resp), &modResult); err != nil {
		log.Printf("ask review: parse error: %v, raw: %s", err, resp)
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Could not understand review response."})
		return
	}

	if modResult.Pass {
		_, dbErr := db.Exec(`UPDATE listings SET status = 'active', updated_at = NOW() WHERE id = $1`, id)
		if dbErr != nil {
			log.Printf("ask review: update error: %v", dbErr)
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Failed to update listing status."})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{
			"status":     "success",
			"message":    "Postimi u rishikua dhe u aktivua.",
			"new_status": "active",
		})
	} else {
		reason := modResult.Reason
		if reason == "" {
			reason = "Content does not meet our guidelines."
		}
		_, dbErr := db.Exec(`UPDATE listings SET status = 'rejected', reason_not_accepted = $1, updated_at = NOW() WHERE id = $2`, reason, id)
		if dbErr != nil {
			log.Printf("ask review: reject update error: %v", dbErr)
		}
		json.NewEncoder(w).Encode(map[string]string{
			"status":     "error",
			"message":    "Postimi u refuzua: " + reason,
			"new_status": "rejected",
		})
	}
}