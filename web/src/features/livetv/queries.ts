import type { components, ItemRef } from '@slouchcat/api-client';
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query';
import { api, apiUrl, request } from '@/api/client';
import { TV_FAVORITES, type TvGroup } from '@/app/paths';
import { playbackCapabilities, type MediaPlatform } from '../player/capabilities';
import { PLAYER_HEADER } from './engine';

// Watching TV (concept 31, 11.1 and 11.5; contract 1.59.0): the channels the active profile may
// watch, by number, and the HLS playlist the browser plays (11.3). The server decides what is
// listed and what plays (rule 12); the client shows its answers.

export type LiveChannel = components['schemas']['LiveChannel'];
export type LiveChannelList = components['schemas']['LiveChannelList'];
export type LiveChannelRef = components['schemas']['LiveChannelRef'];
export type LiveGroup = components['schemas']['LiveGroup'];

/** The channel list, loaded once when «Fernsehen» opens (11.1). */
export const liveTvChannelsQuery = queryOptions({
  queryKey: ['live', 'channels'],
  queryFn: ({ signal }): Promise<LiveChannelList> => request(api.GET('/live/channels', { signal })),
  staleTime: 60_000,
});

/**
 * The decoders this browser names on the live playlist (`LiveCodecs`): `h264` and `hevc` as far as
 * the capability probe finds them, and `aac`. The server reads only whether `hevc` is there.
 */
export const liveCodecs = (platform?: MediaPlatform): string => {
  const video = playbackCapabilities(platform).video.filter(
    (codec) => codec === 'h264' || codec === 'hevc',
  );
  return [...video, 'aac'].join(',');
};

let pageCodecs: string | undefined;

/**
 * The live playlist of a channel for the browser (`getLiveHlsPlaylist`); no secret in it
 * (K31-S-01). The codecs are probed once per page, so the address stays the same on every reload.
 */
export const liveHlsUrl = (channelId: number): string =>
  apiUrl(`/live/channels/${channelId}/hls/index.m3u8?codecs=${(pageCodecs ??= liveCodecs())}`);

/**
 * The channels of `group`: «Alle» (undefined) and «Favoriten» in list order (by number), a group
 * in the order the administrator gave it (`groups[].channelIds`, package 12, D6). The server
 * decides who is in it (rule 12); a channel in several groups is in each of them.
 */
export const channelsOf = (
  channels: readonly LiveChannel[],
  group: TvGroup,
  groups: readonly LiveGroup[],
): LiveChannel[] => {
  if (group === undefined) return [...channels];
  if (group === TV_FAVORITES) return channels.filter((channel) => channel.favorite);
  const byId = new Map(channels.map((channel) => [channel.id, channel]));
  return (groups.find((entry) => entry.id === group)?.channelIds ?? [])
    .map((id) => byId.get(id))
    .filter((channel): channel is LiveChannel => channel !== undefined);
};

/**
 * The group a page shows for the group of its address: «Favoriten» while chosen, a group the list
 * still has, else «Alle» (a group deleted in the administration, or one without a channel here).
 */
export const shownGroupOf = (group: TvGroup, groups: readonly LiveGroup[]): TvGroup =>
  group === TV_FAVORITES || (group !== undefined && groups.some((entry) => entry.id === group))
    ? group
    : undefined;

export type LiveGuide = components['schemas']['LiveGuide'];

/**
 * One window of the programme guide (`getLiveGuide`, 11.5): the programmes of every channel from
 * `from` for `hours` hours. Programme data never comes with a channel change (K31-F-44); the guide
 * asks for the windows in view and the next one. `dataUntil` says how far the data go (E-M25).
 */
export const liveGuideQuery = (from: number, hours: number) =>
  queryOptions({
    queryKey: ['live', 'guide', from, hours],
    queryFn: ({ signal }): Promise<LiveGuide> =>
      request(
        api.GET('/live/guide', {
          params: { query: { from: new Date(from).toISOString(), hours } },
          signal,
        }),
      ),
    staleTime: 5 * 60_000,
  });

/**
 * The logo of a channel from the server's cache (`getLiveChannelLogo`), with the session's cookie
 * like every image of the app; `v` makes it cacheable for good. Undefined without a logo.
 */
export const liveLogoUrl = (
  channel: Pick<LiveChannel, 'id' | 'logoVersion'>,
): string | undefined =>
  channel.logoVersion
    ? apiUrl(`/live/channels/${channel.id}/logo?v=${encodeURIComponent(channel.logoVersion)}`)
    : undefined;

/** The star of a channel for the active profile (K31-F-52); both calls are idempotent. */
export const setLiveFavorite = (channelId: number, favorite: boolean) =>
  favorite
    ? request(api.PUT('/live/favorites/{channelId}', { params: { path: { channelId } } }))
    : request(api.DELETE('/live/favorites/{channelId}', { params: { path: { channelId } } }));

export type LivePause = components['schemas']['LivePause'];
export type LivePauseRequestState = components['schemas']['LivePauseRequest']['state'];
export type LivePauseRefusal = NonNullable<components['schemas']['Problem']['reason']>;

