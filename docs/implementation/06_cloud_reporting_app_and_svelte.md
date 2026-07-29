# Phase 6: Cloud Web App & Svelte UI

This phase transitions the system into a multi-user, multi-tenant cloud portal. We replace the development REPL with a Svelte-based interactive web frontend, implement JWT-based user authentication, and bind Google Go ADK v2 (Vertex AI Gemini) to build intelligent accounting analysis summaries.

---

## 1. Multi-Tenant User Authentication

The cloud app supports human logins. A user can own or be invited to view one or more Tally companies.

```
                  ┌──────────────────┐
                  │   Svelte Client  │
                  └────────┬─────────┘
                           │ HTTPS Request + JWT Token
                           ▼
                  ┌──────────────────┐
                  │ JWT Verification │
                  └────────┬─────────┘
                           │ Extracts UserID & Company context
                           ▼
                  ┌──────────────────┐
                  │ Ingestion / Read │
                  │  Service Layer   │
                  └────────┬─────────┘
                           │ Scopes queries & sets SET LOCAL app.company_id
                           ▼
                  ┌──────────────────┐
                  │ Postgres Database│
                  └──────────────────┘
```

### 1.1 Human Session Middleware (Go / Native pgx/v5)
Creates `/internal/auth/jwt_auth.go` inside the server codebase:

```go
package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type contextKey string
const userIDKey contextKey = "user_id"

type Claims struct {
	UserID uuid.UUID `json:"user_id"`
	jwt.RegisteredClaims
}

func JWTAuthMiddleware(jwtSecret []byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, "Unauthorized: missing token", http.StatusUnauthorized)
				return
			}

			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
			claims := &Claims{}

			token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
				return jwtSecret, nil
			})

			if err != nil || !token.Valid {
				http.Error(w, "Unauthorized: invalid token", http.StatusUnauthorized)
				return
			}

			// Inject user ID context using a type-safe key
			ctx := context.WithValue(r.Context(), userIDKey, claims.UserID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
```

---

## 2. API Routes for Frontend

The server exposes REST endpoints that compile PostgreSQL-backed reports into JSON payloads for the frontend. For all tenant-scoped endpoints, the HTTP handler starts a read-only transaction and executes `SET LOCAL app.company_id = $1` to enforce PostgreSQL Row-Level Security (RLS) policies.

* `GET /api/v1/companies` — Lists companies the authenticated user has access to (via `tally.company_access`).
* `GET /api/v1/reports/trial-balance?company_id={id}` — Returns the JSON representation of the Trial Balance (from `reports.trial_balance`).
* `GET /api/v1/reports/pnl?company_id={id}` — Returns the Profit & Loss statement (from `reports.pnl`).
* `GET /api/v1/reports/balance-sheet?company_id={id}` — Returns the Balance Sheet statement (from `reports.balance_sheet`).
* `GET /api/v1/anomalies?company_id={id}` — Returns aggregated anomaly logs from `analytics.*` views, sorted by computed severity score (`HIGH` for statutory violations in `gst_tax_mismatch` and `cash_threshold_violations`, `MEDIUM` for `tds_no_pan_violations` and `structured_payments`, `LOW` for `benfords_law_check`).

---

## 3. Svelte Web Frontend

The frontend is built using **SvelteKit** or a simple Vite + Svelte setup, connecting to the cloud Go backend.

### 3.1 Design Aesthetics Guidelines
* **Theme:** Sleek dark mode / glassmorphism UI.
* **Palette:** HSL custom dark backgrounds, emerald green for balanced accounts, amber for warning outliers, indigo/blue for UI navigation.
* **Typography:** Inter or Outfit from Google Fonts.
* **Zero Placeholders:** Custom charts (e.g., Chart.js or LayerCake) displaying actual values fetched from PostgreSQL endpoints.

---

## 4. AI Agent Integration: Google Go ADK v2 (Vertex AI Gemini)

We bind **Google Go ADK v2** (`google.golang.org/adk/v2`) and **Google GenAI SDK** (`google.golang.org/genai`) to generate plain-text descriptions of financial health or anomalies.

```go
package agent

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/genai"
)

type Client struct {
	model model.LLM
	cfg   Config
}

func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	m, err := gemini.NewModel(ctx, cfg.Model, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  cfg.Project,
		Location: cfg.Location,
	})
	if err != nil {
		return nil, fmt.Errorf("agent: failed to initialize Vertex AI Gemini model: %w", err)
	}
	return &Client{model: m, cfg: cfg}, nil
}

// Run takes PostgreSQL anomaly logs and asks ADK v2 Gemini agent to summarize them.
func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	userMsg := &genai.Content{
		Role: "user",
		Parts: []*genai.Part{{Text: prompt}},
	}
	var buf strings.Builder
	for ev, err := range a.adkRunner.Run(ctx, "user-default", "session-default", userMsg, agent.RunConfig{}) {
		if err != nil {
			return "", fmt.Errorf("agent: runner execution failed: %w", err)
		}
		if ev != nil && ev.Content != nil {
			for _, part := range ev.Content.Parts {
				if part.Text != "" {
					buf.WriteString(part.Text)
				}
			}
		}
	}
	return strings.TrimSpace(buf.String()), nil
}
```
	}

	var digest string
	for _, output := range response.Output {
		if output.Type == "text" {
			digest += output.Text
		}
	}
	return digest, nil
}
```

---

## 5. Verification Plan

1. **Token Boundary Test:** Log in as User A. Make a request to fetch Trial Balance for a company owned by User B. Verify that the server returns `403 Forbidden` after checking that User A lacks an `owner` or `viewer` entry in `tally.company_access` for that company ID.
2. **Frontend Build Check:** Run Svelte static production builds to verify there are no compilation errors:
   ```bash
   cd web && npm run build
   ```
3. **AI digest Verification:** Trigger the AI Digest endpoint with mock anomalies. Verify that the response contains parsed, professional audit markdown warnings and does not leak system prompts or internal SQL details.
