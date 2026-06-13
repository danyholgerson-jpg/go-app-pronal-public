package handlers

import (
	"net/http"

	"github.com/danyholgerson-jpg/pronal-go/internal/i18n"
	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
)

// T returns a translated message for the user's language from the request session.
// category is typically "messages", key is the message key.
// Falls back to English, then "category.key".
func T(r *http.Request, category, key string) string {
	return i18n.Get(category, key, middleware.GetLang(r))
}

// TE is a shortcut for T(r, "messages", key).
func TE(r *http.Request, key string) string {
	return i18n.Get("messages", key, middleware.GetLang(r))
}
