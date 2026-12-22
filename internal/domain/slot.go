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
	if err := validateName(n.Name); err != nil {
		return err
	}
	if err := validateUnits("capacity", n.Capacity); err != nil {
		return err
	}
	if n.MaxPerClient != nil {
		return validateUnits("max_per_client", *n.MaxPerClient)
	}
	return nil
}

func validateName(name string) error {
	length := utf8.RuneCountInString(name)
	if length < 1 || length > MaxNameLength || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return Invalid(fmt.Sprintf("name must have 1 to %d characters", MaxNameLength))
	}
	return nil
}

func validateUnits(field string, value int) error {
	if value < 1 || value > MaxUnits {
		return Invalid(fmt.Sprintf("%s must be between 1 and %d", field, MaxUnits))
	}
	return nil
}

// SlotUpdate changes the fields that are not nil (FR-04).
type SlotUpdate struct {
	Name     *string
	Capacity *int
	Status   *SlotStatus
}

// Validate checks the values on their own.
func (u SlotUpdate) Validate() error {
	if u == (SlotUpdate{}) {
		return Invalid("send at least one of name, capacity or status")
	}
	if u.Name != nil {
		if err := validateName(*u.Name); err != nil {
			return err
		}
	}
	if u.Capacity != nil {
		if err := validateUnits("capacity", *u.Capacity); err != nil {
			return err
		}
	}
	if u.Status != nil {
		if _, err := ParseSlotStatus(string(*u.Status)); err != nil {
			return err
		}
	}
	return nil
}

// Apply returns the slot with the update, enforcing BR-08.
func (s Slot) Apply(u SlotUpdate) (Slot, error) {
	if u.Name != nil {
		s.Name = *u.Name
	}
	if u.Status != nil {
		s.Status = *u.Status
	}
	if u.Capacity != nil {
		if *u.Capacity < s.Held+s.Confirmed {
			return Slot{}, &Error{Code: CodeCapacityConflict, Detail: "capacity is below the units held or confirmed"}
		}
		s.Capacity = *u.Capacity
	}
	return s, nil
}

// Started reports whether the slot has begun at now (BR-07).
func (s Slot) Started(now time.Time) bool { return s.StartsAt != nil && !now.Before(*s.StartsAt) }

// CheckHold decides whether a client that already uses clientUnits of this
// slot may hold quantity more. The order of the checks is part of the design.
func (s Slot) CheckHold(quantity, clientUnits int, now time.Time) error {
	switch {
	case s.Status == SlotClosed:
		return &Error{Code: CodeSlotClosed, Detail: "the slot does not accept new holds"}
	case s.Started(now):
		return &Error{Code: CodeSlotStarted, Detail: "the slot has already started"}
	case clientUnits+quantity > s.MaxPerClient:
		return &Error{Code: CodeClientLimitExceeded, Detail: fmt.Sprintf("a client may use at most %d units of this slot", s.MaxPerClient)}
	case quantity > s.Available():
		return &Error{Code: CodeInsufficientCapacity, Detail: "not enough units available"}
	}
	return nil
}

// HoldExpiry is when a hold made at now ends. It never outlives the slot start.
func (s Slot) HoldExpiry(now time.Time, ttl time.Duration) time.Time {
	expires := now.Add(ttl)
	if s.StartsAt != nil && s.StartsAt.Before(expires) {
		return *s.StartsAt
	}
	return expires
}

// PerClientLimit returns the limit to store.
func (n NewSlot) PerClientLimit() int {
	if n.MaxPerClient == nil {
		return DefaultMaxPerClient
	}
	return *n.MaxPerClient
}
