// Package service implements the use cases on top of a store.
package service

import (
	"context"
	"fmt"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

// Page sizes of a listing.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// SlotQuery selects a page of slots ordered by ID.
type SlotQuery struct {
	Status *domain.SlotStatus
	After  *uuid.UUID
	Limit  int
}

// SlotPage is one page of results. Next is nil on the last page.
type SlotPage struct {
	Items []domain.Slot
	Next  *uuid.UUID
}

// SlotStore is the persistence the slot use cases need.
type SlotStore interface {
	SlotLocker
	CreateSlot(ctx context.Context, slot domain.NewSlot) (domain.Slot, error)
	GetSlot(ctx context.Context, id uuid.UUID) (domain.Slot, error)
	ListSlots(ctx context.Context, query SlotQuery) ([]domain.Slot, error)
}

// Slots implements slot management.
type Slots struct {
	store SlotStore
}

// NewSlots builds the slot use cases.
func NewSlots(store SlotStore) *Slots { return &Slots{store: store} }

// Create validates and stores a slot.
func (s *Slots) Create(ctx context.Context, input domain.NewSlot) (domain.Slot, error) {
	if err := input.Validate(); err != nil {
		return domain.Slot{}, err
	}
	return s.store.CreateSlot(ctx, input)
}

// Get returns one slot.
func (s *Slots) Get(ctx context.Context, id uuid.UUID) (domain.Slot, error) {
	return s.store.GetSlot(ctx, id)
}

// Update changes a slot under its lock, so BR-08 cannot race with new holds.
func (s *Slots) Update(ctx context.Context, id uuid.UUID, update domain.SlotUpdate) (domain.Slot, error) {
	if err := update.Validate(); err != nil {
		return domain.Slot{}, err
	}
	var slot domain.Slot
	err := s.store.LockSlot(ctx, id, func(tx SlotTx) error {
		var err error
		if slot, err = tx.Slot().Apply(update); err != nil {
			return err
		}
		return tx.UpdateSlot(ctx, slot)
	})
	if err != nil {
		return domain.Slot{}, err
	}
	return slot, nil
}

// List returns one page of slots.
func (s *Slots) List(ctx context.Context, query SlotQuery) (SlotPage, error) {
	if query.Limit < 1 || query.Limit > MaxPageSize {
		return SlotPage{}, domain.Invalid(fmt.Sprintf("limit must be between 1 and %d", MaxPageSize))
	}
	// One extra row tells whether another page exists.
	probe := query
	probe.Limit++
	items, err := s.store.ListSlots(ctx, probe)
	if err != nil {
		return SlotPage{}, err
	}
	page := SlotPage{Items: items}
	if len(items) > query.Limit {
		page.Items = items[:query.Limit]
		page.Next = &page.Items[query.Limit-1].ID
	}
	return page, nil
}
