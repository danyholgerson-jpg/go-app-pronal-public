package services

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
)

// TwilioVerifyResponse matches the PHP twilio_verify.php response format.
type TwilioVerifyResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// TwilioService handles phone verification via Twilio Verify API.
type TwilioService struct {
	cfg *config.Config
}

// NewTwilioService creates a new TwilioService.
func NewTwilioService(cfg *config.Config) *TwilioService {
	return &TwilioService{cfg: cfg}
}

// SendVerificationCode sends a verification code via Twilio Verify API
// using raw HTTP POST (matching the PHP approach, not the SDK).
// channel can be "sms" or "call".
func (s *TwilioService) SendVerificationCode(phone, channel string) error {
	// Normalize phone to E.164 format
	phone = normalizePhone(phone)

	// Validate channel
	if channel == "" {
		channel = "sms"
	}
	if channel != "sms" && channel != "call" {
		channel = "sms"
	}

	apiURL := fmt.Sprintf("https://verify.twilio.com/v2/Services/%s/Verifications", s.cfg.TwilioVerifySID)

	data := url.Values{}
	data.Set("To", phone)
	data.Set("Channel", channel)

	req, err := http.NewRequest("POST", apiURL, strings.NewReader(data.Encode()))
	if err != nil {
		return fmt.Errorf("twilio: create request: %w", err)
	}

	req.SetBasicAuth(s.cfg.TwilioSID, s.cfg.TwilioToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("twilio: send verification: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("twilio: read response: %w", err)
	}

	var twilioResp TwilioVerifyResponse
	if err := json.Unmarshal(body, &twilioResp); err != nil {
		// Try parsing error response
		var errResp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &errResp) == nil && errResp.Message != "" {
			return fmt.Errorf("twilio: verification failed: %s", errResp.Message)
		}
		return fmt.Errorf("twilio: parse response: %w", err)
	}

	// Check status from Twilio response
	if resp.StatusCode >= 400 {
		return fmt.Errorf("twilio: HTTP %d: %s", resp.StatusCode, string(body))
	}

	// Match PHP: return status and message silently
	_ = twilioResp
	return nil
}

// CheckVerificationCode checks a verification code via Twilio Verify API.
// Returns (true, nil) if valid, (false, nil) if invalid, or (false, error) for system errors.
func (s *TwilioService) CheckVerificationCode(phone, code string) (bool, error) {
	phone = normalizePhone(phone)

	apiURL := fmt.Sprintf("https://verify.twilio.com/v2/Services/%s/VerificationCheck", s.cfg.TwilioVerifySID)

	data := url.Values{}
	data.Set("To", phone)
	data.Set("Code", code)

	req, err := http.NewRequest("POST", apiURL, strings.NewReader(data.Encode()))
	if err != nil {
		return false, fmt.Errorf("twilio: create check request: %w", err)
	}

	req.SetBasicAuth(s.cfg.TwilioSID, s.cfg.TwilioToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("twilio: check verification: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("twilio: read check response: %w", err)
	}

	var checkResp struct {
		Status  string `json:"status"`
		Valid   bool   `json:"valid"`
		Message string `json:"message"`
	}

	if err := json.Unmarshal(body, &checkResp); err != nil {
		var errResp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &errResp) == nil && errResp.Message != "" {
			return false, fmt.Errorf("twilio: check failed: %s", errResp.Message)
		}
		return false, fmt.Errorf("twilio: parse check response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return false, fmt.Errorf("twilio: check HTTP %d: %s", resp.StatusCode, string(body))
	}

	return checkResp.Valid, nil
}

// normalizePhone ensures the phone is in E.164 format (+countrycodenumber).
func normalizePhone(phone string) string {
	phone = strings.TrimSpace(phone)
	phone = strings.ReplaceAll(phone, " ", "")
	phone = strings.ReplaceAll(phone, "-", "")
	phone = strings.ReplaceAll(phone, "(", "")
	phone = strings.ReplaceAll(phone, ")", "")

	if phone == "" {
		return phone
	}

	// Ensure leading +
	if !strings.HasPrefix(phone, "+") {
		phone = "+" + phone
	}

	return phone
}
