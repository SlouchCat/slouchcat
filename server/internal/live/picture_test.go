package live

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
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
