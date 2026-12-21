package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/updater"
)

// The orders of the server for the multicast companion (concept 33 sections 3 and 4): the updater
// puts compose.multicast.yaml into the list of compose files of the running project, or takes it
// out, both in the -f list it calls compose with and in COMPOSE_FILE of the env file, so that a
// later `docker compose up -d` by hand means the same. It starts the companion before it recreates
// the server, and removes it only by its container name: with the file in the list the server
// depends on the companion, and a compose stop could take the server along. Every compose up runs
// with --no-deps. An order has its own state in multicast.json and never touches state.json.

const (
	// labelService is the compose service a container belongs to.
	labelService = "com.docker.compose.service"
	// updaterComposeFile is the compose file of the updater, documented as the last one of the list;
	// the companion's goes right before it.
	updaterComposeFile = "compose.updater.yaml"
	// companionViewFor is how long GET /multicast answers from the last look at Docker.
	companionViewFor = 10 * time.Second
	// companionKeep is how many env file backups of each of the two patterns a done order leaves.
	companionKeep = 3
)

// companionBackup is the suffix (after ".bak-vor-") of the env file backup of an order.
func companionBackup(dir updater.CompanionDirection) string {
	if dir == updater.CompanionOn {
		return "multicast-an"
	}
	return "multicast-aus"
}

// errNoComposeFile is returned by composeNames for content without a COMPOSE_FILE line.
var errNoComposeFile = errors.New("no COMPOSE_FILE line")

// composeName is a name in COMPOSE_FILE as the updater accepts it: a file next to the env file,
// without a path, a variable, quotes or spaces.
var composeName = regexp.MustCompile(`^[A-Za-z0-9._@+-]+$`)

// composeNames reads the names of the one COMPOSE_FILE line in data. It accepts only the plain form
// a.yaml:b.yaml, bare or in double quotes; "export", single quotes, a second line or any other
// character is an error.
func composeNames(data []byte) ([]string, error) {
	var names []string
	for line := range bytes.Lines(data) {
		line = bytes.TrimRight(line, "\r\n")
		m := composeFileLine.FindSubmatch(line)
		if m == nil {
			continue
		}
		if names != nil {
			return nil, errors.New("COMPOSE_FILE is set on more than one line")
		}
		if bytes.HasPrefix(bytes.TrimSpace(m[1]), []byte("export")) {
			return nil, errors.New("COMPOSE_FILE is set with export")
		}
		value := line[len(m[1]):]
		start, stop := valueSpan(value)
		if start > 0 && value[start-1] == '\'' {
			return nil, errors.New("COMPOSE_FILE is in single quotes")
		}
		if start > 0 && value[start-1] == '"' {
			if rest := bytes.TrimSpace(value[stop+1:]); len(rest) > 0 && rest[0] != '#' {
				return nil, errors.New("COMPOSE_FILE has text after its quotes")
			}
		}
		names = strings.Split(string(value[start:stop]), ":")
		for _, name := range names {
			if !composeName.MatchString(name) || name == "." || name == ".." {
				return nil, errors.New("COMPOSE_FILE is not a plain list of file names separated by \":\"")
			}
		}
	}
	if names == nil {
		return nil, errNoComposeFile
	}
	return names, nil
}

// withCompanion returns names with compose.multicast.yaml as an order in the direction dir leaves
// them: added right before compose.updater.yaml (at the end without that one), or taken out.
func withCompanion(names []string, dir updater.CompanionDirection) []string {
	out := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == updater.MulticastComposeFile })
	if dir == updater.CompanionOff {
		return out
	}
	i := slices.Index(out, updaterComposeFile)
	if i < 0 {
		i = len(out)
	}
	return slices.Insert(out, i, updater.MulticastComposeFile)
}

// companionConfigured reports whether compose.multicast.yaml is one of the compose files of p,
// wherever it stands in the list.
func companionConfigured(p Project) bool {
	return slices.ContainsFunc(p.ConfigFiles, func(f string) bool { return filepath.Base(f) == updater.MulticastComposeFile })
}

// withFiles returns p with the compose files names of its project folder.
func (p Project) withFiles(names []string) Project {
	p.ConfigFiles = make([]string, len(names))
	for i, name := range names {
		p.ConfigFiles[i] = filepath.Join(p.WorkingDir, name)
	}
	return p
}

