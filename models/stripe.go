package models

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/stripe/stripe-go/v74"
	"github.com/stripe/stripe-go/v74/charge"
	"github.com/stripe/stripe-go/v74/refund"
	"github.com/stripe/stripe-go/v74/webhook"
	"github.com/tylertharp/tech_gym/config"
)

func init() {
	stripe.Key = os.Getenv("STRIPE_SECRET_KEY")
}

type StripeTransaction struct {
	ID            int
	UserID        int
	GymVisitID    int
	Amount        float64
	StripeChargeID string
	Status        string
	TransactionType string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// CreateTransaction creates a new Stripe transaction record
func CreateTransaction(userID, gymVisitID int, amount float64) (*StripeTransaction, error) {
	var tx StripeTransaction
	err := config.DB.QueryRow(`
		INSERT INTO stripe_transactions (user_id, gym_visit_id, amount, status)
		VALUES ($1, $2, $3, $4)
		RETURNING id, user_id, gym_visit_id, amount, stripe_charge_id, status`,
		userID, gymVisitID, amount, "pending").Scan(
		&tx.ID, &tx.UserID, &tx.GymVisitID, &tx.Amount,
		&tx.StripeChargeID, &tx.Status)
	if err != nil {
		return nil, err
	}
	return &tx, nil
}

// ProcessPayment processes the payment through Stripe
func (tx *StripeTransaction) ProcessPayment(token string) error {
	// Convert amount to cents for Stripe
	amountCents := int64(tx.Amount * 100)

	// Create charge
	params := &stripe.ChargeParams{
		Amount:      stripe.Int64(amountCents),
		Currency:    stripe.String(string(stripe.CurrencyUSD)),
		Source:      &stripe.PaymentSourceSourceParams{Token: stripe.String(token)},
		Description: stripe.String(fmt.Sprintf("Gym visit charge for user %d", tx.UserID)),
	}

	ch, err := charge.New(params)
	if err != nil {
		tx.Status = "failed"
		config.DB.Exec(`
			UPDATE stripe_transactions
			SET status = $1
			WHERE id = $2`,
			tx.Status, tx.ID)
		return err
	}

	tx.StripeChargeID = ch.ID
	tx.Status = "completed"
	_, err = config.DB.Exec(`
		UPDATE stripe_transactions
		SET stripe_charge_id = $1, status = $2
		WHERE id = $3`,
		tx.StripeChargeID, tx.Status, tx.ID)
	return err
}

// GetTransactionByVisitID gets a transaction by gym visit ID
func GetTransactionByVisitID(visitID int) (*StripeTransaction, error) {
	var tx StripeTransaction
	err := config.DB.QueryRow(`
		SELECT id, user_id, gym_visit_id, amount, stripe_charge_id, status, created_at, updated_at
		FROM stripe_transactions
		WHERE gym_visit_id = $1`, visitID).Scan(&tx.ID, &tx.UserID, &tx.GymVisitID, &tx.Amount, &tx.StripeChargeID, &tx.Status, &tx.CreatedAt, &tx.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("no transaction found for visit ID %d", visitID)
	}
	if err != nil {
		return nil, err
	}
	return &tx, nil
}

// SavePaymentMethod saves or updates a user's Stripe payment token
func SavePaymentMethod(userID int, token string) error {
	_, err := config.DB.Exec(`
		UPDATE users 
		SET stripe_token = $1
		WHERE id = $2`,
		token, userID)
	return err
}

// GetTransactionByID gets a transaction by ID
func GetTransactionByID(id int) (*StripeTransaction, error) {
	var tx StripeTransaction
	err := config.DB.QueryRow(`
		SELECT id, user_id, gym_visit_id, amount, stripe_charge_id, status, transaction_type, created_at, updated_at
		FROM stripe_transactions
		WHERE id = $1`, id).Scan(&tx.ID, &tx.UserID, &tx.GymVisitID, &tx.Amount, &tx.StripeChargeID, &tx.Status, &tx.TransactionType, &tx.CreatedAt, &tx.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("no transaction found with ID %d", id)
	}
	if err != nil {
		return nil, err
	}
	return &tx, nil
}

// RefundTransaction refunds a completed transaction
func RefundTransaction(transactionID int) error {
	tx, err := GetTransactionByID(transactionID)
	if err != nil {
		return err
	}

	if tx.Status != "completed" {
		return fmt.Errorf("cannot refund transaction with status: %s", tx.Status)
	}

	// Create Stripe refund
	params := &stripe.RefundParams{
		Charge: stripe.String(tx.StripeChargeID),
	}
	
	refund, err := refund.New(params)
	if err != nil {
		return err
	}

	// Create refund transaction record
	refundTx := &StripeTransaction{
		UserID:        tx.UserID,
		GymVisitID:    tx.GymVisitID,
		Amount:        -tx.Amount, // Negative amount for refunds
		Status:        "completed",
		StripeChargeID: refund.ID,
		TransactionType: "refund",
	}

	err = config.DB.QueryRow(`
		INSERT INTO stripe_transactions 
		(user_id, gym_visit_id, amount, status, stripe_charge_id, transaction_type)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`,
		refundTx.UserID, refundTx.GymVisitID, refundTx.Amount,
		refundTx.Status, refundTx.StripeChargeID, refundTx.TransactionType).Scan(&refundTx.ID)

	return err
}

// GetUserTransactions gets all transactions for a user
func GetUserTransactions(userID int) ([]*StripeTransaction, error) {
	rows, err := config.DB.Query(`
		SELECT id, user_id, gym_visit_id, amount, stripe_charge_id, status, 
		       transaction_type, created_at, updated_at
		FROM stripe_transactions
		WHERE user_id = $1
		ORDER BY created_at DESC`,
		userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var transactions []*StripeTransaction
	for rows.Next() {
		tx := &StripeTransaction{}
		err := rows.Scan(&tx.ID, &tx.UserID, &tx.GymVisitID, &tx.Amount,
			&tx.StripeChargeID, &tx.Status, &tx.TransactionType,
			&tx.CreatedAt, &tx.UpdatedAt)
		if err != nil {
			return nil, err
		}
		transactions = append(transactions, tx)
	}
	return transactions, rows.Err()
}

// HandleStripeWebhook handles incoming Stripe webhook events
func HandleStripeWebhook(payload []byte, signature string) error {
	event, err := webhook.ConstructEvent(payload, signature, config.StripeWebhookSecret)
	if err != nil {
		return err
	}

	switch event.Type {
	case "charge.failed":
		var ch stripe.Charge
		err := json.Unmarshal(event.Data.Raw, &ch)
		if err != nil {
			return err
		}
		return handleFailedCharge(ch.ID)
	
	case "charge.disputed":
		var ch stripe.Charge
		err := json.Unmarshal(event.Data.Raw, &ch)
		if err != nil {
			return err
		}
		return handleDispute(ch.ID)
	}

	return nil
}

func handleFailedCharge(chargeID string) error {
	return config.DB.QueryRow(`
		UPDATE stripe_transactions
		SET status = 'failed'
		WHERE stripe_charge_id = $1`,
		chargeID).Err()
}

func handleDispute(chargeID string) error {
	return config.DB.QueryRow(`
		UPDATE stripe_transactions
		SET status = 'disputed'
		WHERE stripe_charge_id = $1`,
		chargeID).Err()
}

// GetDynamicPrice calculates the price based on current gym occupancy
func GetDynamicPrice(basePrice float64, currentOccupancy, maxCapacity int) float64 {
	occupancyRate := float64(currentOccupancy) / float64(maxCapacity)
	
	// Price increases as occupancy increases
	if occupancyRate < 0.5 {
		// Below 50% occupancy: normal price
		return basePrice
	} else if occupancyRate < 0.8 {
		// 50-80% occupancy: 20% increase
		return basePrice * 1.2
	} else {
		// Above 80% occupancy: 50% increase
		return basePrice * 1.5
	}
}
