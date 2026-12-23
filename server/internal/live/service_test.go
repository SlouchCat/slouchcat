package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestServiceAdmin covers the administration of sources (plan B.2): validation codes, the origin
// without credentials, the address only sealed in the database and never in an answer
// (K31-S-01), the one channel per source, and the 404 of unknown sources.
func TestServiceAdmin(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	src := e.addSource("  Das \u202eNeue\u200b ", testAddress(1))
	if src.Name != "Das Neue" || src.Origin != "http://198.51.100.7:8080" || src.Kind != model.LiveSourceStream ||
		src.State != model.LiveStateIdle || src.ChannelID == 0 || src.Problem != "" {
		t.Fatalf("created %+v", src)
	}
	list, err := e.s.ListSources(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	channels, err := e.channels(ctx, nil, viewerSession(1, 1, 10))
	if err != nil || len(channels) != 1 || channels[0].ID != src.ChannelID || channels[0].Name != "Das Neue" {
		t.Fatalf("channels: %v %+v", err, channels)
	}

	// The address is stored sealed and never answered.
	var stored string
	if err := e.db.Read.QueryRowContext(ctx, `SELECT address_enc || ' ' || origin || ' ' || name FROM live_sources`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"iptvuser", "pw-FAKE", "tok-FAKE", "/live/"} {
		if strings.Contains(stored, secret) || strings.Contains(fmt.Sprintf("%+v %+v", list, src), secret) {
			t.Fatalf("%q in the database or an answer", secret)
		}
	}

	name := "Zwei"
	upd, err := e.s.UpdateSource(ctx, src.ID, model.LiveSourceInput{Name: &name})
	if err != nil || upd.Name != "Zwei" || upd.ChannelID != src.ChannelID || upd.Origin != src.Origin {
		t.Fatalf("update name: %v %+v", err, upd)
	}
	addr := "https://cdn.example.net/x.ts"
	if upd, err = e.s.UpdateSource(ctx, src.ID, model.LiveSourceInput{Address: &addr}); err != nil || upd.Origin != "https://cdn.example.net" || upd.Name != "Zwei" {
		t.Fatalf("update address: %v %+v", err, upd)
	}
	if _, err := e.s.UpdateSource(ctx, 999, model.LiveSourceInput{Name: &name}); !isNotFound(err) {
		t.Fatalf("update unknown: %v", err)
	}
	if err := e.s.DeleteSource(ctx, 999, false); !isNotFound(err) {
		t.Fatalf("delete unknown: %v", err)
	}
	if err := e.s.DeleteSource(ctx, src.ID, false); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.s.ListSources(ctx); len(list) != 0 {
		t.Fatalf("after delete: %+v", list)
	}
	if e.s.Enabled(nil, viewerSession(1, 1, 10)) {
		t.Fatal("enabled without a channel")
	}

	long := strings.Repeat("x", nameMaxLen+1)
	for _, tc := range []struct {
		name, address, field, code string
	}{
		{"", "http://198.51.100.7/a.ts", "name", "required"},
		{"\u200b", "http://198.51.100.7/a.ts", "name", "required"},
		{long, "http://198.51.100.7/a.ts", "name", "too_long"},
		{"A", "", "address", "required"},
		{"A", "http://198.51.100.7/" + strings.Repeat("a", addressMaxLen), "address", "too_long"},
		{"A", "198.51.100.7/a.ts", "address", model.LiveAddressInvalid},
		{"A", "http:///a.ts", "address", model.LiveAddressInvalid},
		{"A", "http://198.51.100.7/a.ts#x", "address", model.LiveAddressInvalid},
		{"A", "file:///etc/passwd", "address", model.LiveAddressSchemeNotSupported},
		{"A", "http://127.0.0.1:8080/a.ts", "address", model.LiveAddressLocal},
		{"A", "http://[::ffff:127.0.0.1]/a.ts", "address", model.LiveAddressLocal},
		{"A", "http://169.254.169.254/latest", "address", model.LiveAddressLocal},
		{"A", "http://[::1]/a.ts", "address", model.LiveAddressLocal},
	} {
		_, err := e.s.CreateSource(ctx, model.LiveSourceInput{Name: &tc.name, Address: &tc.address})
		var verr *model.ValidationError
		if !errors.As(err, &verr) || len(verr.Fields) != 1 || verr.Fields[0].Field != tc.field || verr.Fields[0].Code != tc.code {
			t.Errorf("create %q %q: %v, want %s %s", tc.name, tc.address, err, tc.field, tc.code)
		}
	}
	// Since contract 1.59.0: RTSP has a probe code of its own (9.1); multicast is TestMulticastSource.
	rtsp := "rtsp://198.51.100.7/a"
	var pe *model.LiveProbeError
	if _, err := e.s.CreateSource(ctx, model.LiveSourceInput{Name: &name, Address: &rtsp}); !errors.As(err, &pe) || pe.Code != model.LiveProbeRTSPNotSupported {
		t.Errorf("create rtsp: %v", err)
	}
	if list, _ := e.s.ListSources(ctx); len(list) != 0 {
		t.Fatalf("a refused source was stored: %+v", list)
	}
}

// TestRightsNotFoundFirst is K31-F-60 and K31-S-04: without the right of the account or of the
// profile, for an unknown or disabled channel, and for a cookie request from another site, the
// fetch is model.ErrNotFound, before any other code and without opening anything. A bearer request is not subject to Sec-Fetch-Site, and a child
// profile with the right watches (no age rule).
func TestRightsNotFoundFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertSource("Eins", testAddress(1)).ChannelID
		off := e.insertSource("Aus", testAddress(2)).ChannelID
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET enabled = 0 WHERE id = ?`, off); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		ok := viewerSession(1, 1, 10)
		noAccount := ok
		noAccount.Account.LiveTV = false
		noProfile := ok
		noProfile.Profile.LiveTV = false
		noProfileAtAll := ok
		noProfileAtAll.Profile = model.Profile{}
		cookie := ok
		cookie.Kind = model.SessionBrowser
		for _, tc := range []struct {
			name    string
			session model.Session
			channel int64
			header  []string
		}{
			{"account without right", noAccount, ch, nil},
			{"profile without right", noProfile, ch, nil},
			{"no profile", noProfileAtAll, ch, nil},
			{"unknown channel", ok, 9999, nil},
			{"disabled channel", ok, off, nil},
			{"cookie from another site", cookie, ch, []string{"Sec-Fetch-Site", "cross-site"}},
			{"cookie from a sibling site", cookie, ch, []string{"Sec-Fetch-Site", "same-site"}},
		} {
			if err := e.refused(tc.session, tc.channel, tc.header...); !isNotFound(err) {
				t.Errorf("%s: %v, want not found", tc.name, err)
			}
		}
		if _, err := e.channels(t.Context(), nil, noProfile); !isNotFound(err) {
			t.Errorf("list without right: %v", err)
		}
		if e.s.Enabled(nil, noAccount) || !e.s.Enabled(nil, ok) {
			t.Error("Enabled does not follow the rights")
		}
		if e.opens() != 0 {
			t.Fatalf("refused fetches opened %d connections", e.opens())
		}
		child := ok
		child.Profile.MaxRating, child.Profile.Effective.WatchLimitMinutes = 6, 0
		bearerCross := []string{"Sec-Fetch-Site", "cross-site"}
		f := e.fetch(child, ch, bearerCross...)
		f.waitData(t)
		c2 := e.fetch(cookie, ch, "Sec-Fetch-Site", "same-origin")
		c2.waitData(t)
		c3 := e.fetch(cookie, ch) // no Sec-Fetch-Site: an older browser or a direct call
		c3.waitData(t)
		f.stop(t)
		c2.stop(t)
		c3.stop(t)
		synctest.Wait()

		// K31-S-04: while another channel of the same source holds its slot, every case above
		// is still 404, never «slots busy».
		sameSource := func(key string, enabled int) int64 {
			var id int64
			err := e.db.Write.QueryRowContext(t.Context(), `INSERT INTO live_channels (source_id, source_key, name, stream_url_enc, enabled, created_at)
				SELECT source_id, ?, ?, stream_url_enc, ?, created_at FROM live_channels WHERE id = ? RETURNING id`, key, key, enabled, ch).Scan(&id)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		other, offHere := sameSource("zwei", 1), sameSource("drei", 0)
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		holder := e.fetch(viewerSession(5, 5, 50), other)
		holder.waitData(t)
		if err := e.refused(ok, ch); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("the slot is not held: %v", err)
		}
		for _, tc := range []struct {
			name    string
			session model.Session
			channel int64
			header  []string
		}{
			{"account without right", noAccount, ch, nil},
			{"profile without right", noProfile, ch, nil},
			{"no profile", noProfileAtAll, ch, nil},
			{"unknown channel", ok, 9999, nil},
			{"disabled channel of the busy source", ok, offHere, nil},
			{"cookie from another site", cookie, ch, []string{"Sec-Fetch-Site", "cross-site"}},
			{"cookie from a sibling site", cookie, ch, []string{"Sec-Fetch-Site", "same-site"}},
		} {
			if err := e.refused(tc.session, tc.channel, tc.header...); !isNotFound(err) {
				t.Errorf("slot held, %s: %v, want not found", tc.name, err)
			}
		}
		holder.stop(t)
	})
}

// TestStreamHeadersAndData: an admitted fetch answers 200 with the headers of plan B.1 and a
// stream that starts with the tables, then whole packets.
func TestStreamHeadersAndData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		f := e.fetch(viewerSession(1, 1, 10), ch)
		f.waitData(t)
		time.Sleep(time.Second)
		h := f.d.Header()
		if f.d.statusCode() != 200 || h.Get("Content-Type") != "video/mp2t" || h.Get("Cache-Control") != "no-store" ||
			h.Get("X-Accel-Buffering") != "no" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("status %d, headers %v", f.d.statusCode(), h)
		}
		data := f.d.bytes()
		if len(data)%188 != 0 || data[0] != 0x47 || bytes.Count(data, []byte{0x47}) < len(data)/188 {
			t.Fatalf("%d bytes, not whole packets", len(data))
		}
		f.stop(t)
	})
}

// TestWarmPath is K31-N-02: once a channel is received, a new fetch of a profile without limits
// gets its first bytes from memory: the opener is not called again, the playback service is not
// asked, and the database is not touched (it is closed before the fetch). No process exists in the
// package at all (no os/exec, rule 3).
func TestWarmPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		first := e.fetch(viewerSession(1, 1, 10), ch)
		first.waitData(t)
		if e.opens() != 1 {
			t.Fatalf("%d opens", e.opens())
		}
		if err := e.db.Close(); err != nil {
			t.Fatal(err)
		}
		second := e.fetch(viewerSession(2, 2, 20), ch)
		second.waitData(t)
		if w, c := e.watch.calls(); e.opens() != 1 || w != 0 || c != 0 {
			t.Fatalf("warm fetch: %d opens, %d watch-time and %d stream-count calls", e.opens(), w, c)
		}
		first.stop(t)
		second.stop(t)
	})
}

// TestStreamLimits is K31-F-61: a TV fetch counts as one stream toward the stream limit of the
// profile and of the account, together with the playback streams, and the watch time is
// checked before anything opens.
func TestStreamLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		limited := viewerSession(1, 1, 10)
		limited.Profile.Effective.MaxStreams = 1

		e.watch.set(func(f *fakeWatch) { f.profile = 1 }) // a film runs
		var sl *model.StreamLimitError
		if err := e.refused(limited, ch); !errors.As(err, &sl) || sl.MaxStreams != 1 || sl.ActiveStreams != 1 {
			t.Fatalf("film running: %v", err)
		}
		e.watch.set(func(f *fakeWatch) { f.profile = 0 })
		tv := e.fetch(limited, ch)
		tv.waitData(t)
		if p, a := e.s.ActiveStreams(10, 1); p != 1 || a != 1 {
			t.Fatalf("ActiveStreams = %d, %d", p, a)
		}
		if err := e.refused(limited, ch, playerHeader, "second"); !errors.As(err, &sl) || sl.ActiveStreams != 1 {
			t.Fatalf("second TV fetch: %v", err)
		}
		guest := viewerSession(2, 1, 11)
		guest.Account.Limits.MaxStreams = 1
		if err := e.refused(guest, ch); !errors.As(err, &sl) || sl.MaxStreams != 1 || sl.ActiveStreams != 1 {
			t.Fatalf("account limit: %v", err)
		}
		tv.stop(t)
		if p, a := e.s.ActiveStreams(10, 1); p != 0 || a != 0 {
			t.Fatalf("after the end ActiveStreams = %d, %d", p, a)
		}

		watcher := viewerSession(3, 3, 30)
		watcher.Profile.Effective.WatchLimitMinutes = 60
		e.watch.set(func(f *fakeWatch) { f.limit, f.remaining = 60, 0 })
		opens := e.opens()
		var wl *model.WatchLimitError
		if err := e.refused(watcher, ch); !errors.As(err, &wl) || wl.LimitMinutes != 60 || wl.UsedMinutes != 60 {
			t.Fatalf("watch time used up: %v", err)
		}
		if e.opens() != opens {
			t.Fatal("a refused fetch opened a connection")
		}
	})
}

// TestWatchTimeSplitsQuarters: the time between two data writes is credited to the quarter hours
// it falls in; a gap longer than keepAliveEvery (silence, or a source that sends in bursts) credits
// at most keepAliveEvery (review finding 4).
func TestWatchTimeSplitsQuarters(t *testing.T) {
	e := newEnv(t, false)
	base := time.UnixMilli(5*quarterMs - 500)
	now := base
	e.s.now = func() time.Time { return now }
	w := &watcher{profile: model.Profile{ID: 7}}
	e.s.credit(w)
	now = base.Add(800 * time.Millisecond)
	e.s.credit(w)
	now = now.Add(3 * time.Second) // a long silence: at most one second
	e.s.credit(w)
	want := map[creditKey]int64{{7, 4}: 500, {7, 5}: 300 + 1000}
	if len(e.s.credits) != 2 || e.s.credits[creditKey{7, 4}] != want[creditKey{7, 4}] || e.s.credits[creditKey{7, 5}] != want[creditKey{7, 5}] {
		t.Fatalf("credits %v, want %v", e.s.credits, want)
	}

	// A source that sends one chunk every two seconds still accrues: ten chunks, nine gaps.
	b := &watcher{profile: model.Profile{ID: 8}}
	for range 10 {
		e.s.credit(b)
		now = now.Add(2 * time.Second)
	}
	var burst int64
	for k, ms := range e.s.credits {
		if k.profileID == 8 {
			burst += ms
		}
	}
	if burst != 9*keepAliveEvery.Milliseconds() {
		t.Fatalf("bursty source credited %d ms, want %d", burst, 9*keepAliveEvery.Milliseconds())
	}
}

// TestWatchTimeLimitEndsFetch is K31-F-61: watched time is written to live_watch_time every 30 s;
// once the daily limit is reached, the profile's fetches end, and the next fetch is 403.
func TestWatchTimeLimitEndsFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		e.seedViewer()
		s := viewerSession(1, 1, 10)
		s.Profile.Effective.WatchLimitMinutes = 60
		e.watch.set(func(f *fakeWatch) { f.limit, f.remaining = 60, 5 })
		f := e.fetch(s, ch)
		f.waitData(t)
		time.Sleep(creditFlushEvery)
		synctest.Wait()
		var played int64
		if err := e.db.Read.QueryRowContext(t.Context(), `SELECT COALESCE(SUM(played_ms), 0) FROM live_watch_time WHERE profile_id = 10`).Scan(&played); err != nil {
			t.Fatal(err)
		}
		if played < 25_000 || played > creditFlushEvery.Milliseconds() {
			t.Fatalf("after %v: %d ms written", creditFlushEvery, played)
		}
		e.watch.set(func(f *fakeWatch) { f.remaining = 0 })
		time.Sleep(creditFlushEvery)
		select {
		case err := <-f.done:
			if err != nil {
				t.Fatalf("ended fetch returned %v", err)
			}
		default:
			t.Fatal("the fetch runs on after the limit")
		}
		var wl *model.WatchLimitError
		if err := e.refused(s, ch); !errors.As(err, &wl) {
			t.Fatalf("next fetch: %v", err)
		}
	})
}

// TestRecheckEndsWithinAMinute is K31-S-04: when the right of a profile is taken away elsewhere
// (another server process, the database), its fetch ends at the next recheck, within 60 s; the
// session hooks end fetches at once.
func TestRecheckEndsWithinAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		e.seedViewer()
		f := e.fetch(viewerSession(1, 1, 10), ch)
		f.waitData(t)
		time.Sleep(recheckEvery + time.Second)
		select {
		case err := <-f.done:
			t.Fatalf("ended although the right holds: %v", err)
		default:
		}
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE profiles SET live_tv = 0 WHERE id = 10`); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := <-f.done; err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited > recheckEvery {
			t.Fatalf("ended after %v", waited)
		}

		for _, end := range []func(){
			func() { e.s.EndProfile(t.Context(), 20) },
			func() { e.s.EndAccount(t.Context(), 2) },
			func() { e.s.EndSession(t.Context(), 2) },
		} {
			g := e.fetch(viewerSession(2, 2, 20), ch)
			g.waitData(t)
			end()
			if err := <-g.done; err != nil {
				t.Fatal(err)
			}
		}
	})
}

