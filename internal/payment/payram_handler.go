// internal/payment/payram_handler.go
//
// HTTP handlers for the PayRam card-to-crypto payment flow.

package payment

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// PayRamHandler holds dependencies for PayRam HTTP handlers.
type PayRamHandler struct {
	Client        *PayRamClient
	DB            *sql.DB
	UserModel     *models.UserModel
	CreditService *services.CreditService
	AppURL        string
	APIKey        string
}

// ─────────────────────────────────────────────────────────────────────────────
// Request / Response types
// ─────────────────────────────────────────────────────────────────────────────

type payramCreateReq struct {
	PackageID string `json:"package_id"`
	For       string `json:"for"` // "self" or "agency"
}

type payramCreateResp struct {
	CheckoutURL string `json:"checkout_url"`
	ReferenceID string `json:"reference_id"`
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: POST /payments/payram/create
// ─────────────────────────────────────────────────────────────────────────────

// HandleCreate creates a PayRam checkout session and returns the URL to redirect to.
func (h *PayRamHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		jsonError(w, "authentication required", http.StatusUnauthorized)
		return
	}
	userID := middleware.GetUserID(r)
	if userID == 0 {
		jsonError(w, "authentication required", http.StatusUnauthorized)
		return
	}

	// Get user email for PayRam (required field)
	user, err := h.UserModel.FindByID(r.Context(), userID)
	if err != nil || user == nil {
		jsonError(w, "user not found", http.StatusUnauthorized)
		return
	}

	var req payramCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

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

	// Call PayRam API to create a payment session
	payramResp, err := h.Client.CreatePayment(r.Context(), PayRamCreateRequest{
		CustomerEmail: user.Email,
		CustomerID:    strconv.Itoa(userID),
		AmountInUSD:   pkg.AmountUSD,
	})
	if err != nil {
		slog.Error("payram: create payment failed", "user_id", userID, "package_id", pkg.ID, "error", err)
		jsonError(w, "payment gateway error", http.StatusBadGateway)
		return
	}

	// Store pending payment in DB
	_, err = h.DB.ExecContext(r.Context(), `
		INSERT INTO payments (user_id, amount, currency, gateway, status, credits_purchased, credits_for_agency_id, payram_reference_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW())
	`,
		userID,
		pkg.AmountUSD,
		"USD",
		"payram",
		"pending",
		pkg.Credits,
		agencyID,
		payramResp.ReferenceID,
	)
	if err != nil {
		slog.Error("payram: insert pending payment", "user_id", userID, "ref", payramResp.ReferenceID, "error", err)
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}

	slog.Info("payram: checkout created", "user_id", userID, "package_id", pkg.ID, "ref", payramResp.ReferenceID, "amount", pkg.AmountUSD)

	jsonOK(w, payramCreateResp{
		CheckoutURL: payramResp.URL,
		ReferenceID: payramResp.ReferenceID,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: GET /payments/payram/webhook
//
// PayRam sends GET requests (not POST) to this endpoint.
// Query params: reference_id, status, customer_id, amount, currency, etc.
//
// SECURITY: Do NOT trust the webhook query params alone.
// Always verify payment state via the PayRam Status API before granting credits.
// The DB idempotency check prevents double-crediting on duplicate webhooks.
// ─────────────────────────────────────────────────────────────────────────────

func (h *PayRamHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	// Verify API key header — match PayRam's own convention (sends "API-Key", not "X-API-Key")
	incomingKey := r.Header.Get("API-Key")
	if incomingKey == "" || h.APIKey == "" || incomingKey != h.APIKey {
		slog.Warn("payram webhook: invalid or missing API key", "remote", r.RemoteAddr)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var referenceID string
	var statusParam string

	if r.Method == http.MethodPost {
		// POST webhook — read JSON body
		var payload struct {
			ReferenceID      string  `json:"reference_id"`
			Status           string  `json:"status"`
			CustomerID       string  `json:"customer_id"`
			InvoiceID        string  `json:"invoice_id"`
			Amount           string  `json:"amount"`
			Currency         string  `json:"currency"`
			FilledAmount     float64 `json:"filled_amount"`
			FilledAmountUSD  float64 `json:"filled_amount_in_usd"`
			Timestamp        string  `json:"timestamp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			slog.Warn("payram webhook: invalid JSON body", "error", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		defer r.Body.Close()
		referenceID = payload.ReferenceID
		statusParam = payload.Status
	} else {
		// GET webhook — read query params (original PayRam behavior)
		referenceID = r.URL.Query().Get("reference_id")
		statusParam = r.URL.Query().Get("status")
	}

	slog.Info("payram webhook: received", "reference_id", referenceID, "status_param", statusParam)

	if referenceID == "" {
		slog.Warn("payram webhook: missing reference_id")
		http.Error(w, "missing reference_id", http.StatusBadRequest)
		return
	}

	// Lookup pending payment in DB — validates reference_id exists and belongs to us
	var paymentRowID, userID, credits int
	var status string
	err := h.DB.QueryRowContext(r.Context(), `
		SELECT id, user_id, credits_purchased, status
		FROM payments
		WHERE payram_reference_id = $1
		  AND gateway = 'payram'
	`, referenceID).Scan(&paymentRowID, &userID, &credits, &status)
	if err != nil {
		// reference_id not in our DB — could be a probe/replay attack, just 200 and ignore
		slog.Warn("payram webhook: unknown reference_id", "ref", referenceID)
		w.WriteHeader(http.StatusOK)
		return
	}

	// Idempotency: already processed
	if status == "completed" {
		slog.Info("payram webhook: already completed, skipping", "ref", referenceID)
		w.WriteHeader(http.StatusOK)
		return
	}

	// Verify status server-side via PayRam API — do not trust webhook params alone
	payStatus, err := h.Client.GetPaymentStatus(r.Context(), referenceID)
	if err != nil {
		slog.Error("payram webhook: status API error", "ref", referenceID, "error", err)
		// Return 200 so PayRam doesn't retry; will re-verify on next webhook
		w.WriteHeader(http.StatusOK)
		return
	}

	slog.Info("payram webhook: verified status", "ref", referenceID, "state", payStatus.PaymentState)

	switch payStatus.PaymentState {
	case "FILLED", "OVER_FILLED":
		if err := h.handlePaymentCompleted(r, paymentRowID, userID, credits, referenceID); err != nil {
			slog.Error("payram webhook: handle completed failed", "ref", referenceID, "error", err)
		}
	case "CANCELLED":
		h.handlePaymentCancelled(r, paymentRowID, referenceID)
	default:
		// OPEN or PARTIALLY_FILLED — not yet complete, do nothing
		slog.Info("payram webhook: payment not yet complete", "ref", referenceID, "state", payStatus.PaymentState)
	}

	w.WriteHeader(http.StatusOK)
}

func (h *PayRamHandler) handlePaymentCompleted(r *http.Request, paymentRowID, userID, credits int, referenceID string) error {
	// Read credits_for_agency_id from the payment row
	var nullableAgency sql.NullInt64
	err := h.DB.QueryRowContext(r.Context(),
		`SELECT credits_for_agency_id FROM payments WHERE id = $1`, paymentRowID,
	).Scan(&nullableAgency)
	if err != nil {
		return fmt.Errorf("read agency_id: %w", err)
	}

	tx, err := h.DB.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// Mark payment completed
	_, err = tx.ExecContext(r.Context(), `
		UPDATE payments
		SET status = 'completed', updated_at = NOW()
		WHERE id = $1 AND status = 'pending'
	`, paymentRowID)
	if err != nil {
		return fmt.Errorf("update payment: %w", err)
	}

	// Grant credits to personal wallet or agency pool
	var agencyID *int
	if nullableAgency.Valid {
		a := int(nullableAgency.Int64)
		agencyID = &a
	}
	uid := userID
	if err := h.CreditService.AddCredits(&uid, agencyID, credits, "payram_buy", nil); err != nil {
		return fmt.Errorf("add credits: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	slog.Info("payram: credits granted", "ref", referenceID, "user_id", userID, "credits", credits)
	return nil
}

func (h *PayRamHandler) handlePaymentCancelled(r *http.Request, paymentRowID int, referenceID string) {
	_, err := h.DB.ExecContext(r.Context(), `
		UPDATE payments SET status = 'cancelled', updated_at = NOW()
		WHERE id = $1 AND status = 'pending'
	`, paymentRowID)
	if err != nil {
		slog.Error("payram: mark cancelled failed", "ref", referenceID, "error", err)
		return
	}
	slog.Info("payram: payment cancelled", "ref", referenceID)
}

// ─────────────────────────────────────────────────────────────────────────────
// Handler: GET /payments/payram/success
// NOTE: Do NOT grant credits here. Only the webhook grants credits.
// ─────────────────────────────────────────────────────────────────────────────

func (h *PayRamHandler) HandleSuccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html>
<html lang="sq"><head><title>Pagesa u krye!</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#f7f8fa;color:#0d1b2a}.card{background:#fff;border-radius:16px;padding:40px;text-align:center;box-shadow:0 4px 24px rgba(0,0,0,.08);max-width:420px}h1{font-size:24px;margin:0 0 8px}p{color:#6b7a8d;margin:0 0 24px;line-height:1.6}.btn{display:inline-block;background:#e85d26;color:#fff;padding:12px 24px;border-radius:10px;text-decoration:none;font-weight:600}</style></head>
<body><div class="card">
  <h1>&#x2705; Pagesa u krye me sukses!</h1>
  <p>Kreditet tuaja po shfaqen...</p>
  <p style="font-size:13px;color:#999;">Duke ju ridrejtuar te bilanci...</p>
  <a href="/balance" class="btn">Kthehu te bilanci</a>
</div>
<script>
  setTimeout(function() { window.location.href = '/balance?payram=success'; }, 3000);
</script>
</body></html>`)
}

// Handler: GET /payments/payram/cancel
func (h *PayRamHandler) HandleCancel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html>
<html lang="sq"><head><title>Pagesa u anulua</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#f7f8fa;color:#0d1b2a}.card{background:#fff;border-radius:16px;padding:40px;text-align:center;box-shadow:0 4px 24px rgba(0,0,0,.08);max-width:420px}h1{font-size:24px;margin:0 0 8px}p{color:#6b7a8d;margin:0 0 24px;line-height:1.6}.btn{display:inline-block;background:#e85d26;color:#fff;padding:12px 24px;border-radius:10px;text-decoration:none;font-weight:600}</style></head>
<body><div class="card">
  <h1>&#x274c; Pagesa u anulua</h1>
  <p>Nuk ju &#235;sht&#235; ngarkuar asgj&#235;.</p>
  <a href="/balance" class="btn">Provo p&#235;rs&#235;ri</a>
</div></body></html>`)
}
