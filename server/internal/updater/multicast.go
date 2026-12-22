package updater

import "time"

// The orders for the multicast companion (concept 33, ADR 0024 addendum): the server asks the
// updater to add compose.multicast.yaml to the running compose project or to take it out again.
// An order carries no parameter; the updater reads everything else itself.

const (
	// PathMulticast (GET) returns the CompanionStatus; PathMulticastOn and PathMulticastOff (POST)
	// start an order and answer with its CompanionOrder: 202 when it runs, 409 with CodeBusy while
	// something else runs, 422 with the Code of the refusal. All need the token. An updater before
	// concept 33 answers 404 to all three.
	PathMulticast    = "/multicast"
	PathMulticastOn  = "/multicast/on"
	PathMulticastOff = "/multicast/off"

	// MulticastFile holds the last CompanionOrder; only the updater writes it. It is not
	// StateFile: that one, and everything that reads it, knows only installs.
	MulticastFile = "multicast.json"

	// MulticastComposeFile is the compose file the orders add and remove, MulticastService its
	// service, MulticastContainer the fixed name of its container and MulticastDir the folder of
	// its socket, next to the compose files.
	MulticastComposeFile = "compose.multicast.yaml"
	MulticastService     = "multicast"
	MulticastContainer   = "slouchcat-multicast"
	MulticastDir         = "multicast"

	// CompanionPause is how long after the end of an order the next order is refused (CodeBusy).
	// It holds back no install.
	CompanionPause = time.Minute
	// CompanionHold is how long the companion must run without a restart before it counts as
	// started: it has no health check, and it restarts by itself after a crash.
	CompanionHold = 5 * time.Second

	// CompanionWorstCase is the longest an order runs without an interruption: the checks, the
	// probe, starting the companion and watching it, compose up and the wait for the new server,
	// then the way back with compose up, the wait for the old server and removing the companion.
	CompanionWorstCase = CheckTimeout + 2*CommandTimeout + CompanionHold +
		2*(CommandTimeout+WaitTimeout) + CommandTimeout
)

// CompanionDirection is what an order does with the companion.
type CompanionDirection string

const (
	CompanionOn  CompanionDirection = "on"
	CompanionOff CompanionDirection = "off"
)

// CompanionPhase is the step an order is in.
type CompanionPhase string

const (
	CompanionIdle       CompanionPhase = "idle"        // no order yet
	CompanionChecking   CompanionPhase = "checking"    // checks before anything changes
	CompanionPreparing  CompanionPhase = "preparing"   // compose file, folder, .env, probe
	CompanionStarting   CompanionPhase = "starting"    // starting and watching the companion (on)
	CompanionRestarting CompanionPhase = "restarting"  // docker compose up of the server
	CompanionWaiting    CompanionPhase = "waiting"     // waiting for the server to become healthy
	CompanionRemoving   CompanionPhase = "removing"    // removing the companion (off)
	CompanionDone       CompanionPhase = "done"        // the wanted state is in place
	CompanionRolledBack CompanionPhase = "rolled_back" // failed after the restart, the old state runs again
	CompanionFailed     CompanionPhase = "failed"      // stopped; Code says why
)

// Running reports whether an order is under way.
func (p CompanionPhase) Running() bool {
	switch p {
	case CompanionChecking, CompanionPreparing, CompanionStarting, CompanionRestarting,
		CompanionWaiting, CompanionRemoving:
		return true
	}
	return false
}

// Final reports whether p ends an order.
func (p CompanionPhase) Final() bool {
	return p == CompanionDone || p == CompanionRolledBack || p == CompanionFailed
}

// The reasons only an order for the companion has. It also uses CodeBusy, CodeNoComposeLabels,
// CodeOutsideDeployDir, CodeDeployFiles, CodeUnhealthy and CodeRollbackFailed.
const (
	CodeAlreadyOn              Code = "already_on"               // the compose file is already in the project
	CodeAlreadyOff             Code = "already_off"              // the compose file is not in the project
	CodeComposeFileNotInEnv    Code = "compose_file_not_in_env"  // no env file has a COMPOSE_FILE line
	CodeComposeFileUnsupported Code = "compose_file_unsupported" // the line is not a plain list of names
	CodeComposeFileMismatch    Code = "compose_file_mismatch"    // the line and the labels name different files
	CodeEnvDrift               Code = "env_drift"                // recreating the server would change its image
	CodeContainerNameTaken     Code = "container_name_taken"     // another container has the companion's name
	CodeProbeFailed            Code = "probe_failed"             // docker compose config refused the new list
	CodeCompanionNotRunning    Code = "companion_not_running"    // the companion did not stay up
	CodeCommandFailed          Code = "command_failed"           // docker compose up of the server failed
	CodeInterrupted            Code = "interrupted"              // the updater stopped before the order changed the server
)

// CompanionOrder is the content of multicast.json: the last order, running or ended.
type CompanionOrder struct {
	Direction  CompanionDirection `json:"direction,omitempty"`
	Phase      CompanionPhase     `json:"phase"`
	StartedAt  time.Time          `json:"startedAt,omitzero"`
	FinishedAt time.Time          `json:"finishedAt,omitzero"`
	Code       Code               `json:"code,omitempty"`
	Message    string             `json:"message,omitempty"`
	// RollingBack is set in a running phase once the updater takes the order back, so that a start
	// after an interruption finishes that. EnvBackup is the base name of the env file backup of
	// this order. Only the updater reads the two; the server can write the folder, so the updater
	// checks the name before it uses it.
	RollingBack bool   `json:"rollingBack,omitempty"`
	EnvBackup   string `json:"envBackup,omitempty"`
}

// CompanionStatus is the answer of PathMulticast.
type CompanionStatus struct {
	// Configured reports whether compose.multicast.yaml is in the compose project of the running
	// server (its labels).
	Configured bool `json:"configured"`
	// Refusal is the reason an order in the only useful direction (off when Configured, else on)
	// would be refused now, empty when it would run. RefusalMessage says it in words.
	Refusal        Code   `json:"refusal,omitempty"`
	RefusalMessage string `json:"refusalMessage,omitempty"`
	// Order is the last order.
	Order CompanionOrder `json:"order"`
}
