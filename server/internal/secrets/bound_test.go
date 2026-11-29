package secrets

import (
	"errors"
	"strings"
	"testing"
)

// TestBoundValues: a v2 value decrypts only in its own row and column (AK-L-243), a v1 value
// without a binding is refused and the backup placeholder v0 reports ErrPlaceholder.
func TestBoundValues(t *testing.T) {
	k := load(t, t.TempDir())
	own := Binding{Table: "live_sources", Column: "password_enc", Row: 7}
	ct, err := k.EncryptBound("FAKE-livetest-pass", own)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ct, "v2:") || strings.Contains(ct, "FAKE") {
		t.Fatalf("ciphertext %q", ct)
	}
	if got, err := k.DecryptBound(ct, own); err != nil || got != "FAKE-livetest-pass" {
		t.Fatalf("own row = %q, %v", got, err)
	}
	for name, b := range map[string]Binding{
		"other row":    {Table: "live_sources", Column: "password_enc", Row: 8},
		"other column": {Table: "live_sources", Column: "username_enc", Row: 7},
		"other table":  {Table: "live_channel_streams", Column: "password_enc", Row: 7},
	} {
		if _, err := k.DecryptBound(ct, b); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: err = %v, want ErrCorrupt", name, err)
		}
	}
	if _, err := k.Decrypt(ct); !errors.Is(err, ErrUnknownVersion) {
		t.Errorf("Decrypt of v2 = %v, want ErrUnknownVersion", err)
	}
	// A value without a binding (v1) is refused: one in a bound column was copied there (S6).
	v1, _ := k.Encrypt("old")
	if got, err := k.DecryptBound(v1, own); !errors.Is(err, ErrCorrupt) || got != "" {
		t.Errorf("v1 = %q, %v, want ErrCorrupt", got, err)
	}
	if _, err := k.DecryptBound(Placeholder, own); !errors.Is(err, ErrPlaceholder) {
		t.Errorf("placeholder = %v", err)
	}
	if _, err := k.EncryptBound("x", Binding{Table: "t", Column: "c"}); err == nil {
		t.Error("binding without a row accepted")
	}
	other := load(t, t.TempDir())
	if _, err := other.DecryptBound(ct, own); !errors.Is(err, ErrCorrupt) {
		t.Errorf("other key = %v", err)
	}
}