// composeEnv returns the env file whose COMPOSE_FILE line counts (the last listed one that has it)
// and the names in it, or the refusal when no file has a line or it is not a plain list.
func (u *Updater) composeEnv(files []string) (envFile, []string, *refusal) {
	var env envFile
	found := false
	for _, name := range files {
		f, err := readEnvFile(name, u.cfg.uid, u.cfg.gid)
		if err != nil {
			return envFile{}, nil, refuse(updater.CodeComposeFileUnsupported, "could not read the env file: %v", err)
		}
		if hasKey(f.data, pathSeparatorKey) {
			return envFile{}, nil, refuse(updater.CodeComposeFileUnsupported, "%s sets %s", filepath.Base(name), pathSeparatorKey)
		}
		if hasKey(f.data, composeFileKey) {
			env, found = f, true
		}
	}
	if !found {
		return envFile{}, nil, refuse(updater.CodeComposeFileNotInEnv, "no env file has a COMPOSE_FILE line; the project was started with -f")
	}
	names, err := composeNames(env.data)
	if err != nil {
		return envFile{}, nil, refuse(updater.CodeComposeFileUnsupported, "%s: %v", filepath.Base(env.path), err)
	}
	return env, names, nil
}

// companionPlan is an accepted order.
type companionPlan struct {
	old, next Project // the compose files as they are and as the order leaves them
	env       envFile // the env file before the order, with its COMPOSE_FILE line
	names     []string

	// Only for switching on: compose.multicast.yaml as it is, the content to write over it (nil:
	// leave it), and the running version, which names its backup.
	file    envFile
	data    []byte
	version string
	note    string // for the message of the order: why the file was left as it is
}

// companionProject inspects the server and reads its compose project.
func (u *Updater) companionProject(ctx context.Context) (Container, Project, *refusal) {
	c, err := u.docker.Container(ctx, u.cfg.container)
	if err != nil {
		return Container{}, Project{}, refuse(updater.CodeNoComposeLabels, "container %s not found", u.cfg.container)
	}
	p, r := u.project(c)
	return c, p, r
}

// checkCompanion runs the checks of an order that need no network and changes nothing (concept 33
// section 3.2).
func (u *Updater) checkCompanion(ctx context.Context, c Container, p Project, dir updater.CompanionDirection) (companionPlan, *refusal) {
	var plan companionPlan
	switch configured := companionConfigured(p); {
	case configured && dir == updater.CompanionOn:
		return plan, refuse(updater.CodeAlreadyOn, "%s is already one of the compose files", updater.MulticastComposeFile)
	case !configured && dir == updater.CompanionOff:
		return plan, refuse(updater.CodeAlreadyOff, "%s is not one of the compose files", updater.MulticastComposeFile)
	}
	env, names, r := u.composeEnv(p.EnvFiles)
	if r != nil {
		return plan, r
	}
	if !slices.EqualFunc(p.withFiles(names).ConfigFiles, p.ConfigFiles, func(a, b string) bool { return a == filepath.Clean(b) }) {
		return plan, refuse(updater.CodeComposeFileMismatch,
			"COMPOSE_FILE in %s does not name the compose files the server was started with; run docker compose up -d first", filepath.Base(env.path))
	}
	next := withCompanion(names, dir)
	plan = companionPlan{old: p, next: p.withFiles(next), env: env, names: next, version: runningVersion(c)}
	ref, err := u.docker.ComposeImage(ctx, p, service)
	if err != nil {
		return plan, refuse(updater.CodeEnvDrift, "%s", failedMessage("could not resolve the image of the server", err))
	}
	if id, err := u.docker.ImageID(ctx, ref); err != nil || id == "" || id != c.ImageID {
		return plan, refuse(updater.CodeEnvDrift, "the env file and the compose files name the image %s, but the server runs another one", ref)
	}
	if dir == updater.CompanionOff {
		return plan, nil
	}
	if _, err := u.docker.Container(ctx, updater.MulticastContainer); err == nil {
		return plan, refuse(updater.CodeContainerNameTaken, "a container named %s already exists", updater.MulticastContainer)
	}
	if plan.file, err = u.companionFile(p); err != nil {
		return plan, refuse(updater.CodeDeployFiles, "%v", err)
	}
	if info, err := os.Lstat(filepath.Join(p.WorkingDir, updater.MulticastDir)); err == nil && !info.IsDir() {
		return plan, refuse(updater.CodeDeployFiles, "%s next to the compose files is not a folder", updater.MulticastDir)
	}
	return plan, nil
}

