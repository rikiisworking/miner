// Package pinauth provides PinAuth adapters.
package pinauth

import (
	"crypto/sha256"
	"crypto/subtle"
)

// Static verifies a PIN against one configured secret.
type Static struct {
	Secret string
}

// Verify implements ports.PinAuth. An empty secret matches nothing.
//
// Hashing first gives both sides the same length, so neither the length nor the
// content of the secret shows up in how long the comparison takes.
func (s Static) Verify(pin string) bool {
	if s.Secret == "" {
		return false
	}
	got, want := sha256.Sum256([]byte(pin)), sha256.Sum256([]byte(s.Secret))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}
