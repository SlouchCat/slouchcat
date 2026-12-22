package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/updater"
)

const (
	mcCompose    = "services:\n  multicast: {}\n"
	mcOldCompose = "services:\n  multicast: {old: true}\n"
	// The env file with a comment, quotes and CRLF, so that a byte too many shows.
	mcEnvOff = "# Slouchcat\r\nSLOUCHCAT_VERSION=1.15.0\r\nCOMPOSE_FILE=\"compose.yaml:compose.updater.yaml\" # list\r\nSLOUCHCAT_SMTP_PASSWORD=secret-FAKE\r\nPUID=1000"
	mcEnvOn  = "# Slouchcat\r\nSLOUCHCAT_VERSION=1.15.0\r\nCOMPOSE_FILE=\"compose.yaml:compose.multicast.yaml:compose.updater.yaml\" # list\r\nSLOUCHCAT_SMTP_PASSWORD=secret-FAKE\r\nPUID=1000"
	bakOn    = ".env.bak-vor-multicast-an"
	bakOff   = ".env.bak-vor-multicast-aus"

	// The -f list of a compose call as steps prints it.
	listOff = "|updater."
	listOn  = "|multicast.|updater."
)

// mcHarness is an installation with the updater whose release names compose.multicast.yaml; on
// makes the multicast companion part of it, running.
func mcHarness(t *testing.T, on bool) *harness {
	t.Helper()
	h := newHarness(t)
	h.write("compose.updater.yaml", oldCompose)
	h.manifest = `{"version":"1.15.0","image":"` + testImage + `","deploy":{"compose.multicast.yaml":"` + hexSum([]byte(mcCompose)) +
		`"},"deployKnown":{"compose.multicast.yaml":["` + hexSum([]byte(mcOldCompose)) + `"]}}`
	h.files = map[string]string{"/compose.multicast.yaml": mcCompose}
	h.fake.c.ImageID, h.fake.imageID = "sha256:img", "sha256:img"
	h.fake.companionUp = func(f *fakeDocker) error {
		f.companion = companionContainer()
		h.socket()
		return nil
	}
	h.setProject(on)
	if on {
		h.write("compose.multicast.yaml", mcCompose)
		if err := os.Mkdir(filepath.Join(h.deploy, "multicast"), 0o700); err != nil {
			t.Fatal(err)
		}
		h.socket()
		h.fake.companion = companionContainer()
	}
	return h
}

// setProject writes the env file and the labels of the server with or without the companion.
func (h *harness) setProject(on bool) {
	env, names := mcEnvOff, []string{"compose.yaml", "compose.updater.yaml"}
	if on {
		env, names = mcEnvOn, []string{"compose.yaml", "compose.multicast.yaml", "compose.updater.yaml"}
	}
	h.write(".env", env)
	h.label(names...)
}

func (h *harness) label(names ...string) {
	files := make([]string, len(names))
	for i, n := range names {
		files[i] = filepath.Join(h.deploy, n)
	}
	h.fake.c.Labels[labelConfigFiles] = strings.Join(files, ",")
}

func (h *harness) write(name, content string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.deploy, name), []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// companionContainer is the running container of the service multicast.
func companionContainer() *Container {
	return &Container{Running: true, Status: "running", RestartPolicy: "unless-stopped",
		Labels: map[string]string{labelProject: "slouchcat", labelService: "multicast"}}
}

// socket puts a socket at multicast/multicast.sock; nobody listens on it.
func (h *harness) socket() {
	path := filepath.Join(h.deploy, "multicast", "multicast.sock")
	if err := syscall.Mknod(path, syscall.S_IFSOCK|0o600, 0); err != nil && !errors.Is(err, os.ErrExist) {
		h.t.Errorf("socket: %v", err)
	}
}

func (h *harness) call(method, path string, v any) int {
	h.t.Helper()
	req := httptest.NewRequestWithContext(h.t.Context(), method, path, http.NoBody)
	req.Header.Set("Authorization", "Bearer "+string(h.token))
	rec := httptest.NewRecorder()
	h.u.handler(h.token).ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		h.t.Fatalf("%s %s: body %q: %v", method, path, rec.Body.String(), err)
	}
	return rec.Code
}

func (h *harness) order(dir updater.CompanionDirection) (int, updater.CompanionOrder) {
	h.t.Helper()
	path := updater.PathMulticastOn
	if dir == updater.CompanionOff {
		path = updater.PathMulticastOff
	}
	var o updater.CompanionOrder
	status := h.call(http.MethodPost, path, &o)
	return status, o
}

func (h *harness) status() updater.CompanionStatus {
	h.t.Helper()
	var s updater.CompanionStatus
	if status := h.call(http.MethodGet, updater.PathMulticast, &s); status != http.StatusOK {
		h.t.Fatalf("GET %s = %d", updater.PathMulticast, status)
	}
	return s
}

// switchTo runs an accepted order to its end.
func (h *harness) switchTo(dir updater.CompanionDirection) updater.CompanionOrder {
	h.t.Helper()
	status, o := h.order(dir)
	if status != http.StatusAccepted || o.Phase != updater.CompanionPreparing || o.Direction != dir || o.StartedAt.IsZero() {
		h.t.Fatalf("order %s = %d %+v, want 202 preparing", dir, status, o)
	}
	return h.ended()
}

// ended waits for the order and returns it from multicast.json, after the checks every end passes:
// the calls of compose, state.json and the secrets.
func (h *harness) ended() updater.CompanionOrder {
	h.t.Helper()
	h.u.wg.Wait()
	h.checkCalls()
	o := h.diskOrder()
	if !o.Phase.Final() || o.FinishedAt.IsZero() || o.RollingBack {
		h.t.Errorf("order after the end = %+v", o)
	}
	if exists(h.t, filepath.Join(h.deploy, "updater", updater.StateFile)) {
		h.t.Error("an order wrote state.json")
	}
	if exists(h.t, filepath.Join(h.deploy, companionMark)) {
		h.t.Error("the mark is still there after the end")
	}
	if strings.Contains(h.logs.String(), string(h.token)) || strings.Contains(h.logs.String(), "secret-FAKE") {
		h.t.Error("a secret appears in the log")
	}
	return o
}

func (h *harness) diskOrder() updater.CompanionOrder {
	h.t.Helper()
	var o updater.CompanionOrder
	if err := updater.ReadJSON(filepath.Join(h.deploy, "updater", updater.MulticastFile), &o); err != nil {
		h.t.Fatal(err)
	}
	return o
}

func (h *harness) writeOrder(o updater.CompanionOrder) {
	h.t.Helper()
	dir := filepath.Join(h.deploy, "updater")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := updater.WriteJSON(filepath.Join(dir, updater.MulticastFile), o, 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) waitOrder(ph updater.CompanionPhase) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.status().Order.Phase != ph {
		if time.Now().After(deadline) {
			h.t.Fatalf("order = %+v, want the phase %s", h.status().Order, ph)
		}
		time.Sleep(time.Millisecond)
	}
}

// checkCalls: every up is one service with --no-deps, nothing stops or removes through compose, and
// the companion goes only by its container name.
func (h *harness) checkCalls() {
	h.t.Helper()
	for _, c := range h.fake.calls {
		i := slices.IndexFunc(c, func(a string) bool { return a == "up" || a == "config" })
		if i < 0 || slices.Contains(c, "--remove-orphans") {
			h.t.Errorf("compose call = %q", c)
			continue
		}
		if c[i] == "up" {
			want := []string{"up", "-d", "--no-deps", "--no-build", "--pull", "never"}
			if len(c) != i+len(want)+1 || !slices.Equal(c[i:len(c)-1], want) {
				h.t.Errorf("up = %q", c[i:])
			}
		}
	}
	for _, name := range h.fake.rmCont {
		if name != "slouchcat-multicast --force" {
			h.t.Errorf("removed container %q", name)
		}
	}
}

// steps returns the compose calls that act as "<verb> <last argument> <files>", without the look at
// the server's image and the pull of an install.
func (h *harness) steps() []string {
	var out []string
	for _, c := range h.fake.calls {
		if slices.Contains(c, "--format") || slices.Contains(c, "pull") {
			continue
		}
		var files []string
		for i, a := range c {
			if a == "-f" {
				files = append(files, strings.TrimSuffix(strings.TrimPrefix(filepath.Base(c[i+1]), "compose."), "yaml"))
			}
		}
		verb := "up"
		if slices.Contains(c, "config") {
			verb = "config"
		}
		out = append(out, verb+" "+c[len(c)-1]+" "+strings.Join(files, "|"))
	}
	return out
}

func TestCompanionOn(t *testing.T) {
	h := mcHarness(t, false)
	h.start()
	if s := h.status(); s.Configured || s.Refusal != "" || s.Order.Phase != updater.CompanionIdle {
		t.Errorf("status before = %+v", s)
	}
	var envAtStart string
	up := h.fake.companionUp
	h.fake.companionUp = func(f *fakeDocker) error {
		envAtStart = h.readEnv()
		return up(f)
	}
	o := h.switchTo(updater.CompanionOn)
	if o.Phase != updater.CompanionDone || o.Code != "" || o.Message != "" || o.EnvBackup != bakOn {
		t.Errorf("order = %+v", o)
	}
	if got := h.readEnv(); got != mcEnvOn || envAtStart != mcEnvOn {
		t.Errorf(".env = %q, when the companion started %q", got, envAtStart)
	}
	if got := h.readFile(bakOn); got != mcEnvOff {
		t.Errorf("backup = %q", got)
	}
	want := []string{"config --quiet " + listOn, "up multicast " + listOn, "up slouchcat " + listOn}
	if got := h.steps(); !slices.Equal(got, want) {
		t.Errorf("compose calls = %q, want %q", got, want)
	}
	if got := h.readFile("compose.multicast.yaml"); got != mcCompose {
		t.Errorf("compose.multicast.yaml = %q", got)
	}
	for name, mode := range map[string]os.FileMode{
		bakOn:                    0o600,
		"compose.multicast.yaml": 0o644,
		"multicast":              os.ModeDir | 0o700,
		"updater/multicast.json": 0o644,
	} {
		if info, err := os.Lstat(filepath.Join(h.deploy, name)); err != nil || info.Mode() != mode {
			t.Errorf("%s = %v, %v, want mode %v", name, info, err, mode)
		}
	}
	if len(h.fake.rmCont) != 0 {
		t.Errorf("removed containers %v", h.fake.rmCont)
	}
	if s := h.status(); !s.Configured || s.Refusal != updater.CodeBusy || s.Order.Phase != updater.CompanionDone {
		t.Errorf("status right after = %+v, want configured and the pause", s)
	}
}

func TestCompanionOff(t *testing.T) {
	h := mcHarness(t, true)
	h.start()
	if s := h.status(); !s.Configured || s.Refusal != "" {
		t.Errorf("status before = %+v", s)
	}
	running := false
	h.fake.afterUp = func(f *fakeDocker, _ int) { running = f.companion != nil }
	o := h.switchTo(updater.CompanionOff)
	if o.Phase != updater.CompanionDone || o.Code != "" || o.Message != "" || o.EnvBackup != bakOff {
		t.Errorf("order = %+v", o)
	}
	if got := h.readEnv(); got != mcEnvOff {
		t.Errorf(".env = %q", got)
	}
	if got := h.readFile(bakOff); got != mcEnvOn {
		t.Errorf("backup = %q", got)
	}
	if got, want := h.steps(), []string{"config --quiet " + listOff, "up slouchcat " + listOff}; !slices.Equal(got, want) {
		t.Errorf("compose calls = %q, want %q", got, want)
	}
	if !running || h.fake.companion != nil || !slices.Equal(h.fake.rmCont, []string{"slouchcat-multicast --force"}) {
		t.Errorf("companion while the server was recreated: %v, removed %v", running, h.fake.rmCont)
	}
	if !exists(t, filepath.Join(h.deploy, "compose.multicast.yaml")) || !exists(t, filepath.Join(h.deploy, "multicast")) {
		t.Error("the compose file or the folder of the companion is gone")
	}
	if s := h.status(); s.Configured {
		t.Errorf("status after = %+v", s)
	}
}

