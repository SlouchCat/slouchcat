import { createRoute, lazyRouteComponent, type AnyRoute } from '@tanstack/react-router';
import {
  validateLiveChannelProgrammeSearch,
  validateLiveGuideSearch,
  validateLiveProgrammeSearch,
} from '@/features/live/guideSearch';
import { validateLiveChannelsSearch, validateLiveWatchSearch } from '@/features/live/search';
import { loadSpatialNavigation } from '@/ui';

/**
 * The pages of live TV for viewers (concept 28, 14 section 2) below the app header: the start,
 * the channels and «Meine Sender» (stage 1a), the guide, its search, the details of a programme,
 * the programme of a channel and the reminders (stage 2). Without the effective right the server answers 404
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
  return [
    start,
    channels,
    favorites,
    guide,
    guideSearch,
    channelProgramme,
    programme,
    reminders,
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
