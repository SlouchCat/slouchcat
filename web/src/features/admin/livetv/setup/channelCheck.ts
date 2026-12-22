import type { QueryClient } from '@tanstack/react-query';
import {
  checkLiveChannel,
  liveStatusQuery,
  searchLiveAdminChannels,
  type LiveAdminChannel,
} from '../queries';
import type { LiveListMember } from './stepQueries';

// Whether a channel is received (concept 34, 4.5 point 4). `checkLiveChannel` only starts a
// reception and says nothing about its outcome, so this file, and nothing else, reads the outcome
// from what the server reports elsewhere: the formats a reception learns, and the state of the
// source. Once the server answers with a result per channel, only this file changes.

/** `unknown`: no slot came free in time, or the server did not say enough. */
export type CheckResult = 'signal' | 'silent' | 'unknown';

const POLL_MS = 2_000;
/**
 * The companion calls a group silent after 5 s without data; a picture needs a few more to be
 * recognised. A channel that nothing was known of before has formats by then, or no signal.
 */
const SILENT_AFTER_MS = 15_000;
/** The longest wait: a slot may have to come free first, an older fault has to pass. */
const GIVE_UP_MS = 60_000;

/** The problems of a source that say its multicast channels do not arrive. */
const NETWORK_FAULTS: readonly string[] = [
  'no_multicast_data',
  'some_groups_silent',
  'multicast_stopped',
  'companion_missing',
  'grant_missing',
];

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

async function readChannel(
  { channelId, name, sourceId }: LiveListMember,
  signal: AbortSignal,
): Promise<LiveAdminChannel | undefined> {
  const filter = { q: name, sourceIds: [sourceId] };
  const page = await searchLiveAdminChannels({ filter, limit: 100 }, signal);
  return page.channels.find((channel) => channel.id === channelId);
}

const hasFormats = (channel: LiveAdminChannel | undefined): boolean =>
  (channel?.formats?.length ?? 0) > 0;

/** Receives the channel once and says whether a signal came; rejects when aborted. */
export async function checkSignal(
  queryClient: QueryClient,
  member: LiveListMember,
  signal: AbortSignal,
): Promise<CheckResult> {
  // Formats learned earlier prove nothing about now; then only the state of the source counts.
  const wasKnown = hasFormats(await readChannel(member, signal));
  signal.throwIfAborted();
  const { state } = await checkLiveChannel(member.channelId);
  const startedAt = Date.now();
  for (;;) {
    await wait(POLL_MS, signal);
    const channel = await readChannel(member, signal);
    if (channel?.unplayable) return 'silent';
    if (!wasKnown && hasFormats(channel)) return 'signal';
    const elapsed = Date.now() - startedAt;
    if (elapsed >= SILENT_AFTER_MS) {
      if (wasKnown) {
        const status = await queryClient.fetchQuery({ ...liveStatusQuery, staleTime: 0 });
        const source = status.sources.find((entry) => entry.id === member.sourceId);
        const hasFault = status.problems.some(
          (problem) =>
            problem.sourceId === member.sourceId && NETWORK_FAULTS.includes(problem.kind),
        );
        if (source?.state === 'receiving' && !hasFault) return 'signal';
      } else if (state === 'running') {
        return 'silent';
      }
    }
    if (elapsed >= GIVE_UP_MS) return state === 'queued' ? 'unknown' : 'silent';
  }
}
