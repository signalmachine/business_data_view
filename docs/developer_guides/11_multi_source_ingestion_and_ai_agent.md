# Developer Guide 11: Multi-Source Ingestion & AI Agent Integration

**Target Audience:** Systems Engineers, Integration Engineers, and AI / LLM Developers.  
**Scope:** Non-Tally multi-source ingestion pipelines (`internal/multisource` for Stripe, Shopify, Bank feeds), synthetic double-entry voucher generation, Google Go ADK v2 agent architecture (`internal/agent`), Vertex AI Gemini client setup, custom agent tool definitions, and automated executive audit digest generation.

---

## 1. Multi-Source Ingestion Architecture (`internal/multisource`)

While Tally Prime desktop is the primary accounting system of record, `business_data_view` supports ingesting transactions from non-Tally external platforms (Stripe, Shopify, Bank Feeds) and converting them into normalized, balanced double-entry accounting vouchers in PostgreSQL.

```
┌────────────────────────────────────────────────────────────────────────┐
│                     MULTI-SOURCE INGESTION ARCHITECTURE                │
│                                                                        │
│   ┌───────────────┐        ┌───────────────┐       ┌───────────────┐   │
│   │ Stripe Webhook│        │ Shopify Order │       │ Bank CSV Feed │   │
│   └───────┬───────┘        └───────┬───────┘       └───────┬───────┘   │
│           │ Cents/Formatted Str    │ Decimal String        │ Decimal String    │
│           ▼                        ▼                       ▼           │
│   ┌────────────────────────────────────────────────────────────────┐   │
│   │ internal/multisource (Synthetic Voucher Builder)                │   │
│   │                                                                │   │
│   │  1. Parse Amounts with CockroachDB apd/v3 (Check cond.Any())   │   │
│   │  2. Build Balanced Ledger Lines (Debits = Credits)             │   │
│   │  3. Set data_source = 'stripe' | 'shopify' | 'bank_feed'       │   │
│   │  4. Validate Double-Entry Invariants (store.ValidateDoubleEntry)│   │
│   └──────────────────────────────┬─────────────────────────────────┘   │
│                                  │                                     │
│                                  ▼                                     │
│   ┌────────────────────────────────────────────────────────────────┐   │
│   │ PostgreSQL Database (tally.vouchers & tally.voucher_lines)     │   │
│   └────────────────────────────────────────────────────────────────┘   │
└────────────────────────────────────────────────────────────────────────┘
```

---

## 2. Ingestion Rules & Precision Rules per Source

### 2.1 Stripe Transactions (`multisource.BuildStripeChargeVoucher`)
Stripe charge events transmit monetary values as formatted decimal strings or minor-unit integers converted to formatted string (e.g. `"100.00"`).

* **Parsing Rule:** Parses gross amount using `apd.NewFromString(grossAmtStr)` and checks `cond.Any()` and parse errors.
* **Voucher Construction:** Creates a 2-line balanced Sales voucher:
  * Debit: `Stripe Clearing Account` (Gross amount, deemed positive)
  * Credit: `Sales - Stripe Online Revenue` (Gross amount, deemed negative)
  * Deterministic UUID generation via `store.ResolveUUID("stripe", ...)` ensures namespace isolation.

### 2.2 Shopify Orders (`multisource.BuildShopifyOrderVoucher`)
Shopify orders convey product subtotal, shipping charges, and sales tax as formatted decimal strings (`productSubtotalStr`, `shippingStr`, `taxStr`).

* **Parsing & Accumulation Rule:** Uses `apd.NewFromString` for each component, checking `cond.Any()` and parse errors. Order total is accumulated using `apd.BaseContext.WithPrecision(34)` (`total = productSubtotal + shipping + tax`).
* **Voucher Construction:** Creates a multi-line Sales voucher:
  * Debit: `Shopify Payments Clearing` (Total amount)
  * Credit: `Product Sales Revenue` (Product subtotal amount)
  * Credit: `Shipping Income` (Shipping amount, dynamically added if shipping > 0)
  * Credit: `Sales Tax Payable` (Tax amount, dynamically added if tax > 0)
* **Parse Error Propagation:** Any parse failure on any amount string immediately returns an error. Silent defaulting or silent skips are strictly prohibited (Rule 5).

### 2.3 Bank CSV / JSON Feeds (`multisource.BuildBankFeedVoucher`)
Bank statement feeds convey statement dates, transaction IDs, amount strings (`amountStr`), directional side (`"inflow"` vs `"outflow"`), bank ledger name, and party ledger name.

* **Parsing Rule:** Parses `amountStr` using `apd.NewFromString(amountStr)` checking `cond.Any()`.
* **Voucher Construction:**
  * **Inflow / Receipt:** Debit: Bank Ledger (`bankLedgerName`), Credit: Party Ledger (`partyLedgerName`, defaulting to `"Suspense Account"` if empty).
  * **Outflow / Payment:** Debit: Party Ledger (`partyLedgerName`), Credit: Bank Ledger (`bankLedgerName`).

---

