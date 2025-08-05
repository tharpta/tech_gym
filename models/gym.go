package models

import (
	"encoding/base64"
	"fmt"
	"math"
	"time"

	"github.com/skip2/go-qrcode"
	"github.com/tylertharp/tech_gym/config"
)

type Gym struct {
	ID               int
	Name             string
	Address          string
	MaxCapacity      int
	CurrentOccupancy int
	BasePrice        float64
	FlashSalePrice   *float64
	FlashSaleEndTime *time.Time
	CreatedAt        time.Time
}

// GetCurrentPrice returns the current price for the gym based on occupancy or flash sale
func (g *Gym) GetCurrentPrice() float64 {
	// Check if there's an active flash sale
	if g.FlashSalePrice != nil && g.FlashSaleEndTime != nil && time.Now().Before(*g.FlashSaleEndTime) {
		return *g.FlashSalePrice
	}

	// Calculate price based on occupancy (1 to 6 dollars)
	occupancyRatio := float64(g.CurrentOccupancy) / float64(g.MaxCapacity)
	priceRange := 5.0 // $6 max - $1 min
	price := 1.0 + (priceRange * occupancyRatio)
	return math.Round(price*100) / 100 // Round to 2 decimal places
}

// IsAtCapacity checks if the gym is at full capacity
func (g *Gym) IsAtCapacity() bool {
	return g.CurrentOccupancy >= g.MaxCapacity
}

// GetAllGyms returns all gyms
func GetAllGyms() ([]Gym, error) {
	rows, err := config.DB.Query(`
		SELECT id, name, address, max_capacity, current_occupancy, base_price, 
		       flash_sale_price, flash_sale_end_time, created_at
		FROM gyms`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var gyms []Gym
	for rows.Next() {
		var g Gym
		err := rows.Scan(&g.ID, &g.Name, &g.Address, &g.MaxCapacity, &g.CurrentOccupancy,
			&g.BasePrice, &g.FlashSalePrice, &g.FlashSaleEndTime, &g.CreatedAt)
		if err != nil {
			return nil, err
		}
		gyms = append(gyms, g)
	}
	return gyms, nil
}

// GetGymByID returns a gym by its ID
func GetGymByID(id int) (*Gym, error) {
	var g Gym
	err := config.DB.QueryRow(`
		SELECT id, name, address, max_capacity, current_occupancy, base_price, 
		       flash_sale_price, flash_sale_end_time, created_at
		FROM gyms WHERE id = $1`, id).Scan(
		&g.ID, &g.Name, &g.Address, &g.MaxCapacity, &g.CurrentOccupancy,
		&g.BasePrice, &g.FlashSalePrice, &g.FlashSaleEndTime, &g.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// SetFlashSale sets a flash sale price and duration for the gym
func (g *Gym) SetFlashSale(price float64, duration time.Duration) error {
	endTime := time.Now().Add(duration)
	_, err := config.DB.Exec(`
		UPDATE gyms 
		SET flash_sale_price = $1, flash_sale_end_time = $2
		WHERE id = $3`,
		price, endTime, g.ID)
	if err != nil {
		return err
	}
	g.FlashSalePrice = &price
	g.FlashSaleEndTime = &endTime
	return nil
}

// ClearFlashSale removes the flash sale from the gym
func (g *Gym) ClearFlashSale() error {
	_, err := config.DB.Exec(`
		UPDATE gyms 
		SET flash_sale_price = NULL, flash_sale_end_time = NULL
		WHERE id = $1`,
		g.ID)
	if err != nil {
		return err
	}
	g.FlashSalePrice = nil
	g.FlashSaleEndTime = nil
	return nil
}

// UpdateOccupancy updates the current occupancy of the gym
func (g *Gym) UpdateOccupancy(delta int) error {
	newOccupancy := g.CurrentOccupancy + delta
	if newOccupancy < 0 {
		return fmt.Errorf("occupancy cannot be negative")
	}
	if newOccupancy > g.MaxCapacity {
		return fmt.Errorf("occupancy cannot exceed maximum capacity")
	}

	_, err := config.DB.Exec(`
		UPDATE gyms 
		SET current_occupancy = $1
		WHERE id = $2`,
		newOccupancy, g.ID)
	if err != nil {
		return err
	}
	g.CurrentOccupancy = newOccupancy
	return nil
}

// GenerateQRCode generates a QR code for gym entry
func (g *Gym) GenerateQRCode(userID int) (string, string, time.Time, error) {
	// Generate a unique token that includes the gym ID, user ID, and timestamp
	expiry := time.Now().Add(1 * time.Minute)
	token := fmt.Sprintf("%d:%d:%d", g.ID, userID, expiry.Unix())

	// Generate QR code directly
	png, err := qrcode.Encode(token, qrcode.High, 256)
	if err != nil {
		return "", "", time.Time{}, err
	}

	// Convert to base64 and add data URL prefix
	qrBase64 := base64.StdEncoding.EncodeToString(png)
	dataURL := fmt.Sprintf("data:image/png;base64,%s", qrBase64)
	return token, dataURL, expiry, nil
}
