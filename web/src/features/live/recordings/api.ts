import type { components } from '@slouchcat/api-client';
import {
  infiniteQueryOptions,
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query';
import { api, request } from '@/api/client';
import { liveKeys } from '../queries';

// The viewer's API calls of the recordings (contract 1.52.0, concept 28 stage 5, 08 2.4, 2.10,
// 2.11). Every call answers 404 without the effective right «Aufnahmen» (rule 12: the server
// decides, never 403); the primary profile reaches the recordings of its profiles with an age
// limit also without its own «Live-TV» (A-12). The server says per row what the profile may do
// (`actions`); the pages show only those buttons.

export type LiveRecordingBrief = components['schemas']['LiveRecordingBrief'];
export type LiveRecording = components['schemas']['LiveRecording'];
export type LiveRecordingPage = components['schemas']['LiveRecordingPage'];
export type LiveRecordingState = components['schemas']['LiveRecordingState'];
export type LiveRecordingCreate = components['schemas']['LiveRecordingCreate'];
export type LiveRecordingUpdate = components['schemas']['LiveRecordingUpdate'];
export type LiveRecordingPreview = components['schemas']['LiveRecordingPreview'];
export type LiveRecordingUsage = components['schemas']['LiveRecordingUsage'];
export type LiveRecordingGap = components['schemas']['LiveRecordingGap'];
export type LiveWarning = components['schemas']['LiveWarning'];
export type LiveWarningKind = components['schemas']['LiveWarningKind'];
export type LiveRecordingWarnings = components['schemas']['LiveRecordingWarnings'];
export type LiveProfileRecordings = components['schemas']['LiveProfileRecordings'];
export type LiveRetention = components['schemas']['LiveRetentionSuggestion'];
/** The stack of a rule among the recordings (LS-08, contract 1.53.0). */
export type LiveRecordingSeries = components['schemas']['LiveRecordingSeries'];
/** The orders of `listLiveRecordings` (LS-08 «Sortierung»). */
export type LiveRecordingSort = 'newest' | 'oldest' | 'channel' | 'title' | 'size' | 'expiring';

/** The states of a recording that is being written (LS-08 «Läuft»). */
export const RUNNING_STATES: readonly LiveRecordingState[] = [
  'waiting',
  'recording',
  'recording_gap',
];
/** The states of the grid of LS-08: finished, with gaps or cancelled with data (11 3.6). */
export const DONE_STATES: readonly LiveRecordingState[] = ['completed', 'incomplete', 'cancelled'];

export const isRunningState = (state: LiveRecordingState) => RUNNING_STATES.includes(state);

/** A page of the list asks for this many rows (the contract allows 100). */
export const RECORDING_PAGE = 60;

export const recordingKeys = {
  all: [...liveKeys.all, 'recordings'] as const,
  list: (params: RecordingListParams) => [...liveKeys.all, 'recordings', 'list', params] as const,
  usage: (profileId?: number) => [...liveKeys.all, 'recordings', 'usage', profileId ?? 0] as const,
  recording: (id: string) => [...liveKeys.all, 'recordings', 'one', id] as const,
  warnings: [...liveKeys.all, 'recordings', 'warnings'] as const,
  profiles: [...liveKeys.all, 'recordings', 'profiles'] as const,
};

export interface RecordingListParams {
  view?: 'library' | 'upcoming';
  state?: LiveRecordingState[];
  profileId?: number;
  sort?: LiveRecordingSort;
  /** The recordings of one rule (LS-08 `?series=`, contract 1.53.0). */
  ruleId?: string;
}

const readPage = (params: RecordingListParams, offset: number, signal: AbortSignal) =>
  request(
    api.GET('/live/recordings', {
      params: { query: { ...params, offset, limit: RECORDING_PAGE } },
      signal,
    }),
  );

/** The recordings (or the appointments) of a filter page by page («Weitere laden»). */
export const recordingListQuery = (params: RecordingListParams) =>
  infiniteQueryOptions({
    queryKey: recordingKeys.list(params),
    queryFn: ({ pageParam, signal }) => readPage(params, pageParam, signal),
    initialPageParam: 0,
    getNextPageParam: (last: LiveRecordingPage) => {
      const next = last.offset + last.items.length;
      return last.items.length > 0 && next < last.total ? next : undefined;
    },
    retry: false,
  });

/** The number of the own appointments (LS-08 «Geplant (5)»). */
export const upcomingCountQuery = queryOptions({
  queryKey: [...liveKeys.all, 'recordings', 'upcomingCount'] as const,
  queryFn: async ({ signal }): Promise<number> =>
    (
      await request(
        api.GET('/live/recordings', {
          params: { query: { view: 'upcoming', limit: 1 } },
          signal,
        }),
      )
    ).total,
  retry: false,
});

/** The storage of the account as the profile sees it (LS-08, LS-14). */
export const recordingUsageQuery = (profileId?: number) =>
  queryOptions({
    queryKey: recordingKeys.usage(profileId),
    queryFn: ({ signal }): Promise<LiveRecordingUsage> =>
      request(
        api.GET('/live/recordings/usage', {
          params: { query: profileId === undefined ? {} : { profileId } },
          signal,
        }),
      ),
    retry: false,
  });

/** One recording with gaps, tracks and origin (LS-09). */
export const recordingQuery = (id: string) =>
  queryOptions({
    queryKey: recordingKeys.recording(id),
    queryFn: ({ signal }): Promise<LiveRecording> =>
      request(
        api.GET('/live/recordings/{recordingId}', {
          params: { path: { recordingId: id } },
          signal,
        }),
      ),
    retry: false,
  });

/** The conflicts and notes of the own appointments (LS-12, the band of LS-11). */
export const recordingWarningsQuery = queryOptions({
  queryKey: recordingKeys.warnings,
  queryFn: ({ signal }) => request(api.GET('/live/warnings', { signal })),
  retry: false,
});

/** The profiles with an age limit and their recordings, for the primary profile (LS-14). */
export const profileRecordingsQuery = queryOptions({
  queryKey: recordingKeys.profiles,
  queryFn: ({ signal }) =>
    request(api.GET('/live/profile-recordings', { params: { query: { limit: 100 } }, signal })),
  retry: false,
});

/** Reads every list, the usage and the warnings again after a change. */
function useRefreshRecordings() {
  const client = useQueryClient();
  return () => client.invalidateQueries({ queryKey: recordingKeys.all });
}

/** The times, the expected size and the warnings before a recording is stored (LD-01, LD-03). */
export function usePreviewRecording() {
  return useMutation({
    mutationFn: (body: LiveRecordingCreate) =>
      request(api.POST('/live/recordings/preview', { body })),
  });
}

/** Records a programme, a time by hand or now (LD-01, LD-03, LD-04); 200 with an existing row. */
export function useCreateRecording() {
  const refresh = useRefreshRecordings();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: LiveRecordingCreate) => request(api.POST('/live/recordings', { body })),
    onSettled: () =>
      Promise.all([
        refresh(),
        // The details of a programme carry `mine.recordingId` (LS-06).
        client.invalidateQueries({ queryKey: [...liveKeys.all, 'programme'] }),
      ]),
  });
}

