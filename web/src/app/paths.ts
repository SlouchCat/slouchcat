import type { HomeListKey } from '@slouchcat/api-client';

/**
 * The group «Favoriten» of the TV channel list (concept 31, 11.5, K31-F-52): `?favorites=1` in
 * the address, never a group name (a list may name a group «Favoriten» itself).
 */
export const TV_FAVORITES: unique symbol = Symbol('favorites');
/**
 * A group of the TV channel list: a group's id (`LiveGroup.id`, concept 31 package 10),
 * «Favoriten», or undefined for «Alle».
 */
export type TvGroup = number | typeof TV_FAVORITES | undefined;

/** The search of `/tv` and `/tv/$channelId` for a group (the router's `tvSearch`). */
export const tvGroupSearch = (group: TvGroup): { group?: number; favorites?: 1 } =>
  group === undefined ? {} : group === TV_FAVORITES ? { favorites: 1 } : { group };

/** The group of a search of `/tv` or `/tv/$channelId`. */
export const tvGroupOf = (search: { group?: number; favorites?: 1 }): TvGroup =>
  search.favorites === 1 ? TV_FAVORITES : search.group;

/**
 * A part of «Aufnahmen» besides «Fertig» (concept 32, 14.4), as `?view=` in the address; «Fertig»
 * (`view=library` of listLiveRecordings) has none.
 */
export type TvRecordingsView = 'running' | 'upcoming' | 'rules';

const tvQuery = (group: TvGroup): string[] =>
  group === undefined ? [] : [group === TV_FAVORITES ? 'favorites=1' : `group=${group}`];
const tvHref = (path: string, parts: string[]) =>
  parts.length === 0 ? path : `${path}?${parts.join('&')}`;

