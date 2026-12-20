import { focusManager, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { liveKey, type LiveRecording } from './queries';
import { nextRecordingBoundary } from './recordingText';

// The recordings of «Fernsehen» keep themselves current without polling (concept 32, 14.2): once
// at the next instant a recording starts or ends as far as the lists know, and when the window
// comes back to the front. Both end with the page. Every read plans anew (`updatedAt`), also when
// the answer is the same: a boundary beyond one step is followed step by step, and a running
// recording whose window has passed is asked about again a few times (H-neu-2).

/** No read sooner than this after the last one: a boundary right now never makes a loop. */
export const REFRESH_MIN_DELAY_MS = 15_000;
/** A boundary far ahead is waited for in steps (timers hold at most about 24 days). */
export const REFRESH_MAX_DELAY_MS = 6 * 60 * 60_000;
/** The server needs a moment past the boundary to show the new state. */
const REFRESH_GRACE_MS = 2_000;
/**
 * How often a recording that still runs past the end of its window is asked about: after 15 s,
 * then 30 s, 60 s, 120 s. Then no more until something else changes (no endless loop).
 */
export const REFRESH_OVERDUE_TRIES = 4;

/** The running recordings whose window has ended at `now`, as one key. */
const overdueKey = (running: readonly LiveRecording[], now: number): string =>
  running
    .filter((recording) => Date.parse(recording.windowEnd) <= now)
    .map((recording) => recording.id)
    .sort()
    .join(',');

/**
 * @param running the first page of «Läuft gerade»
 * @param upcoming the first page of «Geplant»
 * @param updatedAt when those lists were read last (the newer `dataUpdatedAt` of the two)
 */
export function useRecordingsRefresh(
  running: readonly LiveRecording[] | undefined,
  upcoming: readonly LiveRecording[] | undefined,
  updatedAt: number,
): void {
  const queryClient = useQueryClient();
  // The overdue recordings, how often a read still showed them running, and that read.
  const overdue = useRef({ key: '', tries: 0, at: 0 });

  useEffect(() => {
    const now = Date.now();
    const delays: number[] = [];
    const boundary = nextRecordingBoundary(running ?? [], upcoming ?? [], now);
    if (boundary !== undefined) {
      delays.push(
        Math.min(
          REFRESH_MAX_DELAY_MS,
          Math.max(REFRESH_MIN_DELAY_MS, boundary - now + REFRESH_GRACE_MS),
        ),
      );
    }
    const key = overdueKey(running ?? [], now);
    const last = overdue.current;
    // A new read that still shows the same overdue recordings counts as one more try.
    const tries = key === '' || key !== last.key ? 0 : last.tries + (updatedAt !== last.at ? 1 : 0);
    overdue.current = { key, tries, at: updatedAt };
    if (key !== '' && tries < REFRESH_OVERDUE_TRIES) delays.push(REFRESH_MIN_DELAY_MS * 2 ** tries);
    if (delays.length === 0) return undefined;
    // Everything under `['live']`: the lists, the storage and the marks of the channel lines.
    const timer = setTimeout(
      () => void queryClient.invalidateQueries({ queryKey: liveKey }),
      Math.min(...delays),
    );
    return () => clearTimeout(timer);
  }, [queryClient, running, upcoming, updatedAt]);

  // The lists of recordings do not refetch on focus by themselves (every loaded page would be
  // read again): the page asks for its views when the window is back.
  useEffect(
    () =>
      focusManager.subscribe((focused) => {
        if (focused) void queryClient.invalidateQueries({ queryKey: ['live', 'recordings'] });
      }),
    [queryClient],
  );
}