// Set up by hand the file stands at the end of the list: it counts, and a rollback brings back the
// list as it was.
func TestCompanionOffAfterSetupByHand(t *testing.T) {
	h := mcHarness(t, true)
	env := strings.Replace(mcEnvOn, "compose.multicast.yaml:compose.updater.yaml", "compose.updater.yaml:compose.multicast.yaml", 1)
	h.write(".env", env)
	h.label("compose.yaml", "compose.updater.yaml", "compose.multicast.yaml")
	h.fake.afterUp = func(f *fakeDocker, n int) { f.c.Health = map[bool]string{true: "unhealthy", false: "healthy"}[n == 1] }
	h.start()
	if s := h.status(); !s.Configured || s.Refusal != "" {
		t.Errorf("status = %+v", s)
	}
	if o := h.switchTo(updater.CompanionOff); o.Phase != updater.CompanionRolledBack || o.Code != updater.CodeUnhealthy {
		t.Errorf("order = %+v", o)
	}
	if got := h.readEnv(); got != env {
		t.Errorf(".env = %q", got)
	}
	if got := h.steps(); got[len(got)-1] != "up slouchcat |updater.|multicast." {
		t.Errorf("compose calls = %q", got)
	}
}

func TestComposeNames(t *testing.T) {
	for _, tc := range []struct {
		env  string
		want []string // nil: refused
	}{
		{"COMPOSE_FILE=a.yaml:b.yaml", []string{"a.yaml", "b.yaml"}},
		{"X=1\r\nCOMPOSE_FILE=\"a.yaml:b.yaml\"\r\n", []string{"a.yaml", "b.yaml"}},
		{"COMPOSE_FILE= a.yaml # only one\n", []string{"a.yaml"}},
		{"COMPOSE_FILE=\"a.yaml\" # quoted\n", []string{"a.yaml"}},
		{"#COMPOSE_FILE=a.yaml\n", nil},
		{"export COMPOSE_FILE=a.yaml\n", nil},
		{"COMPOSE_FILE='a.yaml:b.yaml'\n", nil},
		{"COMPOSE_FILE=a.yaml:$EXTRA\n", nil},
		{"COMPOSE_FILE=a.yaml:${EXTRA:-b.yaml}\n", nil},
		{"COMPOSE_FILE=/opt/slouchcat/a.yaml\n", nil},
		{"COMPOSE_FILE=a.yaml:/opt/b.yaml\n", nil},
		{"COMPOSE_FILE=./a.yaml\n", nil},
		{"COMPOSE_FILE=sub/a.yaml\n", nil},
		{"COMPOSE_FILE=a.yaml:..\n", nil},
		{"COMPOSE_FILE=a.yaml;b.yaml\n", nil},
		{"COMPOSE_FILE=a.yaml:\n", nil},
		{"COMPOSE_FILE=\n", nil},
		{"COMPOSE_FILE=\"a.yaml\n", nil},
		{"COMPOSE_FILE=\"a.yaml\":b.yaml\n", nil},
		{"COMPOSE_FILE=\"a b.yaml\"\n", nil},
		{"COMPOSE_FILE=a.yaml\nCOMPOSE_FILE=b.yaml\n", nil},
	} {
		got, err := composeNames([]byte(tc.env))
		if !slices.Equal(got, tc.want) || (err == nil) != (tc.want != nil) {
			t.Errorf("composeNames(%q) = %q, %v, want %q", tc.env, got, err, tc.want)
		}
	}
}

func TestWithCompanion(t *testing.T) {
	const m, u = "compose.multicast.yaml", "compose.updater.yaml"
	for _, tc := range []struct {
		names []string
		dir   updater.CompanionDirection
		want  []string
	}{
		{[]string{"a", u}, updater.CompanionOn, []string{"a", m, u}},
		{[]string{"a", u, "b"}, updater.CompanionOn, []string{"a", m, u, "b"}},
		{[]string{"a"}, updater.CompanionOn, []string{"a", m}},
		{[]string{"a", m, u}, updater.CompanionOff, []string{"a", u}},
		{[]string{"a", u, m}, updater.CompanionOff, []string{"a", u}},
	} {
		in := slices.Clone(tc.names)
		if got := withCompanion(tc.names, tc.dir); !slices.Equal(got, tc.want) || !slices.Equal(tc.names, in) {
			t.Errorf("withCompanion(%q, %s) = %q, want %q; names now %q", in, tc.dir, got, tc.want, tc.names)
		}
	}
}

// Every refusal: nothing changes, multicast.json keeps the last order, and GET /multicast names the
// same reason beforehand.
func TestCompanionRefusals(t *testing.T) {
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "compose.yaml"), []byte(mcOldCompose), 0o600); err != nil {
		t.Fatal(err)
	}
	link := func(target, name string) func(h *harness) {
		return func(h *harness) {
			if err := os.Symlink(filepath.Join(outside, target), filepath.Join(h.deploy, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	line := func(s string) func(h *harness) {
		return func(h *harness) { h.write(".env", strings.Replace(h.readEnv(), "COMPOSE_FILE=", s, 1)) }
	}
	onOnly, offOnly := []updater.CompanionDirection{updater.CompanionOn}, []updater.CompanionDirection{updater.CompanionOff}
	both := slices.Concat(onOnly, offOnly)
	for _, tc := range []struct {
		name  string
		dirs  []updater.CompanionDirection
		code  updater.Code
		quiet bool // GET does not say it: it needs the network, or it is not the direction of the button
		setup func(h *harness)
	}{
		{"no container", both, updater.CodeNoComposeLabels, false, func(h *harness) {
			h.fake.inspectFn = func(*fakeDocker) error { return errors.New("gone") }
		}},
		{"no labels", both, updater.CodeNoComposeLabels, false, func(h *harness) { delete(h.fake.c.Labels, labelProject) }},
		{"compose file outside", both, updater.CodeOutsideDeployDir, false, func(h *harness) {
			h.fake.c.Labels[labelConfigFiles] += "," + filepath.Join(outside, "compose.yaml")
		}},
		{"compose file in the folder of the socket", both, updater.CodeOutsideDeployDir, false, func(h *harness) {
			h.fake.c.Labels[labelConfigFiles] += "," + filepath.Join(h.deploy, "multicast", "compose.yaml")
		}},
		{"already on", onOnly, updater.CodeAlreadyOn, true, func(h *harness) { h.setProject(true) }},
		{"already off", offOnly, updater.CodeAlreadyOff, true, func(h *harness) {
			h.setProject(false)
			h.fake.companion = nil
		}},
		{"no line", both, updater.CodeComposeFileNotInEnv, false, line("COMPOSE_FILES=")},
		{"no env file", both, updater.CodeComposeFileNotInEnv, false, func(h *harness) {
			if err := os.Remove(h.env); err != nil {
				t.Fatal(err)
			}
		}},
		{"export", both, updater.CodeComposeFileUnsupported, false, line("export COMPOSE_FILE=")},
		{"separator", both, updater.CodeComposeFileUnsupported, false, line("COMPOSE_PATH_SEPARATOR=;\r\nCOMPOSE_FILE=")},
		{"separator in another env file", both, updater.CodeComposeFileUnsupported, false, func(h *harness) {
			h.write("extra.env", "COMPOSE_PATH_SEPARATOR=:\n")
			h.fake.c.Labels[labelEnvFile] = h.env + "," + filepath.Join(h.deploy, "extra.env")
		}},
		{"other file in the line", both, updater.CodeComposeFileMismatch, false, line("COMPOSE_FILE=")},
		{"other order", both, updater.CodeComposeFileMismatch, false, func(h *harness) {
			list := strings.Split(h.fake.c.Labels[labelConfigFiles], ",")
			slices.Reverse(list)
			h.fake.c.Labels[labelConfigFiles] = strings.Join(list, ",")
		}},
		{"same tag and another image", both, updater.CodeEnvDrift, false, func(h *harness) { h.fake.imageID = "sha256:rebuilt" }},
		{"image not there", both, updater.CodeEnvDrift, false, func(h *harness) { h.fake.imageID = "" }},
		{"image not resolved", both, updater.CodeEnvDrift, false, func(h *harness) { h.fake.imageErr = errors.New("exit status 1") }},
		{"running container of that name", onOnly, updater.CodeContainerNameTaken, false, func(h *harness) { h.fake.companion = companionContainer() }},
		{"stopped container of that name", onOnly, updater.CodeContainerNameTaken, false, func(h *harness) { h.fake.companion = &Container{Status: "exited"} }},
		{"compose file missing and no manifest", onOnly, updater.CodeDeployFiles, true, func(h *harness) { h.srv.Close() }},
		{"compose file missing and not in the manifest", onOnly, updater.CodeDeployFiles, true, func(h *harness) {
			h.manifest = `{"version":"1.15.0","image":"` + testImage + `"}`
		}},
		{"compose file missing and another checksum", onOnly, updater.CodeDeployFiles, true, func(h *harness) {
			h.files["/compose.multicast.yaml"] = "services: {evil: {}}\n"
		}},
		{"compose file missing and no release version", onOnly, updater.CodeDeployFiles, true, func(h *harness) {
			h.fake.c.Labels[labelVersion] = "1.15.0-3-gabc1234"
		}},
		{"compose file links outside", onOnly, updater.CodeDeployFiles, false, link("compose.yaml", "compose.multicast.yaml")},
		{"compose file is a dangling link", onOnly, updater.CodeDeployFiles, false, link("missing.yaml", "compose.multicast.yaml")},
		{"folder behind a link", onOnly, updater.CodeDeployFiles, false, link(".", "multicast")},
	} {
		for _, dir := range tc.dirs {
			t.Run(tc.name+" "+string(dir), func(t *testing.T) {
				h := mcHarness(t, dir == updater.CompanionOff)
				ended := time.Now().Add(-time.Hour)
				last := updater.CompanionOrder{Direction: updater.CompanionOff, Phase: updater.CompanionRolledBack, Code: updater.CodeUnhealthy,
					Message: "the last real order", StartedAt: ended, FinishedAt: ended}
				h.writeOrder(last)
				if tc.name == "other file in the line" {
					h.write(".env", strings.Replace(h.readEnv(), "compose.yaml:", "compose.yaml:compose.intel.yaml:", 1))
				}
				tc.setup(h)
				h.start()
				env, _ := os.ReadFile(h.env)
				folder := exists(t, filepath.Join(h.deploy, "multicast"))
				if s := h.status(); tc.quiet != (s.Refusal == "") || (!tc.quiet && (s.Refusal != tc.code || s.RefusalMessage == "")) {
					t.Errorf("status = %+v, want the refusal %s (quiet %v)", s, tc.code, tc.quiet)
				}
				status, o := h.order(dir)
				if status != http.StatusUnprocessableEntity || o.Phase != updater.CompanionFailed || o.Code != tc.code || o.Message == "" ||
					o.Direction != dir || o.FinishedAt.IsZero() {
					t.Fatalf("order = %d %+v, want 422 %s", status, o, tc.code)
				}
				for _, got := range []updater.CompanionOrder{h.ended(), h.status().Order} {
					if got.Message != last.Message || got.Phase != last.Phase || !got.FinishedAt.Equal(ended) {
						t.Errorf("last order = %+v, want the last real one", got)
					}
				}
				if got, _ := os.ReadFile(h.env); string(got) != string(env) {
					t.Errorf(".env = %q", got)
				}
				if got := h.steps(); len(got) != 0 || len(h.fake.rmCont) != 0 {
					t.Errorf("a refusal called compose %q, removed %q", got, h.fake.rmCont)
				}
				if exists(t, filepath.Join(h.deploy, "multicast")) != folder {
					t.Error("a refusal made the folder")
				}
			})
		}
	}
}

// GET /multicast needs the token, asks no release, changes nothing and looks at Docker only once in
// a while.
func TestCompanionStatusIsQuiet(t *testing.T) {
	h := mcHarness(t, false)
	h.start()
	for _, auth := range []string{"", "Bearer wrong"} {
		for path, method := range map[string]string{updater.PathMulticast: http.MethodGet, updater.PathMulticastOn: http.MethodPost, updater.PathMulticastOff: http.MethodPost} {
			if status, _ := h.request(method, path, auth); status != http.StatusUnauthorized {
				t.Errorf("%s %s with %q = %d", method, path, auth, status)
			}
		}
	}
	inspects := 0
	h.fake.inspectFn = func(*fakeDocker) error { inspects++; return nil }
	for range 5 {
		if s := h.status(); s.Refusal != "" || s.Configured {
			t.Errorf("status = %+v", s)
		}
	}
	if inspects != 1 || len(h.fake.calls) != 1 {
		t.Errorf("%d inspects and %d compose calls for 5 requests", inspects, len(h.fake.calls))
	}
	later := time.Now().Add(companionViewFor + time.Second)
	h.u.now = func() time.Time { return later }
	h.status()
	if inspects != 2 {
		t.Errorf("%d inspects after a while, want 2", inspects)
	}
	if n := h.hits.Load(); n != 0 {
		t.Errorf("GET /multicast sent %d requests to the release server", n)
	}
	for _, name := range []string{"multicast", "compose.multicast.yaml", "updater/multicast.json", bakOn} {
		if exists(t, filepath.Join(h.deploy, name)) {
			t.Errorf("GET /multicast made %s", name)
		}
	}
	if h.readEnv() != mcEnvOff {
		t.Error("GET /multicast changed the env file")
	}
}

func TestCompanionComposeFile(t *testing.T) {
	const own = "services:\n  multicast: {mine: true}\n"
	for _, tc := range []struct {
		name    string
		there   string
		setup   func(h *harness)
		want    string
		message string
	}{
		{name: "official and current", there: mcCompose, want: mcCompose},
		{name: "official and outdated", there: mcOldCompose, want: mcCompose},
		{name: "own changes", there: own, want: own, message: "has own changes"},
		{name: "outdated but no manifest", there: mcOldCompose, setup: func(h *harness) { h.srv.Close() }, want: mcOldCompose, message: "used as it is"},
		{name: "outdated but another checksum", there: mcOldCompose, setup: func(h *harness) {
			h.files["/compose.multicast.yaml"] = "services: {evil: {}}\n"
		}, want: mcOldCompose, message: "used as it is"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, false)
			h.write("compose.multicast.yaml", tc.there)
			h.write("compose.multicast.yaml.bak-vor-1.15.0", "by hand")
			if tc.setup != nil {
				tc.setup(h)
			}
			h.start()
			o := h.switchTo(updater.CompanionOn)
			if o.Phase != updater.CompanionDone || !strings.Contains(o.Message, tc.message) || (tc.message == "") != (o.Message == "") {
				t.Errorf("order = %+v", o)
			}
			if got := h.readFile("compose.multicast.yaml"); got != tc.want {
				t.Errorf("compose.multicast.yaml = %q", got)
			}
			if h.readFile("compose.multicast.yaml.bak-vor-1.15.0") != "by hand" {
				t.Error("an existing backup was replaced")
			}
			const backup = "compose.multicast.yaml.bak-vor-1.15.0-2"
			replaced := tc.there != tc.want
			if got := exists(t, filepath.Join(h.deploy, backup)); got != replaced {
				t.Errorf("backup = %v, want %v", got, replaced)
			}
			if replaced && h.readFile(backup) != tc.there {
				t.Error("the backup holds something else")
			}
		})
	}
}

// A development build has no release file: nothing is asked from the release server, and the compose
// file there is used as it is. Its image is a local one without a registry digest.
func TestCompanionDevelopmentBuild(t *testing.T) {
	for _, version := range []string{branchVersion, "1.61.0-12-gabc1234"} {
		for _, dir := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
			t.Run(version+" "+string(dir), func(t *testing.T) {
				h := mcHarness(t, dir == updater.CompanionOff)
				h.fake.c.Labels[labelVersion], h.fake.digests = version, nil
				h.write("compose.multicast.yaml", mcOldCompose) // of an older release: would be replaced
				h.start()
				if o := h.switchTo(dir); o.Phase != updater.CompanionDone || o.Message != "" {
					t.Errorf("order = %+v", o)
				}
				if got := h.readFile("compose.multicast.yaml"); got != mcOldCompose {
					t.Errorf("compose.multicast.yaml = %q", got)
				}
				if n := h.hits.Load(); n != 0 {
					t.Errorf("%d requests to the release server", n)
				}
			})
		}
		t.Run(version+" without the file", func(t *testing.T) {
			h := mcHarness(t, false)
			h.fake.c.Labels[labelVersion] = version
			h.start()
			status, o := h.order(updater.CompanionOn)
			if status != http.StatusUnprocessableEntity || o.Code != updater.CodeDeployFiles ||
				!strings.Contains(o.Message, "is missing, and the running version \""+version+"\" is not a release") {
				t.Errorf("order = %d %+v", status, o)
			}
			if n := h.hits.Load(); n != 0 || h.readEnv() != mcEnvOff || len(h.steps()) != 0 {
				t.Errorf("%d requests, .env = %q, compose calls %q", n, h.readEnv(), h.steps())
			}
		})
	}
}

