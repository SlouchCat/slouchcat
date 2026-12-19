package live

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestExtraStreamsCountForTV is K32-S-07 from the side of live TV: the streams of the hook (the
// playback of a recording) count toward the stream limits of the profile and of the account
// together with the playback streams and the TV fetches; without a hook, or while it reports
// nothing, a TV start counts as before.
func TestExtraStreamsCountForTV(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		limited := viewerSession(1, 1, 10)
		limited.Profile.Effective.MaxStreams = 1

		recordings := map[int64]int{10: 1}
		e.s.OnExtraStreams(func(profileID, _ int64) (int, int) { return recordings[profileID], 0 })
		var sl *model.StreamLimitError
		if err := e.refused(limited, ch); !errors.As(err, &sl) || sl.MaxStreams != 1 || sl.ActiveStreams != 1 {
			t.Fatalf("a recording plays: %v", err)
		}
		guest := viewerSession(2, 2, 20)
		guest.Account.Limits.MaxStreams = 1
		e.s.OnExtraStreams(func(_, accountID int64) (int, int) {
			if accountID == 2 {
				return 0, 1 // a recording plays on another profile of the guest
			}
			return 0, 0
		})
		if err := e.refused(guest, ch); !errors.As(err, &sl) || sl.MaxStreams != 1 || sl.ActiveStreams != 1 {
			t.Fatalf("account limit with a recording: %v", err)
		}

		e.s.OnExtraStreams(func(int64, int64) (int, int) { return 0, 0 })
		tv := e.fetch(limited, ch)
		tv.waitData(t)
		tv.stop(t)
		e.s.OnExtraStreams(nil)
		tv = e.fetch(limited, ch)
		tv.waitData(t)
		tv.stop(t)
	})
}
