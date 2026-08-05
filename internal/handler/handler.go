package handler

import (
	"github.com/cockroachdb/apd/v3"
)

func formatAmountDec(d *apd.Decimal) string {
	if d == nil {
		return "0.00"
	}
	var q apd.Decimal
	cond := apd.BaseContext.WithPrecision(34)
	_, _ = cond.Quantize(&q, d, -2)
	return q.Text('f')
}