// An existing folder gets its mode again; what lies in it is left alone.
func TestCompanionFolderThere(t *testing.T) {
	h := mcHarness(t, false)
	dir := filepath.Join(h.deploy, "multicast")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	h.write("multicast/planted", "x")
	h.start()
	if o := h.switchTo(updater.CompanionOn); o.Phase != updater.CompanionDone {
		t.Errorf("order = %+v", o)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder = %v, %v", info, err)
	}
	if h.readFile("multicast/planted") != "x" {
		t.Error("the content of the folder changed")
	}
}

// The companion does not stay up: it goes, the env file comes back, and the server was never
// recreated.
func TestCompanionNotRunning(t *testing.T) {
	play := func(change func(c *Container)) func(h *harness, f *fakeDocker) error {
		return func(h *harness, f *fakeDocker) error {
			h.socket()
			f.companion = companionContainer()
			change(f.companion)
			return nil
		}
	}
	const log = "multicast: no interface eth9"
	for _, tc := range []struct {
		name    string
		up      func(h *harness, f *fakeDocker) error
		message string
		removed int
	}{
		{"restart loop", play(func(c *Container) { c.RestartCount = 1 }), log, 1},
		{"restarting", play(func(c *Container) { c.Restarting = true }), log, 1},
		{"exited", play(func(c *Container) { c.Running, c.Status = false, "exited" }), log, 1},
		{"no socket", func(_ *harness, f *fakeDocker) error {
			f.companion = companionContainer()
			return nil
		}, log, 1},
		{"socket behind a link", func(h *harness, f *fakeDocker) error {
			f.companion = companionContainer()
			target := filepath.Join(h.deploy, "real.sock")
			if err := syscall.Mknod(target, syscall.S_IFSOCK|0o600, 0); err != nil {
				return err
			}
			return os.Symlink(target, filepath.Join(h.deploy, "multicast", "multicast.sock"))
		}, log, 1},
		{"up fails", func(*harness, *fakeDocker) error {
			return newCommandError("compose", errors.New("exit status 1"), []byte("no such image: x"))
		}, "docker compose up of the multicast companion failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, false)
			h.fake.companionUp = func(f *fakeDocker) error { return tc.up(h, f) }
			h.fake.logs = []string{log}
			h.start()
			o := h.switchTo(updater.CompanionOn)
			if o.Phase != updater.CompanionFailed || o.Code != updater.CodeCompanionNotRunning || !strings.Contains(o.Message, tc.message) {
				t.Errorf("order = %+v, want %q in the message", o, tc.message)
			}
			if got := h.readEnv(); got != mcEnvOff {
				t.Errorf(".env = %q", got)
			}
			if h.fake.ups != 0 {
				t.Errorf("the server was recreated: %q", h.steps())
			}
			if h.fake.companion != nil || len(h.fake.rmCont) != tc.removed {
				t.Errorf("companion %v, removed %q", h.fake.companion, h.fake.rmCont)
			}
			if !exists(t, filepath.Join(h.deploy, "compose.multicast.yaml")) || !exists(t, filepath.Join(h.deploy, "multicast")) {
				t.Error("the fetched file or the folder is gone")
			}
		})
	}
}

func TestCompanionProbeFailed(t *testing.T) {
	for _, dir := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
		t.Run(string(dir), func(t *testing.T) {
			h := mcHarness(t, dir == updater.CompanionOff)
			h.fake.probeErr = newCommandError("compose", errors.New("exit status 15"), []byte("yaml: line 3: bad SLOUCHCAT_SMTP_PASSWORD=secret-FAKE"))
			h.start()
			env := h.readEnv()
			o := h.switchTo(dir)
			if o.Phase != updater.CompanionFailed || o.Code != updater.CodeProbeFailed || strings.Contains(o.Message, "yaml: line 3") {
				t.Errorf("order = %+v", o)
			}
			if got := h.readEnv(); got != env {
				t.Errorf(".env = %q", got)
			}
			if got := h.steps(); len(got) != 1 || len(h.fake.rmCont) != 0 {
				t.Errorf("compose calls = %q, removed %q: something was started", got, h.fake.rmCont)
			}
		})
	}
}

// The server fails with the new list: env file, server and companion as before.
func TestCompanionRollback(t *testing.T) {
	unhealthy := func(ups int) func(h *harness) {
		return func(h *harness) {
			h.fake.afterUp = func(f *fakeDocker, n int) {
				f.c.Health = "healthy"
				if n <= ups {
					f.c.Health = "unhealthy"
				}
			}
		}
	}
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		phase updater.CompanionPhase
		code  updater.Code
		stays bool // the server never left the old list and is healthy: it is not recreated again
	}{
		{"unhealthy", unhealthy(1), updater.CompanionRolledBack, updater.CodeUnhealthy, false},
		{"crash loop", func(h *harness) {
			h.fake.afterUp = func(f *fakeDocker, n int) {
				f.c.Running, f.c.RestartCount = true, 0
				if n == 1 {
					f.c.Running, f.c.RestartCount = false, maxRestarts
				}
			}
		}, updater.CompanionRolledBack, updater.CodeUnhealthy, false},
		{"up fails", func(h *harness) { h.fake.upErrs = []error{errors.New("exit status 1")} }, updater.CompanionRolledBack, updater.CodeCommandFailed, true},
		{"server not recreated", func(h *harness) {
			old := h.fake.c.Labels
			h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Labels = old }
		}, updater.CompanionRolledBack, updater.CodeUnhealthy, true},
		{"both unhealthy", unhealthy(2), updater.CompanionFailed, updater.CodeRollbackFailed, false},
		{"both ups fail", func(h *harness) {
			h.fake.upErr = errors.New("exit status 1")
			h.fake.inspectFn = func(f *fakeDocker) error {
				if c := f.calls; len(c) > 0 && slices.Contains(c[len(c)-1], "up") {
					f.c.Health = "unhealthy" // the failed up took the server down
				}
				return nil
			}
		}, updater.CompanionFailed, updater.CodeRollbackFailed, false},
	} {
		for _, dir := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
			t.Run(tc.name+" "+string(dir), func(t *testing.T) {
				h := mcHarness(t, dir == updater.CompanionOff)
				tc.setup(h)
				h.start()
				env, list := h.readEnv(), listOff
				if (dir == updater.CompanionOff) != tc.stays {
					list = listOn
				}
				o := h.switchTo(dir)
				if o.Phase != tc.phase || o.Code != tc.code || o.Message == "" {
					t.Errorf("order = %+v, want %s %s", o, tc.phase, tc.code)
				}
				if got := h.readEnv(); got != env {
					t.Errorf(".env = %q", got)
				}
				if got := h.steps(); got[len(got)-1] != "up slouchcat "+list {
					t.Errorf("compose calls = %q, want the list %q last", got, list)
				}
				if on := h.fake.companion != nil; on != (dir == updater.CompanionOff) {
					t.Errorf("companion runs: %v", on)
				}
			})
		}
	}
}

