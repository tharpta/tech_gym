package models

import (
	"fmt"
	"time"

	"github.com/tylertharp/tech_gym/config"
)

type Visit struct {
	ID             int
	UserID         int
	GymID          int
	CheckInTime    time.Time
	CheckOutTime   *time.Time
	PriceCharged   float64
	PenaltyCharged float64
	QRCode         string
	QRExpiry       time.Time
	ScannedAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// GetActiveVisit returns the active visit for a user if one exists
func GetActiveVisit(userID int) (*Visit, error) {
	var visit Visit
	err := config.DB.QueryRow(`
		SELECT id, user_id, gym_id, check_in_time, check_out_time, 
		       price_charged, penalty_charged, qr_code, qr_expiry, scanned_at,
		       created_at, updated_at
		FROM gym_visits 
		WHERE user_id = $1 AND check_out_time IS NULL AND scanned_at IS NOT NULL
		LIMIT 1`,
		userID).Scan(
		&visit.ID, &visit.UserID, &visit.GymID, &visit.CheckInTime,
		&visit.CheckOutTime, &visit.PriceCharged, &visit.PenaltyCharged,
		&visit.QRCode, &visit.QRExpiry, &visit.ScannedAt,
		&visit.CreatedAt, &visit.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &visit, nil
}

// GetUnscannedVisit returns any unscanned visit for a user
func GetUnscannedVisit(userID int) (*Visit, error) {
	var visit Visit
	err := config.DB.QueryRow(`
		SELECT id, user_id, gym_id, check_in_time, check_out_time, 
		       price_charged, penalty_charged, qr_code, qr_expiry, scanned_at,
		       created_at, updated_at
		FROM gym_visits 
		WHERE user_id = $1 AND check_out_time IS NULL AND scanned_at IS NULL
		LIMIT 1`,
		userID).Scan(
		&visit.ID, &visit.UserID, &visit.GymID, &visit.CheckInTime,
		&visit.CheckOutTime, &visit.PriceCharged, &visit.PenaltyCharged,
		&visit.QRCode, &visit.QRExpiry, &visit.ScannedAt,
		&visit.CreatedAt, &visit.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &visit, nil
}

// CreateVisit creates a new gym visit
func CreateVisit(userID, gymID int, qrCode string, qrExpiry time.Time, price float64) (*Visit, error) {
	// Check if user already has an active visit
	active, _ := GetActiveVisit(userID)
	if active != nil {
		return nil, fmt.Errorf("user already has an active gym visit")
	}

	// Check if user has an unscanned visit
	unscanned, _ := GetUnscannedVisit(userID)
	if unscanned != nil {
		return nil, fmt.Errorf("you have a pending QR code that hasn't been scanned yet")
	}

	var visit Visit
	err := config.DB.QueryRow(`
		INSERT INTO gym_visits (user_id, gym_id, qr_code, qr_expiry, price_charged, scanned_at)
		VALUES ($1, $2, $3, $4, $5, NULL)
		RETURNING id, user_id, gym_id, check_in_time, check_out_time, 
		          price_charged, penalty_charged, qr_code, qr_expiry, scanned_at,
		          created_at, updated_at`,
		userID, gymID, qrCode, qrExpiry, price).Scan(
		&visit.ID, &visit.UserID, &visit.GymID, &visit.CheckInTime,
		&visit.CheckOutTime, &visit.PriceCharged, &visit.PenaltyCharged,
		&visit.QRCode, &visit.QRExpiry, &visit.ScannedAt,
		&visit.CreatedAt, &visit.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &visit, nil
}

// CheckOut checks out a user from their gym visit
func (v *Visit) CheckOut() error {
	now := time.Now()
	_, err := config.DB.Exec(`
		UPDATE gym_visits 
		SET check_out_time = $1
		WHERE id = $2`,
		now, v.ID)
	if err != nil {
		return err
	}
	v.CheckOutTime = &now
	return nil
}

// ApplyPenalty applies a penalty charge to the visit
func (v *Visit) ApplyPenalty(amount float64) error {
	_, err := config.DB.Exec(`
		UPDATE gym_visits 
		SET penalty_charged = $1
		WHERE id = $2`,
		amount, v.ID)
	if err != nil {
		return err
	}
	v.PenaltyCharged = amount
	return nil
}

// Save updates the visit in the database
func (v *Visit) Save() error {
	_, err := config.DB.Exec(`
		UPDATE gym_visits 
		SET check_in_time = $1, check_out_time = $2, 
		    price_charged = $3, penalty_charged = $4,
		    qr_code = $5, qr_expiry = $6, scanned_at = $7
		WHERE id = $8`,
		v.CheckInTime, v.CheckOutTime,
		v.PriceCharged, v.PenaltyCharged,
		v.QRCode, v.QRExpiry, v.ScannedAt,
		v.ID)
	return err
}

// GetOverstayedVisits returns all visits that have exceeded the time limit without checkout
// GetVisitByQRCode returns a visit by its QR code
func GetVisitByQRCode(qrCode string) (*Visit, error) {
	var visit Visit
	err := config.DB.QueryRow(`
		SELECT id, user_id, gym_id, check_in_time, check_out_time, 
		       price_charged, penalty_charged, qr_code, qr_expiry, scanned_at
		FROM gym_visits 
		WHERE qr_code = $1
		LIMIT 1`,
		qrCode).Scan(
		&visit.ID, &visit.UserID, &visit.GymID, &visit.CheckInTime,
		&visit.CheckOutTime, &visit.PriceCharged, &visit.PenaltyCharged,
		&visit.QRCode, &visit.QRExpiry, &visit.ScannedAt,
		&visit.CreatedAt, &visit.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("failed to get visit by QR code: %v", err)
	}

	return &visit, nil
}

func GetOverstayedVisits() ([]Visit, error) {
	threeHoursAgo := time.Now().Add(-3 * time.Hour)
	rows, err := config.DB.Query(`
		SELECT id, user_id, gym_id, check_in_time, check_out_time, 
		       price_charged, penalty_charged, qr_code, qr_expiry
		FROM gym_visits 
		WHERE check_in_time < $1 
		AND check_out_time IS NULL 
		AND penalty_charged = 0`,
		threeHoursAgo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var visits []Visit
	for rows.Next() {
		var v Visit
		err := rows.Scan(
			&v.ID, &v.UserID, &v.GymID, &v.CheckInTime,
			&v.CheckOutTime, &v.PriceCharged, &v.PenaltyCharged,
			&v.QRCode, &v.QRExpiry)
		if err != nil {
			return nil, err
		}
		visits = append(visits, v)
	}
	return visits, nil
}
