package live

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The token lt and the limits of live sessions without the simulator (concept 28, T-21, 08 4.2;
// AK-L-264, AK-L-167).

// AK-L-264: a token opens one tune of one session for 12 hours; a forged MAC, another session,
// another tune, another key and an expired token fail alike.
func TestTokenBinding(t *testing.T) {
	t.Parallel()
	key := []byte("live-token-test-key-0123456789ab")
	id, other := ulid.Make().String(), ulid.Make().String()
	at := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	tok, ok := signToken(key, id, 3, at)
	if !ok || strings.ContainsAny(tok, "+/=") {
		t.Fatalf("token %q, %v: not base64url without padding", tok, ok)
	}
	if issued, ok := checkToken(key, tok, id, 3, at.Add(TokenLifetime-time.Second), TokenLifetime); !ok || !issued.Equal(at) {
		t.Fatalf("valid token refused (%v, %v)", issued, ok)
	}
	if _, ok := checkToken(key, tok, id, 3, at.Add(TokenLifetime), TokenLifetime); ok {
		t.Error("a token of 12 hours opens after 12 hours")
	}
	bad := []byte(tok)
	bad[5] ^= 1
	for name, c := range map[string]struct {
		tok, id string
		tune    int
		key     []byte
	}{
		"forged":         {string(bad), id, 3, key},
		"other session":  {tok, other, 3, key},
		"other tune":     {tok, id, 4, key},
		"other key":      {tok, id, 3, []byte("another-key-of-another-server!!!")},
		"empty":          {"", id, 3, key},
		"not base64":     {"***", id, 3, key},
		"not a ULID":     {tok, "session", 3, key},
		"truncated":      {tok[:len(tok)-2], id, 3, key},
		"tune zero path": {tok, id, 0, key},
	} {
		if _, ok := checkToken(c.key, c.tok, c.id, c.tune, at.Add(time.Minute), TokenLifetime); ok {
			t.Errorf("%s: opened", name)
		}
	}
	if _, ok := signToken(key, "not-a-ulid", 1, at); ok {
		t.Error("signed a token for an id that is no ULID")
	}
	if _, ok := signToken(key, id, 0, at); ok {
		t.Error("signed a token for tune 0")
	}
}

// AK-L-167, AK-L-166: live TV has no limit of its own: the limits of account and profile have
// exactly the four fields of file playback, and the settings of live TV no stream, bit rate,
// height, home-network or transcode right of a viewer.
func TestNoLiveLimitOfItsOwn(t *testing.T) {
	t.Parallel()
	fields := func(v any) []string {
		var out []string
		for f := range reflect.TypeOf(v).Fields() {
			out = append(out, f.Name)
		}
		return out
	}
	if got := fields(model.PlaybackLimits{}); !slices.Equal(got, []string{"MaxBitrateKbps", "MaxHeight", "MaxStreams", "WatchLimitMinutes"}) {
		t.Errorf("PlaybackLimits fields = %v", got)
	}
	for _, f := range fields(model.LiveConfig{}) {
		l := strings.ToLower(f)
		for _, bad := range []string{"stream", "bitrate", "height", "home", "local", "transcoderight", "watch"} {
			if strings.Contains(l, bad) {
				t.Errorf("LiveConfig has %s", f)
			}
		}
	}
}

// The heartbeat of the player while a channel starts (web/src/features/live/player/controller.ts):
// three after 0.5, 1 and 1.5 s, then one every 2 s. The bucket of a session (04 8.5: 0.5 per
// second, burst 3) takes all of them, from a full bucket; a fourth quick one would be refused.
func TestHeartbeatLimitTakesTheStartingPolls(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	s := &Sessions{now: func() time.Time { return at }}
	l := s.newLimiter("live-heartbeat", heartbeatPerSecond, heartbeatBurst)
	start := at
	for _, ms := range []int{500, 1000, 1500, 3500, 5500, 7500, 9500} {
		at = start.Add(time.Duration(ms) * time.Millisecond)
		if !l.Allow() {
			t.Fatalf("heartbeat at %d ms refused", ms)
		}
	}
	quick := s.newLimiter("live-heartbeat", heartbeatPerSecond, heartbeatBurst)
	for i, ms := range []int{500, 1000, 1500, 2000} {
		at = start.Add(time.Duration(ms) * time.Millisecond)
		if got := quick.Allow(); got != (i < heartbeatBurst) {
			t.Fatalf("quick heartbeat %d at %d ms: allowed %v", i+1, ms, got)
		}
	}
}