// Switching off when the companion cannot be removed: the server already runs without it.
func TestCompanionNotRemoved(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *fakeDocker)
		phase updater.CompanionPhase
		code  updater.Code
		text  string
	}{
		{"docker fails", func(f *fakeDocker) { f.rmContErr = errors.New("daemon is busy") },
			updater.CompanionFailed, updater.CodeCommandFailed, "daemon is busy"},
		{"foreign container", func(f *fakeDocker) { f.companion.Labels = map[string]string{labelProject: "iptv"} },
			updater.CompanionFailed, updater.CodeCommandFailed, "does not belong"},
		{"already gone", func(f *fakeDocker) { f.companion = nil }, updater.CompanionDone, "", ""},
		{"gone in between", func(f *fakeDocker) {
			f.rmContErr = newCommandError("container", errors.New("exit status 1"), []byte("Error response from daemon: No such container: slouchcat-multicast"))
		}, updater.CompanionDone, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, true)
			tc.setup(h.fake)
			h.start()
			if o := h.switchTo(updater.CompanionOff); o.Phase != tc.phase || o.Code != tc.code || !strings.Contains(o.Message, tc.text) {
				t.Errorf("order = %+v", o)
			}
			if got := h.readEnv(); got != mcEnvOff {
				t.Errorf(".env = %q", got)
			}
			if tc.name == "foreign container" && (h.fake.companion == nil || len(h.fake.rmCont) != 0) {
				t.Error("a foreign container was removed")
			}
		})
	}
}

// Every line of the table in concept 33 section 4.2. No comma in a name (see TestStartEndsInterruptedInstall).
func TestCompanionInterrupted(t *testing.T) {
	const on, off = updater.CompanionOn, updater.CompanionOff
	started := func(h *harness) { h.fake.companion = companionContainer() }
	down := func(status string) func(h *harness) {
		return func(h *harness) {
			h.fake.c.Running, h.fake.c.Status, h.fake.c.Health = false, status, ""
			h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Running, f.c.Status, f.c.Health = true, "running", "healthy" }
		}
	}
	rebuilt := func(h *harness) { h.fake.imageID = "sha256:rebuilt" }
	both := func(setups ...func(h *harness)) func(h *harness) {
		return func(h *harness) {
			for _, f := range setups {
				f(h)
			}
		}
	}
	for _, tc := range []struct {
		name    string
		dir     updater.CompanionDirection
		phase   updater.CompanionPhase
		rolling bool
		env     string // .env at the start
		applied bool   // the server runs with the new list
		setup   func(h *harness)

		want    updater.CompanionPhase
		code    updater.Code
		wantEnv string
		steps   []string
		removed bool // the companion was removed
		runs    bool // the companion runs at the end
	}{
		{name: "checking", dir: on, phase: updater.CompanionChecking, env: mcEnvOff,
			want: updater.CompanionFailed, code: updater.CodeInterrupted, wantEnv: mcEnvOff},
		{name: "preparing: env written", dir: on, phase: updater.CompanionPreparing, env: mcEnvOn,
			want: updater.CompanionFailed, code: updater.CodeInterrupted, wantEnv: mcEnvOff},
		{name: "preparing: env not written yet", dir: on, phase: updater.CompanionPreparing, env: mcEnvOff,
			want: updater.CompanionFailed, code: updater.CodeInterrupted, wantEnv: mcEnvOff},
		{name: "preparing off", dir: off, phase: updater.CompanionPreparing, env: mcEnvOff,
			want: updater.CompanionFailed, code: updater.CodeInterrupted, wantEnv: mcEnvOn, runs: true},
		{name: "starting", dir: on, phase: updater.CompanionStarting, env: mcEnvOn, setup: started,
			want: updater.CompanionFailed, code: updater.CodeInterrupted, wantEnv: mcEnvOff, removed: true},
		{name: "starting: no container yet", dir: on, phase: updater.CompanionStarting, env: mcEnvOn,
			want: updater.CompanionFailed, code: updater.CodeInterrupted, wantEnv: mcEnvOff},
		{name: "restarting: new list", dir: on, phase: updater.CompanionRestarting, env: mcEnvOn, applied: true,
			want: updater.CompanionDone, wantEnv: mcEnvOn, runs: true},
		{name: "restarting: old list", dir: on, phase: updater.CompanionRestarting, env: mcEnvOn, setup: started,
			want: updater.CompanionRolledBack, code: updater.CodeInterrupted, wantEnv: mcEnvOff, removed: true},
		{name: "restarting: old list and server down", dir: on, phase: updater.CompanionRestarting, env: mcEnvOn, setup: both(started, down("exited")),
			want: updater.CompanionRolledBack, code: updater.CodeInterrupted, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
		{name: "restarting: old list and server down with another image", dir: on, phase: updater.CompanionRestarting, env: mcEnvOn,
			setup: both(started, down("exited"), rebuilt),
			want:  updater.CompanionFailed, code: updater.CodeEnvDrift, wantEnv: mcEnvOff, removed: true},
		{name: "restarting: new list and never started", dir: on, phase: updater.CompanionRestarting, env: mcEnvOn, applied: true, setup: down("created"),
			want: updater.CompanionDone, wantEnv: mcEnvOn, steps: []string{"up slouchcat " + listOn}, runs: true},
		{name: "restarting: new list and never started with another image", dir: on, phase: updater.CompanionRestarting, env: mcEnvOn, applied: true,
			setup: both(down("created"), rebuilt),
			want:  updater.CompanionFailed, code: updater.CodeEnvDrift, wantEnv: mcEnvOn, runs: true},
		{name: "waiting off: new list and exited", dir: off, phase: updater.CompanionWaiting, env: mcEnvOff, applied: true, setup: both(started, down("exited")),
			want: updater.CompanionDone, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
		{name: "waiting: new list", dir: on, phase: updater.CompanionWaiting, env: mcEnvOn, applied: true,
			want: updater.CompanionDone, wantEnv: mcEnvOn, runs: true},
		{name: "waiting: new list and server unhealthy", dir: on, phase: updater.CompanionWaiting, env: mcEnvOn, applied: true, setup: func(h *harness) {
			h.fake.c.Health = "unhealthy"
			h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Health = "healthy" }
		}, want: updater.CompanionRolledBack, code: updater.CodeUnhealthy, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
		{name: "waiting: new list and companion down", dir: on, phase: updater.CompanionWaiting, env: mcEnvOn, applied: true,
			setup: func(h *harness) { h.fake.companion.RestartCount = 7 },
			want:  updater.CompanionRolledBack, code: updater.CodeCompanionNotRunning, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
		{name: "waiting off: new list", dir: off, phase: updater.CompanionWaiting, env: mcEnvOff, applied: true, setup: started,
			want: updater.CompanionDone, wantEnv: mcEnvOff, removed: true},
		{name: "restarting off: old list", dir: off, phase: updater.CompanionRestarting, env: mcEnvOff,
			want: updater.CompanionRolledBack, code: updater.CodeInterrupted, wantEnv: mcEnvOn, runs: true},
		{name: "removing", dir: off, phase: updater.CompanionRemoving, env: mcEnvOff, applied: true, setup: started,
			want: updater.CompanionDone, wantEnv: mcEnvOff, removed: true},
		{name: "removing: already gone", dir: off, phase: updater.CompanionRemoving, env: mcEnvOff, applied: true,
			want: updater.CompanionDone, wantEnv: mcEnvOff},
		{name: "rolling back: env and server new", dir: on, phase: updater.CompanionWaiting, rolling: true, env: mcEnvOn, applied: true,
			want: updater.CompanionRolledBack, code: updater.CodeUnhealthy, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
		{name: "rolling back: env old and server new", dir: on, phase: updater.CompanionWaiting, rolling: true, env: mcEnvOff, applied: true,
			want: updater.CompanionRolledBack, code: updater.CodeUnhealthy, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
		{name: "rolling back: all but the companion", dir: on, phase: updater.CompanionRestarting, rolling: true, env: mcEnvOff, setup: started,
			want: updater.CompanionRolledBack, code: updater.CodeUnhealthy, wantEnv: mcEnvOff, removed: true},
		{name: "rolling back: server new with another image", dir: on, phase: updater.CompanionWaiting, rolling: true, env: mcEnvOn, applied: true,
			setup: both(down("exited"), rebuilt),
			want:  updater.CompanionFailed, code: updater.CodeEnvDrift, wantEnv: mcEnvOn, runs: true},
		{name: "rolling back off", dir: off, phase: updater.CompanionWaiting, rolling: true, env: mcEnvOff, applied: true, setup: started,
			want: updater.CompanionRolledBack, code: updater.CodeUnhealthy, wantEnv: mcEnvOn, steps: []string{"up slouchcat " + listOn}, runs: true},
		{name: "rolling back: the old one does not come up", dir: on, phase: updater.CompanionWaiting, rolling: true, env: mcEnvOn, applied: true,
			setup: func(h *harness) { h.fake.upErr = errors.New("exit status 1") },
			want:  updater.CompanionFailed, code: updater.CodeRollbackFailed, wantEnv: mcEnvOff, steps: []string{"up slouchcat " + listOff}, removed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The server runs with the companion when switching on is applied or switching off is not.
			h := mcHarness(t, tc.applied == (tc.dir == on))
			h.write(".env", tc.env)
			before, bak := mcEnvOff, bakOn+"-2"
			if tc.dir == off {
				before, bak = mcEnvOn, bakOff+"-2"
			}
			h.write(bak, before)
			o := updater.CompanionOrder{Direction: tc.dir, Phase: tc.phase, RollingBack: tc.rolling, StartedAt: time.Now()}
			h.writeMark(o.Direction, o.StartedAt)
			if tc.phase != updater.CompanionChecking {
				o.EnvBackup = bak
			}
			h.writeOrder(o)
			if tc.setup != nil {
				tc.setup(h)
			}
			h.start()
			got := h.ended()
			if got.Phase != tc.want || got.Code != tc.code || got.Direction != tc.dir || (got.Message == "") != (tc.want == updater.CompanionDone) {
				t.Errorf("order = %+v, want %s %q", got, tc.want, tc.code)
			}
			// Every env_drift of the table leaves a server that does not run.
			if strings.Contains(got.Message, "then run docker compose up -d") != (tc.code == updater.CodeEnvDrift) {
				t.Errorf("message = %q", got.Message)
			}
			if env := h.readEnv(); env != tc.wantEnv {
				t.Errorf(".env = %q", env)
			}
			if steps := h.steps(); !slices.Equal(steps, tc.steps) {
				t.Errorf("compose calls = %q, want %q", steps, tc.steps)
			}
			if (len(h.fake.rmCont) == 1) != tc.removed || (h.fake.companion != nil) != tc.runs {
				t.Errorf("removed %q, companion %v", h.fake.rmCont, h.fake.companion)
			}
			// An ended order stays as it is at the next start.
			h.start()
			h.u.wg.Wait()
			if again := h.diskOrder(); !again.FinishedAt.Equal(got.FinishedAt) {
				t.Errorf("a second start changed the order: %+v", again)
			}
		})
	}
}

// What multicast.json says is not trusted: a backup name that does not fit is dropped, a phase the
// labels of the server contradict changes nothing, and an unknown order counts as none.
func TestCompanionForgedOrder(t *testing.T) {
	const failed, check = updater.CompanionFailed, "check COMPOSE_FILE"
	backup := func(name string) updater.CompanionOrder {
		return updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionPreparing, EnvBackup: name}
	}
	for _, tc := range []struct {
		name    string
		on      bool // the server runs with the companion
		order   updater.CompanionOrder
		plant   func(h *harness)
		want    updater.CompanionPhase
		wantEnv string
		message string
	}{
		{"path", false, backup("../" + bakOn), nil, failed, mcEnvOn, check},
		{"absolute path", false, backup("/etc/passwd"), nil, failed, mcEnvOn, check},
		{"backup of an install", false, backup(".env.bak-vor-1.15.0"), nil, failed, mcEnvOn, check},
		{"backup of the other direction", false, backup(bakOff), nil, failed, mcEnvOn, check},
		{"no name", false, backup(""), nil, failed, mcEnvOn, check},
		{"backup not there", false, backup(bakOn + "-9"), nil, failed, mcEnvOn, check},
		{"link", false, backup(bakOn + "-2"), func(h *harness) {
			if err := os.Symlink(bakOn, filepath.Join(h.deploy, bakOn+"-2")); err != nil {
				t.Fatal(err)
			}
		}, failed, mcEnvOn, check},
		{"backup with another list", false, backup(bakOn + "-2"), func(h *harness) { h.write(bakOn+"-2", "COMPOSE_FILE=compose.yaml\n") }, failed, mcEnvOn, check},
		// Only the list comes from the backup: an old one does not bring back an old version.
		{"old backup", false, backup(bakOn + "-2"), func(h *harness) {
			h.write(bakOn+"-2", strings.Replace(mcEnvOff, "1.15.0", "1.0.0", 1))
		}, failed, mcEnvOff, "the server was not touched"},
		{"starting while the companion is configured", true,
			updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionStarting, EnvBackup: bakOn}, nil, failed, mcEnvOn, "nothing was changed"},
		{"removing while the companion is configured", true,
			updater.CompanionOrder{Direction: updater.CompanionOff, Phase: updater.CompanionRemoving}, nil, failed, mcEnvOn, "nothing was changed"},
		{"unhealthy and no way back", true,
			updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionWaiting, EnvBackup: "x"},
			func(h *harness) { h.fake.c.Health = "unhealthy" }, failed, mcEnvOn, check},
		{"unknown phase", true, updater.CompanionOrder{Direction: updater.CompanionOn, Phase: "exploding"}, nil, updater.CompanionIdle, mcEnvOn, ""},
		{"unknown direction", true, updater.CompanionOrder{Direction: "sideways", Phase: updater.CompanionStarting}, nil, updater.CompanionIdle, mcEnvOn, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, tc.on)
			h.write(".env", mcEnvOn)
			h.write(bakOn, mcEnvOff)
			h.write(bakOff, mcEnvOn)
			h.write(".env.bak-vor-1.15.0", mcEnvOff)
			if tc.plant != nil {
				tc.plant(h)
			}
			h.writeOrder(tc.order)
			h.start()
			h.u.wg.Wait()
			if got := h.status().Order; got.Phase != tc.want || !strings.Contains(got.Message, tc.message) {
				t.Errorf("order = %+v, want %s with %q", got, tc.want, tc.message)
			}
			if env := h.readEnv(); env != tc.wantEnv {
				t.Errorf(".env = %q", env)
			}
			if len(h.fake.rmCont) != 0 || len(h.steps()) != 0 {
				t.Errorf("removed %q, compose calls %q", h.fake.rmCont, h.steps())
			}
		})
	}
}

