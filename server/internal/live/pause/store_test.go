package pause

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"
)

const testBudget = 1 << 20

// plenty is a free-space reading far above MinFree.
func plenty(*os.Root) (int64, error) { return MinFree * 4, nil }

// openStore opens a store on a new folder below t.TempDir() with a fixed clock and plenty of space.
func openStore(t *testing.T, budget int64) (*Store, string, *time.Time) {
	t.Helper()
	base := t.TempDir()
	clock := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	dir := filepath.Join(base, "cache", "live-pause")
	s := Open(Config{Dir: dir, ConfigDir: filepath.Join(base, "config"), Budget: budget,
		Now: func() time.Time { return clock }, Log: slog.New(slog.DiscardHandler)}, []string{filepath.Join(base, "media")})
	s.free = plenty
	t.Cleanup(func() { _ = s.Close() })
	return s, dir, &clock
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// D11: the store creates its folder 0700 and removes only the entries p-* an earlier run left.
func TestOpenCreatesTheFolderAndRemovesOnlyLeftovers(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "live-pause")
	for _, d := range []string{"p-0123456789abcdef/x", "keep/y"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"p-file", "other"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := Open(Config{Dir: dir, ConfigDir: filepath.Join(base, "config"), Budget: testBudget, Log: slog.New(slog.DiscardHandler)}, nil)
	defer s.Close()
	if u := s.Usage(); u.State != StateOK || u.Problem != "" || u.Dir != dir {
		t.Fatalf("Usage = %+v, want ok", u)
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range names {
		got = append(got, n.Name())
	}
	if len(got) != 2 || got[0] != "keep" || got[1] != "other" {
		t.Errorf("folder holds %v, want [keep other]", got)
	}

	fresh := filepath.Join(base, "new", "live-pause")
	s2 := Open(Config{Dir: fresh, Budget: testBudget, Log: slog.New(slog.DiscardHandler)}, nil)
	defer s2.Close()
	if s2.Usage().State != StateOK {
		t.Fatalf("fresh folder: %+v", s2.Usage())
	}
	if m := mode(t, fresh); m != 0o700 {
		t.Errorf("created folder has mode %o, want 700", m)
	}
}

// D11: relative, "/", the config folder and library roots (equal, inside, above, through a
// symlink) and a folder without write permission are unusable, and NewSpool refuses.
func TestOpenRefusesUnsafeFolders(t *testing.T) {
	base := t.TempDir()
	config := filepath.Join(base, "config")
	media := filepath.Join(base, "media", "films")
	for _, d := range []string{config, media} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(config, link); err != nil {
		t.Fatal(err)
	}
	closed := filepath.Join(base, "closed")
	if err := os.MkdirAll(closed, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	writable := ProblemWritable
	shared := func(mode os.FileMode) string {
		dir := filepath.Join(t.TempDir(), "pause")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, mode); err != nil { // past the umask
			t.Fatal(err)
		}
		return dir
	}
	if os.Geteuid() == 0 { // root may write anywhere
		writable = ""
	}
	for _, tc := range []struct {
		name, dir, want string
	}{
		{"relative", "cache/live-pause", ProblemRelative},
		{"file system root", "/", ProblemRelative},
		{"config itself", config, ProblemConfig},
		{"inside config", filepath.Join(config, "live-pause"), ProblemConfig},
		{"above config", base, ProblemConfig},
		{"library root", media, ProblemLibrary},
		{"inside a library root", filepath.Join(media, "pause"), ProblemLibrary},
		{"above a library root", filepath.Join(base, "media"), ProblemLibrary},
		{"symlink into config", filepath.Join(link, "pause"), ProblemConfig},
		{"not writable", closed, writable},
		// Security review K31, finding 9: a folder others may write in is not changed, it is refused.
		{"group writable", shared(0o770), ProblemShared},
		{"world writable", shared(0o777), ProblemShared},
		{"world writable with sticky bit", shared(0o1777), ProblemShared},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Open(Config{Dir: tc.dir, ConfigDir: config, Budget: testBudget, Log: slog.New(slog.DiscardHandler)}, []string{media})
			defer s.Close()
			s.free = plenty
			u := s.Usage()
			if tc.want == "" {
				if u.State != StateOK {
					t.Fatalf("Usage = %+v, want ok", u)
				}
				return
			}
			if u.State != StateUnusable || u.Problem != tc.want {
				t.Fatalf("Usage = %+v, want unusable %s", u, tc.want)
			}
			if _, err := s.NewSpool(KindTS, time.Minute, []string{media}); !errors.Is(err, ErrUnusable) {
				t.Errorf("NewSpool = %v, want ErrUnusable", err)
			}
		})
	}
	for _, d := range []string{"live-pause", "pause"} {
		if _, err := os.Stat(filepath.Join(config, d)); err == nil {
			t.Errorf("the check created %s inside the config folder", d)
		}
	}
}