/** Changes pre- and post-roll, times, channel, retention or notes of a row (LD-01, LD-03, LD-11). */
export function useUpdateRecording() {
  const refresh = useRefreshRecordings();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: LiveRecordingUpdate }) =>
      request(
        api.PATCH('/live/recordings/{recordingId}', {
          params: { path: { recordingId: id } },
          body,
        }),
      ),
    onSettled: refresh,
  });
}

/** Ends a running recording and keeps it. */
export function useStopRecording() {
  const refresh = useRefreshRecordings();
  return useMutation({
    mutationFn: (id: string) =>
      request(
        api.POST('/live/recordings/{recordingId}/stop', { params: { path: { recordingId: id } } }),
      ),
    onSettled: refresh,
  });
}

/** Deletes a recording or cancels an appointment (LD-06). */
export function useDeleteRecording() {
  const refresh = useRefreshRecordings();
  return useMutation({
    mutationFn: (id: string) =>
      request(
        api.DELETE('/live/recordings/{recordingId}', { params: { path: { recordingId: id } } }),
      ),
    onSettled: refresh,
  });
}

/** Deletes the chosen recordings (LS-08 «Auswählen»); running ones come back as skipped. */
export function useDeleteRecordings() {
  const refresh = useRefreshRecordings();
  return useMutation({
    mutationFn: (ids: string[]) => request(api.POST('/live/recordings/delete', { body: { ids } })),
    onSettled: refresh,
  });
}
