import type { SessionInfo, StatsDays } from '@slouchcat/api-client';
import type { QueryClient } from '@tanstack/react-query';
import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  lazyRouteComponent,
  Outlet,
  redirect,
  type RouterHistory,
} from '@tanstack/react-router';
import { HomePage } from '@/features/catalog/HomePage';
import { ItemPage } from '@/features/catalog/ItemPage';
import { homeQuery } from '@/features/catalog/queries';
import { isStatsDays } from '@/features/admin/statsDays';
import { validateLibraryParams } from '@/features/catalog/libraryParams';
import { validateHomeListSearch } from '@/features/catalog/homeListParams';
import { validateCollectionsParams } from '@/features/discover/collectionsParams';
import { validateSearchParams } from '@/features/discover/searchParams';
import {
  channelSearch,
  listsSearch,
  type ChannelSearch,
  type ListsSearch,
} from '@/features/admin/livetv/address';
import { validateWatchedParams } from '@/features/discover/watchedParams';
import { validateRecordingsParams } from '@/features/livetv/recordingsParams';
import {
  validateTitlesParams,
  validateWishSearchParams,
} from '@/features/wishes/discover/wishesAreaParams';
import { validateWishesParams } from '@/features/wishes/wishesParams';
import { validateRadioSearch } from '@/features/radio/filters';
import { leaveOfflineProfile, offlineChoice } from '@/features/offline/offlineSession';
import { offlineSupported } from '@/features/offline/support';
import {
  firstOpenStep,
  isSetupPath,
  PUBLIC_STEPS,
  setupDeferred,
  setupPath,
  setupProgressQuery,
  setupStepOf,
} from '@/features/setup/setupState';
import { loadSpatialNavigation } from '@/ui';
import { AppLayout } from './AppLayout';
import { paths } from './paths';
import { RadioProvider } from './radio/RadioProvider';
import { isReturnTarget } from './returnTarget';
import { RootError, RootLayout } from './RootLayout';
import {
  applyProfileAccent,
  applyProfileLanguage,
  sessionQuery,
  setupStatusQuery,
  type ActiveSession,
} from './session';

export interface RouterContext {
  queryClient: QueryClient;
}

/** The selection of an administration page in its address (concept 12, S-14). */
export interface AdminSearch {
  /** The selected tab (Tabs, useSearchSelection). */
  tab?: string;
  /** The selected item of a MasterDetail, or a row that is open; `me` is the own account. */
  item?: string;
}

/**
 * A tab id or an item id: a slug, a number, a ULID or a dotted job type (`metadata.apply`), never
 * a path or a whole sentence.
 */
const SELECTION = /^[A-Za-z0-9](?:[A-Za-z0-9_-]|\.(?!\.)){0,63}$/;

/**
 * `validateSearch` of the administration pages with tabs or a selection: keeps `?tab=` and
 * `?item=` when they look like an id and drops them otherwise; whether the id exists is the
 * page's business (useSearchSelection falls back to its default). A route with parameters of its
 * own spreads this into its validator: `(search) => ({ ...adminSearch(search), library: … })`.
 * A number in the address (`?item=12`) arrives parsed as a number and is kept as text.
 */
export function adminSearch(search: Record<string, unknown>): AdminSearch {
  const pick = (value: unknown) => {
    const text = typeof value === 'number' && Number.isInteger(value) ? String(value) : value;
    return typeof text === 'string' && SELECTION.test(text) ? text : undefined;
  };
  const tab = pick(search.tab);
  const item = pick(search.item);
  return { ...(tab === undefined ? {} : { tab }), ...(item === undefined ? {} : { item }) };
}

/** The offline library and its player: they never ask the server (C-1, O-4). */
const isOfflinePath = (pathname: string) =>
  pathname === paths.offline || pathname.startsWith(`${paths.offline}/`);

/**
 * Longest wait for the session before an app that can keep downloads opens the offline library
 * (C-1: the library within 3 s, also when the server does not answer at all, W10).
 */
export const SESSION_TIMEOUT_MS = 2000;

/** The session did not come within SESSION_TIMEOUT_MS. */
class SessionTimeout extends Error {
  constructor() {
    super(`no session within ${SESSION_TIMEOUT_MS} ms`);
    this.name = 'SessionTimeout';
  }
}

/**
 * fetch rejects with a TypeError when the network or the server cannot be reached; a session
 * that does not come in time counts the same.
 */
const isNetworkError = (error: unknown) =>
  error instanceof TypeError || error instanceof SessionTimeout;

