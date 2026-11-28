// Package sandboxguard holds the list test of the sandbox mode (concept 29, section 8.4, guard 2;
// ADR 0057). It contains no production code, only this description, two checked lists and their
// tests.
//
// # The sites list (sites.txt, TestSandboxCoversEveryOutwardSite)
//
// The test loads every package of the server module with type information (no test files) and
// finds the places that can have an effect outside the installation. A site has a kind:
//
//   - http: a call of net/http.NewRequest or NewRequestWithContext whose method is not the constant
//     GET or HEAD (a method held in a variable or parameter is a site), every call of
//     net/http.Post and PostForm and of the same methods of *http.Client, and every assignment to
//     the field Method of an http.Request.
//   - smtp: every use of package net/smtp.
//   - webpush: every use of the Web Push library (github.com/SherClockHolmes/webpush-go).
//   - file: every use of a function of package os that creates, changes or removes something in
//     the file system (Create, OpenFile unless the flag is a constant that opens for reading only,
//     without O_CREATE, O_TRUNC or O_APPEND, WriteFile, Mkdir, Remove, Rename, Link, Chmod, Chtimes,
//     Truncate and the others named in fileFuncs in sites_test.go), and the same-named methods of
//     *os.Root. A function used as a value, not called, is a site as well.
//
// A site is identified by kind, package path below the module and the enclosing function or method
// (for example "file internal/library (*Service).writePodcastMetadata"), never by a line number.
// Several uses of one kind in one function are one site. A function literal belongs to the
// function that contains it; code outside any function is "package-level".
//
// Every site needs one line in sites.txt:
//
//	<kind> <package> <function> <class> [<guard tests>] <reason>
//
// The classes are:
//
//   - blocked: refused in sandbox mode. The fifth field names the TestSandbox… test (several
//     separated by commas) that proves the block; each must exist in a _test.go file of the module.
//   - reads: the call changes nothing on the other side although it is no GET (a login, a GraphQL
//     or SPARQL query, a probe).
//   - inside: the effect stays inside the installation (section 8.2 of the paper: the updater
//     companion on the internal network, the config, cache and deploy folders).
//   - helper: the function writes at a path its caller chooses (paths.Remove, fetch.Fetch). The
//     site is not judged itself; instead every use of the function anywhere in the module is a file
//     site in the calling function, which needs its own line. Helpers of helpers work the same way.
//
// For the kind file only, a whole package can be classified inside with the function "*", when the
// package never receives a path inside a library root for writing. Packages that handle library
// roots are listed function by function.
//
// # How to add a site
//
// When the test reports an unlisted outward site, decide first: if the call reaches the world
// outside the installation and changes something there (sends a message, writes in Seerr, Radarr
// or Sonarr, writes or deletes in a library root), block it in sandbox mode with an error that
// wraps model.ErrSandbox, write a TestSandbox… guard test with a fake counterpart, and list the
// site as blocked with that test. Only when it reads, or stays inside the installation, list it as
// reads or inside with the reason. A list entry that matches no site any more is stale and must be
// removed.
//
// # The row table (rows.txt, TestSandboxHasATestPerRow)
//
// One line per row of table 8.1 of docs/planning/29-drei-umgebungen.md with the guard tests that
// cover it, unit level and, where the row has a UI call, the API level in internal/api. The test
// checks that no row is empty and that every named test exists.
package sandboxguard
