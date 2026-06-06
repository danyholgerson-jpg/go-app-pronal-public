package handlers

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// ContactHandler holds dependencies for the contact form handler.
type ContactHandler struct {
	ListingModel *models.ListingModel
	UserModel    *models.UserModel
	EmailService *services.EmailService
	MediaDir     string
}

// HandleContactForm processes the property contact form submission.
// POST /property/{id}/contact
func (h *ContactHandler) HandleContactForm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Metodë e palejuar.",
		})
		return
	}

	if err := r.ParseForm(); err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Kërkesë e pavlefshme.",
		})
		return
	}

	idStr := r.PathValue("id")
	if idStr == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Mungon ID e pronës.",
		})
		return
	}

	listingID, err := strconv.Atoi(idStr)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "ID e pavlefshme e pronës.",
		})
		return
	}

	fromName := strings.TrimSpace(r.FormValue("name"))
	fromEmail := strings.TrimSpace(strings.ToLower(r.FormValue("email")))
	fromPhone := strings.TrimSpace(r.FormValue("phone"))
	message := strings.TrimSpace(r.FormValue("message"))

	if fromName == "" || fromEmail == "" || message == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Të gjitha fushat janë të detyrueshme.",
		})
		return
	}

	listing, err := h.ListingModel.GetByID(r.Context(), listingID)
	if err != nil {
		slog.Error("contact: listing lookup error", "error", err)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Prona nuk u gjet.",
		})
		return
	}

	// Find the listing owner's email
	ownerEmail := ""
	if listing.ResponsableID != nil {
		owner, err := h.UserModel.FindByID(r.Context(), *listing.ResponsableID)
		if err == nil {
			ownerEmail = owner.Email
		}
	}

	if ownerEmail == "" {
		slog.Warn("contact: no owner email found", "listing_id", listingID)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Pronari nuk ka email të regjistruar.",
		})
		return
	}

	propertyURL := "https://" + r.Host + "/property/" + idStr

	// Build listing details for email
	listingTitle := listing.Title
	listingDesc := ""
	if listing.Description != nil {
		listingDesc = *listing.Description
		if len(listingDesc) > 200 {
			listingDesc = listingDesc[:200] + "..."
		}
	}
	listingImageHTML := ""
	if listing.Image != nil && *listing.Image != "" {
		imgPath := h.MediaDir + "/medium_img/" + *listing.Image
		imgData, err := os.ReadFile(imgPath)
		if err == nil && len(imgData) > 0 {
			encoded := base64.StdEncoding.EncodeToString(imgData)
			listingImageHTML = `<img src="data:image/jpeg;base64,` + encoded + `" alt="` + listingTitle + `" width="100%" style="display:block;border-radius:13px 13px 0 0;" />`
		} else {
			listingImageHTML = `<div class="prop-img-inner"><div class="prop-img-icon">-</div><div class="prop-img-label">Pa foto</div></div>`
		}
	} else {
		listingImageHTML = `<div class="prop-img-inner"><div class="prop-img-icon">-</div><div class="prop-img-label">Pa foto</div></div>`
	}

	// Send notification email to the listing owner
	sendErr := h.EmailService.SendContactNotification(ownerEmail, fromName, fromEmail, message, propertyURL, listingTitle, listingDesc, listingImageHTML, listingID)
	if sendErr != nil {
		slog.Error("contact: send email error", "error", sendErr)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Dërgimi i email-it dështoi. Ju lutemi provoni përsëri.",
		})
		return
	}

	// Store the contact inquiry in the database
	if listing.ResponsableID != nil {
		// Get client IP
		ip := r.RemoteAddr
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			parts := strings.Split(fwd, ",")
			ip = strings.TrimSpace(parts[0])
		} else if fwd := r.Header.Get("X-Real-IP"); fwd != "" {
			ip = fwd
		}
		// Strip port if present
		if idx := strings.LastIndex(ip, ":"); idx >= 0 {
			// Only strip port for IPv4 or IPv6 with brackets
			if !strings.Contains(ip[:idx], "]") {
				ip = ip[:idx]
			} else if idx2 := strings.LastIndex(ip[:idx], "]"); idx2 >= 0 {
				ip = ip[:idx2+1]
			}
		}

		_, dbErr := h.UserModel.DB.ExecContext(r.Context(),
			`INSERT INTO contact_inquiries (listing_id, user_id, name, email, phone, message, ip_address, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())`,
			listingID, listing.ResponsableID, fromName, fromEmail, fromPhone, message, ip,
		)
		if dbErr != nil {
			slog.Error("contact: store inquiry error", "error", dbErr)
		}
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Mesazhi u dërgua me sukses!",
	})
}
