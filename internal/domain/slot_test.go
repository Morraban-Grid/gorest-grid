package domain

import (
	"errors"
	"strings"
	"testing"
)

// TC-02: slot validation.
func TestNewSlotValidate(t *testing.T) {
	n := func(v int) *int { return &v }
	tests := []struct {
		name  string
		input NewSlot
		ok    bool
	}{
		{"minimal", NewSlot{Name: "a", Capacity: 1}, true},
		{"maximums", NewSlot{Name: strings.Repeat("ñ", 200), Capacity: MaxUnits, MaxPerClient: n(MaxUnits)}, true},
		{"empty name", NewSlot{Capacity: 1}, false},
		{"long name", NewSlot{Name: strings.Repeat("a", 201), Capacity: 1}, false},
		{"NUL in name", NewSlot{Name: "a\x00b", Capacity: 1}, false},
		{"broken UTF-8", NewSlot{Name: "a\xff", Capacity: 1}, false},
		{"zero capacity", NewSlot{Name: "a"}, false},
		{"huge capacity", NewSlot{Name: "a", Capacity: MaxUnits + 1}, false},
		{"zero limit", NewSlot{Name: "a", Capacity: 1, MaxPerClient: n(0)}, false},
		{"huge limit", NewSlot{Name: "a", Capacity: 1, MaxPerClient: n(MaxUnits + 1)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if (err == nil) != tt.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tt.ok)
			}
			if err != nil && !errors.Is(err, &Error{Code: CodeInvalidRequest}) {
				t.Errorf("error = %v, want invalid_request", err)
			}
		})
	}
	if got := (NewSlot{}).PerClientLimit(); got != DefaultMaxPerClient {
		t.Errorf("default limit = %d", got)
	}
	if got := (NewSlot{MaxPerClient: n(3)}).PerClientLimit(); got != 3 {
		t.Errorf("limit = %d, want 3", got)
	}
}

func TestSlotRules(t *testing.T) {
	if got := (Slot{Capacity: 10, Held: 3, Confirmed: 2}).Available(); got != 5 {
		t.Errorf("Available() = %d, want 5", got)
	}
	for _, status := range []string{"open", "closed"} {
		if got, err := ParseSlotStatus(status); err != nil || string(got) != status {
			t.Errorf("ParseSlotStatus(%q) = %q, %v", status, got, err)
		}
	}
	if _, err := ParseSlotStatus("full"); err == nil {
		t.Error("ParseSlotStatus(full) = nil error")
	}
	err := NotFound("slot")
	if err.Error() != "not_found: slot" || errors.Is(err, Invalid("x")) || errors.Is(err, errors.New("x")) {
		t.Errorf("unexpected error behaviour: %v", err)
	}
}
