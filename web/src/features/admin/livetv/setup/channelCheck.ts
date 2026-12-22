import type { QueryClient } from '@tanstack/react-query';
import { checkLiveChannel, liveStatusQuery, type LiveChannelCheck } from '../queries';

// «Sender prüfen» with its outcome (concept 34, 4.5 point 4): `checkLiveChannel` asks for the check
// and names it, `getLiveStatus` has the last check of every channel.

const POLL_MS = 2_000;
/**
 * A check may wait for a free slot, after a restart of the server for up to a minute; a silent
 * channel takes about 30 s to be sure. Past these waits nobody knows, which is no «no signal».
 */
const QUEUED_FOR_MS = 120_000;
const RUNNING_FOR_MS = 90_000;

const wait = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    signal.throwIfAborted();
    const stop = () => {
      clearTimeout(timer);
      reject(signal.reason as Error);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', stop);
      resolve();
    }, ms);
    signal.addEventListener('abort', stop, { once: true });
  });

export const isChecking = (check: LiveChannelCheck): boolean =>
  check.state === 'queued' || check.state === 'running';

/**
 * Checks a channel and waits for the outcome; `onState` hears of every answer on the way. Null
 * when there is no outcome: a newer check took its place, or it took too long. Rejects when the
 * check was refused, or aborted.
 */
export async function checkChannel(
  queryClient: QueryClient,
  channelId: number,
  signal: AbortSignal,
  onState: (check: LiveChannelCheck) => void,
): Promise<LiveChannelCheck | null> {
  let check = await checkLiveChannel(channelId);
  signal.throwIfAborted();
  let since = Date.now();
  for (;;) {
    onState(check);
    if (!isChecking(check)) return check;
    const limit = check.state === 'queued' ? QUEUED_FOR_MS : RUNNING_FOR_MS;
    if (Date.now() - since >= limit) return null;
    await wait(POLL_MS, signal);
    // The server may be away for a moment; the next question comes anyway.
    const status = await queryClient
      .fetchQuery({ ...liveStatusQuery, staleTime: 0 })
      .catch(() => null);
    signal.throwIfAborted();
    if (!status) continue;
    const now = status.checks?.find((entry) => entry.id === check.id);
    if (!now) return null;
    if (now.state !== check.state) since = Date.now();
    check = now;
  }
}