// A SIGTERM while the server starts keeps the phase; the next start carries the order through, and
// meanwhile neither an install nor a self-update begins.
func TestCompanionShutdown(t *testing.T) {
	h := mcHarness(t, false)
	h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Health = "starting" }
	h.wait = time.Minute
	h.start()
	if status, _ := h.order(updater.CompanionOn); status != http.StatusAccepted {
		t.Fatalf("order = %d", status)
	}
	h.waitOrder(updater.CompanionWaiting)
	h.stop()
	if !h.u.drain(5 * time.Second) {
		t.Fatal("the order did not stop")
	}
	if o := h.diskOrder(); o.Phase != updater.CompanionWaiting || o.RollingBack || h.readEnv() != mcEnvOn {
		t.Errorf("multicast.json = %+v, .env = %q", o, h.readEnv())
	}
	h.start()
	if status, s := h.install(); status != http.StatusConflict || s.Code != updater.CodeBusy {
		t.Errorf("install during the resumed order = %d %+v", status, s)
	}
	if h.u.beginSelf() {
		t.Error("a self-update began during the resumed order")
	}
	h.fake.mu.Lock()
	h.fake.c.Health = "healthy"
	h.fake.mu.Unlock()
	h.u.wg.Wait()
	if o := h.diskOrder(); o.Phase != updater.CompanionDone {
		t.Errorf("order = %+v", o)
	}
}

// Installs, self-updates and orders keep each other out, in both directions; the pause after an
// order holds back only the next order.
func TestCompanionExclusion(t *testing.T) {
	refused := func(t *testing.T, h *harness, dir updater.CompanionDirection) {
		t.Helper()
		if status, o := h.order(dir); status != http.StatusConflict || o.Code != updater.CodeBusy || o.Message == "" {
			t.Errorf("order %s = %d %+v, want 409 busy", dir, status, o)
		}
		if s := h.status(); s.Refusal != updater.CodeBusy || s.Order.Code != "" {
			t.Errorf("status = %+v, want busy", s)
		}
	}
	t.Run("during an order", func(t *testing.T) {
		h := mcHarness(t, false)
		h.fake.probeGate = make(chan struct{})
		h.start()
		if status, _ := h.order(updater.CompanionOn); status != http.StatusAccepted {
			t.Fatalf("order = %d", status)
		}
		if status, s := h.install(); status != http.StatusConflict || s.Code != updater.CodeBusy {
			t.Errorf("install = %d %+v", status, s)
		}
		if h.u.beginSelf() {
			t.Error("a self-update began")
		}
		refused(t, h, updater.CompanionOn)
		refused(t, h, updater.CompanionOff)
		close(h.fake.probeGate)
		if o := h.ended(); o.Phase != updater.CompanionDone {
			t.Errorf("order = %+v", o)
		}
	})
	t.Run("during an install", func(t *testing.T) {
		h := mcHarness(t, false)
		h.manifest = `{"version":"1.16.0","image":"` + testImage + `"}`
		h.fake.pullGate = make(chan struct{})
		h.start()
		if status, _ := h.install(); status != http.StatusAccepted {
			t.Fatalf("install = %d", status)
		}
		refused(t, h, updater.CompanionOn)
		close(h.fake.pullGate)
		h.u.wg.Wait()
	})
	t.Run("during a self-update", func(t *testing.T) {
		h := mcHarness(t, false)
		h.start()
		if !h.u.beginSelf() {
			t.Fatal("beginSelf")
		}
		refused(t, h, updater.CompanionOn)
		h.u.endSelf(true)
		refused(t, h, updater.CompanionOn)
	})
	t.Run("while the helper runs", func(t *testing.T) {
		h := mcHarness(t, false)
		h.fake.helper = &Container{Running: true, Status: "running"}
		h.start()
		refused(t, h, updater.CompanionOn)
	})
	t.Run("pause", func(t *testing.T) {
		h := mcHarness(t, false)
		h.start()
		h.switchTo(updater.CompanionOn)
		refused(t, h, updater.CompanionOff)
		if o := h.diskOrder(); o.Phase != updater.CompanionDone || o.Code != "" {
			t.Errorf("multicast.json = %+v, want the done order as it was", o)
		}
		h.start() // the pause survives a restart
		refused(t, h, updater.CompanionOff)
		if status, s := h.install(); status != http.StatusUnprocessableEntity || s.Code != updater.CodeNotNewer {
			t.Errorf("install in the pause = %d %+v, want its own checks to answer", status, s)
		}
		later := time.Now().Add(updater.CompanionPause + time.Second)
		h.u.now = func() time.Time { return later }
		if s := h.status(); !s.Configured || s.Refusal != "" {
			t.Errorf("status after the pause = %+v", s)
		}
		if status, _ := h.order(updater.CompanionOff); status != http.StatusAccepted {
			t.Errorf("order after the pause = %d", status)
		}
		h.u.wg.Wait()
	})
}

// An order leaves the three youngest backups of each of its two patterns, by time, and touches
// no other.
func TestCompanionBackupsTidied(t *testing.T) {
	h := mcHarness(t, false)
	others := []string{".env.bak-vor-1.15.0", ".env.bak-vor-updater-1.15.0", bakOn + "-old", ".env.bak-vor-multicast", "x" + bakOn}
	for i, name := range slices.Concat([]string{bakOn + "-5", bakOn + "-2", bakOn + "-3", bakOn + "-4", bakOff, bakOff + "-2", bakOff + "-3", bakOff + "-9"}, others) {
		h.write(name, name)
		at := time.Now().Add(-24*time.Hour + time.Duration(i)*time.Minute)
		if err := os.Chtimes(filepath.Join(h.deploy, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	h.start()
	if o := h.switchTo(updater.CompanionOn); o.Phase != updater.CompanionDone || o.EnvBackup != bakOn {
		t.Errorf("order = %+v", o)
	}
	entries, err := os.ReadDir(h.deploy)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if strings.Contains(e.Name(), ".env.bak-vor-") {
			got = append(got, e.Name())
		}
	}
	want := slices.Concat([]string{bakOn, bakOn + "-3", bakOn + "-4", bakOff + "-2", bakOff + "-3", bakOff + "-9"}, others)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("backups = %q\nwant %q", got, want)
	}
}

// A failed or rolled back order leaves no copy of the env file of its own when the old list is back,
// and at most three of its pattern in any case.
func TestCompanionBackupsAfterFailure(t *testing.T) {
	const foreign = "COMPOSE_FILE=compose.yaml\n"
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		phase updater.CompanionPhase
		env   string
		own   bool // its backup stays
	}{
		{"probe failed", func(h *harness) { h.fake.probeErr = errors.New("exit status 1") }, updater.CompanionFailed, mcEnvOff, false},
		{"rolled back", func(h *harness) { h.fake.upErrs = []error{errors.New("exit status 1")} }, updater.CompanionRolledBack, mcEnvOff, false},
		{"list changed meanwhile", func(h *harness) {
			h.fake.companionUp = func(*fakeDocker) error {
				h.write(".env", foreign)
				return errors.New("exit status 1")
			}
		}, updater.CompanionFailed, foreign, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, false)
			for i, n := range []string{"", "-2", "-3", "-4"} {
				h.write(bakOn+n, "x")
				at := time.Now().Add(time.Duration(i-10) * time.Minute)
				if err := os.Chtimes(filepath.Join(h.deploy, bakOn+n), at, at); err != nil {
					t.Fatal(err)
				}
			}
			tc.setup(h)
			h.start()
			o := h.switchTo(updater.CompanionOn)
			want, name := []string{"-2", "-3", "-4"}, ""
			if tc.own {
				want, name = []string{"-3", "-4", "-5"}, bakOn+"-5"
			}
			if o.Phase != tc.phase || o.EnvBackup != name || strings.Contains(o.Message, "check COMPOSE_FILE") != tc.own {
				t.Errorf("order = %+v, want the backup %q", o, name)
			}
			if got := h.readEnv(); got != tc.env {
				t.Errorf(".env = %q", got)
			}
			var got []string
			for _, n := range []string{"", "-2", "-3", "-4", "-5"} {
				if exists(t, filepath.Join(h.deploy, bakOn+n)) {
					got = append(got, n)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("backups = %q, want %q", got, want)
			}
		})
	}
}

