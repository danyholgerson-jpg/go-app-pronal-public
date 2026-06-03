// internal/payment/nexapay_client.go
//
// NexaPay API client for PronaAL.
// Docs: https://nexapay.one/docs  (requires account — no KYC)
//
// TODO after account creation:
//   - Verify exact endpoint paths from the NexaPay dashboard docs
//   - Confirm request field names (amount_cents vs amount_usd, etc.)
//   - Confirm webhook signature header name (X-NexaPay-Signature assumed)
//   - Test with a small amount before going live

package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ─────────────────────────────────────────────────────────────────────────────
// Types
// ─────────────────────────────────────────────────────────────────────────────

// NexaPayClient holds the HTTP client and credentials for the NexaPay API.
type NexaPayClient struct {
	APIKey     string
	APIBase    string
	HTTPClient *http.Client
}

// CreatePaymentRequest is the body sent to NexaPay to create a hosted checkout session.
// TODO: Verify exact field names against nexapay.one/docs after account creation.
type CreatePaymentRequest struct {
	Amount             float64           `json:"amount"`              // USD amount, e.g. 9.99
	Currency           string            `json:"currency"`            // "USD"
	SettlementCurrency string            `json:"settlement_currency"` // "USDC" | "USDT"
	WalletAddress      string            `json:"wallet_address"`      // your Solana wallet
	SuccessURL         string            `json:"success_url"`
	CancelURL          string            `json:"cancel_url"`
	Metadata           map[string]string `json:"metadata"` // user_id, package_id, credits
}

// CreatePaymentResponse is what NexaPay returns after creating a session.
// TODO: Verify exact field names from docs/dashboard.
type CreatePaymentResponse struct {
	PaymentID   string `json:"payment_id"`   // NexaPay's internal payment identifier
	CheckoutURL string `json:"checkout_url"` // Hosted page — redirect user here
	Status      string `json:"status"`       // e.g. "created"
}

// NexaPayWebhookPayload is the body NexaPay POSTs to your webhook endpoint.
// TODO: Verify exact field names from NexaPay dashboard webhook docs.
type NexaPayWebhookPayload struct {
	PaymentID          string            `json:"payment_id"`
	Status             string            `json:"status"` // "completed" | "failed" | "expired"
	Amount             float64           `json:"amount"`
	Currency           string            `json:"currency"`
	SettlementCurrency string            `json:"settlement_currency"`
	SettlementAmount   float64           `json:"settlement_amount"`
	WalletAddress      string            `json:"wallet_address"`
	TxHash             string            `json:"tx_hash"` // blockchain transaction hash
	Metadata           map[string]string `json:"metadata"`
	CreatedAt          time.Time         `json:"created_at"`
}

// NexaPayAPIError represents an error response from the NexaPay API.
type NexaPayAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *NexaPayAPIError) Error() string {
	return fmt.Sprintf("nexapay api error %d: %s", e.Code, e.Message)
}

// ─────────────────────────────────────────────────────────────────────────────
// Constructor
// ─────────────────────────────────────────────────────────────────────────────

// NewNexaPayClient creates a new NexaPay API client.
func NewNexaPayClient(apiKey, apiBase string) *NexaPayClient {
	return &NexaPayClient{
		APIKey:  apiKey,
		APIBase: apiBase,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// API Methods
// ─────────────────────────────────────────────────────────────────────────────

// CreatePayment creates a hosted checkout session on NexaPay.
// Returns the checkout URL to redirect the user to.
func (c *NexaPayClient) CreatePayment(ctx context.Context, req CreatePaymentRequest) (*CreatePaymentResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("nexapay: marshal request: %w", err)
	}

	// TODO: Confirm exact endpoint path from nexapay.one/docs
	endpoint := fmt.Sprintf("%s/payments", c.APIBase)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("nexapay: create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	// TODO: Confirm auth header format — could be Bearer token, X-Api-Key, or Authorization
	httpReq.Header.Set("X-Api-Key", c.APIKey)

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("nexapay: http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("nexapay: read response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		var apiErr NexaPayAPIError
		if err := json.Unmarshal(respBody, &apiErr); err != nil {
			return nil, fmt.Errorf("nexapay: unexpected status %d: %s", resp.StatusCode, string(respBody))
		}
		return nil, &apiErr
	}

	var result CreatePaymentResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("nexapay: unmarshal response: %w", err)
	}

	return &result, nil
}

// GetPaymentStatus fetches the current status of a payment from NexaPay.
// Use this as a fallback if a webhook is delayed or missed.
func (c *NexaPayClient) GetPaymentStatus(ctx context.Context, paymentID string) (*NexaPayWebhookPayload, error) {
	// TODO: Confirm exact endpoint path from nexapay.one/docs
	endpoint := fmt.Sprintf("%s/payments/%s", c.APIBase, paymentID)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("nexapay: create request: %w", err)
	}

	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("X-Api-Key", c.APIKey)

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("nexapay: http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("nexapay: read response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nexapay: unexpected status %d: %s", resp.StatusCode, string(respBody))
	}

	var result NexaPayWebhookPayload
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("nexapay: unmarshal response: %w", err)
	}

	return &result, nil
}
