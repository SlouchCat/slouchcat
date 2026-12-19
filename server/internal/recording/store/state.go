package store

// State is the state of the recording folder as the administration and the clients see it
// (K32-T-12); the values are the codes of the contract.
type State string

const (
	// StateUnset: no folder is set; recording is off.
	StateUnset State = "unset"
	// StateOK: every check passes and the marker carries the store id of the setting and the
	// running mode.
	StateOK State = "ok"
	// StateUnavailable: the folder or its marker is missing, or it cannot be written.
	StateUnavailable State = "unavailable"
	// StateForeign: the marker belongs to another store (or is no readable marker), or the folder
	// lies inside another recording folder (Report.Nested).
	StateForeign State = "foreign"
	// StateReadonly: sandbox mode with the folder of this installation's production: its marker
	// carries the store id of the setting and the mode production. Read, never written.
	StateReadonly State = "readonly"
)

// StateOf derives the state from the setting (f) and the report of Inspect. The running mode comes
// only from the report, that is from Env.Sandbox: MarkerOtherMode with a marker of production means
// the server runs in sandbox mode. Readonly is only the folder of this installation (the store id of
// the setting, the other mode); a marker of another store is foreign in either mode. In every state
// but StateOK nothing is written into the folder.
func StateOf(f Folder, r Report) State {
	if !f.IsSet() {
		return StateUnset
	}
	for _, c := range []Check{CheckBelowRoot, CheckNotReserved, CheckNotLibrary, CheckDirectory} {
		if r.Result(c) != Passed {
			return StateUnavailable
		}
	}
	if r.Nested {
		return StateForeign
	}
	switch r.MarkerStatus {
	case MarkerMissing:
		return StateUnavailable
	case MarkerOtherMode:
		if r.Marker.Mode == ModeProduction {
			return StateReadonly
		}
		return StateForeign
	case MarkerInvalid, MarkerOtherStore:
		return StateForeign
	}
	if r.Result(CheckWritable) != Passed {
		return StateUnavailable
	}
	return StateOK
}
