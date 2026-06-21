package handlers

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
	"strconv"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// AIHandler handles AI suggestion and translation requests.
type AIHandler struct {
	DeepSeekAPIKey  string
	KimiAPIKey      string
	KimiVisionModel string
	PhpBaseURL      string
	ImagesBasePath  string
	AppURL          string
	EmailService    *services.EmailService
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
	TitleAlbanian      string `json:"title_albanian,omitempty"`
	DescriptionAlbanian string `json:"description_albanian,omitempty"`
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
	Model     string            `json:"model"`
	Messages  []deepSeekMessage `json:"messages"`
	MaxTokens int               `json:"max_tokens"`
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
	lang := strings.TrimSpace(r.FormValue("lang"))
	if lang == "" {
		lang = "sq"
	}

	if title == "" && description == "" {
		json.NewEncoder(w).Encode(SuggestResponse{
			Status:  "error",
			Message: "Please write a title and/or description first.",
		})
		return
	}

	titleLabel := ""
	descLabel := ""
	switch lang {
	case "en":
		titleLabel = "Original title:\n" + title
		if title == "" {
			titleLabel = "Original title: (not provided)"
		}
		descLabel = "Original description:\n" + description
		if description == "" {
			descLabel = "Original description: (not provided)"
		}
	case "it":
		titleLabel = "Titolo originale:\n" + title
		if title == "" {
			titleLabel = "Titolo originale: (non fornito)"
		}
		descLabel = "Descrizione originale:\n" + description
		if description == "" {
			descLabel = "Descrizione originale: (non fornita)"
		}
	default:
		titleLabel = "Titulli origjinal:\n" + title
		if title == "" {
			titleLabel = "Titulli origjinal: (nuk u dha)"
		}
		descLabel = "Përshkrimi origjinal:\n" + description
		if description == "" {
			descLabel = "Përshkrimi origjinal: (nuk u dha)"
		}
	}

	systemPrompt := ""
	switch lang {
	case "en":
		systemPrompt = `You are an expert real estate copywriter for the Albanian market. The user provides a TITLE and DESCRIPTION of a property listing in English. Your job is to improve the text — make the title more attractive and descriptive, and improve the description to be more compelling while keeping it factual and accurate. Preserve all factual information (price, rooms, area, location, features). Reply ONLY with a valid JSON object with exactly these keys: "improved_title" and "improved_description" (both strings). Do not include any other text before or after the JSON.`
	case "it":
		systemPrompt = `Sei un copywriter esperto di immobili per il mercato albanese. L'utente fornisce un TITOLO e una DESCRIZIONE di un annuncio immobiliare in Italiano. Il tuo compito è migliorare il testo — rendere il titolo più accattivante e descrittivo, e migliorare la descrizione per renderla più convincente mantenendo i fatti accurati. Mantieni tutte le informazioni fattuali (prezzo, stanze, superficie, posizione, caratteristiche). Rispondi SOLO con un oggetto JSON valido con esattamente queste chiavi: "improved_title" e "improved_description" (entrambe stringhe). Non includere altro testo prima o dopo il JSON.`
	default:
		systemPrompt = `Ju jeni një shkrimtar ekspert i pasurive të paluajtshme për tregun shqiptar. Përdoruesi ofron një TITULL dhe PËRSHKRIM të një prone në Shqip. Detyra juaj është të përmirësoni tekstin — bëni titullin më tërheqës dhe përshkrues, dhe përmirësoni përshkrimin për ta bërë më bindës duke ruajtur saktësinë faktike. Ruani të gjitha informacionet faktike (çmimi, dhomat, sipërfaqja, vendndodhja, karakteristikat). Përgjigjuni VETËM me një objekt JSON të vlefshëm me këto çelësa: "improved_title" dhe "improved_description" (të dyja vargje). Mos përfshini asnjë tekst tjetër para ose pas JSON.`
	}

	userPrompt := ""
	switch lang {
	case "en":
		userPrompt = titleLabel + "\n\n" + descLabel + "\n\nRemember: respond only with JSON: {\"improved_title\": \"...\", \"improved_description\": \"...\"}"
	case "it":
		userPrompt = titleLabel + "\n\n" + descLabel + "\n\nRicorda: rispondi solo con JSON: {\"improved_title\": \"...\", \"improved_description\": \"...\"}"
	default:
		userPrompt = titleLabel + "\n\n" + descLabel + "\n\nMos harroni: përgjigjuni vetëm me JSON: {\"improved_title\": \"...\", \"improved_description\": \"...\"}"
	}

	resp, err := h.callDeepSeek(systemPrompt, userPrompt, 1024)
	if err != nil {
		slog.Error("ai suggest: deepseek error", "error", err)
		json.NewEncoder(w).Encode(SuggestResponse{
			Status:  "error",
			Message: "Could not get a suggestion right now.",
		})
		return
	}

	var result struct {
		ImprovedTitle       string `json:"improved_title"`
		ImprovedDescription string `json:"improved_description"`
	}
	if err := json.Unmarshal([]byte(resp), &result); err != nil {
		slog.Error("ai suggest: parse error", "error", err, "raw", resp)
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

	sourceLang := r.FormValue("source_lang")
	if sourceLang == "" {
		sourceLang = "sq" // backward compatibility
	}

	title := strings.TrimSpace(r.FormValue("title"))
	description := strings.TrimSpace(r.FormValue("description"))

	if title == "" && description == "" {
		msg := "Please write a title and/or description first."
		if sourceLang == "sq" {
			msg = "Shkruani fillimisht titullin dhe/ose përshkrimin."
		} else if sourceLang == "it" {
			msg = "Scrivi prima un titolo e/o una descrizione."
		}
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: msg,
		})
		return
	}

	// Build language names
	systemPrompt := ""
	userPrompt := ""
	switch sourceLang {
	case "en":
		systemPrompt = `You are a precise translator for real estate listings. The user provides the TITLE and DESCRIPTION in English. Your job is to translate them into Albanian and Italian. Preserve the meaning but do NOT add new information. IMPORTANT: Reply ONLY with a valid JSON object with exactly these keys: "title_albanian", "description_albanian", "title_english", "description_english", "title_italian", "description_italian" (all strings). Do not include any other text before or after the JSON. Preserve line breaks in descriptions.`
		userPrompt = fmt.Sprintf("Translate the following English listing into Albanian and Italian.\n\nTitle (English):\n%s\n\nDescription (English):\n%s\n\nRemember: respond only with JSON.", title, description)
	case "it":
		systemPrompt = `Sei un traduttore preciso per annunci immobiliari. L'utente fornisce il TITOLO e la DESCRIZIONE in Italiano. Il tuo compito è tradurli in Albanese e Inglese. Mantieni il significato ma NON aggiungere nuove informazioni. IMPORTANTE: Rispondi SOLO con un oggetto JSON valido con esattamente queste chiavi: "title_albanian", "description_albanian", "title_english", "description_english", "title_italian", "description_italian" (tutte stringhe). Non includere altro testo prima o dopo il JSON. Mantieni le interruzioni di riga nelle descrizioni.`
		userPrompt = fmt.Sprintf("Traduci il seguente annuncio in Italiano in Albanese e Inglese.\n\nTitolo (Italiano):\n%s\n\nDescrizione (Italiano):\n%s\n\nRicorda: rispondi solo con JSON.", title, description)
	default:
		systemPrompt = `Ju jeni një përkthyes i saktë për listimet e pasurive të paluajtshme. Përdoruesi ofron TITULLIN dhe PËRSHKRIMIN në Shqip. Detyra juaj është t'i përktheni ato në Anglisht dhe Italianisht. Ruani kuptimin por MOS shtoni informacione të reja. E RËNDËSISHME: Përgjigjuni VETËM me një objekt JSON të vlefshëm me saktësisht këta çelësa: "title_albanian", "description_albanian", "title_english", "description_english", "title_italian", "description_italian" (të gjitha vargje). Mos përfshini asnjë tekst tjetër para ose pas JSON. Ruani ndarjet e rreshtave në përshkrime.`
		userPrompt = fmt.Sprintf("Përktheni listimin e mëposhtëm në Shqip në Anglisht dhe Italianisht.\n\nTitulli (Shqip):\n%s\n\nPërshkrimi (Shqip):\n%s\n\nMos harroni: përgjigjuni vetëm me JSON.", title, description)
	}

	resp, err := h.callDeepSeek(systemPrompt, userPrompt, 1024)
	if err != nil {
		slog.Error("ai translate: deepseek error", "error", err)
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: "Could not get a translation right now.",
		})
		return
	}

	var result struct {
		TitleAlbanian       string `json:"title_albanian"`
		DescriptionAlbanian string `json:"description_albanian"`
		TitleEnglish        string `json:"title_english"`
		DescriptionEnglish  string `json:"description_english"`
		TitleItalian        string `json:"title_italian"`
		DescriptionItalian  string `json:"description_italian"`
	}
	if err := json.Unmarshal([]byte(resp), &result); err != nil {
		slog.Error("ai translate: parse error", "error", err, "raw", resp)
		json.NewEncoder(w).Encode(TranslateResponse{
			Status:  "error",
			Message: "Could not understand translation response.",
		})
		return
	}

	json.NewEncoder(w).Encode(TranslateResponse{
		Status:              "success",
		TitleAlbanian:       result.TitleAlbanian,
		DescriptionAlbanian: result.DescriptionAlbanian,
		TitleEnglish:        result.TitleEnglish,
		DescriptionEnglish:  result.DescriptionEnglish,
		TitleItalian:        result.TitleItalian,
		DescriptionItalian:  result.DescriptionItalian,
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

	db := models.GetDB()
	var title, description, titleEn, descEn sql.NullString
	var responsableID sql.NullInt64
	var pendingCredits int
	err = db.QueryRowContext(r.Context(),
		`SELECT title, description, title_english, description_english, responsable_id, pending_credits FROM listings WHERE id = $1 AND status = 'pending'`,
		id,
	).Scan(&title, &description, &titleEn, &descEn, &responsableID, &pendingCredits)
	if err != nil {
		slog.Error("ask review: fetch error", "error", err)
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

	// Determine if the current user or their agency owns this, and get agency/balance info
	uid := middleware.GetUserID(r)
	if uid == 0 {
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Not authenticated."})
		return
	}

	// Check if user has access to this listing
	responsableIDInt := 0
	if responsableID.Valid {
		responsableIDInt = int(responsableID.Int64)
	}
	if responsableIDInt != uid {
		// Check if user is agency manager for this listing
		var isManager bool
		db.QueryRowContext(r.Context(),
			`SELECT 1 FROM agencies a
			 JOIN "groups" g ON g.agency_id = a.id
			 JOIN group_members gm ON gm.group_id = g.id AND gm.status = 'active'
			 WHERE a.agency_manager_id = $1 AND gm.user_id = $2
			 LIMIT 1`, uid, responsableIDInt,
		).Scan(&isManager)
		if !isManager {
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "You can only request review for your own listings or your agency listings."})
			return
		}
	}

	// Determine agency credits
	useAgencyCredits := false
	var agencyID *int
	var agencyIdVal int
	err = db.QueryRowContext(r.Context(),
		`SELECT g.agency_id FROM group_members gm
		 JOIN "groups" g ON g.id = gm.group_id
		 WHERE gm.user_id = $1 AND g.is_agency = true AND (gm.status = 'active')
		 LIMIT 1`, uid,
	).Scan(&agencyIdVal)
	if err == nil {
		useAgencyCredits = true
		agencyID = &agencyIdVal
	}

	askReviewCost := 1

	// Deduct 1 credit FIRST (like PHP)
	creditDeducted := false
	creditSvc := services.NewCreditService(db)
	if useAgencyCredits && agencyID != nil {
		if ok, deductErr := creditSvc.UseCredits(&uid, agencyID, askReviewCost, "use_ask_review", &id); deductErr != nil {
			slog.Error("ask review: deduct agency credit error", "error", deductErr)
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Could not deduct credit."})
			return
		} else if !ok {
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Not enough credits. Ask Review uses 1 credit."})
			return
		}
	} else {
		if ok, deductErr := creditSvc.UseCredits(&uid, nil, askReviewCost, "use_ask_review", &id); deductErr != nil {
			slog.Error("ask review: deduct user credit error", "error", deductErr)
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Could not deduct credit."})
			return
		} else if !ok {
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": "Not enough credits. Ask Review uses 1 credit."})
			return
		}
	}
	creditDeducted = true

	// Refund helper
	refundAskReviewCredit := func() {
		if !creditDeducted {
			return
		}
		if useAgencyCredits && agencyID != nil {
			creditSvc.AddCredits(&uid, agencyID, askReviewCost, "refund_ask_review", &id)
		} else {
			creditSvc.AddCredits(&uid, nil, askReviewCost, "refund_ask_review", &id)
		}
		creditDeducted = false
	}

	// Helper to return error with refund
	sendError := func(message string) {
		if creditDeducted {
			refundAskReviewCredit()
		}
		json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": message})
	}

	// Call DeepSeek for content moderation
	systemPrompt := `You are a content moderator. Reply with ONLY a valid JSON object with keys "pass" (boolean) and "reason" (string, required when pass is false). No other text.`

	userContent := `You are a content moderator for a real estate listings website. The following title and description may be in Albanian or English.

Rules: PASS only if the content is suitable for a real estate listing (sale/rent of property, apartments, houses, land). FAIL if it contains adult content, is offensive, or is clearly not related to real estate (e.g. spam, unrelated ads, illegal).

Title: ` + titleStr + `

Description: ` + descStr + `

Reply with ONLY a JSON object. Use exactly these keys: "pass" (boolean) and "reason" (string, required when pass is false). Example pass: {"pass": true}. Example fail: {"pass": false, "reason": "offensive language"}.`

	resp, err := h.callDeepSeek(systemPrompt, userContent, 512)
	if err != nil {
		slog.Error("ask review: deepseek error", "error", err)
		sendError("Review service error.")
		return
	}

	var modResult struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason,omitempty"`
	}
	if err := json.Unmarshal([]byte(resp), &modResult); err != nil {
		slog.Error("ask review: parse error", "error", err, "raw", resp)
		sendError("Could not understand review response.")
		return
	}

	if !modResult.Pass {
		// Content did not pass moderation → refund pending_credits
		reason := modResult.Reason
		if reason == "" {
			reason = "Content does not meet our guidelines."
		}

		// Refund pending_credits (like PHP immediate_review.php)
		if pendingCredits > 0 && responsableIDInt > 0 {
			// Determine if the listing owner is in an agency
			var ownerAgencyID *int
			var ownerAgencyIdVal int
			err := db.QueryRowContext(r.Context(),
				`SELECT g.agency_id FROM group_members gm
				 JOIN "groups" g ON g.id = gm.group_id
				 WHERE gm.user_id = $1 AND g.is_agency = true AND (gm.status = 'active')
				 LIMIT 1`, responsableIDInt,
			).Scan(&ownerAgencyIdVal)
			if err == nil {
				ownerAgencyID = &ownerAgencyIdVal
			}

			if ownerAgencyID != nil {
				creditSvc.AddCredits(&responsableIDInt, ownerAgencyID, pendingCredits, "refund_non_accepted", &id)
			} else {
				creditSvc.AddCredits(&responsableIDInt, nil, pendingCredits, "refund_non_accepted", &id)
			}
		}

		_, dbErr := db.ExecContext(r.Context(), `UPDATE listings SET status = 'non_accepted', pending_credits = 0, reason_not_accepted = $1, updated_at = NOW() WHERE id = $2`, reason, id)  /* ref: migration 014_fix_status_check_constraints */
		if dbErr != nil {
			slog.Error("ask review: reject update error", "error", dbErr)
		}
		json.NewEncoder(w).Encode(map[string]string{
			"status":     "error",
			"message":    "Postimi u rishikua dhe nuk u pranua. 1 kredi u zbrit. Kreditë për postimin u rimbursuan.",
			"new_status": "non_accepted",
		})
		h.sendReviewEmail(id, "non_accepted", reason)
		return
	}

	if modResult.Pass {
		// Text moderation passed — now audit images via Kimi if available
		allImagesPassed := true
		if h.KimiAPIKey != "" {
			allImagesPassed = h.auditImagesForListing(r.Context(), db, id)
		}

		if allImagesPassed {
			// Success: set pending_credits = 0 (credits consumed), status = active
			validFrom := time.Now().Format("2006-01-02")
			validUntil := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
			_, dbErr := db.ExecContext(r.Context(), `UPDATE listings SET status = 'active', pending_credits = 0, audit_images = false, valid_from = $1, valid_until = $2, subscription_valid_until = $2, updated_at = NOW() WHERE id = $3`, validFrom, validUntil, id)
			if dbErr != nil {
				slog.Error("ask review: update error", "error", dbErr)
				sendError("Failed to update listing status.")
				return
			}
			json.NewEncoder(w).Encode(map[string]string{
				"status":     "success",
				"message":    "Postimi u rishikua dhe u aktivua.",
				"new_status": "active",
			})
			h.sendReviewEmail(id, "accepted", "")
		} else {
			// Image audit failed: activate the listing but keep audit_images=true for re-audit
			validFrom := time.Now().Format("2006-01-02")
			validUntil := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
			_, dbErr := db.ExecContext(r.Context(), `UPDATE listings SET status = 'active', pending_credits = 0, valid_from = $1, valid_until = $2, subscription_valid_until = $2, updated_at = NOW() WHERE id = $3`, validFrom, validUntil, id)
			if dbErr != nil {
				slog.Error("ask review: update error", "error", dbErr)
				sendError("Failed to update listing status.")
				return
			}

			json.NewEncoder(w).Encode(map[string]string{
				"status":     "success",
				"message":    "Postimi u aktivua. Disa imazhe u refuzuan — mund t'i hiqni dhe të ngarkoni të reja.",
				"new_status": "active",
			})
			h.sendReviewEmail(id, "accepted", "Some images failed moderation and were removed.")
		}
	}
}

