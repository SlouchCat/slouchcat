import { focusManager, useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { liveKey, type LiveRecording } from './queries';
import { nextRecordingBoundary } from './recordingText';

// The recordings area of «Fernsehen» keeps itself current without polling (concept 32, 14.2):
// once at the next instant a recording starts or ends as far as the lists know, and when the
// window comes back to the front. Both end with the area (leaving the page).

/** No read sooner than this after the last one: a boundary right now never makes a loop. */
export const REFRESH_MIN_DELAY_MS = 15_000;
/** A boundary far ahead is waited for in steps (timers hold at most about 24 days). */
const REFRESH_MAX_DELAY_MS = 6 * 60 * 60_000;
/** The server needs a moment past the boundary to show the new state. */
const REFRESH_GRACE_MS = 2_000;

export function useRecordingsRefresh(
  running: readonly LiveRecording[] | undefined,
  upcoming: readonly LiveRecording[] | undefined,
): void {
  const queryClient = useQueryClient();

  useEffect(() => {
    const now = Date.now();
    const boundary = nextRecordingBoundary(running ?? [], upcoming ?? [], now);
    if (boundary === undefined) return undefined;
    const delay = Math.min(
      REFRESH_MAX_DELAY_MS,
      Math.max(REFRESH_MIN_DELAY_MS, boundary - now + REFRESH_GRACE_MS),
    );
    // Everything under `['live']`: the lists, the storage and the marks of the channel lines.
    const timer = setTimeout(
      () => void queryClient.invalidateQueries({ queryKey: liveKey }),
      delay,
    );
    return () => clearTimeout(timer);
  }, [queryClient, running, upcoming]);

  // The lists of recordings do not refetch on focus by themselves (every loaded page would be
  // read again): the area asks for its views when the window is back.
  useEffect(
    () =>
      focusManager.subscribe((focused) => {
        if (focused) void queryClient.invalidateQueries({ queryKey: ['live', 'recordings'] });
      }),
    [queryClient],
  );
}
