package live

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// procsByPicture returns the processes the runner started with the picture encoded and copied.
func (f *fakeRunner) procsByPicture() (encoded, copied []*echoProc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.procs {
		if p.in.Encode {
			encoded = append(encoded, p)
		} else {
			copied = append(copied, p)
		}
	}
	return encoded, copied
}

// TestConversionVariants (package 9): a channel runs its conversion in two variants at once, each
// with its own process and counted once against the one limit. A disturbed encoding variant ends
// alone, the viewers of the copying one go on; ending the channel's conversion ends both. A server
// without the encoding variant answers 415 for it.
func TestConversionVariants(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(true))
		e.start()
		e.feed()
		e.setMaxConversions(2)
		ids := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		ch, other := e.s.channelOf(ids[0]), e.s.channelOf(ids[1])
		orig := e.fetch(viewerSession(1, 1, 10), ch.id) // the reception the conversions read
		orig.waitData(t)

		vc, cc, err := e.s.attachCompat(t.Context(), ch, pictureCopied)
		if err != nil {
			t.Fatal(err)
		}
		defer vc.close()
		ve, _, err := e.s.attachCompat(t.Context(), ch, pictureEncoded)
		if err != nil {
			t.Fatal(err)
		}
		settle()
		enc, cop := run.procsByPicture()
		if len(enc) != 1 || len(cop) != 1 || e.convSet() != sortedIDs(ch.id, ch.id) {
			t.Fatalf("%d encoding and %d copying processes, conversions %s", len(enc), len(cop), e.convSet())
		}
		if err := e.s.convertible(other, pictureCopied); !errors.Is(err, model.ErrLiveConversionsBusy) {
			t.Fatalf("a third conversion with both variants watched: %v, want live_conversions_busy", err)
		}

		for range compat.MaxRestarts + 1 {
			enc, _ = run.procsByPicture()
			enc[len(enc)-1].crash()
			settle()
		}
		ve.close()
		e.s.mu.Lock()
		_, encRuns := e.s.convs[convKey{ch.id, pictureEncoded}]
		copyRuns := e.s.convs[convKey{ch.id, pictureCopied}] == cc
		e.s.mu.Unlock()
		if encRuns || !copyRuns || cop[0].isClosed() {
			t.Fatalf("after the encoding variant was disturbed: encoding runs %v, copying runs %v, copying process closed %v",
				encRuns, copyRuns, cop[0].isClosed())
		}
		select {
		case <-cc.gone:
			t.Fatal("the copying conversion ended with the encoding one")
		default:
		}

		ve, _, err = e.s.attachCompat(t.Context(), ch, pictureEncoded)
		if err != nil {
			t.Fatal(err)
		}
		defer ve.close()
		e.s.mu.Lock()
		e.s.stopConversionLocked(ch.id)
		e.s.mu.Unlock()
		settle()
		if e.convSet() != "[]" {
			t.Fatalf("conversions %s after the channel's conversion ended", e.convSet())
		}
		for i, p := range run.procs {
			if !p.isClosed() {
				t.Errorf("process %d runs on", i+1)
			}
		}
		orig.stop(t)

		bare := newEnv(t, false, WithCompat(run.start))
		bare.start()
		c := bare.s.channelOf(bare.insertChannels(model.LiveSourceList, 3, 1, 1)[0])
		if err := bare.s.convertible(c, pictureEncoded); !errors.Is(err, model.ErrLiveNotPlayable) {
			t.Fatalf("encoding variant without WithPictureConversion: %v, want live_not_playable", err)
		}
	})
}

// Pictures of the synthetic channels (env.picture).
func mpeg2Picture(s *livetest.Stream) {
	s.PMT.Streams[0].Type, s.Key = livetest.TypeMPEG2Video, livetest.MPEG2SeqI
}

func hevcPicture(s *livetest.Stream) {
	s.PMT.Streams[0].Type, s.Key = livetest.TypeHEVC, livetest.HEVCIDR
}

func keyPicture(k livetest.Frame) func(*livetest.Stream) {
	return func(s *livetest.Stream) { s.Key = k }
}

// variantSet lists the running conversions as channel:variant, sorted.
func (e *env) variantSet() string {
	e.s.mu.Lock()
	keys := make([]convKey, 0, len(e.s.convs))
	for k := range e.s.convs {
		keys = append(keys, k)
	}
	e.s.mu.Unlock()
	return keyList(keys)
}

