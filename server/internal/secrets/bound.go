package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Values bound to a row (concept 28, 04 10.5, 07 6.2, 12 SM-14): live TV stores every address,
// credential and header value of a source in the format "v2:" + base64url(nonce || ciphertext),
// with table, column and row id as additional data. A value copied into another row or column
// does not decrypt. "v1:" values stay readable through DecryptBound. "v0:" is the placeholder of
// a backup without secrets («Zugang fehlt», RD-08): it never decrypts and reports ErrPlaceholder.

const versionBound = "v2:"

// Placeholder is the value a backup without secrets writes into every encrypted live column.
const Placeholder = "v0:"

// ErrPlaceholder is the answer of DecryptBound for the placeholder of a backup without secrets.
var ErrPlaceholder = errors.New("secrets: value removed by a backup without secrets")

// Binding names the row a value belongs to.
type Binding struct {
	Table  string
	Column string
	Row    int64
}

func (b Binding) aad() ([]byte, error) {
	if b.Table == "" || b.Column == "" || b.Row <= 0 || strings.ContainsRune(b.Table+b.Column, 0) {
		return nil, fmt.Errorf("secrets: incomplete binding %s.%s row %d", b.Table, b.Column, b.Row)
	}
	return []byte(versionBound + b.Table + "\x00" + b.Column + "\x00" + strconv.FormatInt(b.Row, 10)), nil
}

// EncryptBound returns "v2:" + base64url(nonce || ciphertext) of plaintext bound to b.
func (k *Keyring) EncryptBound(plaintext string, b Binding) (string, error) {
	aad, err := b.aad()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, k.aead.NonceSize(), k.aead.NonceSize()+len(plaintext)+k.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secrets: nonce: %w", err)
	}
	sealed := k.aead.Seal(nonce, nonce, []byte(plaintext), aad)
	return versionBound + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptBound reverses EncryptBound for the same binding; it also reads "v1:" values (no
// binding). The placeholder "v0:" is ErrPlaceholder, a value of another row ErrCorrupt.
func (k *Keyring) DecryptBound(ciphertext string, b Binding) (string, error) {
	switch {
	case ciphertext == Placeholder:
		return "", ErrPlaceholder
	case strings.HasPrefix(ciphertext, version):
		return k.Decrypt(ciphertext)
	}
	body, ok := strings.CutPrefix(ciphertext, versionBound)
	if !ok {
		return "", ErrUnknownVersion
	}
	aad, err := b.aad()
	if err != nil {
		return "", err
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || len(raw) < k.aead.NonceSize()+k.aead.Overhead() {
		return "", ErrCorrupt
	}
	n := k.aead.NonceSize()
	plain, err := k.aead.Open(nil, raw[:n], raw[n:], aad)
	if err != nil {
		return "", ErrCorrupt
	}
	return string(plain), nil
}