/**
 * The session, asked at most SESSION_TIMEOUT_MS (a known one at once). Without network the
 * request fails at once and is not retried; a server that never answers is given up.
 */
async function sessionWithin(queryClient: QueryClient): Promise<SessionInfo | null> {
  const known = queryClient.getQueryData<SessionInfo | null>(sessionQuery.queryKey);
  if (known !== undefined) return known;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_resolve, reject) => {
    timer = setTimeout(() => reject(new SessionTimeout()), SESSION_TIMEOUT_MS);
  });
  try {
    return await Promise.race([
      // `always`: a browser that claims to be offline still asks (the server may be on this
      // machine, K11); without network the request fails at once, so no retry then.
      queryClient.fetchQuery({
        ...sessionQuery,
        networkMode: 'always',
        ...(navigator.onLine ? {} : { retry: false }),
      }),
      timeout,
    ]);
  } catch (error) {
    if (error instanceof SessionTimeout) {
      void queryClient.cancelQueries({ queryKey: sessionQuery.queryKey });
    }
    throw error;
  } finally {
    clearTimeout(timer);
  }
}

// Guard: the session first. A session exists only after the wizard's account step ran, so `/setup`
// is asked only when there is none (401). Without an account only the public steps of the wizard
// are reachable (language, account; concept 22, 3.6); the owner of an unfinished wizard goes to its
// first open step at every sign-in until it is finished, unless «Später fortsetzen» was chosen in
// this browser since the last sign-in (F-11); a finished wizard is gone. On the start page its data is requested in parallel with the session
// instead of after the guard (P-10: two round trips less before the hero image). The prefetch is
// not awaited, so the page renders its skeleton as soon as the session is known.
// Offline start (C-1): where the browser can keep downloads, an app whose session request fails
// at the network (no network, the server unreachable) or does not answer within 2 s opens the
// offline library. A browser that only claims to be offline still reaches a server on the same
// machine (K11). Online nothing changes: a known session is never asked for again, and any other
// failure shows the error page (with the way to the offline library for a 5xx).
const rootRoute = createRootRouteWithContext<RouterContext>()({
  beforeLoad: async ({ context: { queryClient }, location, preload }) => {
    if (isOfflinePath(location.pathname)) return;
    // The profile chosen in the offline library stays there: the app plays for the session's (W1).
    // A preload (hovering "Zur App" in the library) is not leaving it yet.
    if (!preload) leaveOfflineProfile();
    // Without download storage (plain HTTP) there is no offline library: the error page stays.
    const offline = offlineSupported();
    if (location.pathname === paths.home) void queryClient.prefetchQuery(homeQuery);
    let session: SessionInfo | null;
    try {
      session = offline
        ? await sessionWithin(queryClient)
        : await queryClient.ensureQueryData(sessionQuery);
    } catch (error) {
      if (offline && isNetworkError(error)) throw redirect({ to: '/offline' });
      throw error;
    }
    const setupRequired =
      !session && (await queryClient.ensureQueryData(setupStatusQuery)).setupRequired;
    const { pathname } = location;
    const onSetup = isSetupPath(pathname);
    if (setupRequired) {
      const step = setupStepOf(pathname.slice('/setup/'.length));
      if (!step || !PUBLIC_STEPS.includes(step)) throw redirect({ to: setupPath('language') });
      return;
    }
    // Only the owner's primary profile runs the wizard (its endpoints are x-visibility owner):
    // without a chosen profile the picker comes first, another profile never sees it.
    const leads =
      session?.setupPending === true &&
      session.account.isOwner &&
      session.profile?.isPrimary === true;
    if (
      leads &&
      session &&
      !setupDeferred(session) &&
      pathname !== paths.profiles &&
      (!onSetup || pathname === paths.setup)
    ) {
      const progress = await queryClient.ensureQueryData(setupProgressQuery);
      throw redirect({ to: setupPath(firstOpenStep(progress)) });
    }
    if (onSetup && !leads) throw redirect({ to: '/' });
  },
  component: RootLayout,
  errorComponent: RootError,
});

/**
 * The wizard's public steps (concept 22 part A): the language and the account, reachable before an
 * account exists; the owner of an unfinished wizard comes back to the language step to change the
 * profile's language. `/setup` alone leads to the first step the guard picks.
 */
const setupLanguageRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup/language',
  component: lazyRouteComponent(() => import('@/features/setup/LanguageStep'), 'LanguageStep'),
});

const setupAccountRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup/account',
  beforeLoad: async ({ context: { queryClient } }) => {
    // The account exists: the step is done for good.
    const session = await queryClient.ensureQueryData(sessionQuery);
    if (session) throw redirect({ to: setupPath('region') });
  },
  component: lazyRouteComponent(() => import('@/features/setup/AccountStep'), 'AccountStep'),
});

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  beforeLoad: async ({ context }) => {
    const session = await context.queryClient.ensureQueryData(sessionQuery);
    if (session) throw redirect({ to: '/' });
    // Signed out (logout or an expired session): back to the default accent.
    applyProfileAccent(null);
  },
  component: lazyRouteComponent(() => import('@/features/auth/LoginPage'), 'LoginPage'),
});

/** A visitor with an invitation link needs no session; the page works with or without one. */
const inviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/invite/$token',
  component: lazyRouteComponent(() => import('@/features/invite/InvitePage'), 'InvitePage'),
});

/**
 * The offline library (O-4, C-1): the downloads of this device for a profile chosen here, with
 * the PIN checked against the stored verifier. Reachable without a session and without network.
 */
const offlineRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/offline',
  beforeLoad: () => loadSpatialNavigation(),
  component: lazyRouteComponent(
    () => import('@/features/offline/OfflineLibraryPage'),
    'OfflineLibraryPage',
  ),
});

/**
 * The player of a download, online and offline. From the offline library it plays for the
 * profile chosen there; with `as=session` (from /downloads) for the session's active profile,
 * asking the server for the session after a reload (K9). Without either the library comes first.
 */
const offlinePlayRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/offline/play/$downloadId',
  validateSearch: (search: Record<string, unknown>): { as?: 'session' } =>
    search.as === 'session' ? { as: 'session' } : {},
  beforeLoad: async ({ context: { queryClient }, search }) => {
    if (search.as !== 'session') {
      if (!offlineChoice()) throw redirect({ to: '/offline' });
      return;
    }
    const session = await sessionWithin(queryClient).catch(() => undefined);
    if (!session?.profile) throw redirect({ to: '/offline' });
  },
  component: lazyRouteComponent(
    () => import('@/features/offline/OfflinePlayerPage'),
    'OfflinePlayerPage',
  ),
});

/**
 * Everything behind the login: a session, with or without a chosen profile. The radio player
 * lives here (concept 16, 10.3; R-1): it plays on through the profile picker and every page and
 * stops by its own rules; without a profile it stays idle.
 */
const authedRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: '_authed',
  beforeLoad: async ({ context }) => {
    const session = await context.queryClient.ensureQueryData(sessionQuery);
    if (!session) throw redirect({ to: '/login' });
    await applyProfileLanguage(session);
    applyProfileAccent(session);
    return { session };
  },
  component: () => (
    <RadioProvider>
      <Outlet />
    </RadioProvider>
  ),
});

/** The profile picker (K-4): reachable with a session and no profile chosen yet. */
const profilesRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/profiles',
  validateSearch: (search: Record<string, unknown>): { next?: string } =>
    isReturnTarget(search.next) ? { next: search.next } : {},
  beforeLoad: () => loadSpatialNavigation(),
  component: lazyRouteComponent(
    () => import('@/features/profiles/ProfilePickerPage'),
    'ProfilePickerPage',
  ),
});

/**
 * «Zugang erstellt» (concept 35, 5.1): where an accepted invitation leads, on an address of its own
 * so that a reload does not end at the used link. An account session is enough.
 */
const welcomeRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/welcome',
  component: lazyRouteComponent(() => import('@/features/invite/WelcomePage'), 'WelcomePage'),
});

/**
 * The owner's steps of the wizard (concept 22, 3.3, steps 3 to 9): behind the login with the
 * primary profile, without the app header. An unknown step leads to the region.
 */
const setupStepRoute = createRoute({
  getParentRoute: () => activeRoute,
  path: '/setup/$step',
  beforeLoad: ({ params }) => {
    const step = setupStepOf(params.step);
    if (!step || PUBLIC_STEPS.includes(step)) throw redirect({ to: setupPath('region') });
  },
  component: lazyRouteComponent(() => import('@/features/setup/SetupStepPage'), 'SetupStepPage'),
});

