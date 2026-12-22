package live

import (
	"slices"
	"strings"
)

// Qualities of a channel (concept 34, section 4.3): a provider lists «RTL FHD», «RTL HD» and «RTL SD»
// as three entries, the administration shows one tile. The grouping is computed when read, never
// stored; the tiles (tiles.go), the switch of the quality
// (lists_support.go) and the references of an old browser (lists_save.go) use it.

// qualityOrder is the preselection, the best first (concept 34, W-3): some browsers play 4K and HEVC
// only after a conversion in the server.
var qualityOrder = []string{"FHD", "HD", "4K", "HEVC", "", "SD"}

// qualityRank is the place of a quality in the preselection, 0 for the one taken first; an unknown
// value comes last.
func qualityRank(quality string) int {
	if i := slices.Index(qualityOrder, quality); i >= 0 {
		return i
	}
	return len(qualityOrder)
}

// tileName is the name of an entry without the word that names its quality; the name as it is for a
// backup channel, for one without a quality and for a name that is nothing else.
func tileName(name string) string {
	if nameBackup(name) || nameQuality(name) == "" {
		return name
	}
	words := strings.Fields(name)
	if len(words) < 2 {
		return name
	}
	return strings.Join(words[:len(words)-1], " ")
}

// tileKey names the tile an entry belongs to: entries of the same group of the source whose names are
// the same without the quality, regardless of case and white space.
type tileKey struct {
	sourceGroup int64
	name        string
}

// tileKeyOf returns the tile of an entry; false for a backup channel, which is always a tile of its own.
func tileKeyOf(sourceGroup int64, name string) (tileKey, bool) {
	if nameBackup(name) {
		return tileKey{}, false
	}
	return tileKey{sourceGroup: sourceGroup, name: strings.ToLower(strings.Join(strings.Fields(tileName(name)), " "))}, true
}