// The way back changes only COMPOSE_FILE: what someone wrote to the env file meanwhile stays.
func TestCompanionKeepsEnvEdits(t *testing.T) {
	edit := func(h *harness) { h.write(".env", strings.Replace(h.readEnv(), "PUID=1000", "PUID=1234", 1)) }
	for name, setup := range map[string]func(h *harness){
		"companion down": func(h *harness) {
			h.fake.companionUp = func(*fakeDocker) error {
				edit(h)
				return errors.New("exit status 1")
			}
		},
		"server unhealthy": func(h *harness) {
			h.fake.afterUp = func(f *fakeDocker, n int) {
				f.c.Health = "healthy"
				if n == 1 {
					edit(h)
					f.c.Health = "unhealthy"
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := mcHarness(t, false)
			setup(h)
			h.start()
			if o := h.switchTo(updater.CompanionOn); o.Phase == updater.CompanionDone {
				t.Errorf("order = %+v", o)
			}
			if got, want := h.readEnv(), strings.Replace(mcEnvOff, "PUID=1000", "PUID=1234", 1); got != want {
				t.Errorf(".env = %q, want %q", got, want)
			}
		})
	}
}

// The machine went down while compose recreated the server: there is no container slouchcat any more.
// It comes back with the old list; the project comes from the updater's own container, whose list of
// compose files does not count.
func TestCompanionServerGone(t *testing.T) {
	const on, off = updater.CompanionOn, updater.CompanionOff
	missing := newCommandError("container", errors.New("exit status 1"), []byte("Error response from daemon: No such container: slouchcat"))
	began := time.Now()
	noMark := func(h *harness) {
		if err := os.Remove(filepath.Join(h.deploy, companionMark)); err != nil {
			t.Fatal(err)
		}
	}
	setLabel := func(key, value string) func(h *harness) {
		return func(h *harness) { h.fake.self.Labels[key] = value }
	}
	for _, tc := range []struct {
		name  string
		order updater.CompanionOrder
		env   string
		setup func(h *harness)

		want    updater.CompanionPhase
		code    updater.Code
		wantEnv string
		steps   []string
		message string
	}{
		{"on", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn, nil,
			updater.CompanionRolledBack, updater.CodeInterrupted, mcEnvOff, []string{"up slouchcat " + listOff}, "was gone"},
		{"off", updater.CompanionOrder{Direction: off, Phase: updater.CompanionWaiting, EnvBackup: bakOff}, mcEnvOff, nil,
			updater.CompanionRolledBack, updater.CodeInterrupted, mcEnvOn, []string{"up slouchcat " + listOn}, "was gone"},
		{"rolling back with the old env", updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, RollingBack: true, EnvBackup: bakOn}, mcEnvOff, nil,
			updater.CompanionRolledBack, updater.CodeInterrupted, mcEnvOff, []string{"up slouchcat " + listOff}, "was gone"},
		// The mark tells the image the server had; without it bringing the server back comes first. The
		// companion does not count: it may still run the image of an older release.
		{"companion of an older image", updater.CompanionOrder{Direction: off, Phase: updater.CompanionRestarting, EnvBackup: bakOff}, mcEnvOff,
			func(h *harness) { h.fake.companion.ImageID = "sha256:old" },
			updater.CompanionRolledBack, updater.CodeInterrupted, mcEnvOn, []string{"up slouchcat " + listOn}, "was gone"},
		{"on with another image", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) { h.fake.imageID = "sha256:rebuilt" },
			updater.CompanionFailed, updater.CodeEnvDrift, mcEnvOff, nil, "then run docker compose up -d"},
		{"off with another image", updater.CompanionOrder{Direction: off, Phase: updater.CompanionRestarting, EnvBackup: bakOff}, mcEnvOff,
			func(h *harness) { h.fake.imageID = "sha256:rebuilt" },
			updater.CompanionFailed, updater.CodeEnvDrift, mcEnvOn, nil, "then run docker compose up -d"},
		{"another image and none in the mark", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) {
				h.fake.imageID = "sha256:rebuilt"
				if err := updater.WriteJSON(filepath.Join(h.deploy, companionMark), restartMark{Direction: on, StartedAt: began}, 0o600); err != nil {
					t.Fatal(err)
				}
			},
			updater.CompanionRolledBack, updater.CodeInterrupted, mcEnvOff, []string{"up slouchcat " + listOff}, "was gone"},
		// Without the mark of this very order nothing starts: the server can write multicast.json.
		{"no mark", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			noMark,
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "then run docker compose up -d"},
		{"no mark and rolling back", updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, RollingBack: true, EnvBackup: bakOn}, mcEnvOn,
			noMark,
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "then run docker compose up -d"},
		{"mark of the other direction", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) { h.writeMark(off, began) },
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "then run docker compose up -d"},
		{"mark of another order", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) { h.writeMark(on, began.Add(-time.Second)) },
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "then run docker compose up -d"},
		{"mark behind a link", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) {
				path := filepath.Join(h.deploy, companionMark)
				if err := errors.Join(os.Rename(path, path+"-real"), os.Symlink(path+"-real", path)); err != nil {
					t.Fatal(err)
				}
			},
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "then run docker compose up -d"},
		{"before the restart", updater.CompanionOrder{Direction: on, Phase: updater.CompanionStarting, EnvBackup: bakOn}, mcEnvOn, nil,
			updater.CompanionFailed, updater.CodeInterrupted, mcEnvOn, nil, "then run docker compose up -d"},
		{"no updater container", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) { h.fake.self = nil },
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "check the server"},
		{"no project", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			setLabel(labelProject, ""),
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "check the server"},
		{"folder outside", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			setLabel(labelWorkingDir, "/opt"),
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "lies outside"},
		{"env file outside", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			setLabel(labelEnvFile, "/etc/environment"),
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "lies outside"},
		{"forged backup", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: "../" + bakOn}, mcEnvOn, nil,
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "not started again"},
		{"list without the updater", updater.CompanionOrder{Direction: off, Phase: updater.CompanionRestarting}, "COMPOSE_FILE=compose.yaml:compose.multicast.yaml\n", nil,
			updater.CompanionFailed, updater.CodeRollbackFailed, "COMPOSE_FILE=compose.yaml:compose.multicast.yaml\n", nil, "does not name compose.updater.yaml"},
		{"compose file missing", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) {
				if err := os.Remove(filepath.Join(h.deploy, "compose.yaml")); err != nil {
					t.Fatal(err)
				}
			},
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "compose.yaml is not there"},
		{"compose file behind a link", updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, mcEnvOn,
			func(h *harness) {
				path := filepath.Join(h.deploy, "compose.yaml")
				if err := errors.Join(os.Remove(path), os.Symlink("/etc/hostname", path)); err != nil {
					t.Fatal(err)
				}
			},
			updater.CompanionFailed, updater.CodeRollbackFailed, mcEnvOn, nil, "lies outside"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, true)
			h.write(".env", tc.env)
			h.write(bakOn, mcEnvOff)
			h.write(bakOff, mcEnvOn)
			h.fake.self = &Container{Running: true, Status: "running", Labels: map[string]string{
				labelProject: "slouchcat", labelWorkingDir: h.deploy, labelEnvFile: h.env,
				labelConfigFiles: filepath.Join(h.deploy, "compose.intel.yaml"), // of an older day
			}}
			h.fake.inspectFn = func(f *fakeDocker) error {
				if f.ups == 0 {
					return missing
				}
				return nil
			}
			h.writeMark(tc.order.Direction, began)
			if tc.setup != nil {
				tc.setup(h)
			}
			tc.order.StartedAt = began
			h.writeOrder(tc.order)
			h.start()
			o := h.ended()
			if o.Phase != tc.want || o.Code != tc.code || !strings.Contains(o.Message, tc.message) {
				t.Errorf("order = %+v, want %s %s with %q", o, tc.want, tc.code, tc.message)
			}
			if got := h.readEnv(); got != tc.wantEnv {
				t.Errorf(".env = %q", got)
			}
			if got := h.steps(); !slices.Equal(got, tc.steps) {
				t.Errorf("compose calls = %q, want %q", got, tc.steps)
			}
			removed := (tc.want == updater.CompanionRolledBack || tc.code == updater.CodeEnvDrift) && tc.order.Direction == on
			if (h.fake.companion == nil) != removed {
				t.Errorf("companion = %v, removed %q", h.fake.companion, h.fake.rmCont)
			}
		})
	}
}

// The same in a running order: compose removed the old container and could not make the new one.
func TestCompanionUpLosesServer(t *testing.T) {
	for _, dir := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
		for _, drift := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s drift %v", dir, drift), func(t *testing.T) {
				h := mcHarness(t, dir == updater.CompanionOff)
				env, list := h.readEnv(), listOff
				if dir == updater.CompanionOff {
					h.fake.companion.ImageID, list = "sha256:old", listOn
				}
				h.fake.upErrs = []error{errors.New("exit status 1")}
				h.fake.inspectFn = func(f *fakeDocker) error {
					if f.ups > 0 || len(f.upErrs) > 0 {
						return nil // brought back, or not touched yet
					}
					if drift {
						f.imageID = "sha256:rebuilt"
					}
					return errors.New("no such container")
				}
				h.start()
				o := h.switchTo(dir)
				got := h.steps()
				if h.readEnv() != env {
					t.Errorf(".env = %q", h.readEnv())
				}
				if drift {
					if o.Phase != updater.CompanionFailed || o.Code != updater.CodeEnvDrift || h.fake.ups != 0 {
						t.Errorf("order = %+v, compose calls %q", o, got)
					}
					return
				}
				if o.Phase != updater.CompanionRolledBack || o.Code != updater.CodeCommandFailed || got[len(got)-1] != "up slouchcat "+list {
					t.Errorf("order = %+v, compose calls %q", o, got)
				}
			})
		}
	}
}

// writeMark writes the mark an order leaves in the deploy folder before it recreates the server.
func (h *harness) writeMark(dir updater.CompanionDirection, began time.Time) {
	h.t.Helper()
	if err := updater.WriteJSON(filepath.Join(h.deploy, companionMark), restartMark{Direction: dir, StartedAt: began, ImageID: "sha256:img"}, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// The mark lies there at every up of the server, on the way back and after a resume too, and belongs
// to the order; a link in its place is replaced, not followed. ended checks that it goes.
func TestCompanionMark(t *testing.T) {
	const on, off = updater.CompanionOn, updater.CompanionOff
	for _, tc := range []struct {
		name string
		dir  updater.CompanionDirection
		fail bool // the server comes up only at the second up
		down bool // resumed with a server that was made but never started
		old  bool // resumed with the old list on it
		ups  int
	}{
		{"on", on, false, false, false, 1},
		{"off", off, false, false, false, 1},
		{"way back", on, true, false, false, 2},
		{"resumed", on, false, true, false, 1},
		{"resumed and back", on, true, true, false, 2},
		{"resumed on the way back", on, false, true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, (tc.down && !tc.old) || tc.dir == off)
			target, path := filepath.Join(h.deploy, "target"), filepath.Join(h.deploy, companionMark)
			h.write("target", "x")
			if !tc.down {
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			h.fake.afterUp = func(f *fakeDocker, n int) {
				f.c.Running, f.c.Status, f.c.Health = true, "running", "healthy"
				if tc.fail && n == 1 {
					f.c.Health = "unhealthy"
				}
				var m restartMark
				info, err := os.Lstat(path)
				if err != nil || info.Mode() != 0o600 {
					t.Errorf("mark at up %d = %v, %v", n, info, err)
					return
				}
				if err := updater.ReadJSON(path, &m); err != nil {
					t.Error(err)
				}
				if o := h.diskOrder(); m.Direction != tc.dir || m.ImageID != "sha256:img" || m.StartedAt.IsZero() || !m.StartedAt.Equal(o.StartedAt) {
					t.Errorf("mark at up %d = %+v, order %+v", n, m, o)
				}
			}
			if tc.down {
				h.write(bakOn, mcEnvOff)
				h.fake.c.Running, h.fake.c.Status, h.fake.c.Health = false, "created", ""
				o := updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn, StartedAt: time.Now()}
				h.writeMark(o.Direction, o.StartedAt)
				h.writeOrder(o)
				h.start()
				h.ended()
			} else {
				h.start()
				h.switchTo(tc.dir)
			}
			if h.fake.ups != tc.ups || h.readFile("target") != "x" {
				t.Errorf("%d ups, target %q", h.fake.ups, h.readFile("target"))
			}
		})
	}
}

