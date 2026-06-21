// internal/payment/payram_client.go
//
// PayRam API client for PronaAL.
// Docs: https://docs.payram.com/api-integration/payments-api
//
// PayRam is a self-hosted, self-custodied card-to-crypto gateway.
// Customers pay by card; merchant receives USDC/USDT directly in their wallet.
// No signup, no KYB, no custody risk.
//
// PayRam server setup (one command on Ubuntu VPS, 2CPU/8GB RAM):
//   bash <(curl -fsSL https://payram.com/setup_payram.sh)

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

// PayRamClient holds the HTTP client and credentials for the PayRam API.
type PayRamClient struct {
	APIKey     string
	BaseURL    string // e.g. "https://your-payram-server:8443"
	HTTPClient *http.Client
}

// NewPayRamClient creates a new PayRamClient.
func NewPayRamClient(apiKey, baseURL string) *PayRamClient {
	return &PayRamClient{
		APIKey:  apiKey,
		BaseURL: baseURL,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// PayRamCreateRequest is the body for POST /api/v1/payment
type PayRamCreateRequest struct {
	CustomerEmail string  `json:"customerEmail"`
	CustomerID    string  `json:"customerID"`
	AmountInUSD   float64 `json:"amountInUSD"`
}

// PayRamCreateResponse is what PayRam returns after creating a payment.
type PayRamCreateResponse struct {
	Host        string `json:"host"`
	ReferenceID string `json:"reference_id"`
	URL         string `json:"url"` // hosted checkout page — redirect user here
}

// PaymentStatusResponse is what PayRam returns for GET /api/v1/payment/reference/:id
type PayRamStatusResponse struct {
	InvoiceID    string `json:"invoiceID"`
	CustomerID   string `json:"customerID"`
	AmountInUSD  string `json:"amountInUSD"`
	PaymentState string `json:"paymentState"` // OPEN | FILLED | PARTIALLY_FILLED | OVER_FILLED | CANCELLED
	MerchantName string `json:"merchantName"`
	ReferenceID  string `json:"referenceID"`
	CreatedAt    string `json:"createdAt"`
}

// CreatePayment creates a PayRam hosted checkout session.
// Returns the checkout URL to redirect the user to.
func (c *PayRamClient) CreatePayment(ctx context.Context, req PayRamCreateRequest) (*PayRamCreateResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("payram: marshal request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/api/v1/payment", c.BaseURL)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("payram: create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("API-Key", c.APIKey)

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("payram: http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("payram: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("payram: unexpected status %d: %s", resp.StatusCode, string(respBody))
	}

	var result PayRamCreateResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("payram: unmarshal response: %w", err)
	}
	return &result, nil
}

// GetPaymentStatus polls the PayRam API for the current payment state.
// Use this to verify before granting credits (do not rely solely on webhook params).
func (c *PayRamClient) GetPaymentStatus(ctx context.Context, referenceID string) (*PayRamStatusResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/payment/reference/%s", c.BaseURL, referenceID)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("payram: create status request: %w", err)
	}
	httpReq.Header.Set("API-Key", c.APIKey)

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("payram: status http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("payram: read status response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("payram: status unexpected %d: %s", resp.StatusCode, string(respBody))
	}

	var result PayRamStatusResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("payram: unmarshal status: %w", err)
	}
	return &result, nil
}