// companionFile reads compose.multicast.yaml of the project, which may be missing: it must be a
// regular file in the project folder itself, link resolved.
func (u *Updater) companionFile(p Project) (envFile, error) {
	f, err := readEnvFile(filepath.Join(p.WorkingDir, updater.MulticastComposeFile), u.cfg.uid, u.cfg.gid)
	if err != nil {
		return f, err
	}
	dir := filepath.Clean(p.WorkingDir)
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	if !f.exists {
		f.mode = 0o644 // like the other compose files: no secret in it
		return f, nil
	}
	if filepath.Dir(f.path) != dir {
		return f, fmt.Errorf("%s links out of the project folder", updater.MulticastComposeFile)
	}
	return f, nil
}

// fetchCompanionFile sets plan.data to compose.multicast.yaml of the running release when the file
// is missing or an unchanged one of any release: while it is not in the list no install keeps it up
// to date. Its sha256 must be one the manifest names for it. A file with own changes stays, and so
// does an existing one when the release cannot be read; plan.note says so. A missing file that
// cannot be fetched or checked refuses the order.
func (u *Updater) fetchCompanionFile(ctx context.Context, plan *companionPlan) *refusal {
	const name = updater.MulticastComposeFile
	m, err := u.fetchManifest(ctx)
	if err == nil {
		sums := slices.Clone(m.DeployKnown[name])
		if sum, ok := m.Deploy[name]; ok {
			sums = append(sums, sum)
		}
		if plan.file.exists && !slices.Contains(sums, hexSum(plan.file.data)) {
			plan.note = name + " has own changes and was not replaced; compare it with the release file"
			return nil
		}
		var data []byte
		if data, err = u.fetchDeployFile(ctx, plan.version, name, sums...); err == nil {
			if !plan.file.exists || !bytes.Equal(data, plan.file.data) {
				plan.data = data
			}
			return nil
		}
	}
	if !plan.file.exists {
		return refuse(updater.CodeDeployFiles, "%s is missing and could not be fetched: %v", name, err)
	}
	u.log.Warn("updater: compose file of the multicast companion not compared with the release", "err", err)
	plan.note = name + " could not be compared with the release and was used as it is"
	return nil
}

// companionView is the last look at Docker for GET /multicast.
type companionView struct {
	mu         sync.Mutex
	at         time.Time
	full       bool // the checks ran too, not only the look at the labels
	configured bool
	refusal    *refusal
}

// companionStatus answers GET /multicast. It changes nothing and asks no release: that a missing
// compose file cannot be fetched only shows when the order runs.
func (u *Updater) companionStatus() updater.CompanionStatus {
	u.mu.Lock()
	o, r := u.companion, u.companionHeld()
	u.mu.Unlock()
	configured, checked := u.lookAtCompanion(r == nil)
	if r == nil {
		r = checked
	}
	s := updater.CompanionStatus{Configured: configured, Order: o}
	if r != nil {
		s.Refusal, s.RefusalMessage = r.code, r.msg
	}
	return s
}

// lookAtCompanion returns whether the companion is in the compose project of the server and, with
// full, why an order in the direction of the button would be refused. It answers from the last look
// for companionViewFor.
func (u *Updater) lookAtCompanion(full bool) (configured bool, r *refusal) {
	v := &u.view
	v.mu.Lock()
	defer v.mu.Unlock()
	if age := u.now().Sub(v.at); age >= 0 && age < companionViewFor && (v.full || !full) {
		return v.configured, v.refusal
	}
	ctx, cancel := context.WithTimeout(u.ctx, checkTimeout)
	defer cancel()
	c, p, r := u.companionProject(ctx)
	configured = r == nil && companionConfigured(p)
	if r == nil && full {
		dir := updater.CompanionOn
		if configured {
			dir = updater.CompanionOff
		}
		if u.helperRunning() {
			r = refuse(updater.CodeBusy, "the updater is updating itself")
		} else {
			_, r = u.checkCompanion(ctx, c, p, dir)
		}
	}
	v.at, v.full, v.configured, v.refusal = u.now(), full, configured, r
	return configured, r
}

// forgetCompanionView makes the next GET /multicast look at Docker again.
func (u *Updater) forgetCompanionView() {
	u.view.mu.Lock()
	u.view.at = time.Time{}
	u.view.mu.Unlock()
}

// companionHeld is the refusal while something else runs or the last order ended less than
// CompanionPause ago; u.mu is held. An end in the future does not count.
func (u *Updater) companionHeld() *refusal {
	if u.busy() {
		return refuse(updater.CodeBusy, "an install, a self-update or another order runs")
	}
	if u.companion.Phase.Final() {
		if ago := u.now().Sub(u.companion.FinishedAt); ago >= 0 && ago < updater.CompanionPause {
			return refuse(updater.CodeBusy, "the last order ended less than %d seconds ago", int(updater.CompanionPause/time.Second))
		}
	}
	return nil
}