// A mark nobody needs any more goes at the start, whatever multicast.json says about the past.
func TestCompanionMarkLeftOver(t *testing.T) {
	for name, order := range map[string]*updater.CompanionOrder{
		"no order":    nil,
		"ended order": {Direction: updater.CompanionOn, Phase: updater.CompanionDone},
		"checking":    {Direction: updater.CompanionOn, Phase: updater.CompanionChecking},
		"unknown":     {Direction: updater.CompanionOn, Phase: "exploding"},
	} {
		t.Run(name, func(t *testing.T) {
			h := mcHarness(t, false)
			h.writeMark(updater.CompanionOn, time.Time{})
			if order != nil {
				h.writeOrder(*order)
			}
			h.start()
			h.u.wg.Wait()
			if exists(t, filepath.Join(h.deploy, companionMark)) || len(h.steps()) != 0 {
				t.Errorf("the mark is still there, or something started: %q", h.steps())
			}
		})
	}
}

// The updater stops while it waits for the recreated server, and the server does not run at the next
// start: the mark the order wrote itself brings it back.
func TestCompanionLostServerComesBack(t *testing.T) {
	for _, tc := range []struct {
		name string
		lose func(f *fakeDocker)
		want updater.CompanionPhase
		list string
		env  string
	}{
		{"gone", func(f *fakeDocker) {
			f.inspectFn = func(f *fakeDocker) error {
				if f.ups == 1 {
					return errors.New("no such container")
				}
				return nil
			}
		}, updater.CompanionRolledBack, listOff, mcEnvOff},
		{"exited", func(f *fakeDocker) { f.c.Running, f.c.Status, f.c.Health = false, "exited", "" }, updater.CompanionDone, listOn, mcEnvOn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, false)
			h.fake.self = &Container{Running: true, Status: "running", Labels: map[string]string{
				labelProject: "slouchcat", labelWorkingDir: h.deploy, labelConfigFiles: filepath.Join(h.deploy, "compose.yaml")}}
			h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Health = "starting" }
			h.wait = time.Minute
			h.start()
			if status, _ := h.order(updater.CompanionOn); status != http.StatusAccepted {
				t.Fatalf("order = %d", status)
			}
			h.waitOrder(updater.CompanionWaiting)
			h.stop()
			if !h.u.drain(5 * time.Second) {
				t.Fatal("the order did not stop")
			}
			h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Running, f.c.Status, f.c.Health = true, "running", "healthy" }
			tc.lose(h.fake)
			h.start()
			if o := h.ended(); o.Phase != tc.want {
				t.Errorf("order = %+v", o)
			}
			if got := h.steps(); h.fake.ups != 2 || got[len(got)-1] != "up slouchcat "+tc.list || h.readEnv() != tc.env {
				t.Errorf("compose calls = %q, .env = %q", got, h.readEnv())
			}
		})
	}
}

// The server wrote a running order into multicast.json, and the administrator stopped it: without the
// mark nothing starts it again. A server that runs is followed as before, without an up.
func TestCompanionForgedOrderStartsNothing(t *testing.T) {
	const on, off = updater.CompanionOn, updater.CompanionOff
	state := func(running bool, status, health string) func(h *harness) {
		return func(h *harness) { h.fake.c.Running, h.fake.c.Status, h.fake.c.Health = running, status, health }
	}
	stopped := state(false, "exited", "")
	for _, tc := range []struct {
		name    string
		on      bool // the server and .env have the companion
		order   updater.CompanionOrder
		setup   func(h *harness)
		want    updater.CompanionPhase
		message string
	}{
		{"on and old list", false, updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting}, stopped, updater.CompanionFailed, "does not run"},
		{"on and new list", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, stopped, updater.CompanionFailed, "does not run"},
		{"on and waiting", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, EnvBackup: bakOn}, state(false, "created", ""), updater.CompanionFailed, "does not run"},
		{"on and rolling back", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, RollingBack: true, EnvBackup: bakOn}, stopped, updater.CompanionFailed, "does not run"},
		{"on and no way back", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, EnvBackup: "x"}, stopped, updater.CompanionFailed, "does not run"},
		{"off and old list", true, updater.CompanionOrder{Direction: off, Phase: updater.CompanionRestarting}, stopped, updater.CompanionFailed, "does not run"},
		{"off and new list", false, updater.CompanionOrder{Direction: off, Phase: updater.CompanionWaiting, EnvBackup: bakOff}, stopped, updater.CompanionFailed, "does not run"},
		{"mark of another order", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting, EnvBackup: bakOn}, func(h *harness) {
			stopped(h)
			h.writeMark(on, time.Now().Add(-time.Hour))
		}, updater.CompanionFailed, "does not run"},
		{"running with the new list", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, EnvBackup: bakOn}, nil, updater.CompanionDone, ""},
		{"running with the old list", false, updater.CompanionOrder{Direction: on, Phase: updater.CompanionRestarting}, nil, updater.CompanionRolledBack, "as before"},
		{"still starting with the old list", true, updater.CompanionOrder{Direction: off, Phase: updater.CompanionRestarting}, func(h *harness) {
			state(true, "running", "starting")(h)
			looks := 0
			h.fake.inspectFn = func(f *fakeDocker) error {
				if looks++; looks > 5 {
					f.c.Health = "healthy"
				}
				return nil
			}
		}, updater.CompanionRolledBack, "as before"},
		{"unhealthy with the new list", true, updater.CompanionOrder{Direction: on, Phase: updater.CompanionWaiting, EnvBackup: bakOn},
			state(true, "running", "unhealthy"), updater.CompanionFailed, "was not started and keeps the new list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, tc.on)
			h.write(bakOn, mcEnvOff)
			h.write(bakOff, mcEnvOn)
			env := h.readEnv()
			if tc.setup != nil {
				tc.setup(h)
			}
			tc.order.StartedAt = time.Now()
			h.writeOrder(tc.order)
			h.start()
			o := h.ended()
			if o.Phase != tc.want || !strings.Contains(o.Message, tc.message) || (o.Phase == updater.CompanionFailed) != (o.Code == updater.CodeRollbackFailed) {
				t.Errorf("order = %+v, want %s with %q", o, tc.want, tc.message)
			}
			if tc.message == "does not run" && !strings.Contains(o.Message, "then run docker compose up -d") {
				t.Errorf("message = %q", o.Message)
			}
			if got := h.steps(); len(got) != 0 || h.readEnv() != env {
				t.Errorf("compose calls = %q, .env = %q", got, h.readEnv())
			}
			if (h.fake.companion != nil) != tc.on {
				t.Errorf("companion = %v", h.fake.companion)
			}
		})
	}
}

// How long a resumed order looks for the server depends on what docker answers.
func TestCompanionWaitsForServer(t *testing.T) {
	order := updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionRestarting, EnvBackup: bakOn}
	for _, tc := range []struct {
		name     string
		answer   string // of docker, for the first looks
		looks    int    // the look that finds the server; 0: never
		goneWait time.Duration
		want     updater.CompanionPhase
	}{
		{"appears late", "no such container", 5, time.Minute, updater.CompanionDone},
		{"clearly gone", "no such container", 0, 0, updater.CompanionFailed},
		// Longer than the wait after a clear answer.
		{"docker not there yet", "Cannot connect to the Docker daemon", 30, time.Millisecond, updater.CompanionDone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, true)
			h.write(bakOn, mcEnvOff)
			h.wait, h.goneWait = 20*time.Second, tc.goneWait
			looks := 0
			h.fake.inspectFn = func(*fakeDocker) error {
				if looks++; tc.looks == 0 || looks < tc.looks {
					return errors.New(tc.answer)
				}
				return nil
			}
			h.writeOrder(order)
			began := time.Now()
			h.start()
			if o := h.ended(); o.Phase != tc.want || len(h.steps()) != 0 {
				t.Errorf("order = %+v, compose calls %q", o, h.steps())
			}
			if took := time.Since(began); took > h.wait/2 {
				t.Errorf("took %s", took)
			}
		})
	}
}

// A SIGTERM does not cut off a docker compose up under way: it would leave a half recreated
// container.
func TestCompanionShutdownDuringUp(t *testing.T) {
	for _, svc := range []string{updater.MulticastService, service} {
		t.Run(svc, func(t *testing.T) {
			// Switching off recreates only the server.
			dir, done := updater.CompanionOn, func(f *fakeDocker) bool { return f.companion != nil }
			if svc == service {
				dir, done = updater.CompanionOff, func(f *fakeDocker) bool { return f.ups == 1 }
			}
			h := mcHarness(t, svc == service)
			h.fake.upGate = make(chan struct{})
			h.start()
			if status, _ := h.order(dir); status != http.StatusAccepted {
				t.Fatalf("order = %d", status)
			}
			h.waitFake("the up", func(f *fakeDocker) bool {
				c := f.calls[len(f.calls)-1]
				return slices.Contains(c, "up") && c[len(c)-1] == svc
			})
			h.stop()
			if h.u.drain(50 * time.Millisecond) {
				t.Error("the order ended during the up")
			}
			close(h.fake.upGate)
			if !h.u.drain(5 * time.Second) {
				t.Fatal("the order did not stop")
			}
			if !done(h.fake) {
				t.Errorf("the up of %s was cut off", svc)
			}
		})
	}
}

// The companion comes up and crashes before the hold is over.
func TestCompanionCrashesDuringHold(t *testing.T) {
	for name, crash := range map[string]func(c *Container){
		"restarted": func(c *Container) { c.RestartCount = 1 },
		"exited":    func(c *Container) { c.Running, c.Status = false, "exited" },
	} {
		t.Run(name, func(t *testing.T) {
			h := mcHarness(t, false)
			h.fake.companionLook = func(c *Container, look int) {
				if look == 3 {
					crash(c)
				}
			}
			h.start()
			h.u.companionHold = 2 * time.Second // far more than three looks take
			if o := h.switchTo(updater.CompanionOn); o.Phase != updater.CompanionFailed || o.Code != updater.CodeCompanionNotRunning {
				t.Errorf("order = %+v", o)
			}
			if h.fake.ups != 0 || h.fake.companion != nil || h.readEnv() != mcEnvOff {
				t.Errorf("server ups %d, companion %v, .env %q", h.fake.ups, h.fake.companion, h.readEnv())
			}
		})
	}
}

// While compose reads the new list the env file is already changed, so multicast.json must name the
// backup.
func TestCompanionBackupNamedBeforeTheProbe(t *testing.T) {
	h := mcHarness(t, false)
	h.fake.probeGate = make(chan struct{})
	h.start()
	if status, _ := h.order(updater.CompanionOn); status != http.StatusAccepted {
		t.Fatalf("order = %d", status)
	}
	h.waitFake("the probe", func(f *fakeDocker) bool {
		return slices.ContainsFunc(f.calls, func(c []string) bool { return slices.Contains(c, "--quiet") })
	})
	if o := h.diskOrder(); o.Phase != updater.CompanionPreparing || o.EnvBackup != bakOn || h.readEnv() != mcEnvOn || h.readFile(bakOn) != mcEnvOff {
		t.Errorf("multicast.json during the probe = %+v, .env = %q", o, h.readEnv())
	}
	close(h.fake.probeGate)
	h.ended()
}

