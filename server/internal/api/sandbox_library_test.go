package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/library"
	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Guard test of sandbox mode at the API (concept 29 8.1 and 8.4, ADR 0057): on a server whose
// library service runs in sandbox mode, deleteItem with files and downloadPodcastEpisodes answer
// 409 sandbox and the file stays; getLibrary shows the podcast folder as not writable (read_only).
// With the switch off the file goes, the download is queued and the folder is writable.
func TestSandboxLibraryRefusedAtTheAPI(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			pf := newProfileFixture(t)
			f := pf.f
			a := f.Audio
			log := vistest.Logger()
			ring, err := secrets.Load(t.TempDir(), log)
			if err != nil {
				t.Fatal(err)
			}
			lib := library.New(f.DB, jobs.NewQueue(f.DB.Write, nil), transcode.Runner{}, log, library.WithSandbox(sandbox))
			pods := metadata.New(f.DB, jobs.NewQueue(f.DB.Write, nil), nil, t.TempDir(), transcode.Runner{}, log,
				metadata.WithPodcastSettingHooks(lib.PodcastSavable, lib.QueuePodcastSettingChanged),
				metadata.WithPodcastStates(lib.PodcastStates), metadata.WithSandbox(sandbox))
			o := pf.opts
			o.Admin = admin.New(f.DB, pf.a, lib, ring, &authTestTMDB{}, func(string) string { return "" }, log).
				WithPodcasts(pods).WithPodcastStorage(lib).WithTitleDeletion(lib)
			h := NewHandler(o)

			// getLibrary of a podcast library with a podcast folder.
			dir := t.TempDir()
			pr, err := paths.NewRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			fsType, err := paths.FSTypeAt(pr, ".")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := appq.New(f.DB.Write).InsertLibraryRoot(context.Background(), appq.InsertLibraryRootParams{LibraryID: a.PodcastLibraryID,
				Path: dir, FsType: string(fsType), Watch: "poll", Content: model.RootPodcast,
				Providers: model.ProvidersJSON(model.DefaultProviders(model.RootPodcast)), Now: 1}); err != nil {
				t.Fatal(err)
			}
			var l struct {
				PodcastFolder *struct {
					Writable bool   `json:"writable"`
					Problem  string `json:"problem"`
				} `json:"podcastFolder"`
			}
			rec := send(t, h, http.MethodGet, fmt.Sprintf("%s/admin/libraries/%d", BasePath, a.PodcastLibraryID), "p18", "", nil)
			wantStatus(t, rec, http.StatusOK)
			decode(t, rec, &l)
			switch {
			case l.PodcastFolder == nil:
				t.Error("getLibrary: no podcastFolder")
			case sandbox && (l.PodcastFolder.Writable || l.PodcastFolder.Problem != model.PodcastFolderReadOnly):
				t.Errorf("getLibrary in sandbox mode: podcastFolder %+v, want not writable, read_only", *l.PodcastFolder)
			case !sandbox && (!l.PodcastFolder.Writable || l.PodcastFolder.Problem != ""):
				t.Errorf("getLibrary: podcastFolder %+v, want writable", *l.PodcastFolder)
			}
			if names, err := os.ReadDir(dir); err != nil || len(names) != 0 {
				t.Errorf("podcast folder after getLibrary: %v %v, want empty", names, err)
			}

			// downloadPodcastEpisodes («Laden»).
			rec = send(t, h, http.MethodPost, BasePath+"/admin/podcasts/"+a.Podcast.ID+"/download", "p18",
				`{"episodeIds":["`+a.EnclosureOnly.ID+`"]}`, nil)
			if refused := rec.Code == http.StatusConflict && problemCode(t, rec) == "sandbox"; refused != sandbox ||
				(!sandbox && rec.Code != http.StatusAccepted) {
				t.Errorf("downloadPodcastEpisodes: %d %s", rec.Code, rec.Body.String())
			}

			// deleteItem with files, on a preview with the files' identities recorded.
			path := BasePath + "/admin/items/" + fixtureFilm6 + "/deletion"
			var preview gen.ItemDeletionPreview
			decode(t, send(t, h, http.MethodGet, path, "p18", "", nil), &preview)
			for _, file := range preview.Files {
				fi, err := os.Lstat(filepath.Join(file.RootPath, filepath.FromSlash(file.Path)))
				if err != nil {
					t.Fatal(err)
				}
				st := fi.Sys().(*syscall.Stat_t)
				f.RecordFileIdentity(t, file.Path, st.Dev, st.Ino)
			}
			rec = send(t, h, http.MethodGet, path, "p18", "", nil)
			wantStatus(t, rec, http.StatusOK)
			decode(t, rec, &preview)
			if len(preview.Files) == 0 || !preview.FilesDeletable {
				t.Fatalf("preview = %+v", preview)
			}
			first := filepath.Join(preview.Files[0].RootPath, filepath.FromSlash(preview.Files[0].Path))
			body := fmt.Sprintf(`{"mode":"files","expectedFiles":{"count":%d,"hash":%q},"confirmTitle":%s}`,
				preview.ExpectedFiles.Count, preview.ExpectedFiles.Hash, strconv.Quote(preview.ConfirmTitle))
			rec = send(t, h, http.MethodPost, path, "p18", body, nil)
			_, statErr := os.Lstat(first)
			if sandbox {
				if rec.Code != http.StatusConflict || problemCode(t, rec) != "sandbox" || statErr != nil {
					t.Errorf("deleteItem with files in sandbox mode: %d %s, file %v; want 409 sandbox and the file kept", rec.Code, rec.Body.String(), statErr)
				}
				// The title is still there: its preview answers with the same files.
				rec = send(t, h, http.MethodGet, path, "p18", "", nil)
				wantStatus(t, rec, http.StatusOK)
				var again gen.ItemDeletionPreview
				decode(t, rec, &again)
				if again.ExpectedFiles != preview.ExpectedFiles {
					t.Errorf("files after the refused delete = %+v, want %+v", again.ExpectedFiles, preview.ExpectedFiles)
				}
				return
			}
			if rec.Code != http.StatusOK || statErr == nil {
				t.Errorf("deleteItem with files: %d %s, file %v; want 200 and the file gone", rec.Code, rec.Body.String(), statErr)
			}
		})
	}
}
