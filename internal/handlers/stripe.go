package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/payment"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
	"github.com/stripe/stripe-go/v74"
	"github.com/stripe/stripe-go/v74/checkout/session"
)

// StripeHandler holds dependencies for Stripe checkout handlers.
type StripeHandler struct {
	UserModel     *models.UserModel
	CreditService *services.CreditService
	Config        struct {
		StripeKey         string
		StripePublishable string
		AppURL            string
	}
}

// stripeSessionRecord represents a row in stripe_session_processed.
type stripeSessionRecord struct {
	SessionID string
	UserID    int
	Amount    int
	Processed bool
}

// StripeCheckout creates a Stripe Checkout Session and redirects the user.
// GET /stripe/checkout?pack_id=pack_10 or ?pack_id=pack_100 or ?pack_id=pack_500
// Legacy: ?pack=10 also accepted (maps to pack_10)
func (h *StripeHandler) StripeCheckout(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	userID := middleware.GetUserID(r)

	// Determine which credit pack (accept both pack_id and legacy pack params)
	packID := r.URL.Query().Get("pack_id")
	if packID == "" {
		// Legacy ?pack=N support
		packStr := r.URL.Query().Get("pack")
		if credits, err := strconv.Atoi(packStr); err == nil {
			packID = "pack_" + strconv.Itoa(credits)
		}
	}
	if packID == "" {
		http.Error(w, TE(r, "invalidAmount"), http.StatusBadRequest)
		return
	}

	pkg, err := payment.GetPackage(packID)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	// Determine purchase target: personal wallet or agency pool
	purchaseFor := r.URL.Query().Get("for")
	var agencyID *int
	if purchaseFor == "agency" {
		agencyID = h.CreditService.GetUserAgencyID(r.Context(), userID)
		if agencyID == nil {
			http.Error(w, TE(r, "notAgencyPermission"), http.StatusBadRequest)
			return
		}
	}

	// Set Stripe key
	stripe.Key = h.Config.StripeKey

	// Generate a unique idempotency key based on user + pack
	idempotencyKey := fmt.Sprintf("pronal_credits_%d_%d_%d", userID, pkg.Credits, time.Now().UnixNano())

	// Build metadata
	metadata := map[string]string{
		"credits": strconv.Itoa(pkg.Credits),
		"user_id": strconv.Itoa(userID),
	}
	if agencyID != nil {
		metadata["agency_id"] = strconv.Itoa(*agencyID)
	}

	params := &stripe.CheckoutSessionParams{
		Mode:              stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:        stripe.String(h.Config.AppURL + "/stripe/success?session_id={CHECKOUT_SESSION_ID}"),
		CancelURL:         stripe.String(h.Config.AppURL + "/balance"),
		ClientReferenceID: stripe.String(fmt.Sprintf("%d", userID)),
		Params: stripe.Params{
			IdempotencyKey: stripe.String(idempotencyKey),
			Metadata:       metadata,
		},
		LineItems: []*stripe.CheckoutSessionLineItemParams{
			{
				PriceData: &stripe.CheckoutSessionLineItemPriceDataParams{
					Currency: stripe.String("eur"),
					ProductData: &stripe.CheckoutSessionLineItemPriceDataProductDataParams{
						Name: stripe.String(pkg.Label),
					},
					UnitAmount: stripe.Int64(int64(pkg.AmountUSD * 100)),
				},
				Quantity: stripe.Int64(1),
			},
		},
	}

	s, err := session.New(params)
	if err != nil {
		slog.Error("stripe: create checkout session", "error", err)
		http.Error(w, TE(r, "genericError"), http.StatusInternalServerError)
		return
	}

	// Record the session in the database for idempotency
	_, dbErr := h.UserModel.DB.Exec(
		`INSERT INTO stripe_session_processed (session_id, user_id, credits, amount, processed, created_at, agency_id)
		 VALUES ($1, $2, $3, $4, false, NOW(), $5)
		 ON CONFLICT (session_id) DO NOTHING`,
		s.ID, userID, pkg.Credits, int(pkg.AmountUSD), agencyID,
	)
	if dbErr != nil {
		slog.Error("stripe: record session error", "error", dbErr)
	}

	// Redirect to Stripe Checkout
	http.Redirect(w, r, s.URL, http.StatusSeeOther)
}