/** `setLivePause` of one player on a channel; `keepalive` lets it outlive the page. */
export type LivePauseControl = (
  channelId: number,
  state: LivePauseRequestState,
  keepalive?: boolean,
) => Promise<LivePause>;

/**
 * The pause of the player `playerId` over the server (package 11, `setLivePause`): `paused`
 * pauses (and is the sign of life), `playing` plays behind live from the pause store, `live` ends
 * the pause. A refused pause is 409 `live_pause_unavailable` with `reason`. `playerId` null sends
 * no `X-Slouchcat-Player`: the session is the player, as for the platform's own HLS player, whose
 * requests cannot carry the header (LiveEngine.player).
 */
export const livePauseControl =
  (playerId: string | null): LivePauseControl =>
  (channelId, state, keepalive = false) =>
    request(
      api.POST('/live/channels/{channelId}/pause', {
        params: {
          path: { channelId },
          ...(playerId === null ? {} : { header: { [PLAYER_HEADER]: playerId } }),
        },
        body: { state },
        ...(keepalive ? { keepalive: true } : {}),
      }),
    );

export type LiveRecording = components['schemas']['LiveRecording'];
export type LiveRecordingList = components['schemas']['LiveRecordingList'];
export type LiveRecordingView = components['schemas']['LiveRecordingView'];
export type LiveRecordingListMedia = components['schemas']['LiveRecordingListMedia'];
export type LiveRecordingRule = components['schemas']['LiveRecordingRule'];
export type LiveRecordingRuleList = components['schemas']['LiveRecordingRuleList'];
export type LiveRecordingStorage = components['schemas']['LiveRecordingStorage'];

/**
 * What narrows a list of recordings (concept 32, 13.4): the kind (`media`, V-3) and a search (`q`,
 * V-4) of «Fertig», or the episodes of one series (`series`). The server takes `media` and `q`
 * only with the view `library` and never together with `series`.
 */
export interface LiveRecordingsFilter {
  media?: LiveRecordingListMedia;
  q?: string;
  series?: string;
}

/**
 * One view of the account's recordings (`listLiveRecordings`, 13.1): `upcoming` (planned and
 * waiting), `running` or `library` (everything with an end state, series as groups), page by
 * page as the list scrolls. The pages follow `nextCursor`; `total` of the first page counts the
 * whole view after its filter. What is listed is the server's answer (9.2, 9.3, rule 12).
 */
