package recording

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// R-6 of the review of package 5b: the starts of recordings count each other only once admitted.

// Six starts of recordings of one profile with a limit of one stream, all registered at once while
// the library's start lock is taken: exactly one is admitted (before, each counted the other
// registered starts and all were refused).
func TestPlaybackConcurrentStartsAdmitOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlayEnv(t)
		id, _ := e.recorded(1, model.RecordingCompleted, 8)
		limited := func(login int64) model.Session {
			s := primaryLogin(login)
			s.Profile.Effective.MaxStreams = 1
			return s
		}
		// Inside the hook of every start the recordings count at most the admitted ones and the
		// start itself: never another start that is not admitted yet.
		e.extra = func(profileID, accountID int64) (int, int) {
			p, _ := e.svc.ActiveStreams(profileID, accountID)
			e.svc.plmu.Lock()
			in := 0
			for _, ps := range e.svc.plays {
				if ps.admitted {
					in++
				}
			}
			e.svc.plmu.Unlock()
			if p > in+1 {
				t.Errorf("a start counted %d playbacks of recordings, %d admitted", p, in)
			}
			return 0, 0
		}
		holding, release := make(chan struct{}), make(chan struct{})
		go func() {
			_ = e.pb.AdmitStream(context.Background(), limited(99), e.svc.now(), func(int, int) error {
				close(holding)
				<-release
				return errors.New("no stream")
			})
		}()
		<-holding
		var wg sync.WaitGroup
		var admitted atomic.Int32
		for i := range 6 {
			wg.Go(func() {
				if _, err := e.start(limited(int64(10+i)), id, appCaps); err == nil {
					admitted.Add(1)
				} else if !errors.Is(err, model.ErrStreamLimit) {
					t.Errorf("start: %v", err)
				}
			})
		}
		synctest.Wait()
		close(release)
		wg.Wait()
		if n := admitted.Load(); n != 1 {
			t.Errorf("%d of six starts admitted at a limit of one, want exactly one", n)
		}
	})
}

// The same login starts the same recording twice at once next to a TV stream, at a limit of one:
// neither start is admitted (before, the first counted itself only and took the second, not yet
// admitted, as the playback it replaces: TV and a recording at a limit of one).
func TestPlaybackDoubleStartBesideTV(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlayEnv(t)
		id, _ := e.recorded(1, model.RecordingCompleted, 8)
		s := primaryLogin(1)
		s.Profile.Effective.MaxStreams = 1
		counted, release := make(chan struct{}), make(chan struct{})
		var held atomic.Bool
		e.extra = func(profileID, _ int64) (int, int) {
			if held.CompareAndSwap(false, true) {
				close(counted)
				<-release
			}
			return 1, 1 // a TV stream of the profile
		}
		first, second := make(chan error, 1), make(chan error, 1)
		go func() { _, err := e.start(s, id, appCaps); first <- err }()
		<-counted
		go func() { _, err := e.start(s, id, appCaps); second <- err }()
		synctest.Wait()
		close(release)
		for _, err := range []error{<-first, <-second} {
			if !errors.Is(err, model.ErrStreamLimit) {
				t.Errorf("a start next to a TV stream at a limit of one: %v, want stream_limit_reached", err)
			}
		}
		if p, _ := e.svc.ActiveStreams(pPrimary, 1); p != 0 {
			t.Errorf("%d playbacks of recordings left, want none", p)
		}
	})
}

// A start of the library against a start of a recording's playback at a limit of one: exactly one
// gets the stream. The library's start is its admission under its start lock with the hook and a
// reservation inside it (AdmitStream, the way playback.admit counts; the environment holds no
// title of the library). The recording counts first and is held until the library waits for the
// lock; and both start at once.
func TestPlaybackLibraryStartAgainstRecordingStart(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := primaryLogin(1)
	s.Profile.Effective.MaxStreams = 1
	var library atomic.Int32
	startLibrary := func() error {
		return e.pb.AdmitStream(context.Background(), s, e.svc.now(), func(profile, _ int) error {
			if profile+int(library.Load()) >= 1 {
				return &model.StreamLimitError{MaxStreams: 1, ActiveStreams: profile}
			}
			library.Add(1) // the reservation of the library's start, inside the lock
			return nil
		})
	}
	e.extra = func(int64, int64) (int, int) { n := int(library.Load()); return n, n }
	for range 10 {
		library.Store(0)
		var wg sync.WaitGroup
		var recErr, libErr error
		wg.Go(func() { _, recErr = e.start(s, id, appCaps) })
		wg.Go(func() { libErr = startLibrary() })
		wg.Wait()
		if (recErr == nil) == (libErr == nil) {
			t.Fatalf("recording %v, library %v: want exactly one stream", recErr, libErr)
		}
		e.svc.EndProfilePlayback(e.ctx, pPrimary)
	}
}

// primaryLogin is the session of login id of the primary profile.
func primaryLogin(id int64) model.Session { return login(pPrimary, id) }

// P-2: the start of the library and the start of a recording's playback at a limit of one, in both
// orders forced: the first holds inside its admission (the count of the streams under the library's
// start lock) until the second waits for the lock; exactly the first gets the stream.
func TestPlaybackLibraryAndRecordingStartInterleaved(t *testing.T) {
	for _, recordingFirst := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			e := newPlayEnv(t)
			id, _ := e.recorded(1, model.RecordingCompleted, 8)
			s := primaryLogin(1)
			s.Profile.Effective.MaxStreams = 1
			var library atomic.Int32
			counted, release := make(chan struct{}), make(chan struct{})
			var held atomic.Bool
			hold := func() {
				if held.CompareAndSwap(false, true) {
					close(counted)
					<-release
				}
			}
			startLibrary := func() error {
				return e.pb.AdmitStream(context.Background(), s, e.svc.now(), func(profile, _ int) error {
					if !recordingFirst {
						hold()
					}
					if profile+int(library.Load()) >= 1 {
						return &model.StreamLimitError{MaxStreams: 1, ActiveStreams: profile}
					}
					library.Add(1)
					return nil
				})
			}
			e.extra = func(int64, int64) (int, int) {
				if recordingFirst {
					hold()
				}
				n := int(library.Load())
				return n, n
			}
			var recErr, libErr error
			var wg sync.WaitGroup
			first, second := func() { _, recErr = e.start(s, id, appCaps) }, func() { libErr = startLibrary() }
			if !recordingFirst {
				first, second = second, first
			}
			wg.Go(first)
			<-counted
			wg.Go(second)
			synctest.Wait()
			close(release)
			wg.Wait()
			if recordingFirst && (recErr != nil || !errors.Is(libErr, model.ErrStreamLimit)) ||
				!recordingFirst && (libErr != nil || !errors.Is(recErr, model.ErrStreamLimit)) {
				t.Errorf("recording first %v: recording %v, library %v", recordingFirst, recErr, libErr)
			}
		})
	}
}