// kimiVisionResult holds the parsed Kimi moderation response.
type kimiVisionResult struct {
	Pass   bool   `json:"pass"`
	Reason string `json:"reason,omitempty"`
}

// callKimiVision sends one image to Kimi (Moonshot) for content moderation.
// Mirrors PHP call_kimi_audit_image().
func (h *AIHandler) callKimiVision(imagePath string) (*kimiVisionResult, error) {
	if h.KimiAPIKey == "" {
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
		"model": h.KimiVisionModel,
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
	req.Header.Set("Authorization", "Bearer "+h.KimiAPIKey)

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

// auditImagesForListing audits all un-audited images for a listing via Kimi Vision.
// Returns true if all passed, false if any failed.
// Mirrors PHP immediate_review.php and cron_job_audit_images.php logic.
func (h *AIHandler) auditImagesForListing(ctx context.Context, db *sql.DB, listingID int) bool {
	rows, err := db.QueryContext(ctx,
		`SELECT id, media_url FROM media_manager
		 WHERE listing_id = $1 AND audit_status IS NULL AND to_audit = true AND avatar = false
		 AND media_url LIKE 'media/img/%'
		 AND (status IS NULL OR status != 'to_be_deleted')
		 ORDER BY id`, listingID)
	if err != nil {
		slog.Error("audit images: query error", "error", err)
		return false
	}
	defer rows.Close()

	type mediaRow struct {
		ID       int
		MediaURL string
	}
	var mediaRows []mediaRow
	for rows.Next() {
		var mr mediaRow
		if err := rows.Scan(&mr.ID, &mr.MediaURL); err != nil {
			slog.Error("audit images: scan error", "error", err)
			continue
		}
		mediaRows = append(mediaRows, mr)
	}

	if len(mediaRows) == 0 {
		db.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
		return true
	}

	basePath := h.ImagesBasePath
	if basePath == "" {
		basePath = "/var/www/html/pronal"
	}

	allPassed := true
	for _, mr := range mediaRows {
		thumbURL := strings.Replace(mr.MediaURL, "media/img/original_img/", "media/img/thumb/", 1)
		filePath := filepath.Join(basePath, thumbURL)

		result, err := h.callKimiVision(filePath)
		if err != nil {
			slog.Error("audit images: Kimi error", "media_id", mr.ID, "error", err)
			db.ExecContext(ctx, `UPDATE media_manager SET audit_status = 'rejected', status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
				fmt.Sprintf("API error: %v", err), mr.ID)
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
			slog.Warn("audit images: media FAIL", "media_id", mr.ID, "reason", reason)
			db.ExecContext(ctx, `UPDATE media_manager SET audit_status = 'rejected', status = 'rejected', to_audit = false, reason_failed = $1 WHERE id = $2`,
				reason, mr.ID)
			allPassed = false
		} else {
			slog.Info("audit images: media pass", "media_id", mr.ID)
			db.ExecContext(ctx, `UPDATE media_manager SET audit_status = 'approved', status = 'active', to_audit = false WHERE id = $1`, mr.ID)
		}
	}

	if allPassed {
		db.ExecContext(ctx, `UPDATE listings SET audit_images = false WHERE id = $1`, listingID)
	}

	return allPassed
}

// min returns the smaller of a and b.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// sendReviewEmail sends a post-status-update email to the listing owner after an immediate review.
// Includes full image audit results with CID-embedded thumbnails so images render
// even when the server uses self-signed SSL or images aren't publicly accessible.
func (h *AIHandler) sendReviewEmail(listingID int, status, reason string) {
	var email, title, titleEn, titleIt string
	db := models.GetDB()
	err := db.QueryRow(
		`SELECT u.email, COALESCE(l.title, ''), COALESCE(l.title_english, ''), COALESCE(l.title_italian, '')
		 FROM listings l JOIN users u ON u.id = l.responsable_id WHERE l.id = $1`, listingID,
	).Scan(&email, &title, &titleEn, &titleIt)
	if err != nil {
		slog.Error("sendReviewEmail: query error", "listing_id", listingID, "error", err)
		return
	}
	if email == "" {
		return
	}

	// Fetch image audit results
	rows, err := db.Query(
		`SELECT id, media_url, audit_status, COALESCE(reason_failed, '') FROM media_manager
		 WHERE listing_id = $1 AND avatar = false AND (status IS NULL OR status != 'to_be_deleted')
		 ORDER BY id`, listingID)
	var imagesStatus []services.ImageStatus
	var lines []string
	var thumbBlocks []string
	var embeddedImages []services.EmbeddedImage
	n := 0
	basePath := h.ImagesBasePath
	if basePath == "" {
		basePath = "/var/www/html/pronal"
	}

	if err == nil && rows != nil {
		defer rows.Close()
		for rows.Next() {
			var id int
			var mediaURL, auditStatus, reasonStr string
			if err := rows.Scan(&id, &mediaURL, &auditStatus, &reasonStr); err != nil {
				continue
			}
			n++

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
				Reason:   reasonStr,
			})

			line := fmt.Sprintf("Image %d: %s", n, statusLabel)
			if statusLabel == "rejected" && reasonStr != "" {
				line += " – " + reasonStr
			}
			lines = append(lines, line)

			// Thumb path: handle all three variants
			thumbPath := mediaURL
			thumbPath = strings.Replace(thumbPath, "media/img/original_img/", "media/img/thumb/", 1)
			thumbPath = strings.Replace(thumbPath, "media/img/medium_img/", "media/img/thumb/", 1)

			// Read the actual thumbnail file and embed it as CID
			filePath := filepath.Join(basePath, thumbPath)
			imgData, readErr := os.ReadFile(filePath)
			cid := fmt.Sprintf("img%d", n)

			// Detect mime type from extension
			mimeType := "image/jpeg"
			ext := strings.ToLower(filepath.Ext(fName))
			switch ext {
			case ".png":
				mimeType = "image/png"
			case ".gif":
				mimeType = "image/gif"
			case ".webp":
				mimeType = "image/webp"
			}

			if readErr == nil && len(imgData) > 0 {
				embeddedImages = append(embeddedImages, services.EmbeddedImage{
					CID:      cid,
					MimeType: mimeType,
					Filename: fName,
					Data:     imgData,
				})
			} else {
				slog.Warn("sendReviewEmail: cannot read thumb file for CID embed, hotlinking instead",
					"path", filePath, "error", readErr)
			}

			// Build thumb block: use CID if embedded, otherwise fall back to hotlink URL
			var imgTag string
			if readErr == nil && len(imgData) > 0 {
				imgTag = `<img src="cid:` + cid + `" width="80" height="80" ` +
					`style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" ` +
					`alt="Image ` + fmt.Sprintf("%d", n) + `" />`
			} else {
				baseURL := strings.TrimRight(h.AppURL, "/")
				hotlinkURL := baseURL + "/" + thumbPath
				hotlinkURL = strings.ReplaceAll(hotlinkURL, "&", "&amp;")
				hotlinkURL = strings.ReplaceAll(hotlinkURL, "<", "&lt;")
				hotlinkURL = strings.ReplaceAll(hotlinkURL, ">", "&gt;")
				imgTag = `<img src="` + hotlinkURL + `" width="80" height="80" ` +
					`style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" ` +
					`alt="Image ` + fmt.Sprintf("%d", n) + `" />`
			}

			esc := func(s string) string {
				s = strings.ReplaceAll(s, "&", "&amp;")
				s = strings.ReplaceAll(s, "<", "&lt;")
				s = strings.ReplaceAll(s, ">", "&gt;")
				s = strings.ReplaceAll(s, `"`, "&quot;")
				return s
			}
			labelText := fmt.Sprintf("Image %d: %s", n, esc(statusLabel))
			if statusLabel == "rejected" && reasonStr != "" {
				labelText += " – " + esc(reasonStr)
			}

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
	}

	imagesStatusList := "No images."
	if len(lines) > 0 {
		imagesStatusList = strings.Join(lines, "\n")
	}
	imagesWithThumbs := "No images."
	if len(thumbBlocks) > 0 {
		imagesWithThumbs = strings.Join(thumbBlocks, "\n")
	}

	listingURL := strings.TrimRight(h.AppURL, "/") + "/property/" + fmt.Sprintf("%d", listingID)
	if len(embeddedImages) > 0 {
		if sendErr := h.EmailService.SendPostStatusUpdateEmbedded(email, title, titleEn, titleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbs, embeddedImages); sendErr != nil {
			slog.Error("sendReviewEmail: send error (CID)", "listing_id", listingID, "error", sendErr)
		} else {
			slog.Info("sendReviewEmail: sent with CID", "listing_id", listingID, "status", status, "email", email, "images", n)
		}
	} else {
		if sendErr := h.EmailService.SendPostStatusUpdate(email, title, titleEn, titleIt, status, reason, listingURL, imagesStatusList, imagesWithThumbs, strings.TrimRight(h.AppURL, "/")); sendErr != nil {
			slog.Error("sendReviewEmail: send error (hotlink)", "listing_id", listingID, "error", sendErr)
		} else {
			slog.Info("sendReviewEmail: sent (hotlink)", "listing_id", listingID, "status", status, "email", email, "images", n)
		}
	}
}
