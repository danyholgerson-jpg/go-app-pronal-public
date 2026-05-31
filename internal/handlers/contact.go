package handlers

import (
	"log"
	"net/http"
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
}

// HandleContactForm processes the property contact form submission.
// POST /property/{id}/contact
func (h *ContactHandler) HandleContactForm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	idStr := r.PathValue("id")
	if idStr == "" {
		http.Error(w, "Missing property ID", http.StatusBadRequest)
		return
	}

	listingID, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid property ID", http.StatusBadRequest)
		return
	}

	fromName := strings.TrimSpace(r.FormValue("name"))
	fromEmail := strings.TrimSpace(strings.ToLower(r.FormValue("email")))
	fromPhone := strings.TrimSpace(r.FormValue("phone"))
	message := strings.TrimSpace(r.FormValue("message"))

	// Validation
	if fromName == "" || fromEmail == "" || message == "" {
		accept := r.Header.Get("Accept")
		if strings.Contains(accept, "application/json") {
			http.Error(w, "Missing required fields", http.StatusBadRequest)
		} else {
			http.Redirect(w, r, "/property/"+idStr+"?contact_error=missing_fields", http.StatusSeeOther)
		}
		return
	}

	listing, err := h.ListingModel.GetByID(listingID)
	if err != nil {
		log.Printf("contact: listing lookup error: %v", err)
		http.Error(w, "Property not found", http.StatusNotFound)
		return
	}

	// Find the listing owner's email
	ownerEmail := ""
	if listing.ResponsableID != nil {
		owner, err := h.UserModel.FindByID(*listing.ResponsableID)
		if err == nil {
			ownerEmail = owner.Email
		}
	}

	if ownerEmail == "" {
		log.Printf("contact: no owner email found for listing %d", listingID)
		http.Redirect(w, r, "/property/"+idStr+"?contact_error=no_owner", http.StatusSeeOther)
		return
	}

	propertyURL := r.Host + "/property/" + idStr

	// Send notification email to the listing owner
	err = h.EmailService.SendContactNotification(ownerEmail, fromName, fromEmail, message, propertyURL)
	if err != nil {
		log.Printf("contact: send email error: %v", err)
	}

	// Store the contact inquiry in the database
	if listing.ResponsableID != nil {
		_, dbErr := h.UserModel.DB.Exec(
			`INSERT INTO contact_inquiries (listing_id, user_id, name, email, phone, message, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, NOW())`,
			listingID, listing.ResponsableID, fromName, fromEmail, fromPhone, message,
		)
		if dbErr != nil {
			log.Printf("contact: store inquiry error: %v", dbErr)
		}
	}

	http.Redirect(w, r, "/property/"+idStr+"?contact_success=true", http.StatusSeeOther)
}