// variants returns the keys of the channels ids in the variant pic.
func variants(pic picture, ids ...int64) []convKey {
	out := make([]convKey, len(ids))
	for i, id := range ids {
		out[i] = convKey{id, pic}
	}
	return out
}

// keyList formats keys as variantSet does.
func keyList(keys ...[]convKey) string {
	all := slices.Concat(keys...)
	slices.SortFunc(all, func(a, b convKey) int {
		switch {
		case a.less(b):
			return -1
		case b.less(a):
			return 1
		}
		return 0
	})
	out := make([]string, len(all))
	for i, k := range all {
		out[i] = fmt.Sprintf("%d:%s", k.ch, k.pic)
	}
	return fmt.Sprint(out)
}

// TestBrowserPicture is the rule of 21.3 B with the decisions of 15 December 2026: which variant a
// browser gets, by the channel's formats, the interlace its reception knows, whether the browser
// names hevc and whether the server can encode.
func TestBrowserPicture(t *testing.T) {
	for _, tc := range []struct {
		formats   string // "-": not known
		sc        scan
		hevc      bool
		canEncode bool
		want      string
	}{
		{"mpeg2,mp2", scanNone, false, true, "encoded"},
		{"mpeg2,mp2", scanProgressive, true, true, "encoded"},
		{"mpeg2,mp2", scanNone, true, false, "415"},
		{"hevc,aac", scanNone, true, true, "copied"},
		{"hevc,aac", scanProgressive, true, false, "copied"},
		{"hevc,aac", scanNone, false, true, "encoded"},
		{"hevc,aac", scanProgressive, false, false, "415"},
		{"h264,aac", scanInterlaced, false, true, "encoded"},
		{"h264,ac3", scanInterlaced, true, true, "encoded"},
		{"h264,aac", scanInterlaced, false, false, "copied"},
		{"h264,aac", scanProgressive, false, true, "copied"},
		{"h264,aac", scanNone, false, true, "copied"},
		{"-", scanInterlaced, false, true, "copied"},
		{"aac", scanNone, false, true, "copied"},
	} {
		var formats []string
		if tc.formats != "-" {
			formats = strings.Split(tc.formats, ",")
		}
		pic, err := browserPicture(formats, tc.sc, tc.hevc, tc.canEncode)
		got := pic.String()
		if err != nil {
			got = "415"
			if !errors.Is(err, model.ErrLiveNotPlayable) {
				got = err.Error()
			}
		}
		if got != tc.want {
			t.Errorf("formats %s, scan %d, hevc %v, can encode %v: %s, want %s", tc.formats, tc.sc, tc.hevc, tc.canEncode, got, tc.want)
		}
	}
}

// TestHLSPictureMPEG2 (21.3 B): a browser on a channel with an MPEG-2 picture gets the encoding
// variant; a server that cannot encode answers 415 before any reception, as before package 9.
func TestHLSPictureMPEG2(t *testing.T) {
	for _, encode := range []bool{true, false} {
		t.Run(fmt.Sprint("encode=", encode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &fakeRunner{}
				e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(encode))
				e.picture = mpeg2Picture
				e.start()
				e.feed()
				ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
				e.setFormats(`["mpeg2","aac"]`, ch)
				_, err := e.hlsCall(viewerSession(1, 1, 10), ch, "tab", "index.m3u8")
				if !encode {
					if !errors.Is(err, model.ErrLiveNotPlayable) || e.opens() != 0 {
						t.Fatalf("without encoder: %v, %d connections; want 415 before any reception", err, e.opens())
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				enc, cop := run.procsByPicture()
				if len(enc) != 1 || len(cop) != 0 || enc[0].in.Video != "mpeg2" || e.variantSet() != keyList(variants(pictureEncoded, ch)) {
					t.Fatalf("%d encoding, %d copying processes, conversions %s", len(enc), len(cop), e.variantSet())
				}
			})
		})
	}
}