/** Everything that needs a chosen profile; without one the picker comes first. */
const activeRoute = createRoute({
  getParentRoute: () => authedRoute,
  id: '_active',
  beforeLoad: ({ context, location }) => {
    const { session } = context;
    if (!session.profile) {
      throw redirect({
        to: '/profiles',
        search: location.pathname === paths.home ? {} : { next: location.href },
      });
    }
    return { session: session as ActiveSession };
  },
});

/**
 * Pages with the app header; the player runs full screen without it. Header, start and detail
 * page navigate with norigin, which loads as its own chunk (spatial.tsx).
 */
const chromeRoute = createRoute({
  getParentRoute: () => activeRoute,
  id: '_chrome',
  beforeLoad: () => loadSpatialNavigation(),
  component: AppLayout,
});

const homeRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/',
  component: HomePage,
});

const itemRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/items/$itemId',
  component: ItemPage,
});

const personRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/people/$personId',
  component: lazyRouteComponent(() => import('@/features/catalog/PersonPage'), 'PersonPage'),
});

/**
 * The administration (M8, A-2): the overview with the dashboard and every admin page below one
 * layout that puts the admin navigation above each page. The pages check the role themselves.
 */
const adminRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/admin',
  component: lazyRouteComponent(() => import('@/features/admin/AdminLayout'), 'AdminLayout'),
});

const adminHomeRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/',
  component: lazyRouteComponent(() => import('@/features/admin/AdminHomePage'), 'AdminHomePage'),
});

const integrationsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/integrations',
  validateSearch: adminSearch,
  component: lazyRouteComponent(
    () => import('@/features/admin/IntegrationsPage'),
    'IntegrationsPage',
  ),
});

const maintenanceRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/maintenance',
  // `?tab=` selects a kind of issue or the duplicates.
  validateSearch: adminSearch,
  component: lazyRouteComponent(
    () => import('@/features/admin/MaintenancePage'),
    'MaintenancePage',
  ),
});

const wishesRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/wishes',
  // `?tab=` selects «Seerr-Benutzer» or «Einstellungen» (concept 25).
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/WishesPage'), 'WishesPage'),
});

const devicesRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/devices',
  // `?tab=` selects «Fähigkeiten».
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/DevicesPage'), 'DevicesPage'),
});

const streamsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/streams',
  component: lazyRouteComponent(() => import('@/features/admin/StreamsPage'), 'StreamsPage'),
});

const adminItemRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/items/$itemId',
  // `?tab=` selects Bilder, Dateien or Trailer (concept 12, S-14).
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/AdminItemPage'), 'AdminItemPage'),
});

const librariesRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/libraries',
  // `?tab=` filters the libraries by kind (concept 12, Bib-C).
  validateSearch: adminSearch,
  component: lazyRouteComponent(
    () => import('@/features/admin/libraries/LibrariesPage'),
    'LibrariesPage',
  ),
});

const podcastsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/podcasts',
  // `?tab=` is the library filter, «all» by default (concept 12, S-14).
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/PodcastsPage'), 'PodcastsPage'),
});

// The page of one podcast (concept 19 part A, 12.2): its setting and its episodes; `?tab=` is the
// view of the episode list (all by default).
const podcastRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/podcasts/$podcastId',
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/PodcastPage'), 'PodcastPage'),
});

// admin concept 16: webradio, `?tab=` (uebersicht, sender, einstellungen) and `?item=` (the
// station open in the editor).
const adminRadioRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/radio',
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/RadioAdminPage'), 'RadioAdminPage'),
});

/**
 * The search of /admin/tv: the tab, the filter of «Alle Kanäle» (concept 31 package 14: `q`,
 * `epg`, `addedSince`) and the start of «Kanallisten» (concept 34: `quelle`, `suche`, `neue`).
 */
export interface AdminTvSearch extends AdminSearch, ChannelSearch, ListsSearch {}

// admin concept 31: live TV with its tabs in `?tab=` (11.6).
const adminTvRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/tv',
  validateSearch: (search: Record<string, unknown>): AdminTvSearch => ({
    ...adminSearch(search),
    ...channelSearch(search),
    ...listsSearch(search),
  }),
  // The tab «Gruppen» became «Kanallisten» (concept 34): old links and bookmarks go there.
  beforeLoad: ({ search }) => {
    if (search.tab === 'gruppen') throw redirect({ href: paths.adminTvLists, replace: true });
  },
  component: lazyRouteComponent(() => import('@/features/admin/LiveTvPage'), 'LiveTvPage'),
});