## 3. Vertex AI Gemini Agent Architecture (`internal/agent`)

The platform integrates an automated AI Executive Digest generator powered by Google's official Go ADK v2 framework (`google.golang.org/adk/v2`) and `google.golang.org/genai`.

### 3.1 ADK Client Initialization (`internal/agent/client.go` & `config.go`)

Vertex AI Gemini settings are populated from environment variables via `agent.ConfigFromEnv()`:
* `GOOGLE_CLOUD_PROJECT`: Mandatory GCP Project ID.
* `GOOGLE_CLOUD_LOCATION`: Mandatory Vertex AI region (e.g. `us-central1`).
* `GEMINI_MODEL`: Optional model identifier (defaults to `gemini-3.6-flash`).

```go
package agent

import (
	"context"
	"fmt"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/genai"
)

type Client struct {
	model model.LLM
	cfg   Config
}

func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Project == "" || cfg.Location == "" {
		return nil, fmt.Errorf("agent: missing GOOGLE_CLOUD_PROJECT or GOOGLE_CLOUD_LOCATION")
	}

	m, err := gemini.NewModel(ctx, cfg.Model, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  cfg.Project,
		Location: cfg.Location,
	})
	if err != nil {
		return nil, fmt.Errorf("agent: failed to initialize Vertex AI Gemini model: %w", err)
	}

	return &Client{
		model: m,
		cfg:   cfg,
	}, nil
}
```

---

## 4. LLM Agent & Runner Lifecycle (`internal/agent/agent.go`)

The `Agent` struct wraps the ADK v2 `llmagent.LLMAgent` and in-memory `runner.Runner` instances:

```go
type Agent struct {
	client       *Client
	instructions string
	tools        []tool.Tool
	adkAgent     agent.Agent
	adkRunner    *runner.Runner
}

func New(client *Client, instructions string) (*Agent, error)
func (a *Agent) SetInstructions(instructions string) error
func (a *Agent) AddTool(t tool.Tool) error
func (a *Agent) Run(ctx context.Context, prompt string) (string, error)
```

The internal `rebuildRunner()` method reconstructs the ADK agent engine and runner whenever tools or instructions are updated:

```go
func (a *Agent) rebuildRunner() error {
	adkAg, err := llmagent.New(llmagent.Config{
		Name:        "CorporateAuditor",
		Description: "Expert corporate accounting auditor agent",
		Instruction: a.instructions,
		Model:       a.client.model,
		Tools:       a.tools,
	})
	if err != nil {
		return fmt.Errorf("agent: failed to construct LLMAgent: %w", err)
	}

	r, err := runner.NewInMemory("business_data_view_agent", adkAg)
	if err != nil {
		return fmt.Errorf("agent: failed to construct Runner: %w", err)
	}

	a.adkAgent = adkAg
	a.adkRunner = r
	return nil
}
```

### 4.1 Custom Tool Registration (`internal/agent/tool.go`)
Agents can be equipped with custom Go tools created via `agent.NewFunctionTool[TArgs, TResults](name, description, fn)` (wrapping ADK `functiontool.New`) that allow Gemini to query compliance anomaly tables or trial balance figures during reasoning.

### 4.2 Structured Output Extraction (`internal/agent/structured.go`)
For extraction tasks requiring strictly schema-conforming JSON responses, `internal/agent` provides structured helpers:
* `ResponseSchemaConfig(schema *genai.Schema)`: Configures `genai.GenerateContentConfig` with `ResponseMIMEType: "application/json"` and the target OpenAPI schema.
* `ParseStructuredResponse[T any](jsonStr string)`: Generic function to unmarshal raw model JSON response strings safely into typed target Go structs (`*T`).

---

## 5. Executive Audit Digest Endpoint (`POST /api/v1/ai/digest`)

### Request Flow:
1. Handler receives `POST /api/v1/ai/digest` with request body `{"anomaly_json": "...", "company_id": "<uuid>"}`.
2. Applies strict request body byte limit via `r.Body = http.MaxBytesReader(w, r.Body, 1<<20)` (1 MB payload cap, Rule 4).
3. If `anomaly_json` is absent but `company_id` is supplied, formats synthetic context `{"company_id": "<uuid>"}`.
4. Validates payload format via `json.Valid([]byte(req.AnomalyJSON))` prior to invoking external agent services (Rule 4).
5. Reads Vertex AI settings via `agent.ConfigFromEnv()`. If `GOOGLE_CLOUD_PROJECT` is unconfigured or client initialization fails, safely returns HTTP 200 with a static fallback audit summary.
6. Instantiates `ag, err := agent.New(agentClient, "You are an expert corporate auditor.")`.
7. Formats context prompt `"Analyze the following audit anomaly JSON and generate a concise markdown summary:\n%s"` and executes `ag.Run(ctx, prompt)` via the ADK v2 runner runtime.
8. Returns JSON response:
   ```json
   {
     "digest": "### Audit Summary\n\n- **Status:** Analyzed anomaly dataset cleanly.\n- **Recommendation:** Verify statutory thresholds and vendor PAN records."
   }
   ```
