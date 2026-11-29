import { createRoute, lazyRouteComponent, type AnyRoute } from '@tanstack/react-router';
import { validateLiveChannelsSearch, validateLiveWatchSearch } from '@/features/live/search';
import { loadSpatialNavigation } from '@/ui';

/**
 * The pages of live TV for viewers (concept 28, 14 section 2, stage 1a) below the app header:
 * the start, the channels and «Meine Sender». Without the effective right the server answers 404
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
  return [start, channels, favorites] as const;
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
