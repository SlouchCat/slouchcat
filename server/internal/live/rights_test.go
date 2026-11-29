package live

import (
	"context"
	"errors"
	"go/build"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

func rightsSession(accountTV, profileTV bool) model.Session {
	return model.Session{Account: model.Account{ID: 7, CanLiveTV: accountTV}, Profile: model.Profile{ID: 70, AccountID: 7, CanLiveTV: profileTV}}
}

// AK-L-160 (stage 1a cells): Check passes only with both switches and without a running deletion.
func TestRightsCheck(t *testing.T) {
	t.Parallel()
	r := NewRights(nil)
	for _, c := range []struct{ account, profile, want bool }{{false, false, false}, {false, true, false}, {true, false, false}, {true, true, true}} {
		if err := r.Check(rightsSession(c.account, c.profile)); (err == nil) != c.want || (err != nil && !errors.Is(err, model.ErrNotFound)) {
			t.Errorf("account %v, profile %v: %v", c.account, c.profile, err)
		}
	}
	if err := r.Check(model.Session{Account: model.Account{ID: 7, CanLiveTV: true}}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("without a profile: %v", err)
	}
}

// RD-01 step 1, check list (5): a deletion blocks new starts until it is over and lets the live
// sessions end first; a failing subscriber stops it and lifts the block; taking a switch away
// reaches every subscriber.
func TestRightsRevocationAndDeletion(t *testing.T) {
	t.Parallel()
	r := NewRights(nil)
	var mu sync.Mutex
	var seen []Revocation
	var fail error
	r.OnRevoked(func(_ context.Context, rv Revocation) error {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, rv)
		return fail
	})
	r.OnRevoked(func(ctx context.Context, _ Revocation) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("subscriber without a deadline")
		}
		return nil
	})
	s := rightsSession(true, true)
	release, err := r.PrepareProfileDelete(context.Background(), 7, 70)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(s); !errors.Is(err, model.ErrNotFound) || !r.Blocked(7, 70) {
		t.Errorf("during the deletion: %v", err)
	}
	other := s
	other.Profile.ID = 71
	if err := r.Check(other); err != nil {
		t.Errorf("another profile during the deletion: %v", err)
	}
	release()
	release() // idempotent
	if err := r.Check(s); err != nil {
		t.Errorf("after the deletion: %v", err)
	}
	accRelease, err := r.PrepareAccountDelete(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(other); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("profile of an account being deleted: %v", err)
	}
	accRelease()
	mu.Lock()
	fail = errors.New("live sessions did not end")
	mu.Unlock()
	if _, err := r.PrepareProfileDelete(context.Background(), 7, 70); !errors.Is(err, fail) {
		t.Errorf("failing subscriber: %v", err)
	}
	if r.Blocked(7, 70) {
		t.Error("block left after a failed preparation")
	}
	r.Revoked(context.Background(), 7, 0) // logs the error, does not panic
	mu.Lock()
	defer mu.Unlock()
	want := []Revocation{{7, 70, RevokedDelete}, {7, 0, RevokedDelete}, {7, 70, RevokedDelete}, {7, 0, RevokedRight}}
	if !slices.Equal(seen, want) {
		t.Errorf("revocations = %+v, want %+v", seen, want)
	}
}

// 07 5.2: every viewer query that names the channel table reads the view live_visible_channels.
func TestLiveViewerQueriesUseVisibleChannels(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "queries", "live", "viewer*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no viewer queries: %v", err)
	}
	table := regexp.MustCompile(`\blive_channels\b`)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if table.MatchString(line) {
				t.Errorf("%s:%d reads live_channels, not live_visible_channels", filepath.Base(f), i+1)
			}
		}
	}
}

// AK-L-179, AK-L-285 (O-5): no package of live TV reaches the age check of the libraries, directly
// or through another package of the module.
func TestLiveImportsNoAgeCheck(t *testing.T) {
	t.Parallel()
	const module = "github.com/slouchcat/slouchcat/server/"
	forbidden := []string{module + "internal/visibility", module + "internal/library"}
	root := filepath.Join("..", "..")
	seen := map[string]bool{}
	var walk func(pkg, via string)
	walk = func(pkg, via string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		if slices.Contains(forbidden, pkg) {
			t.Errorf("%s reaches %s", via, pkg)
			return
		}
		p, err := build.ImportDir(filepath.Join(root, strings.TrimPrefix(pkg, module)), 0)
		if err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, module) {
				walk(imp, via)
			}
		}
	}
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !d.IsDir():
			return nil
		case d.Name() == "livetest" || d.Name() == "testdata": // the simulator builds only with its tag
			return filepath.SkipDir
		}
		if m, _ := filepath.Glob(filepath.Join(path, "*.go")); len(m) == 0 {
			return nil
		}
		pkg := module + "internal/live"
		if path != "." {
			pkg += "/" + filepath.ToSlash(path)
		}
		walk(pkg, pkg)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !seen[module+"internal/live/catalog"] || !seen[module+"internal/model"] || len(seen) < 10 {
		t.Fatalf("walked only %d packages", len(seen))
	}
}
