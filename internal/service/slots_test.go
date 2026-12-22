package service

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

type fakeStore struct {
	fakeTx  *fakeTx
	claims  []Claim
	items   []domain.Slot
	err     error
	created int
	query   SlotQuery
}

func (f *fakeStore) CreateSlot(_ context.Context, n domain.NewSlot) (domain.Slot, error) {
	f.created++
	return domain.Slot{Name: n.Name}, f.err
}

func (f *fakeStore) GetSlot(_ context.Context, id uuid.UUID) (domain.Slot, error) {
	return domain.Slot{ID: id}, f.err
}

func (f *fakeStore) ListSlots(_ context.Context, q SlotQuery) ([]domain.Slot, error) {
	f.query = q
	return f.items[:min(len(f.items), q.Limit)], f.err
}

func TestCreateValidatesBeforeStoring(t *testing.T) {
	store := &fakeStore{}
	slots := NewSlots(store)
	if _, err := slots.Create(t.Context(), domain.NewSlot{}); err == nil || store.created != 0 {
		t.Errorf("invalid input: err = %v, stored = %d", err, store.created)
	}
	got, err := slots.Create(t.Context(), domain.NewSlot{Name: "a", Capacity: 1})
	if err != nil || got.Name != "a" || store.created != 1 {
		t.Errorf("Create() = %+v, %v", got, err)
	}
}

func TestGet(t *testing.T) {
	id := uuid.New()
	got, err := NewSlots(&fakeStore{}).Get(t.Context(), id)
	if err != nil || got.ID != id {
		t.Errorf("Get() = %+v, %v", got, err)
	}
}

func TestListPaging(t *testing.T) {
	items := []domain.Slot{{ID: uuid.NewV7()}, {ID: uuid.NewV7()}, {ID: uuid.NewV7()}}
	store := &fakeStore{items: items}
	slots := NewSlots(store)

	page, err := slots.List(t.Context(), SlotQuery{Limit: 2})
	if err != nil || len(page.Items) != 2 || page.Next == nil || *page.Next != items[1].ID {
		t.Errorf("first page = %+v, %v", page, err)
	}
	if store.query.Limit != 3 {
		t.Errorf("store limit = %d, want 3", store.query.Limit)
	}
	if page, err = slots.List(t.Context(), SlotQuery{Limit: 3}); err != nil || page.Next != nil {
		t.Errorf("last page = %+v, %v", page, err)
	}
	for _, limit := range []int{0, MaxPageSize + 1} {
		if _, err := slots.List(t.Context(), SlotQuery{Limit: limit}); err == nil {
			t.Errorf("limit %d accepted", limit)
		}
	}
	store.err = errors.New("boom")
	if _, err := slots.List(t.Context(), SlotQuery{Limit: 1}); !errors.Is(err, store.err) {
		t.Errorf("error = %v", err)
	}
}
