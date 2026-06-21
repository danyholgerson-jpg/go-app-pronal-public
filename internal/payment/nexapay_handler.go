// internal/payment/nexapay_handler.go
//
// HTTP handlers for NexaPay payment flow.

package payment

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// ─────────────────────────────────────────────────────────────────────────────
// Handler struct
// ─────────────────────────────────────────────────────────────────────────────

// NexaPayHandler holds dependencies for payment HTTP handlers.
type NexaPayHandler struct {
	Client        *NexaPayClient
	DB            *sql.DB
	CreditService *services.CreditService
	WebhookSecret string
	SettlementCur string
	WalletAddress string
	AppURL        string
}

// NewNexaPayHandler creates a NexaPayHandler from environment variables.
func NewNexaPayHandler(db *sql.DB, creditService *services.CreditService) *NexaPayHandler {
	return &NexaPayHandler{
		Client: NewNexaPayClient(
			os.Getenv("NEXAPAY_API_KEY"),
			os.Getenv("NEXAPAY_API_BASE"),
		),
		DB:            db,
		CreditService: creditService,
		WebhookSecret: os.Getenv("NEXAPAY_WEBHOOK_SECRET"),
		SettlementCur: os.Getenv("NEXAPAY_SETTLEMENT_CURRENCY"),
		WalletAddress: os.Getenv("NEXAPAY_WALLET_ADDRESS"),
		AppURL:        os.Getenv("APP_URL"),
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Request / Response types
// ─────────────────────────────────────────────────────────────────────────────

type createPaymentReq struct {
	PackageID string `json:"package_id"`
	For       string `json:"for"` // "self" or "agency" — determines credit destination
}

type createPaymentResp struct {
	CheckoutURL string `json:"checkout_url"`
	PaymentID   string `json:"payment_id"`
}

type errorResp struct {
	Error string `json:"error"`
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: POST /payments/nexapay/create
// ─────────────────────────────────────────────────────────────────────────────

// HandleCreate creates a NexaPay hosted checkout session and returns the URL.
func (h *NexaPayHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("NEXAPAY_ENABLED") != "true" {
		jsonError(w, "NexaPay payments are not enabled", http.StatusServiceUnavailable)
		return
	}

	// Get authenticated user ID
	if !middleware.IsAuthenticated(r) {
		jsonError(w, "authentication required", http.StatusUnauthorized)
		return
	}
	userID := middleware.GetUserID(r)
	if userID == 0 {
		jsonError(w, "authentication required", http.StatusUnauthorized)
		return
	}

	// Parse request body
	var req createPaymentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// Look up credit package
	pkg, err := GetPackage(req.PackageID)
	if err != nil {
		jsonError(w, "invalid package_id", http.StatusBadRequest)
		return
	}

	// Determine purchase target: personal wallet or agency pool
	var agencyID *int
	if req.For == "agency" {
		agencyID = h.CreditService.GetUserAgencyID(r.Context(), userID)
		if agencyID == nil {
			jsonError(w, "not a member of any agency", http.StatusBadRequest)
			return
		}
	}

	// Build metadata
	metadata := map[string]string{
		"user_id":    strconv.Itoa(userID),
		"package_id": pkg.ID,
		"credits":    strconv.Itoa(pkg.Credits),
	}
	if agencyID != nil {
		metadata["agency_id"] = strconv.Itoa(*agencyID)
	}

	// Create NexaPay checkout session
	nexaResp, err := h.Client.CreatePayment(r.Context(), CreatePaymentRequest{
		Amount:             pkg.AmountUSD,
		Currency:           "USD",
		SettlementCurrency: h.SettlementCur,
		WalletAddress:      h.WalletAddress,
		SuccessURL:         fmt.Sprintf("%s/payments/nexapay/success", h.AppURL),
		CancelURL:          fmt.Sprintf("%s/payments/nexapay/cancel", h.AppURL),
		Metadata:           metadata,
	})
	if err != nil {
		slog.Error("nexapay: create payment failed", "user_id", userID, "package_id", pkg.ID, "error", err)
		jsonError(w, "payment gateway error", http.StatusBadGateway)
		return
	}

	// Store pending payment in PostgreSQL
	_, err = h.DB.ExecContext(r.Context(), `
		INSERT INTO payments (user_id, amount, currency, gateway, status, credits_purchased, credits_for_agency_id, nexapay_payment_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW())
	`,
		userID,
		pkg.AmountUSD,
		"USD",
		"nexapay",
		"pending",
		pkg.Credits,
		agencyID,
		nexaResp.PaymentID,
	)
	if err != nil {
		slog.Error("nexapay: insert pending payment failed", "user_id", userID, "payment_id", nexaResp.PaymentID, "error", err)
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}

	slog.Info("nexapay: checkout session created", "user_id", userID, "package_id", pkg.ID, "payment_id", nexaResp.PaymentID, "amount", pkg.AmountUSD)

	// Return checkout URL to frontend
	jsonOK(w, createPaymentResp{
		CheckoutURL: nexaResp.CheckoutURL,
		PaymentID:   nexaResp.PaymentID,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: POST /payments/nexapay/webhook
// ─────────────────────────────────────────────────────────────────────────────

// HandleWebhook processes incoming NexaPay payment status notifications.
//
// SECURITY CRITICAL:
//   - CSRF protection must be DISABLED for this route
//   - Signature MUST be verified before any DB operations
//   - Idempotency check prevents double-crediting
//   - Always return HTTP 200 (unless signature fails) so NexaPay doesn't retry
func (h *NexaPayHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	// Read raw body FIRST (needed for signature verification)
	body := r.Body
	if body == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	// Verify webhook signature
	sig := r.Header.Get(NexaPayWebhookSignatureHeader)
	if sig == "" {
		slog.Warn("nexapay webhook: missing signature header")
		http.Error(w, "missing signature", http.StatusBadRequest)
		return
	}

	// Read raw body for signature verification
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1MB cap
	var rawBody []byte
	if r.Body != nil {
		var err error
		rawBody, err = io.ReadAll(r.Body)
		if err != nil {
			slog.Error("nexapay webhook: read body error", "error", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	if len(rawBody) == 0 {
		http.Error(w, "empty body", http.StatusBadRequest)
		return
	}

	// Verify HMAC-SHA256 signature
	if err := VerifyWebhookSignatureWithPrefix(rawBody, sig, h.WebhookSecret); err != nil {
		slog.Warn("nexapay webhook: invalid signature", "remote", r.RemoteAddr)
		http.Error(w, "invalid signature", http.StatusBadRequest)
		return
	}

	// Parse payload
	var payload NexaPayWebhookPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		slog.Error("nexapay webhook: failed to parse payload", "error", err)
		w.WriteHeader(http.StatusOK)
		return
	}

	slog.Info("nexapay webhook: received", "payment_id", payload.PaymentID, "status", payload.Status)

	// Route by status
	switch payload.Status {
	case "completed", "paid": // TODO: confirm exact status strings from NexaPay docs
		if err := h.handlePaymentCompleted(r.Context(), payload, rawBody); err != nil {
			slog.Error("nexapay webhook: handle completed failed", "payment_id", payload.PaymentID, "error", err)
		}
	case "failed", "expired", "cancelled":
		if err := h.handlePaymentFailed(r.Context(), payload); err != nil {
			slog.Error("nexapay webhook: handle failed error", "payment_id", payload.PaymentID, "error", err)
		}
	default:
		slog.Warn("nexapay webhook: unhandled status", "payment_id", payload.PaymentID, "status", payload.Status)
	}

	// Always return 200 to acknowledge receipt
	w.WriteHeader(http.StatusOK)
}

// handlePaymentCompleted grants credits to the user after a successful payment.
func (h *NexaPayHandler) handlePaymentCompleted(ctx context.Context, payload NexaPayWebhookPayload, rawBody []byte) error {
	// Idempotency check: fetch the pending payment record
	var paymentRowID, userID, credits int
	var status string
	var nullableAgency sql.NullInt64

	err := h.DB.QueryRowContext(ctx, `
		SELECT id, user_id, credits_purchased, status, credits_for_agency_id
		FROM payments
		WHERE nexapay_payment_id = $1
	`, payload.PaymentID).Scan(&paymentRowID, &userID, &credits, &status, &nullableAgency)

	if err != nil {
		return fmt.Errorf("query payment row: %w", err)
	}

	// Already completed: idempotency guard
	if status == "completed" {
		slog.Info("nexapay webhook: payment already completed, skipping", "payment_id", payload.PaymentID, "row_id", paymentRowID)
		return nil
	}

	// Atomic: update payment status + credit user in one transaction
	tx, err := h.DB.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Mark payment as completed
	_, err = tx.ExecContext(ctx, `
		UPDATE payments
		SET status = 'completed',
		    raw_webhook = $2,
		    updated_at = NOW()
		WHERE id = $1
	`, paymentRowID, rawBody)
	if err != nil {
		return fmt.Errorf("update payment status: %w", err)
	}

	// Add credits to user's balance using the existing CreditService
	// Credits go to the agency pool if credits_for_agency_id is set
	var agencyID *int
	if nullableAgency.Valid {
		a := int(nullableAgency.Int64)
		agencyID = &a
	}
	uid := userID
	if err := h.CreditService.AddCredits(&uid, agencyID, credits, "nexapay_buy", nil); err != nil {
		return fmt.Errorf("add credits: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	slog.Info("nexapay webhook: payment completed, credits granted", "payment_id", payload.PaymentID, "user_id", userID, "credits", credits)

	return nil
}

// handlePaymentFailed marks a payment as failed in the database.
func (h *NexaPayHandler) handlePaymentFailed(ctx context.Context, payload NexaPayWebhookPayload) error {
	_, err := h.DB.ExecContext(ctx, `
		UPDATE payments
		SET status = 'failed',
		    updated_at = NOW()
		WHERE nexapay_payment_id = $1
		  AND status = 'pending'
	`, payload.PaymentID)
	if err != nil {
		return fmt.Errorf("update payment to failed: %w", err)
	}

	slog.Info("nexapay webhook: payment failed/expired", "payment_id", payload.PaymentID, "status", payload.Status)
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: GET /payments/nexapay/success
// ─────────────────────────────────────────────────────────────────────────────

// HandleSuccess is the page the user lands on after paying.
// NOTE: Do NOT grant credits here. Only the webhook grants credits.
func (h *NexaPayHandler) HandleSuccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html>
<html lang="sq"><head><title>Pagesa u krye!</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#f7f8fa;color:#0d1b2a}.card{background:#fff;border-radius:16px;padding:40px;text-align:center;box-shadow:0 4px 24px rgba(0,0,0,.08);max-width:420px}h1{font-size:24px;margin:0 0 8px}p{color:#6b7a8d;margin:0 0 24px;line-height:1.6}.btn{display:inline-block;background:#e85d26;color:#fff;padding:12px 24px;border-radius:10px;text-decoration:none;font-weight:600}</style></head>
<body><div class="card">
  <h1>✅ Pagesa u krye me sukses!</h1>
  <p>Kreditet tuaja do t&#235; shfaqen brenda disa sekondave.</p>
  <a href="/balance" class="btn">Kthehu te paneli</a>
</div></body></html>`)
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: GET /payments/nexapay/cancel
// ─────────────────────────────────────────────────────────────────────────────

// HandleCancel is the page the user lands on if they cancel payment.
func (h *NexaPayHandler) HandleCancel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html>
<html lang="sq"><head><title>Pagesa u anulua</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#f7f8fa;color:#0d1b2a}.card{background:#fff;border-radius:16px;padding:40px;text-align:center;box-shadow:0 4px 24px rgba(0,0,0,.08);max-width:420px}h1{font-size:24px;margin:0 0 8px}p{color:#6b7a8d;margin:0 0 24px;line-height:1.6}.btn{display:inline-block;background:#e85d26;color:#fff;padding:12px 24px;border-radius:10px;text-decoration:none;font-weight:600}</style></head>
<body><div class="card">
  <h1>&#10060; Pagesa u anulua</h1>
  <p>Nuk ju &#235;sht&#235; ngarkuar asgj&#235;.</p>
  <a href="/balance" class="btn">Provo p&#235;rs&#235;ri</a>
</div></body></html>`)
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(errorResp{Error: msg})
}
