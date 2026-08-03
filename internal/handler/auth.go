package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"business_data_view/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func AuthStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"demo_mode": os.Getenv("ALLOW_DEMO_MODE") == "true",
		"dev_mode":  os.Getenv("ALLOW_DEV_ANONYMOUS") == "true",
	})
}

func AuthLogin(pool *pgxpool.Pool, jwtSecret []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

		var req struct {
			Email    string `json:"email"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		email := strings.TrimSpace(req.Email)
		if email == "" {
			email = strings.TrimSpace(req.Username)
		}
		if email == "" || req.Password == "" {
			http.Error(w, "Email/username and password are required", http.StatusBadRequest)
			return
		}

		var userID uuid.UUID
		var passwordHash string
		err := pool.QueryRow(r.Context(), `
			SELECT id, password_hash 
			FROM tally.users 
			WHERE email = $1
		`, email).Scan(&userID, &passwordHash)

		if err != nil || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)) != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{"error": "Invalid credentials"})
			return
		}

		token, err := auth.GenerateJWTToken(userID, jwtSecret, 24*time.Hour)
		if err != nil {
			log.Printf("[Auth Login Error]: failed to sign JWT token: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":  "success",
			"token":   token,
			"user_id": userID,
		})
	}
}

func GetCompanies(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		isAnonymousAllowed := os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" || os.Getenv("ALLOW_DEMO_MODE") == "true"
		if !ok || (userID == uuid.Nil && !isAnonymousAllowed) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		type companyDTO struct {
			CompanyID         uuid.UUID `json:"company_id"`
			CompanyName       string    `json:"company_name"`
			GUID              string    `json:"guid"`
			BooksStartingFrom string    `json:"books_starting_from"`
			LastAlteredID     int64     `json:"last_altered_id"`
			CurrentlyOpen     bool      `json:"currently_open"`
		}

		var items []companyDTO
		var rows pgx.Rows
		var err error

		if userID == uuid.Nil && isAnonymousAllowed {
			rows, err = pool.Query(r.Context(), `
				SELECT c.company_id, c.display_name, c.tally_guid, COALESCE(c.books_begin_from::text, '2024-04-01'), c.currently_open
				FROM tally.companies c
				WHERE c.is_active = TRUE AND c.is_deleted = FALSE
				ORDER BY c.display_name
			`)
		} else {
			rows, err = pool.Query(r.Context(), `
				SELECT c.company_id, c.display_name, c.tally_guid, COALESCE(c.books_begin_from::text, '2024-04-01'), c.currently_open
				FROM tally.companies c
				WHERE c.is_active = TRUE AND c.is_deleted = FALSE AND (
					c.owner_user_id = $1
					OR EXISTS (SELECT 1 FROM tally.company_access ca WHERE ca.company_id = c.company_id AND ca.user_id = $1)
				)
				ORDER BY c.display_name
			`, userID)
		}

		if err != nil {
			log.Printf("[Get Companies Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var c companyDTO
			if err := rows.Scan(&c.CompanyID, &c.CompanyName, &c.GUID, &c.BooksStartingFrom, &c.CurrentlyOpen); err != nil {
				log.Printf("[Get Companies Scan Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			items = append(items, c)
		}

		if items == nil {
			items = []companyDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}
