package recording

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The two rests of the security recheck of package 3b part 1.

// R-3: an order that exists remembers «Nur im Heimnetz», its source has the switch no more, and the
// recording is hidden from the profile by the age rule. Away from home the profile gets the answer of
// a new order (202), as at home: the place of the request does not tell that the order exists. The
// primary profile, which sees the recording, still gets 404 away from home.
func TestCreateHiddenHomeOnlyOrderAwayFromHome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Daheim", time.Now().Add(time.Hour), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.exec(`UPDATE recordings SET home_only = 1 WHERE public_id = ?`, id)
		e.live.setAway(true)
		if rec, created, err := e.single(pSix, chOne, p.Start); err != nil || rec != nil || created {
			t.Errorf("profile with an age limit away from home: %+v, %v, %v; want the answer of a new order (202)", rec, created, err)
		}
		if rec, _, err := e.single(pPrimary, chOne, p.Start); !errors.Is(err, model.ErrNotFound) || rec != nil {
			t.Errorf("primary profile away from home: %+v, %v; want not found", rec, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 {
			t.Errorf("%d recordings, want 1", n)
		}
		// The same answer as an order of a programme nobody ordered, away from home.
		other := e.programme(chOne, "Danach", p.End, time.Hour)
		if rec, created, err := e.single(pSix, chOne, other.Start); err != nil || rec != nil || created {
			t.Errorf("a new order of the profile away from home: %+v, %v, %v; want 202", rec, created, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE programme_start = ?`, p.Start.UnixMilli()); n != 1 {
			t.Errorf("%d rows of the ordered programme, want 1", n)
		}
	})
}

// On a copy a row of the running mode stands beside the foreign row of the same programme
// (K32-T-30): the mark of the guide names the row of the running mode, whichever the database lists
// first.
func TestSandboxRecordingMarkPrefersTheRunningMode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, true)
		p := e.programme(chOne, "Tatort", time.Now().Add(time.Hour), time.Hour)
		foreign := e.insert(0, model.RecordingPlanned, p.Start.Add(-Lead), p.End.Add(Lag),
			map[string]any{"sandbox_origin": 0, "programme_start": p.Start.UnixMilli(), "programme_end": p.End.UnixMilli()})
		own := e.order(pPrimary, chOne, p)
		if own == foreign {
			t.Fatal("the order returned the foreign row")
		}
		// The foreign row first and last in the order of the table.
		for round := range 2 {
			marks, err := e.svc.Marks(e.ctx, nil, session(pPrimary))
			if err != nil {
				t.Fatal(err)
			}
			if len(marks) != 1 || marks[0].ID != own {
				t.Errorf("round %d: marks %+v, want one mark of %s", round, marks, own)
			}
			e.exec(`UPDATE recordings SET id = id + 100 WHERE public_id = ?`, foreign)
		}
	})
}
