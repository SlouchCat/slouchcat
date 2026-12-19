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
	// StateForeign: the marker belongs to another store (or is no readable marker).
	StateForeign State = "foreign"
	// StateReadonly: sandbox mode with a folder of production: read, never written.
	StateReadonly State = "readonly"
)

// StateOf derives the state from the setting (f), the report of Inspect and the running mode. In
// every state but StateOK nothing is written into the folder.
func StateOf(f Folder, r Report, sandbox bool) State {
	if !f.IsSet() {
		return StateUnset
	}
	for _, c := range []Check{CheckBelowRoot, CheckNotReserved, CheckNotLibrary, CheckDirectory} {
		if r.Result(c) != Passed {
			return StateUnavailable
		}
	}
	switch r.MarkerStatus {
	case MarkerMissing:
		return StateUnavailable
	case MarkerInvalid, MarkerOtherStore, MarkerOtherMode:
		if sandbox && r.Marker.Mode == ModeProduction {
			return StateReadonly
		}
		return StateForeign
	}
	if r.Result(CheckWritable) != Passed {
		return StateUnavailable
	}
	return StateOK
}
