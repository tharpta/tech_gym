package models

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/tylertharp/tech_gym/config"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID           int
	Email        string
	PasswordHash string
	IsAdmin      bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	SelectedGym  *Gym
}

func CreateUser(email, password string) error {
	// Validate email format
	if !isValidEmail(email) {
		return fmt.Errorf("invalid email format")
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	// Insert user
	_, err = config.DB.Exec(`
		INSERT INTO users (email, password_hash)
		VALUES ($1, $2)`,
		email, string(hashedPassword))
	return err
}

func GetUserByEmail(email string) (*User, error) {
	user := &User{}
	err := config.DB.QueryRow(`
		SELECT id, email, password_hash, is_admin, created_at, updated_at
		FROM users WHERE email = $1`,
		email).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.IsAdmin, &user.CreatedAt, &user.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("user not found")
	}
	if err != nil {
		return nil, fmt.Errorf("database error: %v", err)
	}

	// Get selected gym if exists
	var gymID int
	err = config.DB.QueryRow(`
		SELECT gym_id FROM user_selected_gym WHERE user_id = $1`,
		user.ID).Scan(&gymID)
	if err == nil {
		user.SelectedGym, _ = GetGymByID(gymID)
	}

	return user, nil
}

func GetUserByID(id int) (*User, error) {
	user := &User{}
	err := config.DB.QueryRow(`
		SELECT id, email, password_hash, is_admin, created_at, updated_at
		FROM users WHERE id = $1`,
		id).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.IsAdmin, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		return nil, err
	}

	// Get selected gym if exists
	var gymID int
	err = config.DB.QueryRow(`
		SELECT gym_id FROM user_selected_gym WHERE user_id = $1`,
		user.ID).Scan(&gymID)
	if err == nil {
		user.SelectedGym, _ = GetGymByID(gymID)
	}

	return user, nil
}

func (u *User) ValidatePassword(password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password))
	return err == nil
}

func (u *User) GenerateJWT() (string, error) {
	claims := jwt.MapClaims{
		"user_id": u.ID,
		"email":   u.Email,
		"exp":     time.Now().Add(24 * time.Hour).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(config.JWTSecret))
}

func ValidateJWT(tokenString string) (*jwt.Token, error) {
	return jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(config.JWTSecret), nil
	})
}

func isValidEmail(email string) bool {
	// Basic email validation
	return strings.Contains(email, "@") && strings.Contains(email, ".")
}

// GetUserFromSession gets a user from the session cookie
func GetUserFromSession(r *http.Request) (*User, error) {
	cookie, err := r.Cookie("jwt_token")
	if err != nil {
		return nil, err
	}

	// Parse JWT token
	token, err := ValidateJWT(cookie.Value)
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}

	userID := int(claims["user_id"].(float64))
	return GetUserByID(userID)
}

// SelectGym sets the user's selected gym
func (u *User) SelectGym(gymID int) error {
	// Get the gym to make sure it exists
	gym, err := GetGymByID(gymID)
	if err != nil {
		return fmt.Errorf("gym not found")
	}

	// Check if user has an active visit
	visit, _ := GetActiveVisit(u.ID)
	if visit != nil {
		return fmt.Errorf("cannot change gym while checked in")
	}

	// Update or insert the selection
	_, err = config.DB.Exec(`
		INSERT INTO user_selected_gym (user_id, gym_id)
		VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE
		SET gym_id = $2, selected_at = CURRENT_TIMESTAMP`,
		u.ID, gymID)
	if err != nil {
		return err
	}

	u.SelectedGym = gym
	return nil
}

// ClearGymSelection clears the user's gym selection
func (u *User) ClearGymSelection() error {
	_, err := config.DB.Exec(`
		DELETE FROM user_selected_gym
		WHERE user_id = $1`,
		u.ID)
	if err != nil {
		return err
	}

	u.SelectedGym = nil
	return nil
}

// Save updates the user in the database
func (u *User) Save() error {
	var selectedGymID *int
	if u.SelectedGym != nil {
		selectedGymID = &u.SelectedGym.ID
	}

	_, err := config.DB.Exec(`
		UPDATE users
		SET email = $1, password_hash = $2, is_admin = $3, updated_at = $4, selected_gym_id = $5
		WHERE id = $6`,
		u.Email, u.PasswordHash, u.IsAdmin, time.Now(),
		selectedGymID, u.ID)
	return err
}

// GetSelectedGym returns the user's currently selected gym
func (u *User) GetSelectedGym() (*Gym, error) {
	if u.SelectedGym != nil {
		return u.SelectedGym, nil
	}

	var gymID sql.NullInt64
	err := config.DB.QueryRow(`
		SELECT gym_id FROM user_selected_gym
		WHERE user_id = $1`,
		u.ID).Scan(&gymID)
	if err != nil {
		return nil, err
	}

	if !gymID.Valid {
		return nil, nil
	}

	gym, err := GetGymByID(int(gymID.Int64))
	if err != nil {
		return nil, err
	}

	u.SelectedGym = gym
	return gym, nil
}
