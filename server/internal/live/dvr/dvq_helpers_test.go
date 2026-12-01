package dvr_test

import (
	"errors"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The test rig of the rules (stage 6, P3; prefix dvq): the rig of the appointments (dvxRig, clock at
// dvwT0 in Europe/Zurich) with the rule service, channel 2, and the profiles of the access tests:
// profile 1 «Eins» is the primary profile of account 1, profile 2 «Zwei» an adult one, profile 3
// «Kind» has the age limit 6; account 2 has its own primary profile 4 «Fremd». The programme
// dvqRef is «Testserie Beta» on channel 1 tomorrow at 20:15 with episode S1 F5; the guide of the
// series holds it and the next episode a day later. Titles and channels are made up.

type dvqRig struct {
	*dvxRig
	rules dvr.RuleService
}

const (
	dvqRef     = "1-dvq-beta"
	dvqPastRef = "1-dvq-past"
)

func newDvqRig(t *testing.T) *dvqRig {
	t.Helper()
	return newDvqRigWith(t, nil)
}

// newDvqRigWith is newDvqRig with changed options of the service.
func newDvqRigWith(t *testing.T, mod func(*dvr.ServiceOptions)) *dvqRig {
	t.Helper()
	x := newDvxRig(t, mod)
	r := &dvqRig{dvxRig: x, rules: x.svc.Rules()}
	r.channel(2, "Fiktiv Zwei", 0)
	r.profile(2, 1, "Zwei", 18, false)
	r.profile(3, 1, "Kind", 6, false)
	r.account(2, 0)
	r.profile(4, 2, "Fremd", 18, true)
	first := dvxAiring(1, at(1, 20, 15), 45, ns(0, 4))
	r.progs.add(dvqRef, dvr.ProgrammeTarget{ChannelID: 1, EPGSourceID: 1, XMLTVID: "testkanal.invalid", Programme: first.Programme})
	past := dvxAiring(1, at(-1, 20, 15), 45)
	r.progs.add(dvqPastRef, dvr.ProgrammeTarget{ChannelID: 1, EPGSourceID: 1, XMLTVID: "testkanal.invalid", Programme: past.Programme})
	r.series.Set(first, dvxAiring(1, at(2, 20, 15), 45, ns(0, 5)))
	return r
}

// series is the create request of the series of dvqRef.
func dvqSeries(mods ...func(*model.LiveRuleCreate)) model.LiveRuleCreate {
	c := model.LiveRuleCreate{Kind: model.LiveRuleSeries, ProgrammeRef: dvqRef}
	for _, m := range mods {
		m(&c)
	}
	return c
}

// dvqRecurring is a recurring rule on channel 2 from Monday to Friday at 18:00 for 30 minutes.
func dvqRecurring(mods ...func(*model.LiveRuleCreate)) model.LiveRuleCreate {
	c := model.LiveRuleCreate{Kind: model.LiveRuleRecurring, ChannelID: 2, Weekdays: []int{1, 2, 3, 4, 5}, StartLocal: "18:00",
		DurationMinutes: 30, Name: "Testkanal am Abend"}
	for _, m := range mods {
		m(&c)
	}
	return c
}

// create stores a rule of the profile and fails the test on an error.
func (r *dvqRig) create(profileID int64, c model.LiveRuleCreate) model.LiveRuleCreated {
	r.t.Helper()
	out, err := r.rules.Create(r.t.Context(), r.session(profileID), c)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// count runs a query of one number.
func (r *dvqRig) count(q string, args ...any) int {
	r.t.Helper()
	var n int
	if err := r.db.Read.QueryRowContext(r.t.Context(), q, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// notFound fails the test unless err is model.ErrNotFound.
func notFound(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, model.ErrNotFound) {
		t.Errorf("%s: %v, want not found", what, err)
	}
}

// invalid fails the test unless err is a validation error of the field.
func invalid(t *testing.T, what, field string, err error) {
	t.Helper()
	var v *model.ValidationError
	if !errors.As(err, &v) {
		t.Errorf("%s: %v, want a validation error of %s", what, err, field)
		return
	}
	for _, f := range v.Fields {
		if f.Field == field {
			return
		}
	}
	t.Errorf("%s: %v, want a validation error of %s", what, err, field)
}