// The page «Senderliste» of a source became «Kanallisten» (concept 34): old links go there, with
// their source and their search (`q`) or the filter of the new channels (`new`).
const adminTvSourceRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/tv/sources/$sourceId',
  beforeLoad: ({ params, location }) => {
    const old: Record<string, unknown> = location.search;
    const start = listsSearch({ quelle: params.sourceId, suche: old.q, neue: old.new });
    throw redirect({
      href:
        start.quelle === undefined
          ? paths.adminTvLists
          : paths.adminTvListsFrom(start.quelle, { q: start.suche, isNew: start.neue }),
      replace: true,
    });
  },
});

/** The step of the guided steps in the address: 2 (channel lists) to 5 (done); step 1 is `neu`. */
export interface TvSetupSearch {
  schritt?: number;
}

// «Kanäle hinzufügen» (concept 34): step 1 has no source yet; from step 2 on the source exists with
// its draft, so the steps have its address and can be taken up on another device.
const adminTvNewRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/tv/neu',
  component: lazyRouteComponent(
    () => import('@/features/admin/livetv/setup/SetupPage'),
    'SetupStartPage',
  ),
});

const adminTvSetupRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/tv/quelle/$sourceId/einrichten',
  validateSearch: (search: Record<string, unknown>): TvSetupSearch => {
    const step = Number(search.schritt);
    return Number.isInteger(step) && step >= 1 && step <= 5 ? { schritt: step } : {};
  },
  component: lazyRouteComponent(
    () => import('@/features/admin/livetv/setup/SetupPage'),
    'SetupPage',
  ),
});

// The "Zugriff" page became part of "Konten" (ADR 0014): the invitations sit below the account
// list, where the account an invitation creates is managed. Old links and bookmarks go there.
const accessRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/access',
  beforeLoad: () => {
    throw redirect({ to: paths.adminAccounts });
  },
});

// admin M7
/** The user picks (concept 18 part B): their retention and the titles recommended now. */
const picksRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/picks',
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/picks/PicksPage'), 'PicksPage'),
});

const collectionsAdminRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/collections',
  validateSearch: adminSearch,
  component: lazyRouteComponent(
    () => import('@/features/admin/collections/CollectionsPage'),
    'CollectionsPage',
  ),
});

const homeRowsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/home-rows',
  // `?tab=preview` shows the preview of the start page (concept 12, S-14).
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/HomeRowsPage'), 'HomeRowsPage'),
});

// «Meine Medien» (concept 21 P-11): `?tab=preview` shows the side navigation and the tiles.
const myMediaRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/my-media',
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/MyMediaPage'), 'MyMediaPage'),
});
// end admin M7

// admin M11: the spotlight list of the start page (ADR 0011).
const spotlightRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/spotlight',
  component: lazyRouteComponent(() => import('@/features/admin/SpotlightPage'), 'SpotlightPage'),
});

// admin concept 09: the background jobs (ADR 0017).
const jobsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/jobs',
  // `?tab=` selects a group or the failures (`?tab=failed`, the link of the overview).
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/JobsPage'), 'JobsPage'),
});

// admin concept 10: the metadata settings (ADR 0018).
const metadataRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/metadata',
  // `?item=` opens the named fold section (concept 24 3.4). `?library=<id>` of the earlier
  // per-library scope is still read, only so the page can drop it from the address.
  validateSearch: (search: Record<string, unknown>): AdminSearch & { library?: number } => ({
    ...adminSearch(search),
    ...(typeof search.library === 'number' && Number.isInteger(search.library) && search.library > 0
      ? { library: search.library }
      : {}),
  }),
  component: lazyRouteComponent(() => import('@/features/admin/MetadataPage'), 'MetadataPage'),
});

// admin concept 19 D6.6: the book sources of audiobooks, below «Metadaten».
const audiobookSourcesRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/metadata/audiobooks',
  component: lazyRouteComponent(
    () => import('@/features/admin/AudiobookSourcesPage'),
    'AudiobookSourcesPage',
  ),
});

// admin M8: accounts, backup, statistics and announcements.
const accountsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/accounts',
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/AccountsPage'), 'AccountsPage'),
});

const backupRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/backup',
  validateSearch: adminSearch,
  component: lazyRouteComponent(() => import('@/features/admin/BackupPage'), 'BackupPage'),
});

/**
 * `days`: the period of the statistics (A-8); anything but 7, 30, 90 or 365 reads as none. The
 * undefined member overrides the raw value, which the router would otherwise pass on. `tab`: the
 * tab «Aufnahmen» (concept 32, 16), checked as on the other administration pages.
 */
const statsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/stats',
  validateSearch: (search: Record<string, unknown>): { days?: StatsDays; tab?: string } => {
    const days = Number(search.days);
    return { days: isStatsDays(days) ? days : undefined, tab: adminSearch(search).tab };
  },
  component: lazyRouteComponent(() => import('@/features/admin/StatsPage'), 'StatsPage'),
});

/** System › Server (redesign, build plan 4): the server's functions of the former overview. */
const serverRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/server',
  component: lazyRouteComponent(() => import('@/features/admin/ServerPage'), 'ServerPage'),
});

const announcementsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/announcements',
  validateSearch: adminSearch,
  component: lazyRouteComponent(
    () => import('@/features/admin/AnnouncementsPage'),
    'AnnouncementsPage',
  ),
});

// The notification channels of the account inside the administration (concept 15, P-4).
const adminNotificationsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: '/notifications',
  component: lazyRouteComponent(
    () => import('@/features/notifications/ChannelSettingsPage'),
    'AdminChannelSettingsPage',
  ),
});
// end admin M8

const profileSettingsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/settings/profiles',
  component: lazyRouteComponent(
    () => import('@/features/profiles/ProfileSettingsPage'),
    'ProfileSettingsPage',
  ),
});

const playbackSettingsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/settings/playback',
  component: lazyRouteComponent(
    () => import('@/features/profiles/PlaybackSettingsPage'),
    'PlaybackSettingsPage',
  ),
});

const myDevicesRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/settings/devices',
  component: lazyRouteComponent(() => import('@/features/devices/MyDevicesPage'), 'MyDevicesPage'),
});

const notificationSettingsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/settings/notifications',
  component: lazyRouteComponent(
    () => import('@/features/notifications/ChannelSettingsPage'),
    'ChannelSettingsPage',
  ),
});

const downloadsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/downloads',
  component: lazyRouteComponent(() => import('@/features/offline/DownloadsPage'), 'DownloadsPage'),
});

// concept 25: the preview page of a title outside the library and «Meine Wünsche».
const titleRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/titles/$media/$tmdbId',
  component: lazyRouteComponent(() => import('@/features/titles/TitlePage'), 'TitlePage'),
});

const wishesViewerRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/wishes',
  // state (open, available, closed); anything else is dropped.
  validateSearch: validateWishesParams,
  component: lazyRouteComponent(() => import('@/features/wishes/WishesPage'), 'WishesPage'),
});

// The wishes area (concept 25, 5.4): «Entdecken» with its seven rows.
const discoverRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/discover',
  component: lazyRouteComponent(
    () => import('@/features/wishes/discover/DiscoverPage'),
    'DiscoverPage',
  ),
});

// «Filme» and «Serien»: sort, genre and «Vorhandene ausblenden» in the URL.
const discoverMoviesRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/discover/movies',
  validateSearch: validateTitlesParams,
  component: lazyRouteComponent(
    () => import('@/features/wishes/discover/TitlesPage'),
    'WishMoviesPage',
  ),
});

const discoverSeriesRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/discover/series',
  validateSearch: validateTitlesParams,
  component: lazyRouteComponent(
    () => import('@/features/wishes/discover/TitlesPage'),
    'WishSeriesPage',
  ),
});

// «Suche» of the wishes area: the text in the URL.
const discoverSearchRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/discover/search',
  validateSearch: validateWishSearchParams,
  component: lazyRouteComponent(
    () => import('@/features/wishes/discover/WishSearchPage'),
    'WishSearchPage',
  ),
});

// discover M7: search, watchlist, collections and the inbox; browsing pages without react-aria.
const searchRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/search',
  // q, genre, from, to, rating, type, avail (design 4.1); anything else is dropped.
  validateSearch: validateSearchParams,
  component: lazyRouteComponent(() => import('@/features/discover/SearchPage'), 'SearchPage'),
});

const watchlistRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/watchlist',
  component: lazyRouteComponent(() => import('@/features/discover/WatchlistPage'), 'WatchlistPage'),
});

// concept 20 P-7: the whole list behind a row title of the start page.
const homeListRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/lists/$key',
  // content, one kind of the top level; anything else is dropped.
  validateSearch: validateHomeListSearch,
  component: lazyRouteComponent(() => import('@/features/catalog/HomeListPage'), 'HomeListPage'),
});