// setCompanion makes o the current order and writes it to multicast.json, as set and persist do for
// state.json.
func (u *Updater) setCompanion(o updater.CompanionOrder) {
	u.mu.Lock()
	u.companion = o
	u.mu.Unlock()
	path := filepath.Join(u.cfg.dir(), updater.MulticastFile)
	if err := updater.WriteJSONOwned(path, o, 0o644, u.cfg.uid, u.cfg.gid); err != nil {
		u.log.Error("updater: write the order for the multicast companion", "err", err)
	}
}

// StartCompanion begins an order. Like Start it runs the checks first and answers with the status
// code of the HTTP response: 202 and the order when it runs, 409 and the last order while something
// else runs, 422 and a failed order (not written to multicast.json) when a check refused it.
func (u *Updater) StartCompanion(dir updater.CompanionDirection) (updater.CompanionOrder, int) {
	helper := u.helperRunning()
	u.mu.Lock()
	prev, held := u.companion, u.companionHeld()
	if held == nil && helper {
		held = refuse(updater.CodeBusy, "the updater is updating itself")
	}
	if held != nil {
		u.mu.Unlock()
		prev.Code, prev.Message = held.code, held.msg
		return prev, http.StatusConflict
	}
	o := updater.CompanionOrder{Direction: dir, Phase: updater.CompanionChecking, StartedAt: u.now()}
	u.companion = o // under the lock that found nothing running
	u.mu.Unlock()
	u.setCompanion(o)

	ctx, cancel := context.WithTimeout(u.ctx, checkTimeout)
	defer cancel()
	c, p, r := u.companionProject(ctx)
	var plan companionPlan
	if r == nil {
		plan, r = u.checkCompanion(ctx, c, p, dir)
	}
	if r == nil && dir == updater.CompanionOn {
		r = u.fetchCompanionFile(ctx, &plan)
	}
	if r != nil {
		u.forgetCompanionView()
		u.setCompanion(prev) // nothing changed: multicast.json keeps the last order
		u.log.Info("updater: order for the multicast companion refused", "direction", dir, "code", r.code, "message", r.msg)
		o.Phase, o.FinishedAt, o.Code, o.Message = updater.CompanionFailed, u.now(), r.code, r.msg
		return o, http.StatusUnprocessableEntity
	}
	o.Phase = updater.CompanionPreparing
	u.setCompanion(o)
	u.log.Info("updater: order for the multicast companion started", "direction", dir)
	j := &companionJob{u: u, o: o, companionPlan: plan}
	u.wg.Go(j.run)
	return o, http.StatusAccepted
}

// companionJob carries one accepted or resumed order through.
type companionJob struct {
	u *Updater
	o updater.CompanionOrder
	companionPlan
	// noWayBack is set when a resumed order cannot put the env file back; old may be empty then.
	noWayBack error
}

func (j *companionJob) phase(ph updater.CompanionPhase) {
	j.o.Phase = ph
	j.u.setCompanion(j.o)
	j.u.log.Info("updater: multicast companion: phase", "phase", ph, "direction", j.o.Direction)
}

func (j *companionJob) finish(ph updater.CompanionPhase, code updater.Code, msg string) {
	j.o.Phase, j.o.Code, j.o.Message = ph, code, withNote(msg, j.note)
	j.o.FinishedAt, j.o.RollingBack = j.u.now(), false
	j.u.forgetCompanionView()
	j.u.setCompanion(j.o)
	j.u.log.Info("updater: order for the multicast companion finished", "direction", j.o.Direction, "phase", ph, "code", code, "message", j.o.Message)
}

// interrupted reports whether the updater is being stopped. The order then ends where it is, as an
// install does: multicast.json keeps the running phase and the next start takes over.
func (j *companionJob) interrupted() bool {
	if j.u.ctx.Err() == nil {
		return false
	}
	j.u.log.Warn("updater: stopped during an order for the multicast companion; the next start takes over", "phase", j.o.Phase)
	return true
}

func (j *companionJob) run() {
	if !j.prepare() {
		return
	}
	if j.o.Direction == updater.CompanionOn && !j.startCompanion() {
		return
	}
	j.phase(updater.CompanionRestarting)
	j.settle(j.u.upOnly(j.next, service), false)
}

