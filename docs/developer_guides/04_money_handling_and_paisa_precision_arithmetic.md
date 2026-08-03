# Developer Guide 04: Money Handling & Paisa-Precision Arithmetic

**Target Audience:** Core Engine Engineers, Financial Software Engineers, and Backend Developers.  
**Scope:** Paisa-precise arithmetic, CockroachDB `apd/v3` package integration in Go, PostgreSQL `NUMERIC(28,10)` database types, strict condition flag verification, double-entry mathematical invariants, and multi-source decimal ingestion rules.

---

## 1. Accounting Arithmetic Invariants & Rationale

In financial accounting applications, binary floating-point data types (`float32`, `float64`) introduce representation errors during IEEE 754 floating-point conversions (e.g., $0.1 + 0.2 = 0.30000000000000004$). Over millions of transaction lines, rounding drift corrupts trial balance balance sheets and GST/TDS tax reconciliation statements.

### Strict System Directives:
1. **Zero Floats:** Binary floating-point data types (`float32`, `float64`) are **strictly prohibited** anywhere in the codebase for monetary figures or rates.
2. **Zero Minor-Unit Defaulting:** Storing monetary figures as minor units (e.g. paisa or cents integers) is avoided in favour of arbitrary-precision decimals to support multi-currency, fractional GST rates, and high-precision financial ratios.
3. **Database Precision:** All monetary columns in PostgreSQL use `NUMERIC(28,10)`.
4. **Go Precision Package:** All monetary calculations in Go use CockroachDB's `github.com/cockroachdb/apd/v3` (Arbitrary Precision Decimal) package with 34-digit decimal precision context (`apd.BaseContext.WithPrecision(34)`).

---

## 2. Double-Entry Accounting Invariant

Every financial voucher $V$ in the system consists of a set of $N \ge 2$ ledger entries $E = \{e_1, e_2, \dots, e_N\}$. Each entry $e_i$ has an amount $A_i > 0$ and a direction $D_i \in \{\text{debit}, \text{credit}\}$.

The fundamental double-entry invariant requires that the net sum of debits minus credits equals exactly zero:

$$\sum_{i=1}^{N} \text{signed}(e_i) = 0 \quad \text{where} \quad \text{signed}(e_i) = \begin{cases} +A_i & \text{if } D_i = \text{debit} \\ -A_i & \text{if } D_i = \text{credit} \end{cases}$$

This equation is verified at two independent layers:
1. **In-Memory Go Validation (`internal/store/balance.go`):** `ValidateDoubleEntry` checks line amounts using `apd.BaseContext.WithPrecision(34)` and evaluates `cond.Any()` condition flags for parse and arithmetic operations.
2. **PostgreSQL Statement Triggers (`trg_voucher_balance_check_insert/update/delete`):** Enforced per-statement in PostgreSQL via transition tables (`new_table`/`old_table`). Ingestion logic batch-inserts lines in single multi-row statements to maintain this invariant.

---

## 3. Go Money Handling Implementation (`apd/v3`)

### 3.1 Decimal String Parsing & Condition Flag Checking

When parsing decimal amounts from JSON or XML strings, developers **must** inspect both the returned Go `error` and the `apd.Condition` flags across both `apd/v3` API forms:

1. **`apd.NewFromString`** (returns `(*Decimal, Condition, error)`):
```go
amt, cond, err := apd.NewFromString(entry.Amount)
if err != nil || cond.Any() {
    return fmt.Errorf("invalid decimal amount %q (cond: %v): %w", entry.Amount, cond, err)
}
```

2. **`(*apd.Decimal).SetString`** (returns `(*Decimal, Condition, error)`):
```go
var dec apd.Decimal
_, cond, err := dec.SetString(amountStr)
if err != nil || cond.Any() {
    return fmt.Errorf("invalid decimal string %q (cond: %v): %w", amountStr, cond, err)
}
```

#### Why `cond.Any()` Must Be Checked:
`apd` condition flags encode critical numeric anomalies that do not necessarily produce a non-nil Go `error`:
* `Inexact`: Signal that precision was lost during operation.
* `Overflow` / `Underflow`: Exponent boundary violation.
* `NaN` / `InvalidOperation`: Malformed string or illegal numeric operation (e.g., division by zero).

> [!CAUTION]
> Discarding `cond` with `_` or ignoring `cond.Any()` is a critical violation of Rule 5. Corrupted decimal strings could silently evaluate to `0.00` and pass into calculation loops.

> [!WARNING]
> **Prohibition of Conditional Skips:** Checking `apd` condition flags inside an `if err == nil && !cond.Any()` guard and silently skipping failing lines — without returning or propagating an error — is an equally prohibited form of error swallowing. Corrupted decimal strings must return an explicit error to abort the parent transaction or ingestion pipeline.


### 3.2 Double-Entry Validation Implementation (`internal/store/balance.go`)

```go
func ValidateDoubleEntry(entries []tallywire.LedgerLine) error {
    if len(entries) < 2 {
        return fmt.Errorf("voucher must contain at least two ledger lines for double-entry validation")
    }

    sum := apd.New(0, 0)
    ctx := apd.BaseContext.WithPrecision(34)

    for i, entry := range entries {
        amt, cond, err := apd.NewFromString(entry.Amount)
        if err != nil || cond.Any() {
            return fmt.Errorf("invalid decimal amount %q (cond: %v) on line %d: %w", entry.Amount, cond, i, err)
        }
        
        side := strings.ToLower(strings.TrimSpace(entry.Side))
        if side == "credit" {
            _, err = ctx.Sub(sum, sum, amt) // Subtract credits
        } else {
            _, err = ctx.Add(sum, sum, amt) // Add debits
        }
        if err != nil {
            return fmt.Errorf("arithmetic error on line %d: %w", i, err)
        }
    }

    zero := apd.New(0, 0)
    if sum.Cmp(zero) != 0 {
        return fmt.Errorf("double-entry imbalance: ledger entries sum to %s, must balance to zero", sum.String())
    }
    return nil
}
```

---

## 4. Multi-Source Ingestion Decimal Conversion (`internal/multisource`)

Non-Tally external sources (Stripe, Shopify, Bank feeds) present amounts in varying formats:

```
┌─────────────────┐      Stripe Cents ($100.50 -> "100.50")     ┌────────────────────────┐
│ Stripe Payload  │ ──────────────────────────────────────────> │ apd.NewFromString()    │
└─────────────────┘                                             └───────────┬────────────┘
                                                                            │
┌─────────────────┐      Shopify String ("249.99")                  │
│ Shopify Payload │ ──────────────────────────────────────────> │           │
└─────────────────┘                                             ▼           │
                                                       ┌────────────────────┴──┐
┌─────────────────┐      Bank Feed Float ("1500.00")   │ Construct Balanced   │
│ Bank Feed CSV   │ ──────────────────────────────────>│ Voucher JSON Payload │
└─────────────────┘                                    └───────────────────────┘
```

### Ingestion Guidelines:
1. **Stripe Cents:** Convert cents integer to string using `fmt.Sprintf("%d.%02d", cents/100, abs(cents%100))` before `apd.NewFromString`.
2. **Shopify Strings:** Direct parse using `apd.NewFromString`.
3. **Parse Error Propagation:** Any parse failure on an amount line **must** abort the parent voucher construction and return an error to the caller. Silent skips or zero-defaulting are strictly prohibited.
