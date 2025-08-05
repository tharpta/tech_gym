package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"io"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/golang-jwt/jwt/v5"
	"github.com/tylertharp/tech_gym/config"
	"github.com/tylertharp/tech_gym/models"
)

func home(w http.ResponseWriter, r *http.Request) {
	// Get user from session if exists
	user, _ := models.GetUserFromSession(r)

	// Initialize variables
	var activeVisit, unscannedVisit *models.Visit

	// If user is logged in, get their selected gym and visit status
	if user != nil {
		gym, err := user.GetSelectedGym()
		if err == nil {
			user.SelectedGym = gym
		}

		// Get active and unscanned visits
		activeVisit, _ = models.GetActiveVisit(user.ID)
		unscannedVisit, _ = models.GetUnscannedVisit(user.ID)
	}

	// Get error from query params if any
	error := r.URL.Query().Get("error")

	// Generate QR code if user has selected a gym
	var qrToken, qrDataURL, expiry string
	var price float64
	if user != nil && user.SelectedGym != nil {
		log.Printf("Generating QR code for user %d at gym %d", user.ID, user.SelectedGym.ID)
		token, dataURL, expiryTime, err := user.SelectedGym.GenerateQRCode(user.ID)
		if err != nil {
			log.Printf("Error generating QR code: %v", err)
		} else {
			qrToken = token
			qrDataURL = dataURL
			expiry = expiryTime.Format("Jan 2, 2006 3:04 PM")
			price = user.SelectedGym.GetCurrentPrice()
			log.Printf("Successfully generated QR code - Token: %s", token)
			log.Printf("Data URL format check: %s", dataURL[:50])
			log.Printf("Full data URL length: %d", len(dataURL))
		}
	}

	// Prepare data for template
	data := map[string]interface{}{
		"User": user,
		"Error": error,
		"ActiveVisit": activeVisit,
		"UnscannedVisit": unscannedVisit,
		"QRToken": qrToken,
		"QRCode": template.URL(qrDataURL),
		"QRExpiry": expiry,
		"CurrentPrice": price,
	}

	// Check if JSON is requested
	if r.Header.Get("Accept") == "application/json" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
		return
	}

	renderTemplate(w, "home.html", data)
}

func main() {
	// Initialize database connection
	config.InitDB()
	defer config.DB.Close()

	// Set up routes
	mux := http.NewServeMux()

	// Public routes
	mux.HandleFunc("/", home)
	mux.HandleFunc("/register", register)
	mux.HandleFunc("/login", login)
	mux.HandleFunc("/logout", logout)

	// User routes
	mux.HandleFunc("/select_gym", selectGym)
	mux.HandleFunc("/generateQR", generateQR)
	mux.HandleFunc("/test-qr", testUserQR)

	// Admin/Staff routes
	mux.HandleFunc("/validate-qr", validateQR)
	mux.HandleFunc("/scan-qr", scanQR)
	mux.HandleFunc("/check-qr-status", checkQRStatus)

	// Add security headers middleware
	handler := securityHeadersMiddleware(mux)

	fmt.Println("Server starting on :8080")
	http.ListenAndServe(":8080", handler)
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Content-Security-Policy", "default-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:;")
		next.ServeHTTP(w, r)
	})
}

func generateToken(length int) string {
	b := make([]byte, length)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

func testUserQR(w http.ResponseWriter, r *http.Request) {
	// Get user from session
	user, err := models.GetUserFromSession(r)
	if err != nil {
		log.Printf("Session error: %v", err)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Check if user is NOT admin (this is for regular users only)
	if user.IsAdmin {
		log.Printf("Admin user %d cannot use regular user endpoints", user.ID)
		http.Error(w, "Unauthorized - Regular users only", http.StatusUnauthorized)
		return
	}

	log.Printf("User found: ID=%d, Email=%s", user.ID, user.Email)

	// Check if user has selected a gym
	if user.SelectedGym == nil {
		log.Printf("No gym selected for user ID=%d", user.ID)
		http.Error(w, "No gym selected", http.StatusBadRequest)
		return
	}
	log.Printf("Selected gym found: ID=%d", user.SelectedGym.ID)

	// Get the current token
	token, expiry, qrImage, err := user.SelectedGym.GenerateQRCode(user.ID)
	if err != nil {
		http.Error(w, "Failed to get QR code", http.StatusInternalServerError)
		return
	}

	// Return QR info to user
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"qr_code": token,
		"expiry":  expiry,
		"qr_image": qrImage,
	})
}