// TestRecheckEndsAwayWhenOnlyAtHome (security review K31, finding 3 and its follow-up): a fetch of
// a device away from home ends at the next recheck once its source turns «Nur im Heimnetz»; a fetch
// of a device at home goes on. The recheck decides with the current home networks and the
// device's address from its admission: narrowing the home networks ends a device that is away now.
func TestRecheckEndsAwayWhenOnlyAtHome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		src := e.addSource("Eins", testAddress(1))
		e.seedViewer()
		if _, err := e.db.Write.ExecContext(t.Context(), `INSERT INTO sessions (id, token_hash, account_id, profile_id, created_at, last_seen_at, expires_at) VALUES (2, 'h2', 1, 10, 0, 0, 4102444800000)`); err != nil {
			t.Fatal(err)
		}
		setOnlyHome := func(on int) {
			if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_sources SET only_home = ? WHERE id = ?`, on, src.ID); err != nil {
				t.Fatal(err)
			}
			if err := e.s.reload(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		setHome := func(nets ...string) {
			if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{HomeNetworks: &nets}); err != nil {
				t.Fatal(err)
			}
		}
		ends := func(f *fetch, what string) {
			t.Helper()
			select {
			case err := <-f.done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(recheckEvery + time.Second):
				t.Fatalf("%s did not end at the recheck", what)
			}
		}
		setOnlyHome(0)
		setHome("192.168.1.0/24") // the device of e.fetch (192.168.1.50) is at home
		// A device behind a proxy that is not trusted is unknown: away from home.
		away := e.fetch(viewerSession(1, 1, 10), src.ChannelID, "X-Forwarded-For", "203.0.113.9")
		away.waitData(t)
		home := e.fetch(viewerSession(2, 1, 10), src.ChannelID)
		home.waitData(t)
		setOnlyHome(1)
		ends(away, "the fetch away from home")
		select {
		case err := <-home.done:
			t.Fatalf("the fetch at home ended: %v", err)
		default:
		}
		setHome("10.0.0.0/8") // narrowed: the device at 192.168.1.50 is away now
		ends(home, "the fetch of a device away by the narrowed home networks")
	})
}

// TestServiceSourceChangeEndsReception is K31-S-12 through the service: a new address or the
// removal of a source ends its reception at once; a new name does not.
func TestServiceSourceChangeEndsReception(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		src := e.addSource("Eins", testAddress(1))
		f := e.fetch(viewerSession(1, 1, 10), src.ChannelID)
		f.waitData(t)
		name := "Neu"
		if _, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Name: &name}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case err := <-f.done:
			t.Fatalf("a new name ended the reception: %v", err)
		default:
		}
		addr := testAddress(2)
		if _, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Address: &addr}); err != nil {
			t.Fatal(err)
		}
		if err := <-f.done; err != nil {
			t.Fatal(err)
		}
		g := e.fetch(viewerSession(1, 1, 10), src.ChannelID)
		g.waitData(t)
		if e.opens() != 2 {
			t.Fatalf("%d opens", e.opens())
		}
		if err := e.s.DeleteSource(t.Context(), src.ID, false); err != nil {
			t.Fatal(err)
		}
		if err := <-g.done; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if e.s.warm(src.ChannelID) || e.s.slots.inUse() != 0 {
			t.Fatal("reception or slot left after the removal")
		}
	})
}

// TestServiceDisturbedSourceShowsOnlyTheClass is K31-S-03 through the service: a source that
// rejects the login gives the viewer 503 live_no_signal and the administration only the class.
func TestServiceDisturbedSourceShowsOnlyTheClass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		src := e.addSource("Eins", testAddress(1))
		e.pipe.setFail(source.ErrAuthRejected)
		if err := e.refused(viewerSession(1, 1, 10), src.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
			t.Fatalf("fetch: %v", err)
		}
		synctest.Wait()
		list, err := e.s.ListSources(t.Context())
		if err != nil || len(list) != 1 || list[0].State != model.LiveStateDisturbed || list[0].Problem != model.LiveProblemAuthRejected {
			t.Fatalf("list: %v %+v", err, list)
		}
		if e.opens() != 1 {
			t.Fatalf("%d attempts after 403", e.opens())
		}
		// A second fetch is refused the same way, without a new attempt (K31-N-05).
		if err := e.refused(viewerSession(2, 2, 20), src.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) || e.opens() != 1 {
			t.Fatalf("second fetch: %v, %d attempts", err, e.opens())
		}
	})
}

// TestServiceWithoutSourcesStartsNothing is K31-N-09 at the core: a started service without
// sources opens nothing and holds no slot, also after the background work ran.
func TestServiceWithoutSourcesStartsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		time.Sleep(2 * recheckEvery)
		if e.opens() != 0 || e.s.slots.inUse() != 0 {
			t.Fatal("something started without a source")
		}
		if l, err := e.channels(context.Background(), nil, viewerSession(1, 1, 10)); err != nil || len(l) != 0 {
			t.Fatalf("channels: %v %v", l, err)
		}
	})
}

// TestSourceIDsNeverComeBack: the id of a deleted source, also of the newest and after a restart, goes to
// no other one, whatever its kind; a browser that still shows the old source cannot touch a new draft.
func TestSourceIDsNeverComeBack(t *testing.T) {
	e, _, _ := panelEnv(t)
	ctx := t.Context()
	e.answer().set(listAddress, tvList)
	seen := map[int64]string{}
	made := func(what string, src model.LiveSource, err error) model.LiveSource {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if old := seen[src.ID]; old != "" {
			t.Fatalf("%s has the id %d of the deleted %s", what, src.ID, old)
		}
		seen[src.ID] = what
		return src
	}
	name, pass := "Quelle", xtreamPass
	for range 2 {
		for what, in := range map[string]model.LiveSourceInput{
			"list":      {Address: ptr(listAddress), Setup: true},
			"single":    {Address: ptr(testAddress(1)), Setup: true},
			"multicast": {Address: ptr("udp://@239.1.1.1:5000"), Setup: true},
			"guide":     {GuideHint: model.LiveGuideHintTV7},
			"login":     {Setup: true, Xtream: &model.LiveXtreamInput{Server: xtreamServer, Username: xtreamUser, Password: &pass}},
		} {
			in.Name = &name
			src, err := e.s.CreateSource(ctx, in)
			made(what, src, err)
			if err := e.s.DeleteSource(ctx, src.ID, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	old := slices.Max(slices.Collect(maps.Keys(seen)))
	again := New(e.db, e.s.keys, discardLog()) // a restart: nothing is in memory
	again.probeOpen, again.xtreamOff = e.s.probeOpen, true
	if err := again.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer again.Stop()
	src, err := again.CreateSource(ctx, model.LiveSourceInput{Name: &name, Address: ptr(testAddress(2)), Setup: true})
	made("after a restart", src, err)
	if err := again.DeleteSource(ctx, old, true); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("old browser discards: %v", err)
	}
	if _, err := again.SaveSetup(ctx, old, model.LiveSetup{Step: 3}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("old browser stores its draft: %v", err)
	}
}
