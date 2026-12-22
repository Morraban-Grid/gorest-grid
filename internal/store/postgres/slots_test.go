package postgres

import (
	"errors"
	"testing"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
)

func TestUnreachableDatabaseIsUnavailable(t *testing.T) {
	store, err := Open(t.Context(), "postgres://u:p@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, getErr := store.GetSlot(t.Context(), uuid.New())
	_, listErr := store.ListSlots(t.Context(), service.SlotQuery{Limit: 1})
	_, createErr := store.CreateSlot(t.Context(), domain.NewSlot{Name: "a", Capacity: 1})
	for _, err := range []error{getErr, listErr, createErr} {
		if !errors.Is(err, &domain.Error{Code: domain.CodeUnavailable}) {
			t.Errorf("error = %v, want unavailable", err)
		}
	}
}