func register(w http.ResponseWriter, r *http.Request) {
	// Check if user is already logged in
	if user, err := models.GetUserFromSession(r); err == nil && user != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	if r.Method == http.MethodGet {
		renderTemplate(w, "register.html", nil)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	email := r.FormValue("email")
	password := r.FormValue("password")

	// Validate email format using regex
	emailRegex := regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
	if !emailRegex.MatchString(email) {
		data := map[string]interface{}{
			"Error": "Invalid email format",
		}
		renderTemplate(w, "register.html", data)
		return
	}

	// Validate password
	if err := validatePassword(password); err != nil {
		data := map[string]interface{}{
			"Error": err.Error(),
		}
		renderTemplate(w, "register.html", data)
		return
	}

	// Check if email already exists
	existingUser, _ := models.GetUserByEmail(email)
	if existingUser != nil {
		data := map[string]interface{}{
			"Error": "Email already registered",
		}
		renderTemplate(w, "register.html", data)
		return
	}

	// Create new user
	err := models.CreateUser(email, password)
	if err != nil {
		data := map[string]interface{}{
			"Error": "Error creating user: " + err.Error(),
		}
		renderTemplate(w, "register.html", data)
		return
	}

	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func login(w http.ResponseWriter, r *http.Request) {
	// Check if user is already logged in
	if user, err := models.GetUserFromSession(r); err == nil && user != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	if r.Method == http.MethodGet {
		renderTemplate(w, "login.html", nil)
		return
	}

	if r.Method != http.MethodPost {
		log.Printf("Invalid method: %s", r.Method)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse form data
	email := r.FormValue("email")
	password := r.FormValue("password")

	log.Printf("Login attempt for email: %s", email)

	// Get user from database
	user, err := models.GetUserByEmail(email)
	if err != nil {
		log.Printf("Error getting user: %v", err)
		data := map[string]interface{}{
			"Error": "Invalid email or password",
		}
		renderTemplate(w, "login.html", data)
		return
	}

	if !user.ValidatePassword(password) {
		log.Printf("Invalid password for user: %s", email)
		data := map[string]interface{}{
			"Error": "Invalid email or password",
		}
		renderTemplate(w, "login.html", data)
		return
	}

	// Generate JWT
	token, err := user.GenerateJWT()
	if err != nil {
		log.Printf("Error generating token: %v", err)
		data := map[string]interface{}{
			"Error": "Internal server error",
		}
		renderTemplate(w, "login.html", data)
		return
	}

	log.Printf("Login successful for user: %s", email)

	// Set JWT in cookie
	cookie := http.Cookie{
		Name:     "jwt_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   false, // Set to true in production with HTTPS
	}
	http.SetCookie(w, &cookie)

	// Redirect to select gym page
	http.Redirect(w, r, "/select_gym", http.StatusSeeOther)
}

func validatePassword(password string) error {
	if len(password) < 10 {
		return fmt.Errorf("Password must be at least 10 characters long")
	}

	var hasUpper, hasLower, hasNumber, hasSpecial bool
	for _, char := range password {
		switch {
		case unicode.IsUpper(char):
			hasUpper = true
		case unicode.IsLower(char):
			hasLower = true
		case unicode.IsNumber(char):
			hasNumber = true
		case strings.ContainsRune("!@#$%&*", char):
			hasSpecial = true
		}
	}

	if !hasUpper {
		return fmt.Errorf("Password must contain at least one uppercase letter")
	}
	if !hasLower {
		return fmt.Errorf("Password must contain at least one lowercase letter")
	}
	if !hasNumber {
		return fmt.Errorf("Password must contain at least one number")
	}
	if !hasSpecial {
		return fmt.Errorf("Password must contain at least one special character (!@#$%^&*)")
	}

	return nil
}

var funcMap = template.FuncMap{
	"percent": func(current, max int) float64 {
		return float64(current) / float64(max) * 100
	},
	"now": func() time.Time {
		return time.Now()
	},
}

func renderTemplate(w http.ResponseWriter, tmpl string, data interface{}) {
	t := template.New(tmpl).Funcs(funcMap)
	t, err := t.ParseFiles("templates/" + tmpl)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	t.Execute(w, data)
}

func logout(w http.ResponseWriter, r *http.Request) {
	// Clear the session cookie
	cookie := http.Cookie{
		Name:     "jwt_token",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	}
	http.SetCookie(w, &cookie)

	// Redirect to home page
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func protected(w http.ResponseWriter, r *http.Request) {
	// Get JWT token from cookie
	cookie, err := r.Cookie("jwt_token")
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Parse JWT token
	token, err := models.ValidateJWT(cookie.Value)
	if err != nil || !token.Valid {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Extract claims
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Get user data
	userID := int(claims["user_id"].(float64))
	user, err := models.GetUserByID(userID)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Render template with user data
	data := map[string]interface{}{
		"Email": user.Email,
	}
	renderTemplate(w, "protected.html", data)
}

func generateQR(w http.ResponseWriter, r *http.Request) {
	// Get user from session
	user, err := models.GetUserFromSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Check if user has selected a gym
	if user.SelectedGym == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "No gym selected",
		})
		return
	}

	// Generate QR code
	token, dataURL, expiry, err := user.SelectedGym.GenerateQRCode(user.ID)
	if err != nil {
		http.Error(w, "Failed to generate QR code", http.StatusInternalServerError)
		return
	}

	// Get current price for reference
	price := user.SelectedGym.GetCurrentPrice()

	// Get active visit status
	activeVisit, _ := models.GetActiveVisit(user.ID)

	// Prepare response data
	data := map[string]interface{}{
		"QRToken": token,
		"QRCode": template.URL(dataURL),
		"Expiry": expiry.Format("Jan 2, 2006 3:04 PM"),
		"Price": price,
		"ActiveVisit": activeVisit != nil,
	}

	// Check if JSON is requested
	if r.Header.Get("Accept") == "application/json" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
		return
	}

	// Otherwise render template
	renderTemplate(w, "qr_code.html", data)
}

func scanQR(w http.ResponseWriter, r *http.Request) {
	// Get user from session
	user, err := models.GetUserFromSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Only allow staff to access the scanner
	if !user.IsAdmin {
		http.Error(w, "This page is only accessible to gym staff", http.StatusUnauthorized)
		return
	}

	renderTemplate(w, "scan_qr.html", nil)
}

func selectGym(w http.ResponseWriter, r *http.Request) {
	// Get user from session
	user, err := models.GetUserFromSession(r)
	if err != nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// For GET requests, render the gym selection page
	if r.Method == http.MethodGet {
		// Get list of available gyms
		gyms, err := models.GetAllGyms()
		if err != nil {
			http.Error(w, "Failed to get gyms", http.StatusInternalServerError)
			return
		}

		data := map[string]interface{}{
			"Gyms": gyms,
		}
		renderTemplate(w, "select_gym.html", data)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}



	// Parse gym ID from request
	gymIDStr := r.FormValue("gym_id")
	if gymIDStr == "" {
		http.Error(w, "Gym ID is required", http.StatusBadRequest)
		return
	}

	// Convert gymID to int
	gymID, err := strconv.Atoi(gymIDStr)
	if err != nil {
		http.Error(w, "Invalid gym ID", http.StatusBadRequest)
		return
	}

	// Update user's selected gym
	err = user.SelectGym(gymID)
	if err != nil {
		http.Error(w, "Failed to select gym: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Redirect back to home page
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func checkQRStatus(w http.ResponseWriter, r *http.Request) {
	// Get QR code from query params
	qrCode := r.URL.Query().Get("qr_code")
	if qrCode == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"scanned": false,
			"error":   "Missing QR code",
		})
		return
	}

	// Check if visit exists and has been scanned
	visit, err := models.GetVisitByQRCode(qrCode)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"scanned": false,
			"error":   "Invalid QR code",
		})
		return
	}

	// Check if the visit has been scanned
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"scanned": visit.ScannedAt != nil,
	})
}

