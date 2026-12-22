package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

// Limits of a slot, as published in the API contract.
const (
	MaxNameLength       = 200
	MaxUnits            = 1_000_000
	DefaultMaxPerClient = 10
)

// SlotStatus says whether a slot accepts new holds.
type SlotStatus string

// Slot statuses.
const (
	SlotOpen   SlotStatus = "open"
	SlotClosed SlotStatus = "closed"
)

// ParseSlotStatus validates a status received from a caller.
func ParseSlotStatus(s string) (SlotStatus, error) {
	switch status := SlotStatus(s); status {
	case SlotOpen, SlotClosed:
		return status, nil
	}
	return "", Invalid("status must be open or closed")
}

// Slot is a pool of identical units with a fixed capacity. Held counts live
// holds only: overdue ones are already excluded (BR-03).
type Slot struct {
	ID           uuid.UUID
	Name         string
	Capacity     int
	Held         int
	Confirmed    int
	MaxPerClient int
	Status       SlotStatus
	StartsAt     *time.Time
	CreatedAt    time.Time
}

// Available is the number of units a new hold could take.
func (s Slot) Available() int { return s.Capacity - s.Held - s.Confirmed }

// NewSlot is the input to create a slot. A nil MaxPerClient takes the default.
type NewSlot struct {
	Name         string
	Capacity     int
	MaxPerClient *int
	StartsAt     *time.Time
}

// Validate checks FR-01.
func (n NewSlot) Validate() error {
	length := utf8.RuneCountInString(n.Name)
	if length < 1 || length > MaxNameLength || !utf8.ValidString(n.Name) || strings.ContainsRune(n.Name, 0) {
		return Invalid(fmt.Sprintf("name must have 1 to %d characters", MaxNameLength))
	}
	if n.Capacity < 1 || n.Capacity > MaxUnits {
		return Invalid(fmt.Sprintf("capacity must be between 1 and %d", MaxUnits))
	}
	if n.MaxPerClient != nil && (*n.MaxPerClient < 1 || *n.MaxPerClient > MaxUnits) {
		return Invalid(fmt.Sprintf("max_per_client must be between 1 and %d", MaxUnits))
	}
	return nil
}

// PerClientLimit returns the limit to store.
func (n NewSlot) PerClientLimit() int {
	if n.MaxPerClient == nil {
		return DefaultMaxPerClient
	}
	return *n.MaxPerClient
}