export const liveRecordingsQuery = (view: LiveRecordingView, filter: LiveRecordingsFilter = {}) =>
  infiniteQueryOptions({
    queryKey: ['live', 'recordings', view, filter],
    queryFn: ({ pageParam, signal }): Promise<LiveRecordingList> =>
      request(
        api.GET('/live/recordings', {
          params: {
            query: { view, ...filter, ...(pageParam === undefined ? {} : { cursor: pageParam }) },
          },
          signal,
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
    staleTime: 30_000,
    // A refetch reads every page loaded so far: not on a mere return to the window.
    refetchOnWindowFocus: false,
  });

/**
 * One recording of the account (`getLiveRecording`, 13.1), under `['live']` so every change of the
 * recordings reads it anew. 404 for everything the profile may not see (9.3, rule 12).
 */
export const liveRecordingQuery = (recordingId: string) =>
  queryOptions({
    queryKey: ['live', 'recording', recordingId],
    queryFn: ({ signal }): Promise<LiveRecording> =>
      request(
        api.GET('/live/recordings/{recordingId}', { params: { path: { recordingId } }, signal }),
      ),
    staleTime: 30_000,
  });

/** The series rules of the account the profile may see (`listLiveRecordingRules`, 7.6, 9.3). */
export const liveRecordingRulesQuery = queryOptions({
  queryKey: ['live', 'recordingRules'],
  queryFn: ({ signal }): Promise<LiveRecordingRuleList> =>
    request(api.GET('/live/recordings/rules', { signal })),
  staleTime: 30_000,
});

/**
 * The storage of the account and the state of the recording folder (`getLiveRecordingStorage`,
 * 8.4): `state` `unset` means no recording folder, and with it no recordings anywhere in the app
 * (14.2). 404 without the TV right.
 */
export const liveRecordingStorageQuery = queryOptions({
  queryKey: ['live', 'recordingStorage'],
  queryFn: ({ signal }): Promise<LiveRecordingStorage> =>
    request(api.GET('/live/recordings/storage', { signal })),
  staleTime: 30_000,
});

export type LiveRecordingCreate = components['schemas']['LiveRecordingCreate'];

/**
 * What an order of a recording or a rule returned: the recording or rule, or `hidden` when the
 * order stands but the profile may not see it (202 without content, 9.3).
 */
export type Ordered<T> = { hidden: true } | { hidden: false; value: T };

const ordered = async <T>(
  call: Promise<{ data?: T; error?: unknown; response: Response }>,
): Promise<Ordered<T>> => {
  const result = await call;
  const value = await request(Promise.resolve(result));
  return result.response.status === 202 ? { hidden: true } : { hidden: false, value: value as T };
};

/**
 * Orders a recording (`createLiveRecording`, 7.5): an instant recording of the running programme,
 * or with `minutes` on a channel without one. An existing order of the account answers 200 with
 * that recording; the server checks folder, disk and quota (409) and the inputs (422).
 */
export const orderLiveRecording = (body: LiveRecordingCreate) =>
  ordered<LiveRecording>(api.POST('/live/recordings', { body }));

/** Creates a series rule from a programme of the channel (`createLiveRecordingRule`, 7.6). */
export const orderLiveRecordingRule = (channelId: number, programmeStart: string) =>
  ordered<LiveRecordingRule>(
    api.POST('/live/recordings/rules', { body: { channelId, programmeStart } }),
  );

/** Cancels a planned or waiting recording or ends a running one (`stopLiveRecording`). */
export const stopLiveRecording = (recordingId: string) =>
  request(api.POST('/live/recordings/{recordingId}/stop', { params: { path: { recordingId } } }));

/**
 * Deletes a recording with its files for the whole account (`deleteLiveRecording`, 6.6): 409
 * `recording_active` while it is planned, waits or runs, 409 `sandbox` for one of the other mode.
 */
export const deleteLiveRecording = (recordingId: string) =>
  request(api.DELETE('/live/recordings/{recordingId}', { params: { path: { recordingId } } }));

/**
 * Deletes a series rule (`deleteLiveRecordingRule`, 7.6): its planned and waiting recordings go,
 * running ones and those with data stay.
 */
export const deleteLiveRecordingRule = (ruleId: string) =>
  request(api.DELETE('/live/recordings/rules/{ruleId}', { params: { path: { ruleId } } }));

/**
 * Everything of the viewer's TV that a recording changes: the marks of the channel list and the
 * guide, the lists, the rules and the storage (all under `['live']`).
 */
export const liveKey = ['live'] as const;

export type LiveRecordingImageKind = components['schemas']['LiveRecordingImageKind'];

/**
 * An image the match of a recording found (`getLiveRecordingImage`, 10.4); undefined when the
 * recording has none of that kind, so the card shows its stand-in (E-M8) and never a broken image.
 */
export const liveRecordingImageUrl = (
  recording: Pick<LiveRecording, 'id' | 'metadata'>,
  kind: LiveRecordingImageKind,
  size: 'w400' | 'w780',
): string | undefined =>
  recording.metadata?.images?.includes(kind)
    ? apiUrl(`/live/recordings/${encodeURIComponent(recording.id)}/images/${kind}/${size}`)
    : undefined;

/**
 * The images of a recording in the form the head of a detail page takes (`ItemRef['images']`,
 * N-10): poster and backdrop of its match through `getLiveRecordingImage`, in the sizes the route
 * has. Empty without a match or without images; the head then shows the stand-in (E-M8).
 */
export const liveRecordingImages = (
  recording: Pick<LiveRecording, 'id' | 'metadata'>,
): ItemRef['images'] => {
  const kinds = recording.metadata?.images ?? [];
  const url = (kind: LiveRecordingImageKind, size: string) =>
    `/live/recordings/${encodeURIComponent(recording.id)}/images/${kind}/${size}`;
  return {
    ...(kinds.includes('poster')
      ? {
          poster: { url: url('poster', 'w400'), width: 400, height: 600 },
          posterSmall: { url: url('poster', 'w200'), width: 200, height: 300 },
          posterLarge: { url: url('poster', 'w800'), width: 800, height: 1200 },
        }
      : {}),
    ...(kinds.includes('backdrop')
      ? {
          backdrop: { url: url('backdrop', 'w1280'), width: 1280, height: 720 },
          backdropSmall: { url: url('backdrop', 'w780'), width: 780, height: 439 },
          backdropLarge: { url: url('backdrop', 'w1920'), width: 1920, height: 1080 },
        }
      : {}),
  };
};

export type LiveRecordingMatchHit = components['schemas']['LiveRecordingMatchHit'];
export type LiveRecordingMatchSet = components['schemas']['LiveRecordingMatchSet'];
export type LiveRecordingMatchSearch = components['schemas']['LiveRecordingMatchSearch'];

/**
 * The hits for the correction of a recording (`searchLiveRecordingMatch`, 10.5, 14.6): at most
 * 20, without images. A POST, so a mutation of the dialog, not a cached query.
 */
export const searchLiveRecordingMatch = (recordingId: string, body: LiveRecordingMatchSearch) =>
  request(
    api.POST('/live/recordings/{recordingId}/match/search', {
      params: { path: { recordingId } },
      body,
    }),
  ).then((list): LiveRecordingMatchHit[] => list.items);

/** Assigns a film or a series to the recording by hand (`setLiveRecordingMatch`). */
export const setLiveRecordingMatch = (recordingId: string, body: LiveRecordingMatchSet) =>
  request(
    api.PUT('/live/recordings/{recordingId}/match', { params: { path: { recordingId } }, body }),
  );

/** Removes the match: the recording shows its programme data (`clearLiveRecordingMatch`). */
export const clearLiveRecordingMatch = (recordingId: string) =>
  request(
    api.DELETE('/live/recordings/{recordingId}/match', { params: { path: { recordingId } } }),
  );