func validateQR(w http.ResponseWriter, r *http.Request) {
	// Debug request
	body, _ := io.ReadAll(r.Body)
	log.Printf("Validate QR request body: %s", string(body))
	r.Body = io.NopCloser(bytes.NewBuffer(body))

	// Only accept POST requests
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Debug cookies
	log.Printf("Cookies received: %v", r.Cookies())

	// Verify the request is from a staff member
	cookie, err := r.Cookie("jwt_token")
	if err != nil {
		log.Printf("JWT token cookie error: %v", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Not authenticated",
		})
		return
	}

	token, err := models.ValidateJWT(cookie.Value)
	if err != nil || !token.Valid {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid token",
		})
		return
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid token claims",
		})
		return
	}

	staffID := int(claims["user_id"].(float64))
	staff, err := models.GetUserByID(staffID)
	if err != nil || !staff.IsAdmin {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Unauthorized",
		})
		return
	}

	// Parse the request body
	var req struct {
		QRCode string `json:"qr_code"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid request body",
		})
		return
	}

	// Find the visit by QR code
	visit, err := models.GetVisitByQRCode(req.QRCode)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid QR code",
		})
		return
	}

	// Check if QR code has expired
	if time.Now().After(visit.QRExpiry) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "QR code has expired",
		})
		return
	}

	// Get the user's name
	user, err := models.GetUserByID(visit.UserID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "User not found",
		})
		return
	}

	// Mark the visit as scanned and checked in
	now := time.Now()
	visit.ScannedAt = &now
	visit.CheckInTime = now

	// Get the gym's current price
	gym, err := models.GetGymByID(visit.GymID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Failed to get gym details",
		})
		return
	}

	// Set the price charged
	visit.PriceCharged = gym.GetCurrentPrice()

	// Charge the user via Stripe
	err = models.ChargeUser(user.ID, visit.PriceCharged, fmt.Sprintf("Gym visit at %s", gym.Name))
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Failed to process payment",
		})
		return
	}

	// Save the visit
	err = visit.Save()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Failed to update visit",
		})
		return
	}

	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":   true,
		"user_name": user.Email, // Using email as name for now
		"expiry":    visit.QRExpiry,
	})
}