// StripeSuccess handles the success callback from Stripe Checkout.
// GET /stripe/success?session_id=cs_xxx
func (h *StripeHandler) StripeSuccess(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	userID := middleware.GetUserID(r)

	// Check if already processed (idempotency)
	var processed bool
	var recordCredits int
	var recordUserID int
	var recordAgencyID *int
	var nullableAgency sql.NullInt64
	err := h.UserModel.DB.QueryRow(
		`SELECT processed, credits, user_id, agency_id FROM stripe_session_processed WHERE session_id = $1`,
		sessionID,
	).Scan(&processed, &recordCredits, &recordUserID, &nullableAgency)
	if err != nil {
		slog.Error("stripe: session lookup error", "error", err)
		// Session not found in our DB — verify with Stripe API
		h.verifyAndProcess(w, r, sessionID, userID)
		return
	}
	if nullableAgency.Valid {
		a := int(nullableAgency.Int64)
		recordAgencyID = &a
	}

	if processed {
		// Already processed — redirect to balance page with success
		http.Redirect(w, r, "/balance?success=already_processed", http.StatusSeeOther)
		return
	}

	if recordUserID != userID {
		http.Error(w, TE(r, "unauthorized"), http.StatusForbidden)
		return
	}

	// Retrieve session from Stripe to verify payment status
	stripe.Key = h.Config.StripeKey
	s, err := session.Get(sessionID, nil)
	if err != nil {
		slog.Error("stripe: get session error", "error", err)
		http.Error(w, TE(r, "genericError"), http.StatusInternalServerError)
		return
	}

	if s.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		http.Error(w, TE(r, "genericError"), http.StatusBadRequest)
		return
	}

	// Grant credits (to agency pool if applicable, else personal)
	uid := userID
	err = h.CreditService.AddCredits(&uid, recordAgencyID, recordCredits, "buy", nil)
	if err != nil {
		slog.Error("stripe: add credits error", "error", err)
		http.Error(w, TE(r, "genericError"), http.StatusInternalServerError)
		return
	}

	// Mark session as processed
	_, err = h.UserModel.DB.Exec(
		`UPDATE stripe_session_processed SET processed = true, processed_at = NOW() WHERE session_id = $1`,
		sessionID,
	)
	if err != nil {
		slog.Error("stripe: mark processed error", "error", err)
	}

	slog.Info("stripe: user purchased credits", "user_id", userID, "credits", recordCredits, "session", sessionID)

	// Redirect to balance page with success
	http.Redirect(w, r, "/balance?success=true", http.StatusSeeOther)
}

// verifyAndProcess is a fallback that retrieves the session from Stripe API directly
// when the session is not found in the local database.
func (h *StripeHandler) verifyAndProcess(w http.ResponseWriter, r *http.Request, sessionID string, userID int) {
	stripe.Key = h.Config.StripeKey
	s, err := session.Get(sessionID, nil)
	if err != nil {
		slog.Error("stripe: get session (fallback) error", "error", err)
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}

	if s.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		http.Error(w, TE(r, "genericError"), http.StatusBadRequest)
		return
	}

	// Get credits from metadata
	creditsStr := s.Metadata["credits"]
	credits, err := strconv.Atoi(creditsStr)
	if err != nil {
		slog.Error("stripe: invalid credits metadata", "value", creditsStr)
		// Default to 10 if metadata not available
		credits = 10
	}

	// Get agency_id from metadata (if purchasing for agency)
	var agencyID *int
	if agencyStr, ok := s.Metadata["agency_id"]; ok && agencyStr != "" {
		if aid, convErr := strconv.Atoi(agencyStr); convErr == nil {
			agencyID = &aid
		}
	}

	// Grant credits (to agency pool if applicable, else personal)
	uid := userID
	err = h.CreditService.AddCredits(&uid, agencyID, credits, "buy", nil)
	if err != nil {
		slog.Error("stripe: add credits (fallback) error", "error", err)
		http.Error(w, TE(r, "genericError"), http.StatusInternalServerError)
		return
	}

	// Record the session to prevent future processing
	_, dbErr := h.UserModel.DB.Exec(
		`INSERT INTO stripe_session_processed (session_id, user_id, credits, amount, processed, processed_at, created_at, agency_id)
		 VALUES ($1, $2, $3, $4, true, NOW(), NOW(), $5)
		 ON CONFLICT (session_id) DO UPDATE SET processed = true, processed_at = NOW()`,
		sessionID, userID, credits, s.AmountTotal/100, agencyID,
	)
	if dbErr != nil {
		slog.Error("stripe: record session (fallback) error", "error", dbErr)
	}

	slog.Info("stripe: user purchased credits (fallback)", "user_id", userID, "credits", credits, "session", sessionID)
	http.Redirect(w, r, "/balance?success=true", http.StatusSeeOther)
}

// GetCreditPacks returns the available credit packs as JSON.
// GET /api/credit-packs
func (h *StripeHandler) GetCreditPacks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(payment.Packages)
}