package vistest

import (
	"context"
	"testing"
)

// Helpers for the recording tests (concept 32): they change and count title rows, which only
// packages allowed by the itemsaccess analyzer may do, so they live here.

// SetTMDBID sets the TMDB id of a title, so a test can give a recording a match that names a
// title of the library.
func (f *Fixture) SetTMDBID(t testing.TB, itemID string, tmdbID int64) {
	t.Helper()
	exec(t, f.DB, `UPDATE items SET tmdb_id = ? WHERE id = ?`, tmdbID, itemID)
}

// LibraryRows returns the number of rows in items plus the number in media_files, so a test can
// show that an operation leaves the library as it was.
func (f *Fixture) LibraryRows(t testing.TB) int {
	t.Helper()
	var n int
	if err := f.DB.Read.QueryRowContext(context.Background(), `SELECT (SELECT count(*) FROM items) + (SELECT count(*) FROM media_files)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
