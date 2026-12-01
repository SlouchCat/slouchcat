import type { HomeListKey } from '@slouchcat/api-client';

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
  /** Live TV in the administration (concept 28, 15 section 1.1), an area of its own. */
  adminLive: '/admin/live',
  adminLiveSources: '/admin/live/sources',
  adminLiveSourceNew: '/admin/live/sources/new',
  adminLiveSource: (id: number) => `/admin/live/sources/${id}`,
  adminLiveImport: (sourceId: number, importId: number) =>
    `/admin/live/sources/${sourceId}/import/${importId}`,
  adminLiveChannels: '/admin/live/channels',
  /** The programme data (stage 2): `?tab=mapping` is LA-11. */
  adminLiveEpg: '/admin/live/epg',
  /** Reception (LA-09, stage 3): `?tab=schedules` and `?tab=exceptions`. */
  adminLiveReception: '/admin/live/reception',
  adminLiveStreams: '/admin/live/streams',
  adminLiveDiagnostics: '/admin/live/diagnostics',
  /** Timeshift (LA-15) and its storage (LA-16, `?tab=storage`), stage 4. */
  adminLiveStorage: '/admin/live/storage',
  /** Live TV for viewers (concept 28, 14 section 2): start, channels, favourites, the player. */
  live: '/live',
  liveChannels: '/live/channels',
  liveFavorites: '/live/channels/favorites',
  /** The live player; `list` is the zapping list it came from (14 section 4.8). */
  liveWatch: (channelId: number, list?: string) =>
    `/live/watch/${channelId}${list ? `?list=${encodeURIComponent(list)}` : ''}`,
  /** The programme guide (LS-04, stage 2); `day`, `time` and the group in the query. */
  liveGuide: '/live/guide',
  /** The search of the programme guide (LS-05); `q`, `when`, `genre` and the group. */
  liveGuideSearch: (search: { q?: string; genre?: string; when?: string } = {}) => {
    const query = new URLSearchParams(
      Object.entries(search).filter((entry): entry is [string, string] => Boolean(entry[1])),
    ).toString();
    return `/live/guide/search${query ? `?${query}` : ''}`;
  },
  /** The details of a programme (LS-06) by its `programmeRef`. */
  liveProgramme: (ref: string) => `/live/programs/${encodeURIComponent(ref)}`,
  /** The programme of one channel on one day (LS-15); without a day today. */
  liveChannelProgramme: (channelId: number, day?: string) =>
    `/live/guide/channel/${channelId}${day ? `?day=${day}` : ''}`,
  /** The reminders of the active profile (LS-13). */
  liveReminders: '/live/reminders',
  /**
   * The recordings of the active profile (LS-08, stage 5); `state` and `sort` in the query
   * (`?sort=size` from «Aufnahmen aufräumen»).
   */
  liveRecordings: (search: { state?: string; sort?: string } = {}) => {
    const query = new URLSearchParams(
      Object.entries(search).filter((entry): entry is [string, string] => Boolean(entry[1])),
    ).toString();
    return `/live/recordings${query ? `?${query}` : ''}`;
  },
  /** One recording (LS-09). */
  liveRecording: (id: string) => `/live/recordings/${encodeURIComponent(id)}`,
  /**
   * The recording player (LS-10); `from` is where it starts: `resume` at the own position,
   * `start` at the beginning of the programme (after the pre-roll).
   */
  liveRecordingPlay: (id: string, from?: 'resume' | 'start') =>
    `/live/recordings/${encodeURIComponent(id)}/play${from ? `?from=${from}` : ''}`,
  /** The recordings of the profiles with an age limit, for the primary profile (LS-14). */
  liveRecordingProfiles: '/live/recordings/profiles',
  /** The appointments of the active profile (LS-11, tab «Termine»). */
  liveScheduled: '/live/scheduled',
  /** The conflicts and notes of the appointments (LS-12). */
  liveScheduledWarnings: '/live/scheduled/warnings',
  /** Discover and curation (M7). */
  search: '/search',
  watchlist: '/watchlist',
  /** Everything the active profile has watched or heard (concept 20 P-14). */
  watched: '/watched',
  /** Webradio (concept 16): the station catalog with filters, search and favourites. */
  radio: '/radio',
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
  adminBackup: '/admin/backup',
  /** System › Server (redesign, build plan 4): version, updates, restart, storage, server log. */
  adminServer: '/admin/server',
  /** Notification channels of the signed-in account (M8), for every account with the app's column. */
  notificationSettings: '/settings/notifications',
  /** The same page inside the administration (concept 15, P-4), with the admin sidebar. */
  adminNotifications: '/admin/notifications',
  adminItem: (id: string) => `/admin/items/${encodeURIComponent(id)}`,
  invite: (token: string) => `/invite/${encodeURIComponent(token)}`,
} as const;
