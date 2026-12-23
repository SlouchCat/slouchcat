package live

import (
	"slices"
	"testing"
)

// TestTiles: entries of one group of the source that differ only in the quality are one tile; a backup
// channel, another group and another name are not (concept 34, section 4.3).
func TestTiles(t *testing.T) {
	first, ok := tileKeyOf(1, "RTL FHD")
	if !ok {
		t.Fatal("RTL FHD has no tile")
	}
	for name, want := range map[string]bool{"RTL": true, "rtl  HD": true, "RTL sd": true, "RTL UHD": true, "RTL HEVC": true,
		"RTL ZWEI HD": false, "RTL HD backup": false, "RTL +1 HD": false, "RTL ALT": false} {
		if k, ok := tileKeyOf(1, name); (ok && k == first) != want {
			t.Errorf("%s in the tile of RTL FHD: %v, want %v", name, !want, want)
		}
	}
	if k, _ := tileKeyOf(2, "RTL HD"); k == first {
		t.Error("the same name in another group is in the tile")
	}
	for name, want := range map[string]string{"DE: RTL FHD": "DE: RTL", "HD": "HD", "RTL": "RTL", "RTL HD (backup)": "RTL HD (backup)"} {
		if got := tileName(name); got != want {
			t.Errorf("tileName(%q) = %q, want %q", name, got, want)
		}
	}
	got := []string{"SD", "", "HEVC", "4K", "HD", "FHD", "8K"}
	slices.SortFunc(got, func(a, b string) int { return qualityRank(a) - qualityRank(b) })
	if want := []string{"FHD", "HD", "4K", "HEVC", "", "SD", "8K"}; !slices.Equal(got, want) {
		t.Errorf("preselection %q, want %q", got, want)
	}
}
