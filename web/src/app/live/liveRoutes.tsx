import { createRoute, lazyRouteComponent, type AnyRoute } from '@tanstack/react-router';
import {
  validateLiveChannelProgrammeSearch,
  validateLiveGuideSearch,
  validateLiveProgrammeSearch,
} from '@/features/live/guideSearch';
import { validateLiveRecordingsSearch } from '@/features/live/recordings/search';
import { validateLiveScheduledSearch } from '@/features/live/rules/search';
import { validateLiveChannelsSearch, validateLiveWatchSearch } from '@/features/live/search';
import { loadSpatialNavigation } from '@/ui';

/**
 * The pages of live TV for viewers (concept 28, 14 section 2) below the app header: the start,
 * the channels and «Meine Sender» (stage 1a), the guide, its search, the details of a programme,
 * the programme of a channel and the reminders (stage 2), the recordings (stage 5). Without the effective right the server answers 404
 * and the pages show «Nicht gefunden» (rule 12). The router only mounts them.
 */
export function liveRoutes<TParent extends AnyRoute>(parent: TParent) {
  const start = createRoute({
    getParentRoute: () => parent,
    path: '/live',
    component: lazyRouteComponent(() => import('@/features/live/LiveHomePage'), 'LiveHomePage'),
  });
  const channels = createRoute({
    getParentRoute: () => parent,
    path: '/live/channels',
    // q, country, lang, category, fav, view; anything else is dropped.
    validateSearch: validateLiveChannelsSearch,
    component: lazyRouteComponent(
      () => import('@/features/live/LiveChannelsPage'),
      'LiveChannelsPage',
    ),
  });
  const favorites = createRoute({
    getParentRoute: () => parent,
    path: '/live/channels/favorites',
    component: lazyRouteComponent(
      () => import('@/features/live/LiveFavoritesPage'),
      'LiveFavoritesPage',
    ),
  });
  const guide = createRoute({
    getParentRoute: () => parent,
    path: '/live/guide',
    // day, time and the group; anything else is dropped.
    validateSearch: validateLiveGuideSearch,
    component: lazyRouteComponent(() => import('@/features/live/LiveGuidePage'), 'LiveGuidePage'),
  });
  const guideSearch = createRoute({
    getParentRoute: () => parent,
    path: '/live/guide/search',
    validateSearch: validateLiveProgrammeSearch,
    component: lazyRouteComponent(
      () => import('@/features/live/LiveProgrammeSearchPage'),
      'LiveProgrammeSearchPage',
    ),
  });
  const channelProgramme = createRoute({
    getParentRoute: () => parent,
    path: '/live/guide/channel/$channelId',
    validateSearch: validateLiveChannelProgrammeSearch,
    component: lazyRouteComponent(
      () => import('@/features/live/LiveChannelProgrammePage'),
      'LiveChannelProgrammePage',
    ),
  });
  const programme = createRoute({
    getParentRoute: () => parent,
    path: '/live/programs/$programmeRef',
    component: lazyRouteComponent(
      () => import('@/features/live/LiveProgrammePage'),
      'LiveProgrammePage',
    ),
  });
  const reminders = createRoute({
    getParentRoute: () => parent,
    path: '/live/reminders',
    component: lazyRouteComponent(
      () => import('@/features/live/LiveRemindersPage'),
      'LiveRemindersPage',
    ),
  });
  // Stage 5 (14 section 2, LS-08, LS-09, LS-11, LS-12, LS-14): without the right «Aufnahmen» the
  // server answers 404 and the pages show «Nicht gefunden»; the primary profile reaches LS-14 and
  // the recordings of its profiles also without its own «Live-TV» (A-12). «Profile» before the
  // recording: a static segment wins over `$recordingId`.
  const recordings = createRoute({
    getParentRoute: () => parent,
    path: '/live/recordings',
    // state and sort; anything else is dropped.
    validateSearch: validateLiveRecordingsSearch,
    component: lazyRouteComponent(
      () => import('@/features/live/recordings/RecordingsPage'),
      'RecordingsPage',
    ),
  });
  const recordingProfiles = createRoute({
    getParentRoute: () => parent,
    path: '/live/recordings/profiles',
    component: lazyRouteComponent(
      () => import('@/features/live/recordings/ProfileRecordingsPage'),
      'ProfileRecordingsPage',
    ),
  });
  const recording = createRoute({
    getParentRoute: () => parent,
    path: '/live/recordings/$recordingId',
    component: lazyRouteComponent(
      () => import('@/features/live/recordings/RecordingDetailPage'),
      'RecordingDetailPage',
    ),
  });
  const scheduled = createRoute({
    getParentRoute: () => parent,
    path: '/live/scheduled',
    // The tab «Serien» or «Wiederkehrend» (stage 6); anything else is dropped.
    validateSearch: validateLiveScheduledSearch,
    component: lazyRouteComponent(
      () => import('@/features/live/recordings/ScheduledPage'),
      'ScheduledPage',
    ),
  });
  const warnings = createRoute({
    getParentRoute: () => parent,
    path: '/live/scheduled/warnings',
    component: lazyRouteComponent(
      () => import('@/features/live/recordings/WarningsPage'),
      'WarningsPage',
    ),
  });
  return [
    start,
    channels,
    favorites,
    guide,
    guideSearch,
    channelProgramme,
    programme,
    reminders,
    recordings,
    recordingProfiles,
    recording,
    scheduled,
    warnings,
  ] as const;
}

/**
 * The live player (LS-07) full screen without the app header, like the video player; `list` is
 * the zapping list it came from (14 section 4.8).
 */
export function liveWatchRoute<TParent extends AnyRoute>(parent: TParent) {
  return createRoute({
    getParentRoute: () => parent,
    path: '/live/watch/$channelId',
    validateSearch: validateLiveWatchSearch,
    // The channel list's rows take part in the arrow-key navigation of the browsing pages.
    beforeLoad: () => loadSpatialNavigation(),
    component: lazyRouteComponent(
      () => import('@/features/live/player/LivePlayerPage'),
      'LivePlayerPage',
    ),
  });
}

/**
 * The recording player (LS-10, stage 5) full screen without the app header, like the live player;
 * `from` answers where it starts (`resume` at the own position, `start` at the programme, `pre`
 * at the beginning of the recording with its pre-roll).
 */
export function liveRecordingPlayRoute<TParent extends AnyRoute>(parent: TParent) {
  return createRoute({
    getParentRoute: () => parent,
    path: '/live/recordings/$recordingId/play',
    validateSearch: (search: Record<string, unknown>): { from?: 'resume' | 'start' | 'pre' } =>
      search.from === 'resume' || search.from === 'start' || search.from === 'pre'
        ? { from: search.from }
        : {},
    component: lazyRouteComponent(
      () => import('@/features/live/player/RecordingPlayerPage'),
      'RecordingPlayerPage',
    ),
  });
}
