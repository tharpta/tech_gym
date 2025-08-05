package main

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/tylertharp/tech_gym/models"
)

var (
	AuthError    = errors.New("unauthorized")
	ContextKey   = "user"
)

func AuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Get JWT from Authorization header
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			http.Error(w, AuthError.Error(), http.StatusUnauthorized)
			return
		}

		// Parse JWT token
		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		token, err := models.ValidateJWT(tokenString)
		if err != nil || !token.Valid {
			http.Error(w, AuthError.Error(), http.StatusUnauthorized)
			return
		}

		// Extract claims
		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			http.Error(w, AuthError.Error(), http.StatusUnauthorized)
			return
		}

		// Get user from database
		userID := int(claims["user_id"].(float64))
		user, err := models.GetUserByID(userID)
		if err != nil {
			http.Error(w, AuthError.Error(), http.StatusUnauthorized)
			return
		}

		// Add user to context
		ctx := context.WithValue(r.Context(), ContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

func GetUserFromContext(ctx context.Context) *models.User {
	user, ok := ctx.Value(ContextKey).(*models.User)
	if !ok {
		return nil
	}
	return user
}