// D11 before every pause: a library root added later turns the folder unusable for new pauses.
func TestCheckBeforeEveryPause(t *testing.T) {
	s, dir, _ := openStore(t, testBudget)
	if _, err := s.NewSpool(KindTS, time.Minute, nil); err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	roots := []string{filepath.Dir(dir)}
	if st := s.Check(roots); st != StateUnusable {
		t.Fatalf("Check = %s, want unusable", st)
	}
	if _, err := s.NewSpool(KindTS, time.Minute, roots); !errors.Is(err, ErrUnusable) {
		t.Errorf("NewSpool = %v, want ErrUnusable", err)
	}
	if st := s.Check(nil); st != StateOK {
		t.Errorf("Check without the root = %s, want ok", st)
	}
}

// D11 layout: a pause folder p-<16 hex> with mode 0700, files 0600 named by a counter; Close
// removes the folder and frees the bytes; Store.Close closes the rest and refuses new pauses.
func TestSpoolLayoutAndClose(t *testing.T) {
	s, dir, _ := openStore(t, testBudget)
	sp, err := s.NewSpool(KindSegments, time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^p-[0-9a-f]{16}$`).MatchString(sp.name) {
		t.Errorf("pause folder %q, want p-<16 hex>", sp.name)
	}
	folder := filepath.Join(dir, sp.name)
	if m := mode(t, folder); m != 0o700 {
		t.Errorf("pause folder mode %o, want 700", m)
	}
	if err := sp.PutInit(0, []byte("init")); err != nil {
		t.Fatal(err)
	}
	if err := sp.AppendSegment(Segment{Seq: 40, Duration: 2 * time.Second}, []byte("segment")); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if m := mode(t, filepath.Join(folder, strconv.Itoa(i))); m != 0o600 {
			t.Errorf("file %d mode %o, want 600", i, m)
		}
	}
	if u := s.Usage(); u.UsedBytes != 11 || u.Active != 1 || u.FreeBytes != MinFree*4 || u.Budget != testBudget {
		t.Errorf("Usage = %+v", u)
	}
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("pause folder after Close: %v", err)
	}
	if u := s.Usage(); u.UsedBytes != 0 || u.Active != 0 {
		t.Errorf("Usage after Close = %+v", u)
	}
	if err := sp.AppendSegment(Segment{}, []byte("x")); !errors.Is(err, ErrClosed) {
		t.Errorf("append after Close = %v, want ErrClosed", err)
	}
	if _, err := sp.Open(0); !errors.Is(err, ErrClosed) {
		t.Errorf("Open after Close = %v, want ErrClosed", err)
	}

	other, err := s.NewSpool(KindTS, time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, other.name)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("open spool folder after Store.Close: %v", err)
	}
	if _, err := s.NewSpool(KindTS, time.Minute, nil); !errors.Is(err, ErrUnusable) {
		t.Errorf("NewSpool after Store.Close = %v, want ErrUnusable", err)
	}
	if u := s.Usage(); u.Problem != ProblemClosed {
		t.Errorf("Usage after Store.Close = %+v", u)
	}
}

// D12: the budget covers all spools together; a full budget or less than MinFree free refuses a
// new pause, and a running one stops at the budget, keeps what it holds and frees it on DropFront.
func TestBudgetAndMinFree(t *testing.T) {
	s, _, _ := openStore(t, 20)
	a, err := s.NewSpool(KindSegments, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.NewSpool(KindSegments, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AppendSegment(Segment{Seq: 1, Duration: time.Second}, make([]byte, 12)); err != nil {
		t.Fatal(err)
	}
	if err := b.AppendSegment(Segment{Seq: 1, Duration: time.Second}, make([]byte, 9)); !errors.Is(err, ErrFull) {
		t.Fatalf("append beyond the budget = %v, want ErrFull", err)
	}
	if st := b.Stats(); st.Reason != ReasonBudget || st.Bytes != 0 {
		t.Errorf("b.Stats = %+v, want budget, 0 bytes", st)
	}
	if err := a.AppendSegment(Segment{Seq: 2, At: time.Second, Duration: time.Second}, make([]byte, 8)); err != nil {
		t.Fatalf("append up to the budget: %v", err)
	}
	if _, err := s.NewSpool(KindTS, time.Hour, nil); !errors.Is(err, ErrFull) {
		t.Errorf("NewSpool with the budget used up = %v, want ErrFull", err)
	}
	a.DropFront(1)
	if u := s.Usage(); u.UsedBytes != 8 {
		t.Errorf("used after DropFront = %d, want 8", u.UsedBytes)
	}
	s.SetBudget(1 << 20)
	if _, err := s.NewSpool(KindTS, time.Hour, nil); err != nil {
		t.Errorf("NewSpool after a higher budget: %v", err)
	}

	s.free = func(*os.Root) (int64, error) { return MinFree - 1, nil }
	if _, err := s.NewSpool(KindTS, time.Hour, nil); !errors.Is(err, ErrFull) {
		t.Errorf("NewSpool below MinFree = %v, want ErrFull", err)
	}
	s.free = func(*os.Root) (int64, error) { return MinFree + 10, nil }
	c, err := s.NewSpool(KindSegments, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AppendSegment(Segment{Duration: time.Second}, make([]byte, 11)); !errors.Is(err, ErrFull) {
		t.Errorf("append that leaves less than MinFree = %v, want ErrFull", err)
	}
	if c.Stats().Reason != ReasonSpace {
		t.Errorf("reason %q, want space", c.Stats().Reason)
	}
	s.free = func(*os.Root) (int64, error) { return 0, errors.New("statfs failed") }
	d, err := s.NewSpool(KindSegments, time.Hour, nil)
	if !errors.Is(err, ErrFull) || d != nil {
		t.Errorf("NewSpool without free space reading = %v, want ErrFull", err)
	}
}

// readAll reads entry index of sp.
func readAll(t *testing.T, sp *Spool, index int64) []byte {
	t.Helper()
	f, err := sp.Open(index)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Rule 10: without a logger the store logs nothing, never past the redaction handler through the
// default logger of slog.
func TestOpenWithoutLogger(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(w, nil)))
	base := t.TempDir()
	config := filepath.Join(base, "config")
	s := Open(Config{Dir: filepath.Join(config, "pause"), ConfigDir: config, Budget: testBudget}, nil) // unusable: inside the config folder
	slog.SetDefault(prev)
	_ = w.Close()
	_ = s.Close()
	if s.Usage().State != StateUnusable {
		t.Fatalf("state %q", s.Usage().State)
	}
	if out, _ := io.ReadAll(r); len(out) != 0 {
		t.Fatalf("logged through the default logger: %s", out)
	}
}