// TestHLSPictureHEVC (21.3 B): on an HEVC channel a browser that names hevc gets the picture
// copied, one that does not (or names nothing) the picture encoded: two variants of one channel
// at once. Without the encoder the second is 415 before any reception.
func TestHLSPictureHEVC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(true))
		e.picture = hevcPicture
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["hevc","aac"]`, ch)
		if _, err := e.hlsCall(viewerSession(1, 1, 10), ch, "a", "index.m3u8?codecs=h264,hevc,aac"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(viewerSession(2, 2, 20), ch, "b", "index.m3u8?codecs=h264,aac"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(viewerSession(3, 3, 30), ch, "c", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		want := keyList(variants(pictureCopied, ch), variants(pictureEncoded, ch))
		if got := e.variantSet(); got != want || run.starts() != 2 || e.opens() != 1 {
			t.Fatalf("conversions %s (want %s), %d processes, %d connections", got, want, run.starts(), e.opens())
		}

		bare := newEnv(t, false, WithCompat(run.start))
		bare.picture = hevcPicture
		bare.start()
		bare.feed()
		c := bare.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		bare.setFormats(`["hevc","aac"]`, c)
		if _, err := bare.hlsCall(viewerSession(2, 2, 20), c, "b", "index.m3u8?codecs=h264,aac"); !errors.Is(err, model.ErrLiveNotPlayable) || bare.opens() != 0 {
			t.Fatalf("HEVC without decoder and encoder: %v, %d connections", err, bare.opens())
		}
		if _, err := bare.hlsCall(viewerSession(1, 1, 10), c, "a", "index.m3u8?codecs=h264,hevc,aac"); err != nil {
			t.Fatalf("HEVC with decoder, without encoder: %v", err)
		}
	})
}

// TestHLSPictureInterlace (decision of 15 December 2026, «Mit Zeilensprung»): H.264 whose running
// reception knows the picture is interlaced is encoded; progressive and unknown are copied; without
// the encoder interlaced H.264 is copied as before.
func TestHLSPictureInterlace(t *testing.T) {
	for _, tc := range []struct {
		name   string
		key    livetest.Frame
		encode bool
		want   picture
	}{
		{"interlaced", livetest.H264IDRInterlaced, true, pictureEncoded},
		{"progressive", livetest.H264IDRProgressive, true, pictureCopied},
		{"unknown", livetest.H264IDR, true, pictureCopied},
		{"interlaced without encoder", livetest.H264IDRInterlaced, false, pictureCopied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &fakeRunner{}
				e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(tc.encode))
				e.picture = keyPicture(tc.key)
				e.start()
				e.feed()
				ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
				if _, err := e.hlsCall(viewerSession(1, 1, 10), ch, "tab", "index.m3u8"); err != nil {
					t.Fatal(err)
				}
				if got := e.variantSet(); got != keyList(variants(tc.want, ch)) || run.starts() != 1 {
					t.Fatalf("conversions %s, %d processes; want %s", got, run.starts(), tc.want)
				}
			})
		})
	}
}

// TestHLSPictureSharedLimit (plan B.24 with package 9): both variants count against the one limit;
// with every place watched a further viewer gets 409 before any reception, and a variant that only
// lingers gives way to a viewer of another channel.
func TestHLSPictureSharedLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &peakRunner{}
		e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(true))
		e.picture = hevcPicture
		e.start()
		e.feed()
		e.setMaxConversions(2)
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		e.setFormats(`["hevc","aac"]`, ch...)
		a, b := viewerSession(1, 1, 10), viewerSession(2, 2, 20)
		if _, err := e.hlsCall(a, ch[0], "a", "index.m3u8?codecs=h264,hevc,aac"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(b, ch[0], "b", "index.m3u8?codecs=h264,aac"); err != nil {
			t.Fatal(err)
		}
		opens := e.opens()
		if _, err := e.hlsCall(viewerSession(3, 3, 30), ch[1], "c", "index.m3u8?codecs=h264,hevc,aac"); !errors.Is(err, model.ErrLiveConversionsBusy) || e.opens() != opens {
			t.Fatalf("both variants watched: %v, %d new connections; want live_conversions_busy before any reception", err, e.opens()-opens)
		}
		e.s.EndSession(t.Context(), a.ID)
		settle() // the copying variant of ch[0] lingers
		if _, err := e.hlsCall(viewerSession(3, 3, 30), ch[1], "c", "index.m3u8?codecs=h264,hevc,aac"); err != nil {
			t.Fatalf("a lingering variant did not give way: %v", err)
		}
		settle()
		want := keyList(variants(pictureEncoded, ch[0]), variants(pictureCopied, ch[1]))
		if got := e.variantSet(); got != want {
			t.Fatalf("conversions %s, want %s", got, want)
		}
		if p := run.maxAtOnce(); p > 2 {
			t.Fatalf("%d processes at once, limit 2", p)
		}
	})
}

// TestHLSPictureNeighbours (5.5 «Nachbarn», decision «Vorladen» of 15 December 2026): a browser
// keeps its neighbours' conversions in the variant it would get there: MPEG-2 encoded at once,
// interlaced H.264 encoded once the neighbour's reception knows it (no copying variant is started
// on a guess), progressive copied; never above the limit.
func TestHLSPictureNeighbours(t *testing.T) {
	for _, tc := range []struct {
		name    string
		picture func(*livetest.Stream)
		formats string // stored formats of all channels; "" none
		encode  bool
		limit   int
		want    picture
	}{
		{"mpeg2", mpeg2Picture, `["mpeg2","aac"]`, true, 3, pictureEncoded},
		{"interlaced", keyPicture(livetest.H264IDRInterlaced), "", true, 3, pictureEncoded},
		{"interlaced known before", keyPicture(livetest.H264IDRInterlaced), `["h264","aac"]`, true, 3, pictureEncoded},
		{"progressive", keyPicture(livetest.H264IDRProgressive), "", true, 3, pictureCopied},
		{"interlaced without encoder", keyPicture(livetest.H264IDRInterlaced), "", false, 3, pictureCopied},
		{"interlaced at the limit", keyPicture(livetest.H264IDRInterlaced), "", true, 2, pictureEncoded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &peakRunner{}
				e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(tc.encode))
				e.picture = tc.picture
				e.start()
				e.feed()
				e.setMaxConversions(tc.limit)
				ch := e.insertChannels(model.LiveSourceMulticast, 0, 3, 1)
				if tc.formats != "" {
					e.setFormats(tc.formats, ch...)
				}
				if _, err := e.hlsCall(viewerSession(1, 1, 10), ch[1], "tab", "index.m3u8"); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Second) // the neighbours reach their first access point
				settle()
				if got := e.warmSet(ch...); got != fmt.Sprint(ch) {
					t.Fatalf("warm %s", got)
				}
				want := []string{keyList(variants(tc.want, ch...))}
				if tc.limit == 2 {
					// The viewer's and one neighbour's: the neighbours that wait for their first
					// access point take the free place in the order they reach it.
					want = []string{keyList(variants(tc.want, ch[0], ch[1])), keyList(variants(tc.want, ch[1], ch[2]))}
				}
				if got := e.variantSet(); !slices.Contains(want, got) {
					t.Fatalf("conversions %s, want one of %s", got, want)
				}
				enc, cop := run.procsByPicture()
				if (tc.want == pictureEncoded && len(cop) != 0) || (tc.want == pictureCopied && len(enc) != 0) {
					t.Fatalf("%d encoding and %d copying processes started, want only %s", len(enc), len(cop), tc.want)
				}
				if p := run.maxAtOnce(); p > tc.limit {
					t.Fatalf("%d processes at once, limit %d", p, tc.limit)
				}
			})
		})
	}
}

// tvSession is viewerSession of the TV app (the bearer kind tv, ADR 0040).
func tvSession(sessionID, accountID, profileID int64) model.Session {
	s := viewerSession(sessionID, accountID, profileID)
	s.Kind = model.SessionDevice
	return s
}

// TestAppForm is 11.4 for the apps with the decision «Browser und Handy» of 15 December 2026: a
// phone whose codecs do not name the picture gets it encoded anew when it names h264 and aac and
// the server can encode; the TV gets exactly what pickForm gives (21.3: not affected).
func TestAppForm(t *testing.T) {
	for _, tc := range []struct {
		device    string // "-": no query codecs
		channel   string
		phone     bool
		canEncode bool
		want      string
	}{
		{"h264,aac", "mpeg2,mp2", true, true, "compatible/encoded"},
		{"h264,aac", "hevc,aac", true, true, "compatible/encoded"},
		{"h264,aac,ac3", "hevc,ac3", true, true, "compatible/encoded"},
		{"h264,aac", "mpeg2,mp2", true, false, "415"},
		{"h264", "mpeg2,mp2", true, true, "415"},
		{"aac", "mpeg2,mp2", true, true, "415"},
		{"h264,aac", "mpeg2,mp2", false, true, "415"},
		{"h264,aac", "hevc,aac", false, true, "415"},
		{"mpeg2,aac", "mpeg2,mp2", true, true, "compatible/copied"},
		{"mpeg2,aac", "mpeg2,mp2", false, true, "compatible/copied"},
		{"h264,aac", "h264,ac3", true, true, "compatible/copied"},
		{"h264,aac", "h264,aac", true, true, "original/copied"},
		{"-", "mpeg2,mp2", true, true, "original/copied"},
		{"h264,aac", "aac", true, true, "original/copied"},
	} {
		var device []string
		has := tc.device != "-"
		if has {
			device = strings.Split(tc.device, ",")
		}
		f, pic, err := appForm(device, has, strings.Split(tc.channel, ","), tc.phone, tc.canEncode)
		got := map[form]string{formOriginal: "original", formCompatible: "compatible"}[f] + "/" + pic.String()
		if err != nil {
			got = "415"
			if !errors.Is(err, model.ErrLiveNotPlayable) {
				got = err.Error()
			}
		}
		if got != tc.want {
			t.Errorf("device %q, channel %q, phone %v, can encode %v: %s, want %s", tc.device, tc.channel, tc.phone, tc.canEncode, got, tc.want)
		}
	}
}

// TestAppPicture (decision «Browser und Handy», 21.3): on an MPEG-2 channel a phone without mpeg2
// gets the encoding variant, a TV without mpeg2 still 415; a TV with mpeg2 but without the sound
// decoder gets the copying variant as before, beside the encoding one of the phone and the browser
// (which joins it). A phone without aac, and every phone on a server that cannot encode, get 415.
func TestAppPicture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(true))
		e.picture, e.sound = mpeg2Picture, livetest.TypeMP2
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["mpeg2","mp2"]`, ch)

		if err := e.refused(tvSession(4, 4, 40), ch, "?", "codecs=h264,aac"); !errors.Is(err, model.ErrLiveNotPlayable) {
			t.Fatalf("TV without mpeg2: %v, want 415", err)
		}
		if err := e.refused(viewerSession(5, 5, 50), ch, "?", "codecs=h264"); !errors.Is(err, model.ErrLiveNotPlayable) {
			t.Fatalf("phone without aac: %v, want 415", err)
		}
		if e.opens() != 0 || run.starts() != 0 {
			t.Fatalf("refused fetches opened %d connections, %d processes", e.opens(), run.starts())
		}
		phone := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		phone.waitData(t)
		tv := e.fetch(tvSession(2, 2, 20), ch, "?", "codecs=mpeg2,aac")
		tv.waitData(t)
		if _, err := e.hlsCall(viewerSession(3, 3, 30), ch, "tab", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		enc, cop := run.procsByPicture()
		want := keyList(variants(pictureCopied, ch), variants(pictureEncoded, ch))
		if got := e.variantSet(); got != want || len(enc) != 1 || len(cop) != 1 || e.opens() != 1 {
			t.Fatalf("conversions %s (want %s), %d encoding and %d copying processes, %d connections", got, want, len(enc), len(cop), e.opens())
		}
		phone.stop(t)
		tv.stop(t)

		bare := newEnv(t, false, WithCompat(run.start))
		bare.picture, bare.sound = mpeg2Picture, livetest.TypeMP2
		bare.start()
		c := bare.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		bare.setFormats(`["mpeg2","mp2"]`, c)
		if err := bare.refused(viewerSession(1, 1, 10), c, "?", "codecs=h264,aac"); !errors.Is(err, model.ErrLiveNotPlayable) {
			t.Fatalf("phone without mpeg2 on a server that cannot encode: %v, want 415", err)
		}
	})
}

