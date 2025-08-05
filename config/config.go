package config

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "github.com/lib/pq"
)

var (
	DB                *sql.DB
	JWTSecret        = []byte(getEnvOrDefault("JWT_SECRET", "your-256-bit-secret"))
	StripeWebhookSecret = getEnvOrDefault("STRIPE_WEBHOOK_SECRET", "whsec_test_your_webhook_secret")
)

func InitDB() {
	connStr := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		getEnvOrDefault("DB_HOST", "localhost"),
		getEnvOrDefault("DB_PORT", "5432"),
		getEnvOrDefault("DB_USER", "postgres"),
		getEnvOrDefault("DB_PASSWORD", "postgres"),
		getEnvOrDefault("DB_NAME", "tech_gym"))

	var err error
	DB, err = sql.Open("postgres", connStr)
	if err != nil {
		log.Fatal(err)
	}

	err = DB.Ping()
	if err != nil {
		log.Fatal(err)
	}

	// Create tables if they don't exist
	err = createTables()
	if err != nil {
		log.Fatal("Error creating tables:", err)
	}
}

func getEnvOrDefault(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

func createTables() error {
	// Create users table with admin flag
	_, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id SERIAL PRIMARY KEY,
			email VARCHAR(255) UNIQUE NOT NULL,
			password_hash VARCHAR(255) NOT NULL,
			is_admin BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return err
	}

	// Create gyms table
	_, err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS gyms (
			id SERIAL PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			address TEXT,
			max_capacity INT NOT NULL,
			current_occupancy INT DEFAULT 0,
			base_price DECIMAL(10,2) NOT NULL,
			flash_sale_price DECIMAL(10,2),
			flash_sale_end_time TIMESTAMP WITH TIME ZONE,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return err
	}

	// Create gym_visits table
	_, err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS gym_visits (
			id SERIAL PRIMARY KEY,
			user_id INT REFERENCES users(id),
			gym_id INT REFERENCES gyms(id),
			check_in_time TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
			check_out_time TIMESTAMP WITH TIME ZONE,
			price_charged DECIMAL(10,2),
			penalty_charged DECIMAL(10,2) DEFAULT 0,
			qr_code TEXT,
			qr_expiry TIMESTAMP WITH TIME ZONE
		)
	`)
	if err != nil {
		return err
	}

	// Create waitlist table
	_, err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS waitlist (
			id SERIAL PRIMARY KEY,
			user_id INT REFERENCES users(id),
			gym_id INT REFERENCES gyms(id),
			position INT NOT NULL,
			joined_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
			notified BOOLEAN DEFAULT FALSE,
			UNIQUE(user_id, gym_id)
		)
	`)
	if err != nil {
		return err
	}

	// Create user_selected_gym table
	_, err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS user_selected_gym (
			user_id INT REFERENCES users(id),
			gym_id INT REFERENCES gyms(id),
			selected_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (user_id)
		)
	`)
	if err != nil {
		return err
	}

	// Create stripe_transactions table
	_, err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS stripe_transactions (
			id SERIAL PRIMARY KEY,
			user_id INT REFERENCES users(id),
			gym_visit_id INT REFERENCES gym_visits(id),
			amount DECIMAL(10,2) NOT NULL,
			stripe_charge_id VARCHAR(255),
			status VARCHAR(50),
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
		)
	`)

	return err
}