// prepare writes the compose file and the folder of the companion (switching on), backs up the env
// file, sets COMPOSE_FILE and lets compose read the new list.
func (j *companionJob) prepare() bool {
	u := j.u
	fail := func(code updater.Code, msg string) bool {
		j.finish(updater.CompanionFailed, code, msg)
		return false
	}
	if j.o.Direction == updater.CompanionOn {
		if err := j.writeFile(); err != nil {
			return fail(updater.CodeDeployFiles, "could not write "+updater.MulticastComposeFile+": "+err.Error())
		}
		dir := filepath.Join(j.next.WorkingDir, updater.MulticastDir)
		err := os.Mkdir(dir, 0o700)
		if err == nil || errors.Is(err, fs.ErrExist) {
			err = ownDir(dir, u.cfg.uid, u.cfg.gid)
		}
		if err != nil {
			return fail(updater.CodeDeployFiles, "could not prepare the folder "+updater.MulticastDir+": "+err.Error())
		}
	}
	env, err := readEnvFile(j.env.path, u.cfg.uid, u.cfg.gid)
	if err == nil && !bytes.Equal(env.data, j.env.data) {
		return fail(updater.CodeComposeFileMismatch, "the env file changed during the checks; nothing was started")
	}
	if err == nil {
		j.o.EnvBackup, err = env.backup(companionBackup(j.o.Direction))
	}
	if err != nil {
		return fail("", "could not back up the env file: "+err.Error())
	}
	u.setCompanion(j.o) // names the backup before the env file changes
	if err := env.write(setValue(env.data, composeFileKey, strings.Join(j.names, ":"))); err != nil {
		u.restoreEnv(env) // the rename may have happened before the error
		return fail("", "could not write the env file: "+err.Error())
	}
	ctx, cancel := context.WithTimeout(u.ctx, commandTimeout)
	defer cancel()
	if err := u.docker.Compose(ctx, j.next, "config", "--quiet"); err != nil {
		u.restoreEnv(env)
		if j.interrupted() {
			return false
		}
		return fail(updater.CodeProbeFailed, failedMessage("docker compose refused the new list of compose files", err))
	}
	return true
}

// writeFile writes compose.multicast.yaml of the running release, with a backup of the one there.
func (j *companionJob) writeFile() error {
	if j.data == nil {
		return nil
	}
	backup, err := j.file.backup(j.version)
	if err != nil {
		return err
	}
	if err := j.file.write(j.data); err != nil {
		return err
	}
	j.u.log.Info("updater: compose file of the multicast companion written", "file", j.file.path, "backup", backup)
	return nil
}

// startCompanion starts the companion and watches it. When it does not stay up it is removed and
// the env file put back; the server was not touched.
func (j *companionJob) startCompanion() bool {
	u := j.u
	j.phase(updater.CompanionStarting)
	msg := ""
	if err := u.upOnly(j.next, updater.MulticastService); err != nil {
		msg = failedMessage("docker compose up of the multicast companion failed", err)
	} else if !u.watchCompanion(j.next) {
		msg = u.companionDown()
	}
	if msg == "" {
		return true
	}
	if j.interrupted() {
		return false
	}
	if err := u.removeCompanion(j.next); err != nil {
		msg = withNote(msg, "the companion could not be removed: "+err.Error())
	}
	if err := j.env.restore(); err != nil {
		u.log.Error("updater: restore env file", "err", err)
		msg = withNote(msg, "could not put the env file back; check COMPOSE_FILE: "+err.Error())
	}
	j.finish(updater.CompanionFailed, updater.CodeCompanionNotRunning, msg)
	return false
}

// settle follows docker compose up of the server (upErr) to the end of the order: it waits for the
// server with the new compose files, then completes the order or takes it back. A resumed order also
// watches the companion again.
func (j *companionJob) settle(upErr error, resumed bool) {
	u := j.u
	on := j.o.Direction == updater.CompanionOn
	var code updater.Code
	var cause string
	if upErr != nil {
		code, cause = updater.CodeCommandFailed, failedMessage("docker compose up of the server failed", upErr)
	} else {
		j.phase(updater.CompanionWaiting)
		listed := false
		healthy, gaveUp := u.poll(u.ctx, func(c Container) bool {
			p, r := u.project(c)
			listed = r == nil && companionConfigured(p) == on
			return c.Healthy()
		})
		switch {
		case gaveUp:
			code, cause = updater.CodeUnhealthy, "the server "+u.failCause(waitGaveUp)
		case !healthy:
			code, cause = updater.CodeUnhealthy, "the server "+u.failCause(waitUnhealthy)
		case !listed:
			code, cause = updater.CodeUnhealthy, "docker compose did not recreate the server with the new list of compose files"
		case resumed && on && !u.watchCompanion(j.next):
			code, cause = updater.CodeCompanionNotRunning, u.companionDown()
		}
	}
	if code == "" {
		j.complete()
		return
	}
	if !j.interrupted() {
		j.rollback(code, cause)
	}
}