// TestAppPictureNeighbours: a phone holds the conversions of its neighbours in the variant it would
// get there (MPEG-2 encoded); a TV holds none for an MPEG-2 neighbour, as before.
func TestAppPictureNeighbours(t *testing.T) {
	for _, tc := range []struct {
		name    string
		session model.Session
		codecs  string
		want    string // the neighbours' variant, "" none
	}{
		{"phone", viewerSession(1, 1, 10), "codecs=h264,aac", "encoded"},
		{"tv", tvSession(1, 1, 10), "codecs=mpeg2,aac", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &fakeRunner{}
				e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(true))
				e.picture, e.sound = mpeg2Picture, livetest.TypeMP2
				e.start()
				e.feed()
				ch := e.insertChannels(model.LiveSourceMulticast, 0, 3, 1)
				e.setFormats(`["mpeg2","mp2"]`, ch...)
				f := e.fetch(tc.session, ch[1], "?", fmt.Sprintf("%s&prev=%d&next=%d", tc.codecs, ch[0], ch[2]))
				f.waitData(t)
				settle()
				own := pictureCopied
				if tc.name == "phone" {
					own = pictureEncoded
				}
				want := keyList(variants(own, ch[1]))
				if tc.want == "encoded" {
					want = keyList(variants(pictureEncoded, ch...))
				}
				if got := e.variantSet(); got != want || e.warmSet(ch...) != fmt.Sprint(ch) {
					t.Fatalf("conversions %s (want %s), warm %s", got, want, e.warmSet(ch...))
				}
				f.stop(t)
			})
		})
	}
}
