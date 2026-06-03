// internal/payment/nexapay_verify.go
//
// Webhook signature verification for NexaPay.
// NexaPay signs its webhook payloads with HMAC-SHA256 using your webhook secret.
// NEVER skip this check — it prevents fake payment confirmations.

package payment

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

// NexaPayWebhookSignatureHeader is the HTTP header NexaPay sends the signature in.
// TODO: Confirm exact header name from nexapay.one/docs after account creation.
const NexaPayWebhookSignatureHeader = "X-NexaPay-Signature"

// ErrInvalidWebhookSignature is returned when a webhook signature doesn't match.
var ErrInvalidWebhookSignature = errors.New("nexapay: invalid webhook signature")

// VerifyWebhookSignature verifies that a webhook payload was sent by NexaPay.
//
// Parameters:
//   - payload: the raw request body bytes (read with io.ReadAll BEFORE json.Unmarshal)
//   - signature: the value of the X-NexaPay-Signature header
//   - secret: your NEXAPAY_WEBHOOK_SECRET from .env
//
// Returns nil if signature is valid, ErrInvalidWebhookSignature otherwise.
func VerifyWebhookSignature(payload []byte, signature, secret string) error {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := hex.EncodeToString(mac.Sum(nil))

	// Use hmac.Equal for constant-time comparison to prevent timing attacks
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return ErrInvalidWebhookSignature
	}
	return nil
}

// VerifyWebhookSignatureWithPrefix handles cases where NexaPay prefixes the
// signature with a scheme like "sha256=" (similar to GitHub/Stripe).
func VerifyWebhookSignatureWithPrefix(payload []byte, signatureHeader, secret string) error {
	const prefix = "sha256="
	signature := signatureHeader

	// Strip prefix if present
	if len(signatureHeader) > len(prefix) && signatureHeader[:len(prefix)] == prefix {
		signature = signatureHeader[len(prefix):]
	}

	return VerifyWebhookSignature(payload, signature, secret)
}
