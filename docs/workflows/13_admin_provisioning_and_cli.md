# Workflow 13: Admin Provisioning & Credential Generation CLI

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `13_admin_provisioning_and_cli` |
| **Title** | Admin Provisioning & Credential Generation CLI |
| **Tier** | **Tier 2** (Cryptographic Secret Generation, Bcrypt Hashing, SHA-256 Storage, Migration Execution) |
| **Primary Category** | Administration & Provisioning CLI |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: admin-cli` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow provides a CLI tool (`cmd/admin`) for platform administrators to provision user accounts, run embedded database schema migrations, execute migration state forcing (`migrate-force`), and generate 64-character hex Connector API Keys. Plaintext keys are displayed ONCE to the administrator and stored exclusively as SHA-256 hashes (`hashed_key`) in PostgreSQL.

### 2.2 Triggers
- Command-line execution:
  - `admin create-user -email=<email> -password=<pass> [-admin]`
  - `admin create-connector-key [-email=<email>] [-company=<uuid>]`
  - `admin migrate-force -version=<version>`

### 2.3 Expected End State
1. User account inserted/updated in `tally.users` with `bcrypt` password hash.
2. 64-character hex API key generated via `crypto/rand`.
3. SHA-256 key hash saved to `tally.connector_credentials`. Plaintext key printed to console ONCE.
4. Database migrations applied via embedded `golang-migrate` `iofs` driver (Rule 3).

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Admin as System Administrator (CLI Terminal)
    participant CLI as cmd/admin/main.go
    participant Migrations as migrations/fs.go
    participant Crypto as crypto/rand & sha256
    participant DB as PostgreSQL

    Admin->>CLI: Exec: admin create-connector-key -email=user@example.com
    CLI->>CLI: config.LoadEnv()
    CLI->>Migrations: runMigrations() via iofs.New(migrations.FS, ".")
    Migrations->>DB: Apply pending up-migrations
    
    CLI->>Crypto: rand.Read(32 random bytes)
    Crypto-->>CLI: Return 32 random bytes
    CLI->>CLI: hex.EncodeToString() -> 64-character plaintextKey
    CLI->>Crypto: sha256.Sum256([]byte(plaintextKey)) -> hashedKey
    
    CLI->>DB: INSERT INTO tally.connector_credentials (hashed_key, company_id, user_id, is_active)
    DB-->>CLI: Success
    CLI-->>Admin: Print 64-char key to stdout ("This key will only be shown once")
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go#L26-L49)**
   - Entry point loads configuration and parses subcommands (`create-user`, `create-connector-key`, `migrate-force`).

2. **[`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go#L58-L88)**
   - `runMigrations()` initializes PostgreSQL pool and executes embedded database migrations using standard library `//go:embed` paired with `golang-migrate` `iofs` driver (`iofs.New(migrations.FS, ".")`) (Rule 3). `handleMigrateForce` (`cmd/admin/main.go:252-289`) clears dirty migration states.

3. **[`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go#L108-L158)**
   - **`handleCreateUser`**:
     - Hashes plain password: `bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)` (Rule 17).
     - Upserts record: `INSERT INTO tally.users (...) VALUES (...) ON CONFLICT (email) DO UPDATE`.

4. **[`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go#L160-L250)**
   - **`handleCreateConnectorKey`**:
     - Generates 32 cryptographically secure random bytes via `crypto/rand` (Rule 18).
     - Hex-encodes to 64-character string: `plaintextKey := hex.EncodeToString(bytes)`.
     - Computes SHA-256 hash: `hashedKey := hex.EncodeToString(sha256.Sum256([]byte(plaintextKey)))`.
     - Inserts `hashedKey` into `tally.connector_credentials`.
     - Prints `plaintextKey` to console once with explicit warning: `"This key will only be shown once"` (Rule 18).

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables
- **`tally.users`**: `id`, `email`, `password_hash`, `full_name`, `is_admin`.
- **`tally.connector_credentials`**: `credential_id`, `company_id` (nullable for pre-binding), `user_id`, `hashed_key` (SHA-256), `is_active`.

---

## 5. Transactions, Concurrency & Security

1. **Cryptographic Secret Generation & One-Time Delivery (Rule 18)**:
   - Plaintext API keys MUST NEVER be persisted to database columns or logged. They are hashed with SHA-256 before storage and output to terminal exactly once upon creation.
2. **Dedicated Admin Bootstrapping CLI (Rule 17)**:
   - User account creation and credential generation MUST use the dedicated CLI (`cmd/admin`). Conflated seed scripts generating fake financial data in production databases are prohibited.

---

## 6. Known Weak Points & Edge Cases

1. **Lost Plaintext API Key**:
   - Because plaintext keys are never saved in PostgreSQL, lost keys cannot be recovered. Admin must revoke the lost key and issue a new connector key.

---

## 7. Tests & Verification

- **Admin CLI Tests**: [`cmd/admin/admin_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/admin_test.go) (`TestPasswordHashing_BcryptFormat`, `TestAdminCreateUserFlagSetParsing`, `TestAdminCreateConnectorKeyFlagSetParsing`, `TestAdminMigrateForceFlagSetParsing`).

---

## 8. Related Workflows

- **[`01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md)**: Auto-binds un-bound connector credentials created by this CLI tool.
- **[`06_user_authentication_and_jwt_session.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/06_user_authentication_and_jwt_session.md)**: Authenticates users provisioned by `admin create-user`.
