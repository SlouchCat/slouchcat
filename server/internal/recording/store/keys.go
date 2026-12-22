package store

import (
	"crypto/rand"
	"fmt"
	"strings"
)

// KeyLen is the length of an account key and of a store id: 26 characters of Crockford base32
// (130 random bits).
const KeyLen = 26

// crockford is the alphabet of Crockford base32 (no I, L, O, U).
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewKey draws a random key (K32-S-03): 26 characters of Crockford base32. It is the folder key of
// an account and the id of a store; it never carries an account id, an e-mail address or a name.
func NewKey() (string, error) {
	var b [KeyLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("recording store: random key: %w", err)
	}
	for i := range b {
		b[i] = crockford[b[i]&31]
	}
	return string(b[:]), nil
}

// ValidKey reports whether s has the form of a key: exactly 26 characters of the alphabet, upper
// case. A key from the database passes this before it becomes part of a path, so a copied or
// damaged database cannot slip a path in.
func ValidKey(s string) bool {
	if len(s) != KeyLen {
		return false
	}
	for i := range len(s) {
		if !strings.ContainsRune(crockford, rune(s[i])) {
			return false
		}
	}
	return true
}
