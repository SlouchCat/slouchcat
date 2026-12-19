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
//     Truncate and the others named in fileFuncs in sites_test.go), the same-named methods of
//     *os.Root, and Chmod, Chown and Truncate of *os.File. A function used as a value, not called,
//     is a site as well.
//   - live: in a package below internal/live only, every call of Do, Get and Head of *http.Client
//     and of the package-level client, of RoundTrip of http.RoundTripper and *http.Transport, of
//     Dial and DialContext of *net.Dialer and of net.Dial, DialTimeout, DialTCP, DialUDP, DialIP
//     and DialUnix, a GET too (concept 31; ADR 0057, addenda): every request of live TV is judged.
//     Since the decision of 14 December 2026 live TV runs in sandbox mode as in production; its
//     sites are classed by rule 13's wording (GET: reads; the companion socket: inside).
//     TestSandboxLiveFinderReportsNewSite injects such a reception into a live package and into
//     another one and checks that only the first is a site.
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
//   - marked: the function writes or deletes only in a folder whose marker belongs to the running
//     mode (concept 32, K32-S-02, K32-S-18 and K32-S-20: the recording folder and its marker
//     .slouchcat-recordings). It is neither blocked (what sandbox mode created itself runs there)
//     nor simply inside (it stays in the installation only while the marker fits). The function
//     reads and compares the marker itself before it writes, and never changes an existing marker;
//     the one write without a marker is a new marker in an empty folder, which then carries the
//     running mode. Like blocked, the fifth field names the TestSandbox… tests (several separated
//     by commas), each of which must exist; their wrong counterpart is a folder with the marker of
//     production in sandbox mode, and they prove that no write and no new entry arrives there and
//     that the marker stays the same byte for byte. Only a file site can be marked.
//   - helper: the function writes at a path or below a root its caller chooses (a path, a
//     directory, an *os.Root or a paths.Root parameter: paths.Remove, fetch.Fetch, the podcast
//     download's functions below the root it opens, metadata's functions below the cache root their
//     caller opens). The site is not judged itself; instead every use of the function anywhere in
//     the module is a file site in the calling function, which needs its own line. Helpers of
//     helpers work the same way, so the chain ends at the function that chooses the place, and that
//     one is judged.
//
// For the kind file only, a whole package can be classified inside with the function "*", when the
// package never receives a path inside a library root for writing. A package line covers only the
// package's own uses of package os: a use that is a site because it calls a helper always needs an
// exact line, also in a package with a package line (otherwise such a package could call
// paths.Remove on a library root unseen). An exported function of such a package that writes where
// its caller says is a helper of its own line (store.StageRestore, updater.WriteJSONOwned). Packages
// that handle library roots are listed function by function.
//
// # Blocked entries and reviewed claims
//
// A blocked entry is either a function whose own body returns model.ErrSandbox in sandbox mode
// before it writes or sends (seerr and arr exchange, library podcastDownload, CheckPodcastFolder,
// sweepPodcastLeftovers, removeFile, removeEmptyFolders), or it is reached only through such a
// place. The second kind is a reviewed claim about reachability, which the scan does not prove:
// the Telegram client's call, the SMTP sender's deliver and auth and the Web Push sender's Send are
// reached only through package notify, whose New replaces the three senders with refusing ones in
// sandbox mode (sandboxMailer, sandboxPusher, sandboxTelegram) behind the guards of deliver,
// sendOn, TestChannel, SendTestEmail, CreateTelegramLink and the Telegram poll. The guard tests
// named on those lines prove the entry points (TestSandboxSendersRefuse: New installs the refusing
// senders; TestSandboxDeliveriesSkipped, TestSandboxTestMessagesRefused,
// TestSandboxTelegramNoPollNoLink: the guards). A new caller of these senders outside notify is not
// caught by this test; review it.
//
// # Excluded packages and limits
//
// Not scanned are the developer tools (tools/..., cmd/apicheck) and the test helper packages named
// in testHelperPackages (arrtest, livetest, radiotest, seerrtest, storetest, vistest). A non-test
// file of a scanned package that imports an excluded package fails the test. The scan does not
// follow interface dispatch, build tags other than the default, raw system calls or the files a
// child process (ffmpeg) writes at a path it is given.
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
// checks that no row is empty and that every named test exists. The number of rows is the constant
// tableRows in rows_test.go: the test does not read docs/ across the module border, so a new row of
// table 8.1 has to be added by hand there and in rows.txt.
//
// # The wiring of the switch (TestSandboxSwitchIsWired)
//
// Every function named WithSandbox in the module is called at least once in non-test code; in
// cmd/slouchcat a call passes the configuration's field Sandbox (cfg.Sandbox), elsewhere the
// caller's own field sandbox (s.sandbox); no call passes a constant or another expression. Removing
// one wiring line therefore fails the test.
package sandboxguard
