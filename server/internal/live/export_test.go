package live

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// This file is compiled only with the tests of the package. It lends the external test package
// live_test the test environment of the service (a real Service on a migrated database whose
// sources open pipes fed with a livetest.Stream, the opener seam that the tap tests of package 4a
// use under testing/synctest), so the recordings can be tested end to end against the real TV
// service without a seam in the production code.

// Times of the service that the end-to-end tests wait for.
const (
	RestartHold = restartHold
	TapGrace    = tapGrace
)

// PipedEnv is a started service whose sources are pipes fed by a synthetic channel.
type PipedEnv struct {
	e     *env
	count *connCount
}

// NewPipedEnv starts a service on a migrated test database; every connection of its sources is fed
// with the stream that picture shapes (see feedStream). The connections are counted and kept, so a
// test can read how many were open at once and break them. opts are options of the service. The
// service stops at the end of the test.
func NewPipedEnv(t *testing.T, picture func(*livetest.Stream), opts ...Option) *PipedEnv {
	t.Helper()
	e := newEnv(t, false, opts...)
	e.picture = picture
	e.seedViewer()
	p := &PipedEnv{e: e, count: e.countConns()}
	e.start()
	e.feed()
	return p
}

// Service is the service under test.
func (p *PipedEnv) Service() *Service { return p.e.s }

// DB is the database of the service.
func (p *PipedEnv) DB() *store.DB { return p.e.db }

// Channels stores a source of a list with slots and n channels and returns their ids.
func (p *PipedEnv) Channels(slots, n int) []int64 {
	return p.e.insertChannels(model.LiveSourceList, slots, n, 1)
}

// Opens is how many connections the sources opened in all.
func (p *PipedEnv) Opens() int { return p.e.opens() }

// MostConns is the most connections that were open at the same time.
func (p *PipedEnv) MostConns() int { return p.count.highest() }

// ChangeSource changes how the channel is received (its user agent), as an edit of the source in
// the administration does: its reception ends with «source_changed».
func (p *PipedEnv) ChangeSource(t *testing.T, channelID int64) {
	t.Helper()
	if _, err := p.e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET http_user_agent = 'Other/2.0' WHERE id = ?`, channelID); err != nil {
		t.Fatal(err)
	}
	if err := p.e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// InUse is how many slots the service holds.
func (p *PipedEnv) InUse() int { return p.e.s.slots.inUse() }

// Viewer is the session of the viewer that NewPipedEnv stores (account 1, profile 10).
func Viewer() model.Session { return viewerSession(1, 1, 10) }

// Fetch is one running stream of a viewer.
type Fetch struct{ f *fetch }

// Watch starts a stream of the channel for the viewer.
func (p *PipedEnv) Watch(channelID int64) *Fetch { return &Fetch{p.e.fetch(Viewer(), channelID)} }

// WatchCodecs starts a stream of the channel for the viewer on a device that plays the codecs (the
// query parameter codecs, e.g. "h264,aac").
func (p *PipedEnv) WatchCodecs(channelID int64, codecs string) *Fetch {
	return &Fetch{p.e.fetch(Viewer(), channelID, "?", "codecs="+codecs)}
}

// SetFormats stores learned formats of channels as a reception would and loads the catalog.
func (p *PipedEnv) SetFormats(formats string, ids ...int64) { p.e.setFormats(formats, ids...) }

// Refused runs a stream of the channel for the viewer that must be refused, and returns its error.
func (p *PipedEnv) Refused(channelID int64) error { return p.e.refused(Viewer(), channelID) }

// WaitData waits until the stream got data.
func (f *Fetch) WaitData(t *testing.T) { f.f.waitData(t) }

// Bytes is how many bytes the stream got.
func (f *Fetch) Bytes() int { return len(f.f.d.bytes()) }

// Stop ends the stream from the device and waits for its end.
func (f *Fetch) Stop(t *testing.T) { f.f.stop(t) }

// WatchAs starts a stream of the channel for session s (H-6 of the review of package 5b).
func (p *PipedEnv) WatchAs(s model.Session, channelID int64) *Fetch {
	return &Fetch{p.e.fetch(s, channelID)}
}

// Refusal reports, without waiting, whether the stream ended with an error and which.
func (f *Fetch) Refusal() (error, bool) {
	select {
	case err := <-f.f.done:
		return err, true
	default:
		return nil, false
	}
}
