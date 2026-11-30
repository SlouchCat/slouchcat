//go:build linux

package storage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Review of stage 4, item 13: a container that restarts without the drive shows the folder of the
// host below it as a mount, so being mounted proves nothing («nie auf die Platte darunter»). Every
// folder that was a location and lost its proof is refused without the confirmation for exactly
// its state, and nothing is written before; that holds for the folder of the factory too.
func TestStorageRenewalNeedsConfirmation(t *testing.T) {
	empty := func(r *rig, dir string) {
		for _, f := range files(r.t, dir) {
			must(r.t, os.RemoveAll(filepath.Join(dir, f)))
		}
	}
	for _, c := range []struct {
		name, reason string
		lose         func(r *rig, dir string)
	}{
		{"network drive missing", model.LiveStorageRenewalOtherFS, func(r *rig, dir string) {
			empty(r, dir)
			r.set(func() { r.fsType = "ext4" })
		}},
		{"network drive missing, marker copied", model.LiveStorageRenewalOtherFS, func(r *rig, _ string) {
			r.set(func() { r.fsType = "ext4" })
		}},
		{"another disk of the same type", model.LiveStorageRenewalOtherDevice, func(r *rig, dir string) {
			empty(r, dir)
			r.set(func() { r.dev = 5 })
		}},
		{"another disk with the same number", model.LiveStorageRenewalNoProof, empty},
		{"marker of another location", model.LiveStorageRenewalOtherMarker, func(r *rig, dir string) {
			must(r.t, os.WriteFile(filepath.Join(dir, markerName), []byte(ulid.Make().String()), 0o600))
		}},
	} {
		for _, place := range []string{"mount", "factory"} {
			t.Run(c.name+", "+place, func(t *testing.T) {
				r := newRig(t)
				r.fsType = "nfs"
				r.start()
				if place == "mount" {
					_, err := r.m.SetLocation(t.Context(), r.other, "")
					must(t, err)
				}
				old := r.row()
				c.lose(r, old.Path)
				r.m = r.manager(false)
				r.start()
				r.wantHealth(HealthMissing)

				before := files(t, r.base)
				marker, _ := os.ReadFile(filepath.Join(old.Path, markerName))
				check := untouched(t, old.Path, filepath.Dir(old.Path))
				v, err := r.m.Validate(t.Context(), old.Path)
				must(t, err)
				re := v.Renewal
				if !v.OK || re == nil || re.Reason != c.reason || re.PreviousFSType != "nfs" || re.FSType == "" || re.Confirmation == "" {
					t.Fatalf("validation %+v, renewal %+v", v, re)
				}
				_, err = r.m.SetLocation(t.Context(), old.Path, "")
				wantFieldOf(t, err, "confirmation", "required")
				_, err = r.m.SetLocation(t.Context(), old.Path, "true")
				wantFieldOf(t, err, "confirmation", "changed")
				// The folder changes after the administrator looked: the confirmation is void.
				r.set(func() { r.dev++ })
				_, err = r.m.SetLocation(t.Context(), old.Path, re.Confirmation)
				wantFieldOf(t, err, "confirmation", "changed")
				r.set(func() { r.dev-- })
				check()
				now, _ := os.ReadFile(filepath.Join(old.Path, markerName))
				if after := files(t, r.base); !slices.Equal(after, before) || string(now) != string(marker) || r.row().ID != old.ID {
					t.Fatalf("written before the confirmation: %v, before %v", after, before)
				}

				_, err = r.m.SetLocation(t.Context(), old.Path, re.Confirmation)
				must(t, err)
				if row := r.row(); row.ID <= old.ID || row.Health != HealthReady {
					t.Fatalf("row %+v, was %+v", row, old)
				}
				r.place()
			})
		}
	}
}

// What the server can prove needs no question: with its marker on its file system the folder is
// the old one. Where it can prove that nothing is mounted, no confirmation helps.
func TestStorageRenewalProof(t *testing.T) {
	r := newRig(t).start()
	_, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	row, marker := r.row(), filepath.Join(r.other, markerName)
	back := move(t, marker, filepath.Join(r.base, "aside"))
	r.check()
	r.wantHealth(HealthMissing)
	v, err := r.m.Validate(t.Context(), r.other)
	must(t, err)
	confirmation := v.Renewal.Confirmation

	mounts := r.mounts
	r.set(func() { r.mounts = slices.Clone(mounts); r.mounts[2].ID++ })
	_, err = r.m.SetLocation(t.Context(), r.other, confirmation)
	wantField(t, err, model.LiveStorageCheckMounted)
	_, err = r.m.prepare(r.other, confirmation)
	wantErr(t, err, errNotMounted)
	wantFiles(t, r.other)
	r.set(func() { r.mounts = mounts })

	back()
	r.set(func() { r.dev = 3 })
	if v, err = r.m.Validate(t.Context(), r.other); err != nil || !v.OK || v.Renewal != nil {
		t.Fatalf("validation %+v, renewal %+v, %v", v, v.Renewal, err)
	}
	_, err = r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	if again := r.row(); again.MarkerID != row.MarkerID {
		t.Fatalf("marker %s, was %s", again.MarkerID, row.MarkerID)
	}
}

// A detour over another location does not avoid the question.
func TestStorageRenewalAfterDetour(t *testing.T) {
	r := newRig(t).start()
	factory := r.row().Path
	for _, p := range []string{r.other, factory} {
		_, err := r.m.SetLocation(t.Context(), p, "")
		must(t, err)
	}
	must(t, os.Remove(filepath.Join(r.other, markerName)))
	_, err := r.m.SetLocation(t.Context(), r.other, "")
	wantFieldOf(t, err, "confirmation", "required")
	wantFiles(t, r.other)
	if p := r.place(); p.Root.Dir() != factory {
		t.Fatalf("place %+v", p)
	}
}