// complete ends an order whose server runs with the new list; switching off removes the companion
// now that the server no longer depends on it.
func (j *companionJob) complete() {
	u := j.u
	if j.o.Direction == updater.CompanionOff {
		j.phase(updater.CompanionRemoving)
		if err := u.removeCompanion(j.next); err != nil {
			j.finish(updater.CompanionFailed, updater.CodeCommandFailed,
				"the server runs without the multicast companion, but the companion could not be removed (docker rm -f "+
					updater.MulticastContainer+"): "+err.Error())
			return
		}
	}
	u.pruneCompanionBackups(j.env.path)
	j.finish(updater.CompanionDone, "", "")
}

// rollback takes the order back after the server was (perhaps) recreated: env file, server with the
// old list, and the companion goes when the order had started it. RollingBack is written first, so
// that a start after an interruption finishes this.
func (j *companionJob) rollback(code updater.Code, cause string) {
	u := j.u
	j.o.RollingBack = true
	u.setCompanion(j.o)
	envErr := j.noWayBack
	if envErr == nil {
		envErr = j.env.restore()
	}
	if envErr != nil {
		u.log.Error("updater: restore env file", "err", envErr)
		cause = withNote(cause, "could not put the env file back; check COMPOSE_FILE: "+envErr.Error())
	}
	if len(j.old.ConfigFiles) == 0 {
		j.finish(updater.CompanionFailed, updater.CodeRollbackFailed, cause)
		return
	}
	healthy := false
	if err := u.upOnly(j.old, service); err != nil {
		cause = withNote(cause, failedMessage("docker compose up of the server with the old list failed", err))
	} else {
		healthy, _ = u.waitHealthy(u.ctx)
	}
	if !healthy && j.interrupted() {
		return
	}
	if j.o.Direction == updater.CompanionOn {
		if err := u.removeCompanion(j.old); err != nil {
			cause = withNote(cause, "the companion could not be removed: "+err.Error())
		}
	}
	switch {
	case !healthy:
		j.finish(updater.CompanionFailed, updater.CodeRollbackFailed, withNote(cause, "the server did not come back with the old list either"))
	case envErr != nil:
		j.finish(updater.CompanionFailed, updater.CodeRollbackFailed, cause)
	default:
		j.finish(updater.CompanionRolledBack, code, withNote(cause, "the server runs again as before"))
	}
}

// upOnly recreates only the service svc of p from a local image. It is not cut off by the shutdown
// of the updater (see run).
func (u *Updater) upOnly(p Project, svc string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(u.ctx), commandTimeout)
	defer cancel()
	return u.docker.Compose(ctx, p, "up", "-d", "--no-deps", "--no-build", "--pull", "never", svc)
}

// watchCompanion reports whether the companion runs for u.companionHold without a restart and its
// socket is there. It has no health check and Docker restarts it after a crash, so "running" alone
// says nothing. The socket is only a second sign: the server can write the folder. The socket gets
// as long again to appear.
func (u *Updater) watchCompanion(p Project) bool {
	deadline := time.Now().Add(2 * u.companionHold)
	var since time.Time
	for {
		ctx, cancel := context.WithTimeout(u.ctx, commandTimeout)
		c, err := u.docker.Container(ctx, updater.MulticastContainer)
		cancel()
		switch {
		case err != nil:
			since = time.Time{}
		case !c.Running || c.Restarting || c.RestartCount != 0:
			return false
		default:
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) >= u.companionHold && companionSocket(filepath.Join(p.WorkingDir, updater.MulticastDir)) {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-u.ctx.Done():
			return false
		case <-time.After(u.every):
		}
	}
}

// companionSocket reports whether the socket of the companion lies in dir, through the open folder
// and without following a symbolic link: the server can write there.
func companionSocket(dir string) bool {
	d, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0) //nolint:gosec // G304: <deploy>/multicast, the project folder checked to lie inside the deploy folder
	if err != nil {
		return false
	}
	defer func() { _ = d.Close() }()
	var st unix.Stat_t
	err = unix.Fstatat(int(d.Fd()), filepath.Base(config.DefaultMulticastSocket), &st, unix.AT_SYMLINK_NOFOLLOW)
	return err == nil && st.Mode&unix.S_IFMT == unix.S_IFSOCK
}