// waitFake waits until done holds for the fake docker.
func (h *harness) waitFake(what string, done func(f *fakeDocker) bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.fake.mu.Lock()
		ok := done(h.fake)
		h.fake.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// A SIGTERM while the companion is watched: the phase stays, and the next start takes it back.
func TestCompanionShutdownWhileStarting(t *testing.T) {
	h := mcHarness(t, false)
	h.start()
	h.u.companionHold = time.Minute
	if status, _ := h.order(updater.CompanionOn); status != http.StatusAccepted {
		t.Fatalf("order = %d", status)
	}
	h.waitFake("the companion", func(f *fakeDocker) bool { return f.companionLooks > 1 })
	h.stop()
	if !h.u.drain(5 * time.Second) {
		t.Fatal("the order did not stop")
	}
	if o := h.diskOrder(); o.Phase != updater.CompanionStarting || o.EnvBackup != bakOn || h.readEnv() != mcEnvOn || h.fake.companion == nil {
		t.Errorf("multicast.json = %+v, .env = %q, companion %v", o, h.readEnv(), h.fake.companion)
	}
	h.start()
	if o := h.ended(); o.Phase != updater.CompanionFailed || o.Code != updater.CodeInterrupted {
		t.Errorf("order = %+v", o)
	}
	if h.readEnv() != mcEnvOff || h.fake.companion != nil || h.fake.ups != 0 {
		t.Errorf(".env = %q, companion %v, server ups %d", h.readEnv(), h.fake.companion, h.fake.ups)
	}
}

// A SIGTERM on the way back: RollingBack is stored, so the next start does not carry the order on.
func TestCompanionShutdownWhileRollingBack(t *testing.T) {
	for _, dir := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
		t.Run(string(dir), func(t *testing.T) {
			h := mcHarness(t, dir == updater.CompanionOff)
			env := h.readEnv()
			h.fake.afterUp = func(f *fakeDocker, n int) {
				switch n {
				case 1: // crash loop with the new list
					f.c.Running, f.c.RestartCount, f.c.Health = false, maxRestarts, ""
				case 2: // the old list still starts
					f.c.Running, f.c.RestartCount, f.c.Health = true, 0, "starting"
				default:
					f.c.Health = "healthy"
				}
			}
			h.wait = time.Minute
			h.start()
			if status, _ := h.order(dir); status != http.StatusAccepted {
				t.Fatalf("order = %d", status)
			}
			h.waitFake("the way back", func(f *fakeDocker) bool { return f.ups == 2 })
			h.stop()
			if !h.u.drain(5 * time.Second) {
				t.Fatal("the order did not stop")
			}
			if o := h.diskOrder(); !o.RollingBack || o.Phase != updater.CompanionWaiting || !o.FinishedAt.IsZero() {
				t.Errorf("multicast.json = %+v, want it rolling back", o)
			}
			h.start()
			if o := h.ended(); o.Phase != updater.CompanionRolledBack || o.Code != updater.CodeUnhealthy {
				t.Errorf("order = %+v", o)
			}
			if got := h.readEnv(); got != env || (h.fake.companion != nil) != (dir == updater.CompanionOff) {
				t.Errorf(".env = %q, companion %v", got, h.fake.companion)
			}
		})
	}
}

// Someone writes the env file while the checks run: the order does not overwrite it.
func TestCompanionEnvChangedDuringChecks(t *testing.T) {
	for _, dir := range []updater.CompanionDirection{updater.CompanionOn, updater.CompanionOff} {
		t.Run(string(dir), func(t *testing.T) {
			h := mcHarness(t, dir == updater.CompanionOff)
			edited := strings.Replace(h.readEnv(), "PUID=1000", "PUID=1234", 1)
			h.fake.imageLook = func() { h.write(".env", edited) }
			h.start()
			o := h.switchTo(dir)
			if o.Phase != updater.CompanionFailed || o.Code != updater.CodeComposeFileMismatch || o.EnvBackup != "" {
				t.Errorf("order = %+v", o)
			}
			if got := h.readEnv(); got != edited || len(h.steps()) != 0 || len(h.fake.rmCont) != 0 {
				t.Errorf(".env = %q, compose calls %q, removed %q", got, h.steps(), h.fake.rmCont)
			}
		})
	}
}

// The new list names another image for the companion than the one the server runs: nothing starts.
func TestCompanionImageDiffers(t *testing.T) {
	h := mcHarness(t, false)
	h.fake.companionImage = "sha256:other"
	h.start()
	if o := h.switchTo(updater.CompanionOn); o.Phase != updater.CompanionFailed || o.Code != updater.CodeEnvDrift || !strings.Contains(o.Message, companionRef) {
		t.Errorf("order = %+v", o)
	}
	if got := h.steps(); len(got) != 1 || h.readEnv() != mcEnvOff || h.fake.companion != nil {
		t.Errorf("compose calls = %q, .env = %q, companion %v", got, h.readEnv(), h.fake.companion)
	}
}

// Whether the companion is configured comes from the label alone, also when the project is refused.
func TestCompanionConfiguredOfRefusedProject(t *testing.T) {
	for _, on := range []bool{true, false} {
		h := mcHarness(t, on)
		h.fake.c.Labels[labelConfigFiles] += ",/opt/compose.extra.yaml"
		h.start()
		if s := h.status(); s.Configured != on || s.Refusal != updater.CodeOutsideDeployDir {
			t.Errorf("status = %+v, want configured %v and %s", s, on, updater.CodeOutsideDeployDir)
		}
	}
	h := mcHarness(t, true)
	h.fake.inspectFn = func(*fakeDocker) error { return errors.New("no such container") }
	h.start()
	if s := h.status(); s.Configured || s.Refusal != updater.CodeNoComposeLabels {
		t.Errorf("status without a container = %+v", s)
	}
}

// GET /multicast never answers with what docker said before the last step of an order, and an order
// does not wait for a look at docker under way.
func TestCompanionStatusIsFresh(t *testing.T) {
	t.Run("server recreated", func(t *testing.T) {
		h := mcHarness(t, false)
		h.fake.probeGate = make(chan struct{})
		h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Health = "starting" }
		h.wait = time.Minute
		h.start()
		h.status()
		if status, _ := h.order(updater.CompanionOn); status != http.StatusAccepted {
			t.Fatalf("order = %d", status)
		}
		if s := h.status(); s.Configured { // fills the view during the order
			t.Errorf("status before the restart = %+v", s)
		}
		close(h.fake.probeGate)
		h.waitOrder(updater.CompanionWaiting)
		if s := h.status(); !s.Configured {
			t.Errorf("status while waiting = %+v, want configured", s)
		}
		h.fake.mu.Lock()
		h.fake.c.Health = "healthy"
		h.fake.mu.Unlock()
		h.ended()
	})
	t.Run("order during a look", func(t *testing.T) {
		h := mcHarness(t, false)
		h.start()
		looks := 0
		h.fake.inspectFn = func(*fakeDocker) error { looks++; return nil }
		h.fake.imageLook = func() {
			h.fake.imageLook = nil
			h.u.setCompanion(updater.CompanionOrder{Phase: updater.CompanionIdle})
		}
		h.status()
		h.status()
		if looks != 2 {
			t.Errorf("%d looks, want a second one after the order", looks)
		}
	})
	t.Run("refusal during a look", func(t *testing.T) {
		h := mcHarness(t, false)
		h.start()
		h.u.view.mu.Lock() // a look that hangs
		answered := make(chan int, 1)
		go func() {
			_, status := h.u.StartCompanion(updater.CompanionOff)
			answered <- status
		}()
		select {
		case status := <-answered:
			if status != http.StatusUnprocessableEntity {
				t.Errorf("order = %d", status)
			}
		case <-time.After(5 * time.Second):
			t.Error("the refusal waits for the look")
		}
		h.u.view.mu.Unlock()
	})
}

// What docker compose prints may quote a broken env file: it stays in the log of the updater.
func TestCompanionComposeOutputStaysInside(t *testing.T) {
	quoted := newCommandError("compose", errors.New("exit status 1"), []byte(`failed to read .env: unexpected character "?" near "hunter2"`))
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
	}{
		{"image", func(h *harness) { h.fake.imageErr = quoted }},
		{"probe", func(h *harness) { h.fake.probeErr = quoted }},
		{"companion", func(h *harness) { h.fake.companionUp = func(*fakeDocker) error { return quoted } }},
		{"server", func(h *harness) { h.fake.upErr = quoted }},
		{"way back", func(h *harness) {
			h.fake.upErrs = []error{nil, quoted}
			h.fake.afterUp = func(f *fakeDocker, _ int) { f.c.Health = "unhealthy" }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, false)
			tc.setup(h)
			h.start()
			before := h.status()
			_, o := h.order(updater.CompanionOn)
			h.u.wg.Wait()
			after := h.status()
			for _, msg := range []string{before.RefusalMessage, o.Message, after.RefusalMessage, after.Order.Message} {
				if strings.Contains(msg, "hunter2") {
					t.Errorf("message = %q", msg)
				}
			}
			if !strings.Contains(o.Message+after.Order.Message, "see the log of the updater") {
				t.Errorf("messages = %q, %q", o.Message, after.Order.Message)
			}
		})
	}
}

// The project of the server cannot be read after an install that ended after a restart.
func TestRaiseCompanionProjectUnreadable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		on    bool
		setup func(h *harness)
		note  bool
	}{
		{"no container", true, func(h *harness) { h.fake.inspectFn = func(*fakeDocker) error { return errors.New("gone") } }, true},
		{"outside with the companion", true, func(h *harness) { h.fake.c.Labels[labelConfigFiles] += ",/opt/x.yaml" }, true},
		{"outside without the companion", false, func(h *harness) { h.fake.c.Labels[labelConfigFiles] += ",/opt/x.yaml" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, tc.on)
			tc.setup(h)
			h.start()
			if note := h.u.raiseCompanionOfServer(); strings.Contains(note, "was not updated") != tc.note || (note != "") != tc.note {
				t.Errorf("note = %q", note)
			}
			if got := h.steps(); len(got) != 0 {
				t.Errorf("compose calls = %q", got)
			}
		})
	}
}

// An install recreates the companion after the healthy start of the server (concept 33 section
// 3.5); a failure there does not fail it. Without the companion nothing of it is called.
func TestInstallRaisesCompanion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		on      bool
		resumed bool // the updater stopped while it waited for the new version
		err     error
		steps   []string
		message string
	}{
		{"with companion", true, false, nil, []string{"up slouchcat " + listOn, "up multicast " + listOn}, ""},
		{"companion fails", true, false, newCommandError("compose", errors.New("exit status 1"), []byte("no space")),
			[]string{"up slouchcat " + listOn, "up multicast " + listOn}, "the multicast companion was not updated"},
		{"without companion", false, false, nil, []string{"up slouchcat " + listOff}, ""},
		{"after an interruption", true, true, nil, []string{"up multicast " + listOn}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := mcHarness(t, tc.on)
			h.manifest = `{"version":"1.16.0","image":"` + testImage + `"}`
			newVersionComesUp(h)
			healthy := false
			h.fake.companionUp = func(f *fakeDocker) error {
				healthy = f.c.Healthy() && f.c.Labels[labelVersion] == "1.16.0"
				return tc.err
			}
			if tc.resumed {
				if err := os.MkdirAll(filepath.Join(h.deploy, "updater"), 0o700); err != nil {
					t.Fatal(err)
				}
				h.fake.afterUp(h.fake, 1)
				if err := updater.WriteJSON(filepath.Join(h.deploy, "updater", updater.StateFile),
					updater.State{Phase: updater.PhaseWaiting, From: "1.15.0", To: "1.16.0", StartedAt: time.Now()}, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			h.start()
			if !tc.resumed {
				if status, _ := h.install(); status != http.StatusAccepted {
					t.Fatalf("install = %d", status)
				}
			}
			s := h.finish()
			if s.Phase != updater.PhaseDone || s.Code != "" || !strings.Contains(s.Message, tc.message) || (tc.message == "") != (s.Message == "") {
				t.Errorf("state = %+v", s)
			}
			if got := h.steps(); !slices.Equal(got, tc.steps) {
				t.Errorf("compose ups = %q, want %q", got, tc.steps)
			}
			if healthy != tc.on {
				t.Errorf("the companion was recreated after the healthy start: %v, want %v", healthy, tc.on)
			}
			if exists(t, filepath.Join(h.deploy, "updater", updater.MulticastFile)) {
				t.Error("an install wrote multicast.json")
			}
		})
	}
}
