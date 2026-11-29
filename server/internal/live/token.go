package live

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"math"
	"time"

	"github.com/oklog/ulid/v2"
)

// The live token lt (concept 28, architecture T-21 and 10.3, 08 4.2): it opens the playlists and
// segments of one tune of one live session, nothing else. A token is
//
//	lt = base64url( session id (16 bytes ULID) ‖ tune (uint32) ‖ issued at (uint32 Unix seconds) ‖ mac )
//
// with mac = HMAC-SHA256 under secrets.Keyring.Derive("live-token") over the fields before it and
// the label "live-v1", cut to 128 bits. It lives 12 hours from issue; from 11 hours on the heartbeat
// issues a new one while the channel is still visible (T-29). The HMAC is checked first, before any
// state is read; every failure is the same 404 as «no right» (RT-12).

const (
	// TokenLifetime is how long a token opens its tune.
	TokenLifetime = 12 * time.Hour
	// TokenRenewAfter is the age from which the heartbeat hands out a new token.
	TokenRenewAfter = 11 * time.Hour
	// TokenKeyLabel is the label of the key in secrets.Keyring.Derive.
	TokenKeyLabel = "live-token"

	tokenLabel = "live-v1"
	tokenMAC   = 16
	tokenBody  = 16 + 4 + 4
)

// signToken returns the token of tune of session id, issued at issued. The id is a ULID.
func signToken(key []byte, id string, tune int, issued time.Time) (string, bool) {
	u, err := ulid.ParseStrict(id)
	sec := issued.Unix()
	if err != nil || tune < 1 || tune > math.MaxUint32 || sec < 0 || sec > math.MaxUint32 {
		return "", false
	}
	b := make([]byte, tokenBody, tokenBody+tokenMAC)
	copy(b, u[:])
	binary.BigEndian.PutUint32(b[16:], uint32(tune))
	binary.BigEndian.PutUint32(b[20:], uint32(sec))
	b = append(b, tokenSum(key, b)...)
	return base64.RawURLEncoding.EncodeToString(b), true
}

// checkToken reports whether token opens tune of session id at now, lifetime after its issue,
// and when it was issued.
func checkToken(key []byte, token, id string, tune int, now time.Time, lifetime time.Duration) (time.Time, bool) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != tokenBody+tokenMAC {
		return time.Time{}, false
	}
	if !hmac.Equal(b[tokenBody:], tokenSum(key, b[:tokenBody])) {
		return time.Time{}, false
	}
	u, err := ulid.ParseStrict(id)
	if err != nil || !hmac.Equal(u[:], b[:16]) || int64(binary.BigEndian.Uint32(b[16:])) != int64(tune) {
		return time.Time{}, false
	}
	issued := time.Unix(int64(binary.BigEndian.Uint32(b[20:])), 0)
	if now.Before(issued.Add(-time.Minute)) || !now.Before(issued.Add(lifetime)) {
		return time.Time{}, false
	}
	return issued, true
}

func tokenSum(key, body []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(body)
	m.Write([]byte(tokenLabel))
	return m.Sum(nil)[:tokenMAC]
}
