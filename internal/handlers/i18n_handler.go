package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/danyholgerson-jpg/pronal-go/internal/i18n"
	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
)

// I18nHandler serves i18n API endpoints.
type I18nHandler struct{}

// APII18n returns translations for a given language.
// GET /api/i18n?lang=sq|en|it
func (h *I18nHandler) APII18n(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang == "" {
		lang = middleware.GetLang(r)
	}
	lang = i18n.NormalizeLang(lang)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	json.NewEncoder(w).Encode(i18n.GetAllForLanguage(lang))
}

// APISetLang sets the user's language preference.
// POST /api/lang with form: lang=sq|en|it
func (h *I18nHandler) APISetLang(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	lang := i18n.NormalizeLang(r.FormValue("lang"))
	middleware.SetLang(w, r, lang)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "lang": lang})
}