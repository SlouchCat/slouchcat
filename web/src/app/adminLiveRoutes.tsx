import { createRoute, lazyRouteComponent, type AnyRoute } from '@tanstack/react-router';
import {
  liveChannelsSearch,
  liveDiagnosticsSearch,
  liveEpgSearch,
  liveReceptionSearch,
  liveStorageSearch,
} from '@/features/admin/live/search';

/**
 * The pages of live TV in the administration (concept 28, 15 section 1.1, stage 1a), below the
 * administration's layout: the overview, the sources with their form and import, the channels
 * with the editor in `?edit=`, the programme data (stage 2), the reception (stage 3), the receivers,
 * the diagnosis, and Timeshift with its storage (stage 4). The router only mounts them.
 */
export function adminLiveRoutes<TParent extends AnyRoute>(parent: TParent) {
  const overview = createRoute({
    getParentRoute: () => parent,
    path: '/live',
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveOverviewPage'),
      'LiveOverviewPage',
    ),
  });
  const sources = createRoute({
    getParentRoute: () => parent,
    path: '/live/sources',
    validateSearch: (search: Record<string, unknown>): { open?: number } => {
      const open = Number(search.open);
      return Number.isInteger(open) && open > 0 ? { open } : {};
    },
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveSourcesPage'),
      'LiveSourcesPage',
    ),
  });
  const sourceNew = createRoute({
    getParentRoute: () => parent,
    path: '/live/sources/new',
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveSourceFormPage'),
      'LiveSourceNewPage',
    ),
  });
  const source = createRoute({
    getParentRoute: () => parent,
    path: '/live/sources/$sourceId',
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveSourceFormPage'),
      'LiveSourceEditPage',
    ),
  });
  const importRun = createRoute({
    getParentRoute: () => parent,
    path: '/live/sources/$sourceId/import/$importId',
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveImportPage'),
      'LiveImportPage',
    ),
  });
  const channels = createRoute({
    getParentRoute: () => parent,
    path: '/live/channels',
    validateSearch: liveChannelsSearch,
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveChannelsPage'),
      'LiveChannelsPage',
    ),
  });
  const epg = createRoute({
    getParentRoute: () => parent,
    path: '/live/epg',
    validateSearch: liveEpgSearch,
    component: lazyRouteComponent(() => import('@/features/admin/live/LiveEpgPage'), 'LiveEpgPage'),
  });
  const reception = createRoute({
    getParentRoute: () => parent,
    path: '/live/reception',
    validateSearch: liveReceptionSearch,
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveReceptionPage'),
      'LiveReceptionPage',
    ),
  });
  const streams = createRoute({
    getParentRoute: () => parent,
    path: '/live/streams',
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveStreamsPage'),
      'LiveStreamsPage',
    ),
  });
  const diagnostics = createRoute({
    getParentRoute: () => parent,
    path: '/live/diagnostics',
    validateSearch: liveDiagnosticsSearch,
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveDiagnosticsPage'),
      'LiveDiagnosticsPage',
    ),
  });
  const storage = createRoute({
    getParentRoute: () => parent,
    path: '/live/storage',
    validateSearch: liveStorageSearch,
    component: lazyRouteComponent(
      () => import('@/features/admin/live/LiveStoragePage'),
      'LiveStoragePage',
    ),
  });
  return [
    overview,
    sources,
    sourceNew,
    source,
    importRun,
    channels,
    epg,
    reception,
    streams,
    diagnostics,
    storage,
  ] as const;
}
