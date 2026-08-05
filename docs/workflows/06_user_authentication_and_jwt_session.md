# Workflow 06: User Authentication & JWT Session Issuance

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `06_user_authentication_and_jwt_session` |
| **Title** | User Authentication & JWT Session Issuance |
| **Tier** | **Tier 2** (Auth Security, Bcrypt Password Verification, JWT Signing, Session Expiration) |
| **Primary Category** | Authentication & Security |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: user-auth` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow authenticates web portal users against stored `bcrypt` password hashes in `tally.users`, generates signed HMAC-SHA256 JWT bearer tokens containing claims (`user_id`, `is_admin`, `exp`), and stores the token in the client browser's `localStorage` for API session authorization.

### 2.2 Triggers
- User submits credentials on the login form [`web/server/src/routes/login/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/login/+page.svelte).
- API request to `POST /api/v1/auth/login`.

### 2.3 Expected End State
1. Authenticated user receives JSON `{ "status": "success", "token": "<jwt_string>", "user": {...} }`.
2. Token stored in browser `localStorage` under `jwt_token`.
3. Client SPA redirects to `${base}/dashboard/overview`.
4. Subsequent requests pass `Authorization: Bearer <jwt_token>` header.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant UI as web/server/src/routes/login/+page.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant Handler as internal/handler/auth.go
    participant Store as internal/store/tenant.go
    participant JWT as internal/auth/jwt_auth.go
    participant DB as PostgreSQL (tally.users)

    UI->>API: login(email, password)
    API->>Server: POST /api/v1/auth/login (JSON: { email, password })
    Server->>Handler: AuthLogin(pool, jwtSecret)
    Handler->>Handler: Enforce http.MaxBytesReader(1MB) & Validate payload
    Handler->>Store: GetUserByEmail(ctx, pool, email)
    Store->>DB: SELECT id, password_hash, full_name, is_admin FROM tally.users WHERE email = $1
    alt User Found & Password Valid
        Handler->>Handler: bcrypt.CompareHashAndPassword(hash, password)
        Handler->>JWT: GenerateJWT(userID, isAdmin, secret, ttl)
        JWT->>JWT: Sign claims (user_id, is_admin, exp=24h)
        Handler-->>API: 200 OK { token, user }
        API->>UI: Save token in localStorage & return response
        UI->>UI: goto(`${base}/dashboard/overview`)
    else Invalid Password / User Not Found
        Handler-->>API: 401 Unauthorized { error: "Invalid credentials" }
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/login/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/login/+page.svelte)**
   - User enters email/password and submits form.
   - Invokes `api.auth.login(email, password)` from [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L87-L91).

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L120-L150)**
   - Routes request `POST /api/v1/auth/login` to `handler.AuthLogin(pool, jwtSecret)`.

3. **[`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go#L27-L79)**
   - `AuthLogin` wraps request body with `http.MaxBytesReader(w, r.Body, 1<<20)` (Rule 4).
   - Queries `tally.users` for user record (`SELECT id, password_hash FROM tally.users WHERE email = $1`).
   - Verifies password hash: `bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password))`. Fails with HTTP 401 on mismatch.
   - Calls [`auth.GenerateJWTToken(user.ID, jwtSecret, 24*time.Hour)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L81-L91).
   - Returns JSON response with signed token.

4. **[`internal/auth/jwt_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L91)**
   - `GenerateJWTToken`: Constructs claims (`user_id`, `is_admin`, `exp`), signs with HMAC-SHA256.
   - `JWTAuthMiddleware`: Intercepts protected `/api/v1/*` routes. Extracts `Authorization: Bearer <token>`, validates signature & expiry, and attaches `auth.UserIDKey` and `auth.IsAdminKey` to context.

5. **[`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L46-L51)**
   - Global response interceptor catches 401 Unauthorized (Rule 19): purges `jwt_token` from `localStorage` and redirects to `${base}/login` using SvelteKit `$app/paths`.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables
- **`tally.users`**: `id` (UUID PK), `email` (TEXT UNIQUE), `password_hash` (TEXT bcrypt), `full_name`, `is_admin` (BOOL), `created_at`.

---

## 5. Transactions, Concurrency & Security

1. **No Client-Side Dev Bypasses (Rule 20)**:
   - Login page does NOT contain dev fallback buttons or hardcoded valid tokens.
2. **Global 401 Redirect Interceptor (Rule 19)**:
   - Client API interceptor uses `${base}/login` imported from `$app/paths` — never hardcoded `/login` string literals — ensuring navigation works under non-empty subpath deployments.
3. **No Hardcoded Tokens (Rule 11)**:
   - API client headers retrieve tokens dynamically from `localStorage.getItem('jwt_token')`. Default fallback string tokens (`demo_token_123`) are prohibited.

---

## 6. Known Weak Points & Edge Cases

1. **Missing `jwt_token` on First Load**:
   - Route guard in `+layout.svelte` checks token presence before mounting child pages. Redirects immediately if token is missing.

---

## 7. Tests & Verification

- **Auth Handler Tests**: [`internal/auth/auth_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/auth_test.go) (`TestJWTAuthMiddleware_ValidToken`, `TestJWTAuthMiddleware_ExpiredToken`).
- **Server Auth E2E Tests**: [`cmd/server/server_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/server_test.go) (`TestAuthLogin_SuccessAndFailure`).

---

## 8. Related Workflows

- **[`07_tenant_company_context_resolution.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/07_tenant_company_context_resolution.md)**: Authenticated sessions established here are used to resolve company access rights.
- **[`13_admin_provisioning_and_cli.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/13_admin_provisioning_and_cli.md)**: Admin CLI provisions initial user accounts and bcrypt password hashes authenticated by this workflow.
