// Package live will hold the live TV service of concept 28 (docs/planning/28-live-tv/): rights
// checks with 404 for anything not visible, live sessions with token and heartbeat, the streams
// with their hold reasons, admission and the shutdown. Nothing is built here yet; this file only
// fixes the boundaries the lint enforces from the first line of code on (architecture T-24,
// build step 0.5):
//
//   - Subpackages live below internal/live: mpegts (pure TS library), hub, ingest, spool,
//     catalog, guide and dvr (architecture section 3.2).
//   - The live TV tables have their own generated package store/liveq. Only internal/live/** and
//     internal/store/** may import it (depguard rule "liveq" in server/.golangci.yml, the pattern
//     of wishq).
//   - No live package reads or writes items, media_files or tracks (CLAUDE.md rule 2): live is
//     not on the allow list of the itemsaccess analyzer, and store/liveq is checked even though
//     the rest of internal/store is allowed.
//   - Every process start goes through internal/transcode (CLAUDE.md rule 3); replacing a process
//     (syscall.Exec, unix.Exec, syscall.ForkExec, os.StartProcess) is forbidden outside it.
//   - Every file access with user data goes through internal/paths (rule 4), stream endpoints are
//     http.Handler (rule 6).
//   - The test simulator internal/live/livetest is built only with the tag livetest; a release
//     binary that carries the tag or the package fails scripts/release-binary-check.sh.
package live
