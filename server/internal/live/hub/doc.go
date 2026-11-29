// Package hub is the distributor of one received channel (concept 28, architecture T-6 to T-8
// and 3.2, streaming 3.1 to 3.7): a ring of unchanged TS packets in memory outside the Go heap,
// the index of entry points (GOP index) with the tables in force, an unfolded 64-bit clock,
// sections and discontinuities, readers and measurements. No network, no database, no
// goroutine of its own: the receiver writes from its goroutine, readers read from theirs.
//
// Rules the package keeps:
//
//   - One writer, many readers. The writer never waits for a reader and takes no lock a reader
//     holds while copying; the index lock is held only to add and drop entries (streaming 3.5).
//   - Readers copy and check afterwards whether the writer has overwritten what they copied; if
//     so they drop the copy and continue at the next entry point after a gap (T-8).
//   - A new reader starts at the last complete GOP, preferring a closed entry point; with only
//     the newest entry point in the ring it starts there (no fast start). There is no read by
//     wall-clock time, and readers only move forward (streaming 3.7).
//   - The ring holds at most Length of stream time (15 s, four segment durations for long
//     segments, never over 30 s) and at most 96 MiB; it never grows in place (T-7).
//   - A new section starts only with a changed set of PIDs, a changed codec, changed picture
//     parameters or a new source; a jump of the clock is a discontinuity within the section
//     (T-6, streaming 3.4).
package hub
