package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func hashOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func TestAuthenticate(t *testing.T) {
	ring, err := ParseKeys("ops:admin:" + hashOf("a-key") + ", shop:client:" + hashOf("c-key"))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := ring.Authenticate("c-key"); !ok || got != (Principal{ClientID: "shop", Role: Client}) {
		t.Errorf("Authenticate(c-key) = %+v, %v", got, ok)
	}
	if got, ok := ring.Authenticate("a-key"); !ok || got.Role != Admin {
		t.Errorf("Authenticate(a-key) = %+v, %v", got, ok)
	}
	for _, key := range []string{"", "other", hashOf("a-key")} {
		if _, ok := ring.Authenticate(key); ok {
			t.Errorf("Authenticate(%q) accepted", key)
		}
	}
}

func TestParseKeysRejects(t *testing.T) {
	good := "shop:client:" + hashOf("k")
	for name, spec := range map[string]string{
		"empty":     " ",
		"parts":     "shop:client",
		"client id": "a b:client:" + hashOf("k"),
		"role":      "shop:root:" + hashOf("k"),
		"raw key":   "shop:client:super-secret-key",
		"short":     "shop:client:abcd",
		"duplicate": good + "," + good,
	} {
		_, err := ParseKeys(spec)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "super-secret-key") {
			t.Errorf("%s: error leaks the key", name)
		}
	}
}
