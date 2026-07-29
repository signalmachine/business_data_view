package store_test

import (
	"testing"

	"business_data_view/internal/store"
	"github.com/google/uuid"
)

func TestResolveUUID(t *testing.T) {
	validUUIDStr := "a1b2c3d4-e5f6-4a5b-8c7d-9e8f7a6b5c4d"
	u1 := store.ResolveUUID("tally", validUUIDStr)
	if u1.String() != validUUIDStr {
		t.Errorf("expected %s, got %s", validUUIDStr, u1.String())
	}

	externalID := "ch_1N3x8aLkdIwHu4"
	u2 := store.ResolveUUID("stripe", externalID)
	if u2 == uuid.Nil {
		t.Errorf("expected deterministic UUID for external ID %s, got nil", externalID)
	}

	u3 := store.ResolveUUID("stripe", externalID)
	if u2 != u3 {
		t.Errorf("expected deterministic UUID match, got %s vs %s", u2, u3)
	}
}
