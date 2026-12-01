package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The counter «Vorladen mangels Platz unterlassen» at the overview (contract 1.52.0, AK-L-361, X-3
// of the eighth addendum to question 37): a number since the start of the server, absent when the
// service does not report it, never a channel.
func TestContractLiveOverviewPreloadsSkippedForRoom(t *testing.T) {
	js := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	n := int64(7)
	o := toLiveOverview(model.LiveOverview{PreloadsSkippedForRoom: &n})
	if deref(o.Counts.PreloadsSkippedForRoom) != 7 {
		t.Errorf("overview %s", js(o))
	}
	if o := js(toLiveOverview(model.LiveOverview{})); strings.Contains(o, "preloadsSkippedForRoom") {
		t.Errorf("overview without the counter %s", o)
	}
}