// concept 20 O-3: every collection, the target of the start page row's title.
const collectionsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/collections',
  // q, min, sort (concept 21 P-10); anything else is dropped.
  validateSearch: validateCollectionsParams,
  component: lazyRouteComponent(
    () => import('@/features/discover/CollectionsPage'),
    'CollectionsPage',
  ),
});

// concept 20 P-14: the page «Gesehen».
const watchedRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/watched',
  // content, sort; anything else is dropped.
  validateSearch: validateWatchedParams,
  component: lazyRouteComponent(() => import('@/features/discover/WatchedPage'), 'WatchedPage'),
});

const collectionRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/collections/$collectionId',
  component: lazyRouteComponent(
    () => import('@/features/discover/CollectionPage'),
    'CollectionPage',
  ),
});

// concept 08: a library as a grid and every one of Cat's recommendations.
const libraryRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/libraries/$libraryId',
  // content, sort, order, letter, genre, status, from, to, rating; anything else is dropped.
  validateSearch: validateLibraryParams,
  component: lazyRouteComponent(() => import('@/features/catalog/LibraryPage'), 'LibraryPage'),
});

// concept 19 D4.3: an audiobook series of a library with its volumes.
const audioSeriesRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/libraries/$libraryId/series/$seriesId',
  component: lazyRouteComponent(() => import('@/features/catalog/SeriesPage'), 'SeriesPage'),
});

// concept 16: webradio, the station catalog with filters, search and favourites.
const radioRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/radio',
  // q, country, region, language, genre, kind, mood, quality, titles, fav, top, sort; anything
  // else is dropped.
  validateSearch: validateRadioSearch,
  component: lazyRouteComponent(() => import('@/features/radio/RadioPage'), 'RadioPage'),
});

/**
 * `group`: the id of a group of the channel list (concept 31, 11.5 and package 10), or
 * `favorites=1` for «Favoriten» (which wins over a group); anything else is dropped, so an old
 * address with a group's name shows «Alle».
 */
const tvSearch = (search: Record<string, unknown>): { group?: number; favorites?: 1 } => {
  if (search.favorites === 1 || search.favorites === '1' || search.favorites === true) {
    return { favorites: 1 };
  }
  const group = typeof search.group === 'string' ? Number(search.group) : search.group;
  return typeof group === 'number' && Number.isSafeInteger(group) && group > 0 ? { group } : {};
};

/** `/tv` also takes `view=guide`: the programme guide as the page's view (11.5). */
const tvListSearch = (
  search: Record<string, unknown>,
): { group?: number; favorites?: 1; view?: 'guide' } => ({
  ...tvSearch(search),
  ...(search.view === 'guide' ? { view: 'guide' as const } : {}),
});

// concept 31: «Fernsehen», the channel list; the channel itself plays full screen (tvChannelRoute).
const tvRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/tv',
  validateSearch: tvListSearch,
  component: lazyRouteComponent(() => import('@/features/livetv/LiveTvPage'), 'LiveTvPage'),
});

// concept 32, 14.4: «Aufnahmen», the account's recordings in four parts. A static path under
// «Fernsehen»: it wins over the channel's `/tv/$channelId` (router.test.ts).
const tvRecordingsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/tv/recordings',
  // view (running, upcoming, rules), and for «Fertig» media and q; anything else is dropped.
  validateSearch: validateRecordingsParams,
  component: lazyRouteComponent(() => import('@/features/livetv/RecordingsPage'), 'RecordingsPage'),
});

// concept 32, 14.4: one recording and the episodes of a series; static under `/tv/recordings`, so
// both win over the channel's `/tv/$channelId` (router.test.ts).
const tvRecordingRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/tv/recordings/$recordingId',
  component: lazyRouteComponent(() => import('@/features/livetv/RecordingPage'), 'RecordingPage'),
});

const tvRecordingSeriesRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/tv/recordings/series/$seriesKey',
  component: lazyRouteComponent(
    () => import('@/features/livetv/RecordingSeriesPage'),
    'RecordingSeriesPage',
  ),
});

const picksPageRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/picks',
  component: lazyRouteComponent(() => import('@/features/catalog/PicksPage'), 'PicksPage'),
});

const notificationsRoute = createRoute({
  getParentRoute: () => chromeRoute,
  path: '/notifications',
  component: lazyRouteComponent(
    () => import('@/features/discover/NotificationsPage'),
    'NotificationsPage',
  ),
});