// companionDown words that the companion did not stay up, with its last log line (redacted by Logs).
func (u *Updater) companionDown() string {
	const msg = "the multicast companion did not stay up"
	ctx, cancel := context.WithTimeout(u.ctx, commandTimeout)
	defer cancel()
	lines, err := u.docker.Logs(ctx, updater.MulticastContainer, 1)
	if err != nil || len(lines) == 0 {
		return msg
	}
	return msg + ": " + lines[len(lines)-1]
}

// removeCompanion removes the companion by its container name, running or not; one already gone
// counts as removed. A container of that name from another project stays.
func (u *Updater) removeCompanion(p Project) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(u.ctx), commandTimeout)
	defer cancel()
	c, err := u.docker.Container(ctx, updater.MulticastContainer)
	if err == nil && (c.Labels[labelProject] != p.Name || c.Labels[labelService] != updater.MulticastService) {
		return fmt.Errorf("the container %s does not belong to this compose project", updater.MulticastContainer)
	}
	if err == nil {
		err = u.docker.RemoveContainer(ctx, updater.MulticastContainer, true)
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such container") {
		return nil
	}
	return err
}

// raiseCompanion recreates the companion after an install, so that it runs the image of the new
// release, when the project has it. A failure does not change the result of the install; it returns
// the note for the message.
func (u *Updater) raiseCompanion(p Project) string {
	if !companionConfigured(p) {
		return ""
	}
	if err := u.upOnly(p, updater.MulticastService); err != nil {
		u.log.Warn("updater: multicast companion not recreated", "err", err)
		return failedMessage("the multicast companion was not updated: docker compose up failed", err)
	}
	u.log.Info("updater: multicast companion recreated")
	return ""
}

// raiseCompanionOfServer is raiseCompanion for an install that ended after a restart of the updater.
func (u *Updater) raiseCompanionOfServer() string {
	ctx, cancel := context.WithTimeout(u.ctx, commandTimeout)
	defer cancel()
	_, p, r := u.companionProject(ctx)
	if r != nil {
		u.log.Warn("updater: multicast companion not checked after the install", "err", r.Error())
		return ""
	}
	return u.raiseCompanion(p)
}

// pruneCompanionBackups leaves the companionKeep youngest env file backups of each of the two
// patterns of the orders next to the env file: each one holds every secret of the file. It never
// touches another backup.
func (u *Updater) pruneCompanionBackups(env string) {
	if env == "" { // a resumed order without a readable env file
		return
	}
	dir := filepath.Dir(env)
	entries, err := os.ReadDir(dir)
	if err != nil {
		u.log.Warn("updater: env file backups not tidied", "err", err)
		return
	}
	for _, d := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
		re := regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(env)+".bak-vor-"+companionBackup(d)) + `(?:-[0-9]+)?$`)
		var found []fs.FileInfo
		for _, e := range entries {
			if !re.MatchString(e.Name()) || !e.Type().IsRegular() {
				continue
			}
			if info, err := e.Info(); err == nil {
				found = append(found, info)
			}
		}
		// By time, not by number: a removed name is free again and goes to the next backup.
		slices.SortFunc(found, func(a, b fs.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
		for _, info := range found[min(companionKeep, len(found)):] {
			if err := os.Remove(filepath.Join(dir, info.Name())); err != nil {
				u.log.Warn("updater: env file backup not removed", "file", info.Name(), "err", err)
			}
		}
	}
}

// recoverCompanion loads multicast.json, as recover does for state.json. The server can write the
// folder: an order without a known phase and direction counts as none, and what a running one says
// is checked against the labels of the server before anything happens (resumeCompanion). An order
// interrupted while checking ends here; Resume ends any other one.
func (u *Updater) recoverCompanion() {
	u.companion = updater.CompanionOrder{Phase: updater.CompanionIdle}
	var o updater.CompanionOrder
	err := updater.ReadJSON(filepath.Join(u.cfg.dir(), updater.MulticastFile), &o)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	known := (o.Phase.Running() || o.Phase.Final()) && (o.Direction == updater.CompanionOn || o.Direction == updater.CompanionOff)
	if err != nil || (!known && o.Phase != updater.CompanionIdle) {
		u.log.Warn("updater: unreadable order for the multicast companion, starting without one", "err", err)
		return
	}
	if !known {
		return
	}
	u.companion = o
	if o.Phase == updater.CompanionChecking {
		j := &companionJob{u: u, o: o}
		j.finish(updater.CompanionFailed, updater.CodeInterrupted, "the updater stopped during the checks; nothing was changed")
		return
	}
	if o.Phase.Running() {
		u.log.Warn("updater: interrupted order for the multicast companion", "interrupted", o.Phase, "direction", o.Direction)
		u.resumeOrder = true
	}
}

