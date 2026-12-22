// Package auth authenticates callers by API key.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Role decides which operations a caller may use.
type Role string

// Roles.
const (
	Admin  Role = "admin"
	Client Role = "client"
)

// Principal is an authenticated caller.
type Principal struct {
	ClientID string
	Role     Role
}

type entry struct {
	principal Principal
	hash      [sha256.Size]byte
}

// Keyring holds the hashes of the accepted API keys.
type Keyring struct {
	entries []entry
}

var validClientID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ParseKeys reads "client_id:role:sha256hex" entries separated by commas.
// Errors name the entry position only, in case a raw key was pasted by mistake.
func ParseKeys(spec string) (*Keyring, error) {
	if strings.TrimSpace(spec) == "" {
		return nil, errors.New("no API keys configured")
	}
	ring := &Keyring{}
	seen := map[[sha256.Size]byte]bool{}
	for i, item := range strings.Split(spec, ",") {
		fail := func(reason string) (*Keyring, error) {
			return nil, fmt.Errorf("API key entry %d: %s", i+1, reason)
		}
		parts := strings.Split(strings.TrimSpace(item), ":")
		if len(parts) != 3 {
			return fail("want client_id:role:sha256hex")
		}
		if !validClientID.MatchString(parts[0]) {
			return fail("invalid client_id")
		}
		role := Role(parts[1])
		if role != Admin && role != Client {
			return fail("role must be admin or client")
		}
		digest, err := hex.DecodeString(parts[2])
		if err != nil || len(digest) != sha256.Size {
			return fail("hash must be 64 hexadecimal characters")
		}
		e := entry{principal: Principal{ClientID: parts[0], Role: role}, hash: [sha256.Size]byte(digest)}
		if seen[e.hash] {
			return fail("duplicate key")
		}
		seen[e.hash] = true
		ring.entries = append(ring.entries, e)
	}
	return ring, nil
}

// Authenticate returns the owner of key. It compares against every entry in
// constant time so that timing does not reveal which one matched (NFR-08).
func (k *Keyring) Authenticate(key string) (Principal, bool) {
	hash := sha256.Sum256([]byte(key))
	var found Principal
	ok := false
	for _, e := range k.entries {
		if subtle.ConstantTimeCompare(hash[:], e.hash[:]) == 1 {
			found, ok = e.principal, true
		}
	}
	return found, ok
}
