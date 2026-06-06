package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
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

// CreditPack defines a purchasable credit pack.
type CreditPack struct {
	Credits int
	Price   int64 // in cents (Euro)
	Label   string
}

var creditPacks = []CreditPack{
	{Credits: 10, Price: 1000, Label: "10 Credits"},    // €10
	{Credits: 100, Price: 10000, Label: "100 Credits"}, // €100
}

// StripeCheckout creates a Stripe Checkout Session and redirects the user.
// GET /stripe/checkout?pack=10 or ?pack=100
func (h *StripeHandler) StripeCheckout(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	userID := middleware.GetUserID(r)

	// Determine which credit pack
	packStr := r.URL.Query().Get("pack")
	credits, err := strconv.Atoi(packStr)
	if err != nil {
		http.Error(w, "Invalid pack parameter", http.StatusBadRequest)
		return
	}

	var selectedPack *CreditPack
	for _, p := range creditPacks {
		if p.Credits == credits {
			selectedPack = &p
			break
		}
	}
	if selectedPack == nil {
		http.Error(w, "Invalid credit pack", http.StatusBadRequest)
		return
	}

	// Set Stripe key
	stripe.Key = h.Config.StripeKey

	// Generate a unique idempotency key based on user + pack
	idempotencyKey := fmt.Sprintf("pronal_credits_%d_%d_%d", userID, credits, time.Now().UnixNano())

	params := &stripe.CheckoutSessionParams{
		Mode:              stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:        stripe.String(h.Config.AppURL + "/stripe/success?session_id={CHECKOUT_SESSION_ID}"),
		CancelURL:         stripe.String(h.Config.AppURL + "/credits"),
		ClientReferenceID: stripe.String(fmt.Sprintf("%d", userID)),
		Params: stripe.Params{
			IdempotencyKey: stripe.String(idempotencyKey),
		},
		LineItems: []*stripe.CheckoutSessionLineItemParams{
			{
				PriceData: &stripe.CheckoutSessionLineItemPriceDataParams{
					Currency: stripe.String("eur"),
					ProductData: &stripe.CheckoutSessionLineItemPriceDataProductDataParams{
						Name: stripe.String(selectedPack.Label),
					},
					UnitAmount: stripe.Int64(selectedPack.Price),
				},
				Quantity: stripe.Int64(1),
			},
		},
	}

	s, err := session.New(params)
	if err != nil {
		slog.Error("stripe: create checkout session", "error", err)
		http.Error(w, "Failed to create checkout session", http.StatusInternalServerError)
		return
	}

	// Record the session in the database for idempotency
	_, dbErr := h.UserModel.DB.Exec(
		`INSERT INTO stripe_session_processed (session_id, user_id, credits, amount, processed, created_at)
		 VALUES ($1, $2, $3, $4, false, NOW())
		 ON CONFLICT (session_id) DO NOTHING`,
		s.ID, userID, credits, selectedPack.Price/100,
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
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		http.Error(w, "Missing session_id", http.StatusBadRequest)
		return
	}

	userID := middleware.GetUserID(r)

	// Check if already processed (idempotency)
	var processed bool
	var recordCredits int
	var recordUserID int
	err := h.UserModel.DB.QueryRow(
		`SELECT processed, credits, user_id FROM stripe_session_processed WHERE session_id = $1`,
		sessionID,
	).Scan(&processed, &recordCredits, &recordUserID)
	if err != nil {
		slog.Error("stripe: session lookup error", "error", err)
		// Session not found in our DB — verify with Stripe API
		h.verifyAndProcess(w, r, sessionID, userID)
		return
	}

	if processed {
		// Already processed — redirect to credits page with success
		http.Redirect(w, r, "/credits?success=already_processed", http.StatusSeeOther)
		return
	}

	if recordUserID != userID {
		http.Error(w, "Session user mismatch", http.StatusForbidden)
		return
	}

	// Retrieve session from Stripe to verify payment status
	stripe.Key = h.Config.StripeKey
	s, err := session.Get(sessionID, nil)
	if err != nil {
		slog.Error("stripe: get session error", "error", err)
		http.Error(w, "Failed to verify session", http.StatusInternalServerError)
		return
	}

	if s.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		http.Error(w, "Payment not completed", http.StatusBadRequest)
		return
	}

	// Grant credits
	uid := userID
	err = h.CreditService.AddCredits(&uid, nil, recordCredits, "buy", nil)
	if err != nil {
		slog.Error("stripe: add credits error", "error", err)
		http.Error(w, "Failed to add credits", http.StatusInternalServerError)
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

	// Redirect to credits page with success
	http.Redirect(w, r, "/credits?success=true", http.StatusSeeOther)
}

// verifyAndProcess is a fallback that retrieves the session from Stripe API directly
// when the session is not found in the local database.
func (h *StripeHandler) verifyAndProcess(w http.ResponseWriter, r *http.Request, sessionID string, userID int) {
	stripe.Key = h.Config.StripeKey
	s, err := session.Get(sessionID, nil)
	if err != nil {
		slog.Error("stripe: get session (fallback) error", "error", err)
		http.Error(w, "Session not found", http.StatusNotFound)
		return
	}

	if s.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		http.Error(w, "Payment not completed", http.StatusBadRequest)
		return
	}

	// Get credits from metadata
	creditsStr := s.Metadata["credits"]
	credits, err := strconv.Atoi(creditsStr)
	if err != nil {
		slog.Info("stripe: invalid credits metadata", "value", creditsStr)
		// Default to 10 if metadata not available
		credits = 10
	}

	// Grant credits
	uid := userID
	err = h.CreditService.AddCredits(&uid, nil, credits, "buy", nil)
	if err != nil {
		slog.Error("stripe: add credits (fallback) error", "error", err)
		http.Error(w, "Failed to add credits", http.StatusInternalServerError)
		return
	}

	// Record the session to prevent future processing
	_, dbErr := h.UserModel.DB.Exec(
		`INSERT INTO stripe_session_processed (session_id, user_id, credits, amount, processed, processed_at, created_at)
		 VALUES ($1, $2, $3, $4, true, NOW(), NOW())
		 ON CONFLICT (session_id) DO UPDATE SET processed = true, processed_at = NOW()`,
		sessionID, userID, credits, s.AmountTotal/100,
	)
	if dbErr != nil {
		slog.Error("stripe: record session (fallback) error", "error", dbErr)
	}

	slog.Info("stripe: user purchased credits (fallback)", "user_id", userID, "credits", credits, "session", sessionID)
	http.Redirect(w, r, "/credits?success=true", http.StatusSeeOther)
}

// GetCreditPacks returns the available credit packs as JSON.
// GET /api/credit-packs
func (h *StripeHandler) GetCreditPacks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(creditPacks)
}
