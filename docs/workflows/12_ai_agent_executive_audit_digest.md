# Workflow 12: AI Agent Executive Audit Digest & Insights

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `12_ai_agent_executive_audit_digest` |
| **Title** | AI Agent Executive Audit Digest & Insights |
| **Tier** | **Tier 1** (AI LLM Inference, Responses API / ADK Structured Extraction, Payload Size Limits) |
| **Primary Category** | AI Agent & Insights |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: ai-agent` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow constructs financial context (sales revenue, net profit, anomaly counts) from database views and invokes the OpenAI Go SDK (`github.com/openai/openai-go`) **Responses API** or Google GenAI ADK to generate structured executive audit digests, narrative financial summaries, and actionable risk mitigation highlights.

### 2.2 Triggers
- User clicks "Generate AI Executive Digest" on the Executive Dashboard ([`web/server/src/routes/dashboard/overview/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/dashboard/overview/+page.svelte)).
- HTTP POST request to `/api/v1/ai/digest` or `/api/v1/ai/insights`.

### 2.3 Expected End State
1. Request payload size limited to 1MB (`http.MaxBytesReader(w, r.Body, 1<<20)`).
2. JSON payload structure pre-validated (`json.Valid`).
3. LLM returns structured JSON digest. If API key or service is unconfigured, handler returns a deterministic financial overview fallback JSON response without failing.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant UI as web/server/src/routes/dashboard/overview/+page.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant Handler as internal/handler/ai_agent.go
    participant Agent as internal/agent/agent.go
    participant LLM as OpenAI SDK Responses API / Vertex AI Gemini

    UI->>API: generateAIDigest(companyId, anomalyData)
    API->>Server: POST /api/v1/ai/digest (JSON Payload)
    Server->>Handler: AIDigest()
    Handler->>Handler: Enforce http.MaxBytesReader(1MB) (Rule 4)
    Handler->>Handler: json.Valid([]byte(req.AnomalyJSON)) payload pre-validation
    
    alt Configured LLM Credentials Present
        Handler->>Agent: agent.ConfigFromEnv() + NewClient() + New()
        Handler->>Agent: ag.Run(r.Context(), prompt)
        Agent->>LLM: Responses API Inference (Structured JSON Extraction)
        LLM-->>Agent: Return Narrative Insights & Risk Cards
        Agent-->>Handler: Return JSON string
    else Unconfigured / External API Failure
        Handler->>Handler: Generate structured financial overview fallback JSON
    end

    Handler-->>API: 200 OK JSON { status: "success", summary: "...", highlights: [...] }
    API-->>UI: Render AI Executive Digest Cards
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/dashboard/overview/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/dashboard/overview/+page.svelte)**
   - User triggers AI digest generation button. Sends POST to `/api/v1/ai/digest`.

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)**
   - Routes request to `handler.AIDigest()`.

3. **[`internal/handler/ai_agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ai_agent.go#L18-L148)**
   - `AIDigest()`:
     - Limits request body to 1MB: `r.Body = http.MaxBytesReader(w, r.Body, 1<<20)` (Rule 4).
     - Pre-validates JSON parameter: `if !json.Valid([]byte(req.AnomalyJSON)) { return 400 Bad Request }` (Rule 4).
     - Instantiates agent client via [`agent.ConfigFromEnv()`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go).
     - Invokes `ag.Run(ctx, prompt)`.
     - On LLM failure or unconfigured API keys, generates fallback summary JSON from database metrics (Rule 12).

4. **[`internal/agent/agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go)** & **[`client.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/client.go#L19-L37)**
   - Uses OpenAI Go SDK (`github.com/openai/openai-go`) **Responses API** or ADK model (`gemini.NewModel`) for structured JSON extraction. Legacy Chat Completions API is strictly avoided.

---

## 4. Data Touched & Relational Schema

### 4.1 Input Context Data
- **`reports.trial_balance`**: Sales revenue aggregation.
- **`reports.pnl`**: Net profit metrics.
- **`analytics.gst_tax_mismatch`** & **`analytics.cash_threshold_violations`**: Anomaly count summaries.

---

## 5. Transactions, Concurrency & Security

1. **Request Body Size Limits (Rule 4)**:
   - Mandatory `http.MaxBytesReader(w, r.Body, 1<<20)` (1MB) to prevent Denial of Service (OOM) memory attacks.
2. **Payload Pre-Validation Order (Rule 4)**:
   - `json.Valid` MUST be checked BEFORE invoking external LLM APIs.
3. **OpenAI Go SDK Responses API**:
   - SDK calls MUST use the Responses API only (legacy Chat Completions is prohibited by architectural stack rules).

---

## 6. Known Weak Points & Edge Cases

1. **API Rate Limit & Network Failures**:
   - `AIInsights` handles upstream LLM timeouts by returning a structured database-derived financial fallback response, keeping the UI functional.

---

## 7. Tests & Verification

- **Agent Unit Tests**: [`internal/agent/agent_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent_test.go) (`TestConfigFromEnv`, `TestNewClient_MissingConfigError`, `TestFunctionTool`, `TestParseStructuredResponse`).
- **Handler Unit Tests**: [`cmd/server/server_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/server_test.go#L232-L256) (`TestHandleAIDigest_FallbackResponse`, `TestHandleAIDigest_InvalidJSONPayload`).
- **E2E Tests**: [`cmd/server/server_e2e_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/server_e2e_test.go#L94-L140) (`TestE2E_AIDigestFallbackPipeline`).

---

## 8. Related Workflows

- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: Supplies financial totals for prompt context.
- **[`11_statutory_tax_compliance_and_anomaly_engine.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/11_statutory_tax_compliance_and_anomaly_engine.md)**: Supplies statutory risk flags summarized in the AI executive digest.
