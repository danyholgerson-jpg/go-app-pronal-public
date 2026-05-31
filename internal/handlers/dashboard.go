package handlers

import (
	"html/template"
	"log"
	"net/http"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

type DashboardHandler struct {
	UserModel   *models.UserModel
	TemplateDir string
}

func (h *DashboardHandler) DashboardPage(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}

	uid := middleware.GetUserID(r)
	user, err := h.UserModel.FindByID(uid)
	if err != nil {
		log.Printf("dashboard: find user error: %v", err)
		http.Error(w, "User not found", http.StatusInternalServerError)
		return
	}

	h.renderTemplate(w, r, "dashboard.html", map[string]interface{}{
		"User": user,
	})
}

func (h *DashboardHandler) renderTemplate(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	data["Lang"] = middleware.GetLang(r)
	data["IsAuthenticated"] = middleware.IsAuthenticated(r)
	data["UserID"] = middleware.GetUserIDStr(r)

	tmplPath := h.TemplateDir + "/" + tmpl
	t, err := template.ParseFiles(tmplPath)
	if err != nil {
		log.Printf("template parse error (%s): %v", tmpl, err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		log.Printf("template execute error (%s): %v", tmpl, err)
	}
}