// Route paths as plain strings for links (AppLink hands them to the router).
export const paths = {
  home: '/',
  login: '/login',
  setup: '/setup',
  profiles: '/profiles',
  profileSettings: '/settings/profiles',
  /**
   * «Einstellungen» (until concept 20, P-13: «Meine Wiedergabe»): languages and subtitles of the
   * active profile (concept 13 11.4).
   */
  playbackSettings: '/settings/playback',
  /** «Meine Geräte»: the devices of the account and their sign-out (concept 27 4.5). */
  myDevices: '/settings/devices',
  adminLibraries: '/admin/libraries',
  adminMaintenance: '/admin/maintenance',
  /** Wishes through Seerr (concept 25): the Seerr users of the accounts and the settings. */
  adminWishes: '/admin/wishes',
  adminDevices: '/admin/devices',
  adminStreams: '/admin/streams',
  /** Downloads of the active profile on this device (M5). */
  downloads: '/downloads',
  /** The offline library: works without a session and without network (C-1, O-4). */
  offline: '/offline',
  /**
   * The player of a download. From the offline library it plays for the profile chosen there;
   * `session` (from /downloads) plays for the session's active profile instead (W1, K9).
   */
  offlinePlay: (downloadId: string, from?: 'session') =>
    `/offline/play/${encodeURIComponent(downloadId)}${from ? `?as=${from}` : ''}`,
  item: (id: string) => `/items/${encodeURIComponent(id)}`,
  /** The preview page of a title outside the library (concept 25, 5.1). */
  title: (media: 'movie' | 'show', tmdbId: number) => `/titles/${media}/${tmdbId}`,
  /** «Meine Wünsche» of the active profile (concept 25, 5.3). */
  wishes: '/wishes',
  /** The wishes area (concept 25, 5.4): «Entdecken», «Filme», «Serien», «Suche». */
  discover: '/discover',
  discoverMovies: '/discover/movies',
  discoverSeries: '/discover/series',
  discoverSearch: '/discover/search',
  /** The player; `file` picks a version (media file) of the title (B-5). */
  play: (id: string, file?: string) =>
    `/play/${encodeURIComponent(id)}${file ? `?file=${encodeURIComponent(file)}` : ''}`,
  /**
   * The player from a position (ms): a chapter of an audiobook (M6), "Von vorne" and "Nochmals
   * ansehen" at 0 (concept 17 D-2); `file` as in `play`.
   */
  playAt: (id: string, positionMs: number, file?: string) =>
    `/play/${encodeURIComponent(id)}?at=${Math.max(0, Math.round(positionMs))}${
      file ? `&file=${encodeURIComponent(file)}` : ''
    }`,
  adminPodcasts: '/admin/podcasts',
  adminPodcast: (id: string) => `/admin/podcasts/${encodeURIComponent(id)}`,
  /** Webradio in the administration (concept 16, 11): catalog, relays, stations, settings. */
  adminRadio: '/admin/radio',
  /** Live TV in the administration (concept 31 package 1): the TV sources. */
  adminTv: '/admin/tv',
  /** «Kanäle hinzufügen», step 1 (concept 34): a new TV source in guided steps. */
  adminTvNew: '/admin/tv/neu',
  /** The guided steps of a TV source, 2 (channel lists) to 5; without `step` where the draft is. */
  adminTvSetup: (sourceId: number, step?: number) =>
    `/admin/tv/quelle/${sourceId}/einrichten${step === undefined ? '' : `?schritt=${step}`}`,
  /** The tab «Kanallisten» of live TV in the administration (concept 34). */
  adminTvLists: '/admin/tv?tab=kanallisten',
  /** The tab «Programmdaten» of live TV in the administration. */
  adminTvGuide: '/admin/tv?tab=programmdaten',
  /** The tab «Quellen» of live TV in the administration. */
  adminTvSources: '/admin/tv?tab=quellen',
  /** «Aufnahmen» of the TV administration (concept 32, 14.7). */
  adminTvRecordings: '/admin/tv?tab=aufnahmen',
  /**
   * «Kanallisten» with the channels of one source to add; `q` starts with that search, `isNew`
   * with the channels new since a sync.
   */
  adminTvListsFrom: (sourceId: number, start: { q?: string; isNew?: boolean } = {}) =>
    `/admin/tv?${[
      'tab=kanallisten',
      `quelle=${sourceId}`,
      ...(start.q ? [`suche=${encodeURIComponent(start.q)}`] : []),
      ...(start.isNew ? ['neue=true'] : []),
    ].join('&')}`,
  /** Discover and curation (M7). */
  search: '/search',
  watchlist: '/watchlist',
  /** Everything the active profile has watched or heard (concept 20 P-14). */
  watched: '/watched',
  /** Webradio (concept 16): the station catalog with filters, search and favourites. */
  radio: '/radio',
  /** «Fernsehen» (concept 31, 11.5): the channel list; `group` the group shown. */
  tv: (group?: TvGroup) => tvHref('/tv', tvQuery(group)),
  /** The programme guide as the view of «Fernsehen»; `group` the group shown (11.5). */
  tvGuide: (group?: TvGroup) => tvHref('/tv', [...tvQuery(group), 'view=guide']),
  /** A channel in full screen; `group` is the ring of up and down (11.5). */
  tvChannel: (channelId: number, group?: TvGroup) => tvHref(`/tv/${channelId}`, tvQuery(group)),
  /** «Aufnahmen» of the account (concept 32, 14.4); `view` the part shown, «Fertig» without. */
  tvRecordings: (view?: TvRecordingsView) =>
    tvHref('/tv/recordings', view === undefined ? [] : [`view=${view}`]),
  /** The page of one recording (concept 32, 14.4): head, state, notes and its facts. */
  tvRecording: (recordingId: string) => `/tv/recordings/${encodeURIComponent(recordingId)}`,
  /**
   * The playback of a recording in the player (concept 32, 14.5); `at` a start in ms (0: «Von
   * Beginn ansehen»), else where the profile stopped.
   */
  tvRecordingPlay: (recordingId: string, at?: number) =>
    `/tv/recordings/${encodeURIComponent(recordingId)}/play${at === undefined ? '' : `?at=${at}`}`,
  /** The episodes of a series of the account (14.4, E-M6), by its `seriesKey` (V-2). */
  tvRecordingSeries: (seriesKey: string) =>
    `/tv/recordings/series/${encodeURIComponent(seriesKey)}`,
  /** A library with every title the active profile may see (concept 08). */
  library: (id: number) => `/libraries/${id}`,
  /** An audiobook series of a library with its volumes (concept 19 D4.3). */
  audioSeries: (libraryId: number, seriesId: string) =>
    `/libraries/${libraryId}/series/${encodeURIComponent(seriesId)}`,
  /** All of Cat's recommendations for the active profile (concept 08). */
  picks: '/picks',
  notifications: '/notifications',
  /**
   * The whole list behind a row title of the start page (concept 20 P-7): spotlight, continue,
   * recent or released.
   */
  homeList: (key: HomeListKey) => `/lists/${key}`,
  /** Every collection the active profile sees (concept 20 O-3). */
  collections: '/collections',
  collection: (id: string) => `/collections/${encodeURIComponent(id)}`,
  adminPicks: '/admin/picks',
  adminCollections: '/admin/collections',
  adminHomeRows: '/admin/home-rows',
  /** «Meine Medien»: order and hiding of the group in the side navigation and on the start page (concept 21 P-11). */
  adminMyMedia: '/admin/my-media',
  /** The spotlight list of the start page (M11, ADR 0011). */
  adminSpotlight: '/admin/spotlight',
  person: (id: number) => `/people/${id}`,
  /** Administration (M8): the overview with what needs attention and links to every area. */
  admin: '/admin',
  adminIntegrations: '/admin/integrations',
  adminMetadata: '/admin/metadata',
  /** «Hörbücher: Quellen» (concept 19 D6.6): the book sources, under «Verwaltung › Metadaten». */
  adminAudiobookSources: '/admin/metadata/audiobooks',
  /** Background jobs (concept 09): job types, their runs, schedules, pause and cancel. */
  adminJobs: '/admin/jobs',
  adminAccounts: '/admin/accounts',
  adminAnnouncements: '/admin/announcements',
  /** Usage statistics; `days` picks the period (7, 30, 90 or 365, default 30). */
  adminStats: '/admin/stats',
  /** The tab «Aufnahmen» of the statistics (concept 32, 16). */
  adminStatsRecordings: '/admin/stats?tab=aufnahmen',
  adminBackup: '/admin/backup',
  /** System › Server (redesign, build plan 4): version, updates, restart, storage, server log. */
  adminServer: '/admin/server',
  /** Notification channels of the signed-in account (M8), for every account with the app's column. */
  notificationSettings: '/settings/notifications',
  /** The same page inside the administration (concept 15, P-4), with the admin sidebar. */
  adminNotifications: '/admin/notifications',
  adminItem: (id: string) => `/admin/items/${encodeURIComponent(id)}`,
  /** «Zugang erstellt» (concept 35, 5.1): where an accepted invitation leads. */
  welcome: '/welcome',
  invite: (token: string) => `/invite/${encodeURIComponent(token)}`,
} as const;