// resumeCompanion ends the order recoverCompanion found interrupted (concept 33 section 4.2). What
// the server runs with (its labels) decides, not multicast.json:
//
//   - preparing, starting: the server was not touched. The companion goes (starting), the env file
//     comes back, the order is failed.
//   - restarting, waiting: with the new list on the server the order goes on, otherwise it is taken
//     back.
//   - removing: the companion is removed again.
//   - RollingBack: the order is taken back.
//
// Before the restart the labels must still name the old list, while removing the new one; otherwise
// the phase is not true and nothing is touched.
func (u *Updater) resumeCompanion() {
	u.mu.Lock()
	o := u.companion
	u.mu.Unlock()
	j := &companionJob{u: u, o: o}
	on := o.Direction == updater.CompanionOn
	cause := fmt.Sprintf("the updater stopped during the phase %s", o.Phase)
	restarted := o.RollingBack || o.Phase == updater.CompanionRestarting || o.Phase == updater.CompanionWaiting

	ctx, cancel := context.WithTimeout(u.ctx, checkTimeout)
	_, p, r := u.companionProject(ctx)
	cancel()
	if r != nil {
		if j.interrupted() {
			return
		}
		code := updater.CodeInterrupted
		if restarted {
			code = updater.CodeRollbackFailed
		}
		j.finish(updater.CompanionFailed, code, cause+"; the compose project of the server could not be read ("+r.msg+"); check the server and COMPOSE_FILE in the env file")
		return
	}
	applied := companionConfigured(p) == on
	j.next = p // the project folder and name; its list only counts when applied
	j.env, j.old, j.noWayBack = u.undoCompanionEnv(o, p)
	if !applied {
		j.old = p
	}
	switch {
	case o.RollingBack:
		j.rollback(updater.CodeUnhealthy, cause+" while taking the order back")
	case restarted && applied:
		j.settle(nil, true)
	case restarted:
		j.rollback(updater.CodeInterrupted, cause+"; the server still runs with the old list")
	case o.Phase == updater.CompanionRemoving && applied && !on:
		j.complete()
	case o.Phase == updater.CompanionRemoving || applied:
		j.finish(updater.CompanionFailed, updater.CodeInterrupted, cause+", which does not fit the compose files of the server; nothing was changed")
	default:
		if o.Phase == updater.CompanionStarting && on {
			if err := u.removeCompanion(p); err != nil {
				cause = withNote(cause, "the companion could not be removed: "+err.Error())
			}
		}
		err := j.noWayBack
		if err == nil {
			err = j.env.restore()
		}
		if err != nil {
			u.log.Error("updater: restore env file", "err", err)
			cause = withNote(cause, "could not put the env file back; check COMPOSE_FILE: "+err.Error())
		}
		j.finish(updater.CompanionFailed, updater.CodeInterrupted, withNote(cause, "the server was not touched"))
	}
}

// undoCompanionEnv returns the env file of p with the COMPOSE_FILE value it had before the order o
// and the project with that list. When the file does not name the list the order wrote, there is
// nothing to undo; on an error only the env file is returned, as it is. The old value comes from the backup named in multicast.json, which is not
// trusted: the name must be one of this order's backups next to the env file (findBackup), the file
// a regular one, and its list the current one but for the companion. Only the one value is taken
// from it, so an old backup cannot bring back anything else.
func (u *Updater) undoCompanionEnv(o updater.CompanionOrder, p Project) (envFile, Project, error) {
	env, names, r := u.composeEnv(p.EnvFiles)
	if r != nil {
		return envFile{}, Project{}, r
	}
	if slices.Contains(names, updater.MulticastComposeFile) != (o.Direction == updater.CompanionOn) {
		return env, p.withFiles(names), nil
	}
	if o.EnvBackup == "" {
		return env, Project{}, errors.New("no backup is named")
	}
	path, err := env.findBackup(companionBackup(o.Direction), o.EnvBackup)
	if err != nil {
		return env, Project{}, err
	}
	data, _, err := readRegular(path)
	if err != nil {
		return env, Project{}, err
	}
	old, err := composeNames(data)
	if err != nil {
		return env, Project{}, err
	}
	if !slices.Equal(withCompanion(old, o.Direction), names) {
		return envFile{}, Project{}, fmt.Errorf("the backup %s does not fit the env file", filepath.Base(path))
	}
	env.data = setValue(env.data, composeFileKey, strings.Join(old, ":"))
	return env, p.withFiles(old), nil
}
