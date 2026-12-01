package dvr_test

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// Rule 13, interpretation Z-2: the writer creates files only below the folder the location opened
// (Space.OpenRoot). When the location refuses to open a place, as package storage does in sandbox
// mode for every folder outside the cache, nothing is written there: the recording gets a gap
// «storage_missing».
func TestSandboxRecordingWriterOnlyBelowOpenedRoot(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.space.Refuse(1, true)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(10 * time.Second)
	r.settle(w)
	res := r.stop(w)
	if files := dvwFiles(t, r.dir); len(files) != 0 || res.Parts != 0 {
		t.Fatalf("files %v, result %+v", files, res)
	}
	if g := r.gaps(dvwRecA); len(g) != 1 || g[0].reason != string(dvr.GapStorageMissing) {
		t.Fatalf("gaps %+v", g)
	}

}
