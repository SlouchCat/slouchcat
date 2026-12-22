package updater

import (
	"encoding/json"
	"testing"
)

func TestCompanionPhases(t *testing.T) {
	for p, want := range map[CompanionPhase][2]bool{ // running, final
		CompanionIdle: {}, "": {}, "unknown": {},
		CompanionChecking: {true, false}, CompanionPreparing: {true, false}, CompanionStarting: {true, false},
		CompanionRestarting: {true, false}, CompanionWaiting: {true, false}, CompanionRemoving: {true, false},
		CompanionDone: {false, true}, CompanionRolledBack: {false, true}, CompanionFailed: {false, true},
	} {
		if got := [2]bool{p.Running(), p.Final()}; got != want {
			t.Errorf("%q: running, final = %v, want %v", p, got, want)
		}
	}
}

// Without an order and a refusal the answer names only the phase, and no zero times.
func TestCompanionStatusJSON(t *testing.T) {
	data, err := json.Marshal(CompanionStatus{Order: CompanionOrder{Phase: CompanionIdle}})
	if want := `{"configured":false,"order":{"phase":"idle"}}`; err != nil || string(data) != want {
		t.Errorf("status = %s, %v, want %s", data, err, want)
	}
}
