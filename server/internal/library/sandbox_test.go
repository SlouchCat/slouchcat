package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// Guard tests of sandbox mode in library (concept 29 8.1 and 8.4, ADR 0057): with the switch on no
// podcast episode is loaded and nothing is written into the podcast folder (no episode, cover,
// metadata, probe or .slouchcat-* file), the folder counts as read-only, the leftovers sweep
// removes nothing, and no library file is deleted; with the switch off the same calls do it.

// allNames lists every path below dir (dot files included), sorted.
func allNames(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out = append(out, rel)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// The download job through the real worker, the folder check and the button «Laden».
func TestSandboxPodcastDownloadWritesNothing(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t)
			f.e.svc.sandbox = sandbox
			ep := f.episode("Folge 12: Der Anfang", "ep12.mp3", time.Date(2026, 11, 9, 18, 0, 0, 0, time.UTC), podcastEpisodeMedia(t, 1))
			before := allNames(t, f.dir)

			check, err := f.e.svc.PodcastFolderOf(f.e.ctx, f.lib.ID)
			if err != nil {
				t.Fatal(err)
			}
			if sandbox && (check.Writable || check.Problem != model.PodcastFolderReadOnly) {
				t.Errorf("folder check in sandbox mode = %+v, want not writable, read_only", check)
			}
			if !sandbox && (!check.Writable || check.Problem != "") {
				t.Errorf("folder check = %+v, want writable", check)
			}

			id, err := f.e.svc.enqueuePodcastDownload(f.e.ctx, podcastDownloadPayload{EpisodeID: ep}, prioPodcastDownload)
			if err != nil {
				t.Fatal(err)
			}
			r := jobs.NewRegistry(f.e.queue, discard)
			f.e.svc.RegisterTypes(r)
			w := jobs.NewWorker(f.e.queue, "podcast-1", discard)
			r.Attach(w, jobs.PoolPodcast)
			ctx, cancel := context.WithCancel(f.e.ctx)
			var wg sync.WaitGroup
			wg.Go(func() { w.Run(ctx) })
			deadline := time.Now().Add(20 * time.Second)
			for f.e.count(`SELECT count(*) FROM jobs WHERE id = ? AND state = 'done'`, id) == 0 {
				if time.Now().After(deadline) {
					cancel()
					wg.Wait()
					t.Fatalf("the download did not end: %s", f.e.str(`SELECT state || ' ' || coalesce(last_error, '') FROM jobs WHERE id = ?`, id))
				}
				time.Sleep(20 * time.Millisecond)
			}
			cancel()
			wg.Wait()
			skipped := f.e.count(`SELECT skipped FROM jobs WHERE id = ?`, id) == 1
			var requests int
			f.srv.set(func(s *enclosureServer) { requests = len(s.ranges) })
			files := f.e.count(`SELECT count(*) FROM media_files WHERE item_id = ?`, ep)
			if failures := f.e.count(`SELECT count(*) FROM podcast_download_failures WHERE item_id = ?`, ep); failures != 0 {
				t.Errorf("download failures recorded = %d", failures)
			}

			// «Laden» on an episode without file.
			ep2 := f.episode("Folge 13", "ep13.mp3", time.Date(2026, 11, 10, 18, 0, 0, 0, time.UTC), nil)
			n, err := f.e.svc.DownloadPodcastEpisodes(f.e.ctx, f.podcast, []string{ep2})
			queued := f.e.count(`SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, JobPodcastDownload)

			if sandbox {
				if !skipped || requests != 0 || files != 0 {
					t.Errorf("sandbox: skipped %v, requests to the enclosure %d, media files %d; want skipped, 0, 0", skipped, requests, files)
				}
				if !errors.Is(err, model.ErrSandbox) || n != 0 || queued != 0 {
					t.Errorf("DownloadPodcastEpisodes in sandbox mode = %d, %v (queued %d); want ErrSandbox and nothing queued", n, err, queued)
				}
				if after := allNames(t, f.dir); !slices.Equal(after, before) {
					t.Errorf("podcast folder changed in sandbox mode:\nbefore %q\nafter  %q", before, after)
				}
				return
			}
			if skipped || requests == 0 || files != 1 {
				t.Errorf("skipped %v, requests to the enclosure %d, media files %d; want a stored episode", skipped, requests, files)
			}
			if err != nil || n != 1 || queued != 1 {
				t.Errorf("DownloadPodcastEpisodes = %d, %v (queued %d); want 1 queued", n, err, queued)
			}
			if !exists(t, f.dir, "Testpodcast/Folge 12 - Der Anfang.mp3") {
				t.Error("the episode was not stored")
			}
		})
	}
}

// The one function through which every write of a download passes refuses on its own: called
// directly, past the handler's check, it loads nothing and writes nothing into the podcast folder.
// With the switch off the same call stores the episode.
func TestSandboxPodcastDownloadAttemptRefused(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t)
			ep := f.episode("Folge 12: Der Anfang", "ep12.mp3", time.Date(2026, 11, 9, 18, 0, 0, 0, time.UTC), podcastEpisodeMedia(t, 1))
			before := allNames(t, f.dir)
			f.e.svc.sandbox = sandbox
			err := f.e.svc.podcastDownload(f.e.ctx, &jobs.Job{Type: JobPodcastDownload, Attempts: 1, MaxAttempts: 3},
				&podcastDownloadPayload{EpisodeID: ep})
			var requests int
			f.srv.set(func(s *enclosureServer) { requests = len(s.ranges) })
			if sandbox {
				if !errors.Is(err, model.ErrSandbox) || requests != 0 {
					t.Errorf("sandbox: %v, %d requests to the enclosure; want model.ErrSandbox and none", err, requests)
				}
				if after := allNames(t, f.dir); !slices.Equal(after, before) {
					t.Errorf("podcast folder changed in sandbox mode:\nbefore %q\nafter  %q", before, after)
				}
				return
			}
			if err != nil || requests == 0 || !exists(t, f.dir, "Testpodcast/Folge 12 - Der Anfang.mp3") {
				t.Errorf("switch off: %v, %d requests; want the episode stored", err, requests)
			}
		})
	}
}

// The planner queues no download in sandbox mode: its run ends skipped and nothing piles up.
func TestSandboxPodcastPlannerQueuesNoDownload(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t)
			f.e.svc.sandbox = sandbox
			ep := f.episode("Folge 12", "ep12.mp3", time.Date(2026, 11, 9, 18, 0, 0, 0, time.UTC), nil)
			n, err := f.e.svc.syncPodcast(f.e.ctx, podcastSyncPayload{PodcastID: f.podcast, NewIDs: []string{ep}})
			if err != nil {
				t.Fatal(err)
			}
			queued := f.e.count(`SELECT count(*) FROM jobs WHERE type = ?`, JobPodcastDownload)
			want := 1
			if sandbox {
				want = 0
			}
			if n != want || queued != want {
				t.Errorf("planner queued %d (jobs %d), want %d", n, queued, want)
			}
		})
	}
}

// The leftovers sweep removes no .slouchcat-* file in sandbox mode.
func TestSandboxPodcastLeftoversKept(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t)
			f.e.svc.sandbox = sandbox
			rel := "Testpodcast/.slouchcat-01J9ZZZZZZZZZZZZZZZZZZZZZZ.part"
			writeFile(t, f.dir, rel, "x")
			old := f.e.clock.Now().Add(-8 * 24 * time.Hour)
			if err := os.Chtimes(filepath.Join(f.dir, filepath.FromSlash(rel)), old, old); err != nil {
				t.Fatal(err)
			}
			if err := f.e.svc.sweepPodcastLeftovers(f.e.ctx); err != nil {
				t.Fatal(err)
			}
			if got := exists(t, f.dir, rel); got != sandbox {
				t.Errorf("leftover exists after the sweep = %v, want %v", got, sandbox)
			}
		})
	}
}

// «Auch die Dateien löschen» is refused before anything is held, cancelled or removed; «Nur aus
// Slouchcat entfernen» stays allowed.
func TestSandboxDeleteFilesRefused(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			dir := tree(t, []string{"Heat (1995).mkv", "Ronin (1998).mkv"})
			lib := e.create(dir)
			e.scan(lib.ID)
			e.svc.sandbox = sandbox
			deleting := model.NewDeletingSet()
			WithDeleting(deleting)(e.svc)
			heat := e.str(`SELECT item_id FROM media_files WHERE rel_path = 'Heat (1995).mkv'`)
			ronin := e.str(`SELECT item_id FROM media_files WHERE rel_path = 'Ronin (1998).mkv'`)
			var removes atomic.Int32
			held := false
			e.svc.removeFileFn = func(root paths.Root, rel string) error {
				removes.Add(1)
				held = held || deleting.Has(heat)
				return paths.Remove(root, rel)
			}
			_, err := e.deleteItem(heat, "de", model.DeleteModeFiles, "", model.Actor{AccountID: 1})
			live := e.count(`SELECT count(*) FROM items WHERE id = ? AND deleted_at IS NULL`, heat)
			if sandbox {
				if !errors.Is(err, model.ErrSandbox) || removes.Load() != 0 || held || deleting.Has(heat) {
					t.Errorf("sandbox: err %v, removes %d, held %v; want ErrSandbox, nothing removed or held", err, removes.Load(), held)
				}
				if !exists(t, dir, "Heat (1995).mkv") || live != 1 {
					t.Errorf("sandbox: file exists %v, title rows %d; want both kept", exists(t, dir, "Heat (1995).mkv"), live)
				}
				if _, err := e.deleteItem(ronin, "de", model.DeleteModeLibrary, "", model.Actor{AccountID: 1}); err != nil {
					t.Errorf("«Nur aus Slouchcat entfernen» in sandbox mode: %v", err)
				}
				if !exists(t, dir, "Ronin (1998).mkv") {
					t.Error("the file of a title taken out of Slouchcat went")
				}
				return
			}
			if err != nil || removes.Load() == 0 || exists(t, dir, "Heat (1995).mkv") || live != 0 {
				t.Errorf("err %v, removes %d, file exists %v, title rows %d; want the file and the title gone",
					err, removes.Load(), exists(t, dir, "Heat (1995).mkv"), live)
			}
		})
	}
}

// The lowest file-removing helpers of delete_files.go are a hard stop of their own.
func TestSandboxRemoveHelpersDeleteNothing(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.svc.sandbox = sandbox
			dir := t.TempDir()
			writeFile(t, dir, "Film/Film.mkv", "video")
			if err := os.MkdirAll(filepath.Join(dir, "Leer", "Staffel 1"), 0o755); err != nil {
				t.Fatal(err)
			}
			root, err := paths.NewRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			err = e.svc.removeFile(root, "Film/Film.mkv", paths.FileID{}, false)
			if sandbox != errors.Is(err, model.ErrSandbox) || (!sandbox && err != nil) {
				t.Errorf("removeFile = %v", err)
			}
			e.svc.removeEmptyFolders(map[string]fileTarget{"k": {root: root, rel: "Leer/Staffel 1"}})
			if got := exists(t, dir, "Film/Film.mkv"); got != sandbox {
				t.Errorf("file exists = %v, want %v", got, sandbox)
			}
			if got := exists(t, dir, "Leer"); got != sandbox {
				t.Errorf("empty folder exists = %v, want %v", got, sandbox)
			}
		})
	}
}
