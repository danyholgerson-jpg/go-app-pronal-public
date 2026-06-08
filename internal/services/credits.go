package services

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
)

// CreditService handles all credit operations for users and agencies.
type CreditService struct {
	DB *sql.DB
}

// NewCreditService creates a new CreditService.
func NewCreditService(db *sql.DB) *CreditService {
	return &CreditService{DB: db}
}

// AddCredits adds credits to a user's or agency's balance and records
// the transaction in credits_history. If both userID and agencyID are nil,
// the credit is recorded as a system-level operation.
func (s *CreditService) AddCredits(userID, agencyID *int, amount int, txType string, referenceID *int) error {
	if amount <= 0 {
		return fmt.Errorf("credits: amount must be positive")
	}

	// Validate transaction type
	if !isValidTxType(txType) {
		return fmt.Errorf("credits: invalid transaction type: %s", txType)
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return fmt.Errorf("credits: begin tx: %w", err)
	}
	defer tx.Rollback()

	// Upsert credits row
	if userID != nil {
		_, err = tx.Exec(
			`INSERT INTO credits (user_id, agency_id, credits)
			 VALUES ($1, $2, $3)
			 ON CONFLICT (user_id, agency_id)
			 DO UPDATE SET credits = credits.credits + $3`,
			*userID, agencyID, amount,
		)
		if err != nil {
			return fmt.Errorf("credits: upsert: %w", err)
		}
	}

	// Record in credits_history with a descriptive type
	historyType := mapTxTypeToHistory(txType)
	_, err = tx.Exec(
		`INSERT INTO credits_history (user_id, agency_id, amount, type, reference_id, description)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		userID, agencyID, amount, historyType, referenceID, txType,
	)
	if err != nil {
		return fmt.Errorf("credits: history insert: %w", err)
	}

	return tx.Commit()
}

// GetBalance returns the total credit balance for a user or agency.
// If both userID and agencyID are provided, returns the combined balance.
func (s *CreditService) GetBalance(ctx context.Context, userID, agencyID *int) (int, error) {
	var total sql.NullInt64

	query := `SELECT COALESCE(SUM(credits), 0) FROM credits WHERE`
	var args []interface{}
	var conditions []string

	argIdx := 1
	if userID != nil {
		conditions = append(conditions, fmt.Sprintf("user_id = $%d", argIdx))
		args = append(args, *userID)
		argIdx++
	}
	if agencyID != nil {
		conditions = append(conditions, fmt.Sprintf("agency_id = $%d", argIdx))
		args = append(args, *agencyID)
		argIdx++
	}

	if len(conditions) == 0 {
		return 0, fmt.Errorf("credits: at least one of userID or agencyID must be provided")
	}

	query += " " + joinConditions(conditions, " OR ")

	err := s.DB.QueryRowContext(ctx, query, args...).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("credits: get balance: %w", err)
	}

	return int(total.Int64), nil
}

// TransferCredits transfers credits from one simple user to another.
// Matches PHP api.php case 'transfer_credits' exactly.
func (s *CreditService) TransferCredits(ctx context.Context, fromUserID, toUserID, amount int) error {
	if amount <= 0 {
		return fmt.Errorf("credits: transfer amount must be positive")
	}
	if fromUserID == toUserID {
		return fmt.Errorf("credits: cannot transfer to self")
	}

	// Idempotency: check for same transfer in last 60 seconds (matches PHP)
	var existing int
	err := s.DB.QueryRowContext(ctx,
		`SELECT 1 FROM credits_history
		 WHERE type = 'transfer' AND user_id = $1 AND reference_id = $2 AND amount = $3
		 AND created_at > NOW() - INTERVAL '60 seconds'
		 LIMIT 1`,
		fromUserID, toUserID, -amount,
	).Scan(&existing)
	if err == nil {
		return nil // Duplicate — return success silently (matches PHP)
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return fmt.Errorf("credits: begin tx: %w", err)
	}
	defer tx.Rollback()

	// Check sender balance (PHP: SELECT COALESCE(SUM(credits), 0) FROM credits WHERE user_id = ?)
	var fromBalance int
	err = tx.QueryRow(
		`SELECT COALESCE(SUM(credits), 0) FROM credits WHERE user_id = $1`,
		fromUserID,
	).Scan(&fromBalance)
	if err != nil {
		return fmt.Errorf("credits: check sender balance: %w", err)
	}

	if fromBalance < amount {
		return fmt.Errorf("credits: insufficient balance: have %d, need %d", fromBalance, amount)
	}

	// Sender: UPDATE only (must affect 1+ rows, matching PHP rowCount() check)
	result, err := tx.Exec(
		`UPDATE credits SET credits = credits - $1 WHERE user_id = $2 AND agency_id IS NULL`,
		amount, fromUserID,
	)
	if err != nil {
		return fmt.Errorf("credits: deduct from sender: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows < 1 {
		return fmt.Errorf("credits: no credits row found for your account")
	}

	// Record history for sender
	_, err = tx.Exec(
		`INSERT INTO credits_history (user_id, agency_id, amount, type, reference_id)
		 VALUES ($1, NULL, $2, 'transfer', $3)`,
		fromUserID, -amount, toUserID,
	)
	if err != nil {
		return fmt.Errorf("credits: history sender: %w", err)
	}

	// Recipient: UPDATE first, if 0 rows affected then INSERT new row (matches PHP)
	result, err = tx.Exec(
		`UPDATE credits SET credits = credits + $1 WHERE user_id = $2 AND agency_id IS NULL`,
		amount, toUserID,
	)
	if err != nil {
		return fmt.Errorf("credits: add to receiver: %w", err)
	}
	rows, _ = result.RowsAffected()
	if rows < 1 {
		_, err = tx.Exec(
			`INSERT INTO credits (user_id, agency_id, credits) VALUES ($1, NULL, $2)`,
			toUserID, amount,
		)
		if err != nil {
			return fmt.Errorf("credits: insert receiver row: %w", err)
		}
	}

	// Record history for receiver
	_, err = tx.Exec(
		`INSERT INTO credits_history (user_id, agency_id, amount, type, reference_id)
		 VALUES ($1, NULL, $2, 'transfer', $3)`,
		toUserID, amount, fromUserID,
	)
	if err != nil {
		return fmt.Errorf("credits: history receiver: %w", err)
	}

	return tx.Commit()
}

// UseCredits deducts credits with a balance check.
// Returns (true, nil) if credits were used, (false, nil) if insufficient balance.
func (s *CreditService) UseCredits(userID, agencyID *int, amount int, txType string, referenceID *int) (bool, error) {
	if amount <= 0 {
		return false, fmt.Errorf("credits: usage amount must be positive")
	}

	if !isValidTxType(txType) {
		return false, fmt.Errorf("credits: invalid transaction type: %s", txType)
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return false, fmt.Errorf("credits: begin tx: %w", err)
	}
	defer tx.Rollback()

	// Check balance
	var currentBalance sql.NullInt64
	var balanceQuery string
	var balanceArgs []interface{}
	if agencyID != nil {
		// When checking agency credits, sum ALL credits for this agency (any user)
		balanceQuery = `SELECT SUM(credits) FROM credits WHERE agency_id = $1`
		balanceArgs = append(balanceArgs, *agencyID)
	} else {
		// Personal credits only
		balanceQuery = `SELECT SUM(credits) FROM credits WHERE user_id = $1 AND agency_id IS NULL`
		balanceArgs = append(balanceArgs, *userID)
	}
	slog.Debug("credits: UseCredits balance check", "query", balanceQuery, "args", balanceArgs, "amount", amount)
	err = tx.QueryRow(balanceQuery, balanceArgs...).Scan(&currentBalance)
	if err != nil {
		if err == sql.ErrNoRows {
			currentBalance.Int64 = 0
			currentBalance.Valid = true
		} else {
			return false, fmt.Errorf("credits: check balance: %w", err)
		}
	}
	slog.Debug("credits: UseCredits balance result", "balance", currentBalance.Int64, "valid", currentBalance.Valid)

	if int(currentBalance.Int64) < amount {
		slog.Warn("credits: insufficient balance", "balance", currentBalance.Int64, "amount", amount, "userID", userID, "agencyID", agencyID)
		return false, nil // insufficient balance
	}

	// Deduct credits
	var deductQuery string
	var deductArgs []interface{}
	deductArgs = append(deductArgs, amount)
	if agencyID != nil {
		// Deduct from any row with this agency_id (pick the one with most credits)
		deductQuery = `UPDATE credits SET credits = credits - $1
		 WHERE agency_id = $2 AND credits > 0
		 AND user_id = (
		   SELECT user_id FROM credits WHERE agency_id = $2 AND credits > 0
		   ORDER BY credits DESC LIMIT 1
		 )`
		deductArgs = append(deductArgs, *agencyID)
	} else {
		deductQuery = `UPDATE credits SET credits = credits - $1 WHERE user_id = $2 AND agency_id IS NULL`
		deductArgs = append(deductArgs, *userID)
	}

	_, err = tx.Exec(deductQuery, deductArgs...)
	if err != nil {
		return false, fmt.Errorf("credits: deduct: %w", err)
	}

	// Record history
	historyType := mapTxTypeToHistory(txType)
	_, err = tx.Exec(
		`INSERT INTO credits_history (user_id, agency_id, amount, type, reference_id, description)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		userID, agencyID, -amount, historyType, referenceID, txType,
	)
	if err != nil {
		return false, fmt.Errorf("credits: history: %w", err)
	}

	return true, tx.Commit()
}