const playRoute = createRoute({
  getParentRoute: () => activeRoute,
  path: '/play/$itemId',
  // `file` picks a version of the title (B-5), `at` a start position in ms (a chapter of an
  // audiobook, M6); anything else is dropped.
  validateSearch: (search: Record<string, unknown>): { file?: string; at?: number } => {
    const at = Number(search.at);
    return {
      ...(typeof search.file === 'string' && search.file !== '' ? { file: search.file } : {}),
      ...(search.at !== undefined && Number.isInteger(at) && at >= 0 ? { at } : {}),
    };
  },
  component: lazyRouteComponent(() => import('@/features/player/PlayerPage'), 'PlayerPage'),
});

// concept 32, 14.5: the playback of a recording in the library's player, full screen without the
// app header like /play. A static path under «Fernsehen»: it wins over the channel's
// `/tv/$channelId` (router.test.ts). `at` starts at a position in ms (0: «Von Beginn ansehen»).
const tvRecordingPlayRoute = createRoute({
  getParentRoute: () => activeRoute,
  path: '/tv/recordings/$recordingId/play',
  validateSearch: (search: Record<string, unknown>): { at?: number } => {
    const at = Number(search.at);
    return search.at !== undefined && Number.isInteger(at) && at >= 0 ? { at } : {};
  },
  component: lazyRouteComponent(
    () => import('@/features/livetv/RecordingPlayerPage'),
    'RecordingPlayerPage',
  ),
});

// concept 31: a TV channel full screen without the app header; the channel list over the picture
// navigates with norigin.
const tvChannelRoute = createRoute({
  getParentRoute: () => activeRoute,
  path: '/tv/$channelId',
  validateSearch: tvSearch,
  beforeLoad: () => loadSpatialNavigation(),
  component: lazyRouteComponent(
    () => import('@/features/livetv/LiveTvChannelPage'),
    'LiveTvChannelPage',
  ),
});

// Home and detail are in the main bundle (LCP, P-10); the form pages (setup, login, admin) and the
// player load on demand, and with them react-aria.
export const routeTree = rootRoute.addChildren([
  setupLanguageRoute,
  setupAccountRoute,
  loginRoute,
  inviteRoute,
  offlineRoute,
  offlinePlayRoute,
  authedRoute.addChildren([
    profilesRoute,
    welcomeRoute,
    activeRoute.addChildren([
      chromeRoute.addChildren([
        homeRoute,
        itemRoute,
        personRoute,
        adminRoute.addChildren([
          adminHomeRoute,
          integrationsRoute,
          librariesRoute,
          podcastsRoute,
          podcastRoute,
          adminRadioRoute,
          adminTvRoute,
          adminTvSourceRoute,
          adminTvNewRoute,
          adminTvSetupRoute,
          // admin M7
          picksRoute,
          collectionsAdminRoute,
          homeRowsRoute,
          myMediaRoute,
          // admin M11
          spotlightRoute,
          jobsRoute,
          metadataRoute,
          audiobookSourcesRoute,
          maintenanceRoute,
          wishesRoute,
          devicesRoute,
          streamsRoute,
          adminItemRoute,
          accessRoute,
          // admin M8
          accountsRoute,
          backupRoute,
          statsRoute,
          serverRoute,
          announcementsRoute,
          adminNotificationsRoute,
        ]),
        profileSettingsRoute,
        playbackSettingsRoute,
        myDevicesRoute,
        notificationSettingsRoute,
        downloadsRoute,
        // discover M7
        searchRoute,
        watchlistRoute,
        homeListRoute,
        collectionsRoute,
        watchedRoute,
        collectionRoute,
        notificationsRoute,
        // concept 08
        libraryRoute,
        picksPageRoute,
        // concept 19
        audioSeriesRoute,
        // concept 16
        radioRoute,
        // concept 31
        tvRoute,
        // concept 32
        tvRecordingsRoute,
        tvRecordingRoute,
        tvRecordingSeriesRoute,
        // concept 25
        titleRoute,
        wishesViewerRoute,
        discoverRoute,
        discoverMoviesRoute,
        discoverSeriesRoute,
        discoverSearchRoute,
      ]),
      playRoute,
      tvRecordingPlayRoute,
      tvChannelRoute,
      setupStepRoute,
    ]),
  ]),
]);

export function createAppRouter(queryClient: QueryClient, history?: RouterHistory) {
  return createRouter({
    routeTree,
    history,
    context: { queryClient },
    defaultPreload: 'intent',
    // Route data comes from TanStack Query; the router itself caches nothing.
    defaultPreloadStaleTime: 0,
    scrollRestoration: true,
  });
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
