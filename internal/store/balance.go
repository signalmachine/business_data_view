// workflow: voucher-ingestion
package store

import (
	"fmt"
	"strings"

	"business_data_view/internal/tallywire"
	"github.com/cockroachdb/apd/v3"
)

// ValidateDoubleEntry checks that the sum of debits minus credits equals zero.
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
		var condArith apd.Condition
		if side == "credit" {
			condArith, err = ctx.Sub(sum, sum, amt) // Subtract credits
		} else {
			condArith, err = ctx.Add(sum, sum, amt) // Add debits
		}
		if err != nil || condArith.Any() {
			return fmt.Errorf("arithmetic error (cond: %v) on line %d: %w", condArith, i, err)
		}
	}

	zero := apd.New(0, 0)
	if sum.Cmp(zero) != 0 {
		return fmt.Errorf("double-entry imbalance: ledger entries sum to %s, must balance to zero", sum.String())
	}
	return nil
}