// isValidTxType checks if the transaction type is one of the allowed values.
func isValidTxType(txType string) bool {
	switch txType {
	case "buy", "new_account_user", "new_account_agency",
		"transfer_out", "transfer_in",
		"use_create_post", "use_edit_post",
		"use_ask_review", "refund_ask_review", "refund_non_accepted",
		"use_revive_post":
		return true
	default:
		return false
	}
}

// mapTxTypeToHistory maps the business transaction types to the
// credits_history.type enum values.
func mapTxTypeToHistory(txType string) string {
	switch txType {
	case "buy":
		return "purchase"
	case "use_create_post", "use_edit_post", "use_ask_review", "use_revive_post":
		return "usage"
	case "refund_non_accepted", "refund_ask_review":
		return "refund"
	case "new_account_user", "new_account_agency":
		return "bonus"
	case "transfer_out", "transfer_in":
		return "transfer"
	default:
		return "adjustment"
	}
}

// GetBalanceForUserAndAgency returns the combined balance for a user and their agency.
// If agencyID is nil, returns only the user's personal balance.
func (s *CreditService) GetBalanceForUserAndAgency(ctx context.Context, userID int, agencyID *int) (int, error) {
	return s.GetBalance(ctx, &userID, agencyID)
}

// Helper to join conditions with an operator.
func joinConditions(conditions []string, op string) string {
	if len(conditions) == 0 {
		return ""
	}
	result := conditions[0]
	for _, c := range conditions[1:] {
		result += " " + op + " " + c
	}
	return result
}
