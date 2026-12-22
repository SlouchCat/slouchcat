import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type {
  LiveListEntry,
  LiveListGroup,
  LiveListStep,
  LiveListSummary,
  LiveRemovalFacts,
  LiveSource,
} from './queries';
import { keepRowInView } from './SourceListPage';

// The most steps of a draft for one test: 200 (LIST_STEPS_MAX) presses would take seconds, the
// refusal is the same after two.
const limit = vi.hoisted(() => ({ steps: Number.POSITIVE_INFINITY }));
vi.mock('./list/draft', async (original) => {
  const actual = await original<typeof import('./list/draft')>();
  return {
    ...actual,
    withStep: (...args: Parameters<typeof actual.withStep>) => {
      const next = actual.withStep(...args);
      return next && next.length > limit.steps ? null : next;
    },
  };
});

// «Senderliste» of one source (concept 31 package 14, 20.3.8): the groups with three honest states,
// the channels of a group with its modes, the draft in the bar, and «Übernehmen …» with the group
// of the viewers, the removal facts and a refusal when the list changed meanwhile.

const source: LiveSource = {
  id: 4,
  kind: 'list',
  name: 'Kabel',
  origin: 'https://list.example',
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 5,
  onlyAtHome: false,
  userAgent: 'Slouchcat/1.59.0',
  listVersion: 3,
  offer: {
    total: 5,
    offered: 1,
    chosenGroups: 0,
    markedGroups: 1,
    singles: 1,
    newGroups: 0,
    newEntries: 0,
  },
};

const entry = (id: number, groupId: number, extra: Partial<LiveListEntry> = {}): LiveListEntry => ({
  id,
  name: `Sender ${id}`,
  ownName: '',
  sourceGroupId: groupId,
  sourceGroupTitle: groupId === 1 ? 'CH: Sport' : 'DE: Kino',
  offered: false,
  marked: false,
  mark: 'out',
  new: false,
  missing: false,
  changed: false,
  prefix: groupId === 1 ? 'CH' : 'DE',
  quality: '',
  backup: false,
  sourceLogo: true,
  tvgId: false,
  ...extra,
});

const removal: LiveRemovalFacts = {
  channels: 1,
  recordingRules: 0,
  recordings: 0,
  watching: [{ profileName: 'Anna', channelName: 'Sender 5', since: '2026-12-17T10:00:00Z' }],
  watchingCount: 1,
  numbers: 1,
  numberLow: 7,
  numberHigh: 7,
  ownGroups: [],
  ownGroupsCount: 0,
  keepWarm: 0,
  favorites: 0,
  favoriteProfiles: 0,
  droppedGroups: [],
  droppedGroupsCount: 0,
  exceptions: [],
  exceptionsCount: 0,
  keptNames: 0,
  keptMappings: 0,
  remaining: [{ sourceId: 4, sourceName: 'Kabel', channels: 0, groups: [] }],
};

/** A small server of one source: the draft's steps decide the groups, entries and summary. */
function server(extra: Routes = {}) {
  let version = 3;
  const entries = [
    entry(1, 1),
    entry(2, 1),
    entry(3, 1),
    entry(4, 2),
    entry(5, 2, { offered: true, marked: true, mark: 'in' }),
  ];
  const state = (steps: readonly LiveListStep[]) => {
    const sport = steps.some(
      (step) => step.kind === 'groupMode' && step.groupId === 1 && step.mode === 'all',
    );
    const demarked = new Set(
      steps.flatMap((step) => (step.kind === 'demark' ? (step.entryIds ?? []) : [])),
    );
    const marked = entries.map((one) => {
      const on = (sport && one.sourceGroupId === 1) || (one.marked && !demarked.has(one.id));
      return { ...one, marked: on, mark: on ? 'in' : 'out', changed: on !== one.offered };
    });
    const added = marked.filter((one) => one.marked && !one.offered).length;
    const removed = marked.filter((one) => !one.marked && one.offered).length;
    const summary: LiveListSummary = {
      added,
      removed,
      newlyChosen: sport ? [{ id: 1, title: 'CH: Sport' }] : [],
      newlyChosenCount: sport ? 1 : 0,
      noLongerChosen: [],
      noLongerChosenCount: 0,
      groups: sport
        ? [
            {
              id: 1,
              title: 'CH: Sport',
              entries: 3,
              marked: 3,
              exceptions: 0,
              added: 3,
              suggestion: { kind: 'new', name: 'Sport' },
            },
          ]
        : [],
      groupsCount: sport ? 1 : 0,
      singles: 0,
      numberFrom: 101,
      numberLast: added > 0 ? 100 + added : undefined,
      numbersExceedMax: false,
      removal: removed > 0 ? removal : undefined,
    };
    const groups: LiveListGroup[] = [
      {
        id: 1,
        title: 'CH: Sport',
        prefix: 'CH',
        entries: 3,
        marked: sport ? 3 : 0,
        exceptions: 0,
        new: 0,
        isNew: false,
        mode: sport ? 'all' : 'none',
        changed: sport,
        suggestion: { kind: 'new', name: 'Sport' },
      },
      {
        id: 2,
        title: 'DE: Kino',
        prefix: 'DE',
        entries: 2,
        marked: demarked.has(5) ? 0 : 1,
        exceptions: 0,
        new: 0,
        isNew: false,
        mode: demarked.has(5) ? 'none' : 'marked',
        changed: demarked.has(5),
        suggestion: { kind: 'new', name: 'Kino' },
      },
    ];
    return { marked, summary, groups };
  };
  const routes: Routes = {
    ...signedIn,
    'GET /admin/live/sources': () => json({ sources: [source] }),
    'GET /admin/live/groups': () => json({ groups: [] }),
    'POST /admin/live/sources/4/list/groups': (call) => {
      const body = call.body as { steps?: LiveListStep[]; filter?: { show?: string } };
      const { groups } = state(body.steps ?? []);
      const shown =
        body.filter?.show === 'offered' ? groups.filter((g) => g.mode !== 'none') : groups;
      return json({
        listVersion: version,
        total: 2,
        matching: shown.length,
        groups: shown,
        prefixes: { CH: 1, DE: 1 },
      });
    },
    'POST /admin/live/sources/4/list/preview': (call) => {
      const body = call.body as {
        steps?: LiveListStep[];
        offset?: number;
        limit?: number;
        filter?: { sourceGroupIds?: number[]; marks?: string[] };
      };
      const { marked, summary } = state(body.steps ?? []);
      const groupIds = body.filter?.sourceGroupIds;
      const hits = marked.filter(
        (one) =>
          (!groupIds || groupIds.includes(one.sourceGroupId)) &&
          (!body.filter?.marks || body.filter.marks.includes(one.mark)),
      );
      const offset = body.offset ?? 0;
      return json({
        listVersion: version,
        total: entries.length,
        matching: hits.length,
        ...(offset === 0
          ? {
              summary,
              facets: {
                sourceGroups: {},
                prefixes: {},
                qualities: {},
                marks: {},
                new: {},
                changed: {},
                backup: {},
                sourceLogo: {},
                tvgId: {},
              },
            }
          : {}),
        entries: hits.slice(offset, offset + (body.limit ?? 100)),
      });
    },
    ...extra,
  };
  return { routes, bump: () => (version += 1) };
}

async function openList(routes: Routes, path = '/admin/tv/sources/4') {
  const api = mockApi(routes);
  const { router } = renderApp(path);
  const user = userEvent.setup();
  expect(
    await screen.findByRole('heading', { level: 2, name: 'Senderliste von «Kabel»' }),
  ).toBeVisible();
  return { user, router, ...api };
}

/** The steps of the reads, in order (each read sends the draft as it rested). */
const stepsRead = (calls: { path: string; body: unknown }[]) =>
  calls
    .filter((call) => call.path.startsWith('/admin/live/sources/4/list/'))
    .map((call) => (call.body as { steps?: LiveListStep[] } | null)?.steps ?? []);

const applies = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.path === '/admin/live/sources/4/list/apply');

/** The filters the entries were read with (the preview of the channels, not of the summary). */
const entryFilters = (calls: { path: string; body: unknown }[]) =>
  calls
    .filter((call) => call.path === '/admin/live/sources/4/list/preview')
    .map((call) => call.body as { filter?: object; limit?: number })
    .filter((body) => body.limit !== 1)
    .map((body) => body.filter);

describe('the channel list of a source', () => {
  it('starts with the channel search across all groups from the address', async () => {
    const { calls } = await openList(server().routes, '/admin/tv/sources/4?q=kino');
    expect(
      await screen.findByRole('heading', { level: 3, name: 'Alle Sender der Quelle' }),
    ).toBeVisible();
    expect(screen.getByRole('searchbox', { name: /In der ganzen Senderliste suchen/ })).toHaveValue(
      'kino',
    );
    expect(screen.getByRole('button', { name: 'Suche «kino» entfernen' })).toBeVisible();
    await waitFor(() => expect(entryFilters(calls)).toContainEqual({ q: 'kino' }));
  });

  it('starts with the filter «Neu» from the address («Neue zeigen»)', async () => {
    const { calls } = await openList(server().routes, '/admin/tv/sources/4?new=true');
    expect(
      await screen.findByRole('heading', { level: 3, name: 'Alle Sender der Quelle' }),
    ).toBeVisible();
    expect(
      screen.getByRole('button', { name: 'Filter Neu: Ja, seit einem Abgleich entfernen' }),
    ).toBeVisible();
    await waitFor(() => expect(entryFilters(calls)).toContainEqual({ new: [true] }));
  });

  it('chooses a group, shows the draft, and takes it with the group of the viewers', async () => {
    const { routes } = server({
      'POST /admin/live/sources/4/list/apply': () =>
        json({ added: 3, removed: 0, groupsCreated: 1, groupsDropped: 0, listVersion: 4 }),
    });
    const { user, calls } = await openList(routes);
    const crumb = screen.getByRole('list', { name: 'Pfad in Fernsehen' });
    expect(within(crumb).getByRole('link', { name: 'Quellen' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=quellen',
    );
    // The group box has three honest states: nothing, single channels, chosen.
    const sport = await screen.findByRole('checkbox', {
      name: 'CH: Sport wählen: alle Sender, auch neue',
    });
    expect(sport).not.toBeChecked();
    const kino = screen.getByRole('checkbox', { name: 'DE: Kino wählen: alle Sender, auch neue' });
    expect(kino).toBePartiallyChecked();
    expect(screen.getByText('1 von 2 markiert, neue nicht')).toBeVisible();

    await user.click(sport);
    expect(await screen.findByText('Entwurf: alle, neue kommen dazu')).toBeVisible();
    const bar = await screen.findByRole('region', { name: 'Entwurf der Senderliste' });
    expect(await within(bar).findByText('3 kommen dazu')).toBeVisible();
    expect(within(bar).getByText('«CH: Sport» alle, neue kommen dazu')).toBeInTheDocument();

    await user.click(within(bar).getByRole('button', { name: 'Übernehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Senderliste von «Kabel» übernehmen',
    });
    expect(within(dialog).getByText('3 Sender kommen ins Angebot')).toBeVisible();
    // The suggested group without the prefix, changeable through the group picker.
    expect(within(dialog).getByRole('combobox', { name: 'Gruppe für CH: Sport' })).toHaveValue(
      'Neue Gruppe «Sport»',
    );
    expect(
      within(dialog).getByText(
        'Die neuen Sender bekommen 101 bis 103; vergebene Nummern werden übersprungen.',
      ),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: '3 Sender ins Angebot nehmen' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(applies(calls)[0]?.body).toEqual({
      steps: [{ kind: 'groupMode', groupId: 1, mode: 'all' }],
      targets: [],
      listVersion: 3,
    });
    expect(
      await screen.findByText(
        'Übernommen: 3 Sender neu im Angebot. Logos und Programmdaten sind unterwegs.',
      ),
    ).toBeInTheDocument();
  });

  it('names who is watching before a channel leaves, and keeps the draft when the list changed', async () => {
    let refused = false;
    const { routes, bump } = server({
      'POST /admin/live/sources/4/list/apply': () => {
        if (!refused) {
          refused = true;
          bump();
          return problem(409, 'live_list_changed');
        }
        return json({ added: 0, removed: 1, groupsCreated: 0, groupsDropped: 0, listVersion: 5 });
      },
    });
    const { user, calls } = await openList(routes);
    await user.click(await screen.findByRole('button', { name: /^DE: Kino/ }));
    const channels = await screen.findByRole('table', { name: 'Sender in DE: Kino' });
    await user.click(within(channels).getByRole('checkbox', { name: 'Sender 5 markieren' }));
    const bar = await screen.findByRole('region', { name: 'Entwurf der Senderliste' });
    expect(await within(bar).findByText('1 fällt weg')).toBeVisible();
    await user.click(within(bar).getByRole('button', { name: 'Übernehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Senderliste von «Kabel» übernehmen',
    });
    expect(within(dialog).getByText('1 Sender fällt aus dem Angebot')).toBeVisible();
    expect(within(dialog).getByText('Gerade geschaut')).toBeVisible();
    // The contract names no number of the watched channel: the sentence goes without one.
    expect(
      within(dialog).getByText('Anna schaut gerade «Sender 5». Das Bild stoppt innert Sekunden.'),
    ).toBeVisible();
    expect(within(dialog).getByText('Die Nummer 7 wird frei.')).toBeVisible();
    expect(within(dialog).getByText('Von dieser Quelle bleibt nichts im Angebot')).toBeVisible();
    const confirm = within(dialog).getByRole('button', { name: '1 Sender aus dem Angebot nehmen' });
    await user.click(confirm);
    // The list changed: the sentence stays in the dialog, the preview is read anew, the steps stay.
    expect(
      await within(dialog).findByText(/^Inzwischen hat sich die Senderliste geändert/),
    ).toBeVisible();
    await waitFor(() => expect(confirm).toBeEnabled());
    await user.click(confirm);
    await waitFor(() => expect(applies(calls)).toHaveLength(2));
    const bodies = applies(calls).map(
      (call) => call.body as { steps: unknown; listVersion: number },
    );
    expect(bodies[1]?.steps).toEqual(bodies[0]?.steps);
    expect(bodies.map((body) => body.listVersion)).toEqual([3, 4]);
    expect(
      await screen.findByText('Übernommen: 1 Sender aus dem Angebot genommen.'),
    ).toBeInTheDocument();
  });

  it('says so for a source without a channel list', async () => {
    mockApi({
      ...signedIn,
      'GET /admin/live/sources': () => json({ sources: [{ ...source, kind: 'stream' }] }),
    });
    renderApp('/admin/tv/sources/4');
    expect(await screen.findByText(/^Diese Quelle hat keine Senderliste/)).toBeVisible();
  });
});

describe('the draft of the channel list', () => {
  afterEach(() => {
    limit.steps = Number.POSITIVE_INFINITY;
  });

  it('asks before leaving while the draft has steps; staying keeps it, leaving drops it', async () => {
    const { routes } = server({
      'POST /admin/live/sources/4/list/apply': () =>
        json({ added: 3, removed: 0, groupsCreated: [], groupsDropped: [], listVersion: 4 }),
    });
    const { user, router } = await openList(routes);
    // Nothing in the draft: leaving does not ask.
    await router.navigate({ to: '/admin/tv', search: { tab: 'quellen' } });
    await waitFor(() => expect(router.state.location.pathname).toBe('/admin/tv'));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    await router.navigate({ to: '/admin/tv/sources/$sourceId', params: { sourceId: '4' } });

    await user.click(
      await screen.findByRole('checkbox', { name: 'CH: Sport wählen: alle Sender, auch neue' }),
    );
    const bar = await screen.findByRole('region', { name: 'Entwurf der Senderliste' });
    expect(await within(bar).findByText('3 kommen dazu')).toBeVisible();

    void router.navigate({ to: '/admin/tv', search: { tab: 'quellen' } });
    const question = await screen.findByRole('alertdialog', {
      name: 'Seite mit ungespeicherten Änderungen verlassen?',
    });
    const stay = within(question).getByRole('button', { name: 'Auf der Seite bleiben' });
    expect(stay).toHaveFocus();
    await user.click(stay);
    await waitFor(() => expect(question).not.toBeInTheDocument());
    expect(router.state.location.pathname).toBe('/admin/tv/sources/4');
    expect(within(bar).getByText('3 kommen dazu')).toBeVisible();

    // «Übernehmen» empties the draft: leaving no longer asks.
    await user.click(within(bar).getByRole('button', { name: 'Übernehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Senderliste von «Kabel» übernehmen',
    });
    await user.click(within(dialog).getByRole('button', { name: '3 Sender ins Angebot nehmen' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    // Nothing is under way (the strip stands not): the focus goes to the title of the list.
    await waitFor(() =>
      expect(
        screen.getByRole('heading', { level: 2, name: 'Senderliste von «Kabel»' }),
      ).toHaveFocus(),
    );
    await router.navigate({ to: '/admin/tv', search: { tab: 'quellen' } });
    await waitFor(() => expect(router.state.location.pathname).toBe('/admin/tv'));
    expect(screen.queryByRole('alertdialog')).toBeNull();

    // A new draft, then «Verwerfen und verlassen»: the page goes and the draft with it.
    await router.navigate({ to: '/admin/tv/sources/$sourceId', params: { sourceId: '4' } });
    await user.click(
      await screen.findByRole('checkbox', { name: 'CH: Sport wählen: alle Sender, auch neue' }),
    );
    void router.navigate({ to: '/admin/tv', search: { tab: 'quellen' } });
    await user.click(await screen.findByRole('button', { name: 'Verwerfen und verlassen' }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/admin/tv'));
    await router.navigate({ to: '/admin/tv/sources/$sourceId', params: { sourceId: '4' } });
    expect(
      await screen.findByRole('checkbox', { name: 'CH: Sport wählen: alle Sender, auch neue' }),
    ).not.toBeChecked();
  });

  it('puts the focus on the title of «Unterwegs» after new channels', async () => {
    const { routes } = server({
      'POST /admin/live/sources/4/list/apply': () =>
        json({ added: 3, removed: 0, groupsCreated: [], groupsDropped: [], listVersion: 4 }),
      'GET /admin/live/underway': () =>
        json({
          since: '2026-12-17T08:00:00Z',
          channels: 3,
          logos: { ok: 0, pending: 3, none: 0, failed: 0 },
          logosOutstanding: 3,
          guides: [],
        }),
    });
    const { user } = await openList(routes);
    await user.click(
      await screen.findByRole('checkbox', { name: 'CH: Sport wählen: alle Sender, auch neue' }),
    );
    const bar = await screen.findByRole('region', { name: 'Entwurf der Senderliste' });
    await within(bar).findByText('3 kommen dazu');
    await user.click(within(bar).getByRole('button', { name: 'Übernehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Senderliste von «Kabel» übernehmen',
    });
    await user.click(within(dialog).getByRole('button', { name: '3 Sender ins Angebot nehmen' }));
    await waitFor(() =>
      expect(screen.getByText('Unterwegs: 3 Sender neu im Angebot')).toHaveFocus(),
    );
  });

  it("keeps a mark made while a group's exceptions are read for its new mode", async () => {
    let release: (() => void) | null = null;
    const sport: LiveListGroup = {
      id: 1,
      title: 'CH: Sport',
      prefix: 'CH',
      entries: 3,
      marked: 2,
      exceptions: 1,
      new: 0,
      isNew: false,
      mode: 'all',
      changed: false,
      suggestion: { kind: 'new', name: 'Sport' },
    };
    const rows = [
      entry(1, 1, { offered: true, marked: true, mark: 'in' }),
      entry(2, 1, { offered: true, marked: true, mark: 'in' }),
      entry(3, 1, { mark: 'excepted' }),
    ];
    const { calls } = await openList({
      ...signedIn,
      'GET /admin/live/sources': () => json({ sources: [source] }),
      'GET /admin/live/groups': () => json({ groups: [] }),
      'POST /admin/live/sources/4/list/groups': () =>
        json({ listVersion: 3, total: 1, matching: 1, groups: [sport], prefixes: { CH: 1 } }),
      'POST /admin/live/sources/4/list/preview': async (call) => {
        const body = call.body as { limit?: number; filter?: { marks?: string[] } };
        const excepted = body.filter?.marks?.includes('excepted') ?? false;
        // The read of setMode (pages of 100) waits until the test lets it go.
        if (excepted && body.limit === 100) {
          await new Promise<void>((resolve) => {
            release = resolve;
          });
        }
        const hits = excepted ? rows.filter((one) => one.mark === 'excepted') : rows;
        return json({ listVersion: 3, total: 3, matching: hits.length, entries: hits });
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /^CH: Sport/ }));
    const modes = await screen.findByRole('radiogroup', {
      name: 'Was aus dieser Gruppe ins Angebot kommt',
    });
    await user.click(within(modes).getByRole('radio', { name: /^Nur markierte/ }));
    // The modes wait for the exceptions and say so.
    const region = modes.closest('[aria-busy]');
    expect(region).not.toBeNull();
    expect(within(modes).getByText('Die Ausnahmen der Gruppe werden gelesen …')).toBeVisible();
    // Meanwhile a channel is taken out.
    const channels = screen.getByRole('table', { name: 'Sender in CH: Sport' });
    await user.click(within(channels).getByRole('checkbox', { name: 'Sender 1 markieren' }));
    await waitFor(() => expect(release).not.toBeNull());
    act(() => release?.());
    await waitFor(() => expect(region).not.toHaveAttribute('aria-busy'));
    // Both stay in the draft: the mark made during the wait and the new mode.
    await waitFor(() =>
      expect(stepsRead(calls).at(-1)).toEqual([
        { kind: 'demark', entryIds: [1] },
        { kind: 'groupMode', groupId: 1, mode: 'marked' },
      ]),
    );
  });

  it('starts Shift+Space anew in another group', async () => {
    const { calls } = await openList(server().routes);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /^CH: Sport/ }));
    const sport = await screen.findByRole('table', { name: 'Sender in CH: Sport' });
    await user.click(within(sport).getByRole('checkbox', { name: 'Sender 1 markieren' }));
    await user.click(screen.getByRole('button', { name: /^DE: Kino/ }));
    const kino = await screen.findByRole('table', { name: 'Sender in DE: Kino' });
    const five = within(kino).getByRole('checkbox', { name: 'Sender 5 markieren' });
    five.focus();
    // From the first row of «CH: Sport» this would reach Sender 4 as well.
    fireEvent.keyDown(five, { key: ' ', shiftKey: true });
    await waitFor(() =>
      expect(stepsRead(calls).at(-1)).toEqual([{ kind: 'mark', entryIds: [1, 5] }]),
    );
  });

  it('says where a full draft refused the step, and gives the focus back on «Schliessen»', async () => {
    limit.steps = 2;
    await openList(server().routes);
    const user = userEvent.setup();
    const chooseAll = await screen.findByRole('button', { name: 'Alle 2 wählen' });
    await user.click(chooseAll);
    await user.click(screen.getByRole('button', { name: 'Alle 2 abwählen' }));
    chooseAll.focus();
    await user.keyboard('{Enter}');
    const groups = screen.getByRole('region', { name: 'Gruppen der Quelle' });
    const refusal = await within(groups).findByRole('alert');
    expect(refusal).toHaveTextContent(/^Der Entwurf liess sich nicht anwenden/);
    await user.click(within(refusal).getByRole('button', { name: 'Schliessen' }));
    expect(within(groups).queryByRole('alert')).toBeNull();
    await waitFor(() => expect(chooseAll).toHaveFocus());
  });

  it('names the count the server marked as seen', async () => {
    const base = server({
      'POST /admin/live/sources/4/list/seen': () => json({ updated: 2 }),
    });
    const preview = base.routes['POST /admin/live/sources/4/list/preview'] as (
      call: unknown,
    ) => Promise<Response> | Response;
    const { user, calls } = await openList({
      ...base.routes,
      'POST /admin/live/sources/4/list/preview': async (call) => {
        const body = (await (await preview(call)).json()) as { facets?: { new: object } };
        if (body.facets) body.facets.new = { true: 4 };
        return json(body);
      },
    });
    await user.click(await screen.findByRole('button', { name: /^DE: Kino/ }));
    await user.click(await screen.findByRole('button', { name: 'Bei 4 nicht mehr «neu» zeigen' }));
    expect(
      await screen.findByText('2 Sender zeigen nicht mehr «neu». Sie bleiben in der Senderliste.'),
    ).toBeInTheDocument();
    // The entries the filter of the page matches are sent, never the whole source.
    const sent = calls.find((call) => call.path === '/admin/live/sources/4/list/seen');
    expect(sent?.body).toEqual({ listVersion: 3, refs: [{ entryId: 4 }, { entryId: 5 }] });
  });

  it('sends one apply for Enter in «Nummern ab» and takes no number below 1', async () => {
    let answer: (() => void) | null = null;
    const { routes } = server({
      'POST /admin/live/sources/4/list/apply': async () => {
        await new Promise<void>((resolve) => {
          answer = resolve;
        });
        return json({ added: 3, removed: 0, groupsCreated: [], groupsDropped: [], listVersion: 4 });
      },
    });
    const { user, calls } = await openList(routes);
    await user.click(
      await screen.findByRole('checkbox', { name: 'CH: Sport wählen: alle Sender, auch neue' }),
    );
    const bar = await screen.findByRole('region', { name: 'Entwurf der Senderliste' });
    await within(bar).findByText('3 kommen dazu');
    await user.click(within(bar).getByRole('button', { name: 'Übernehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Senderliste von «Kabel» übernehmen',
    });
    const numbers = within(dialog).getByRole('textbox', { name: /^Nummern ab/ });
    await user.type(numbers, '0');
    expect(numbers).toHaveAttribute('aria-invalid', 'true');
    expect(
      within(dialog).getByText('«Nummern ab» muss eine ganze Zahl von 1 bis 99999 sein.'),
    ).toBeVisible();
    await user.keyboard('{Enter}');
    expect(applies(calls)).toHaveLength(0);
    await user.clear(numbers);
    await user.type(numbers, '201');
    await waitFor(() =>
      expect(
        within(dialog).getByRole('button', { name: '3 Sender ins Angebot nehmen' }),
      ).toBeEnabled(),
    );
    await user.keyboard('{Enter}');
    await waitFor(() => expect(applies(calls)).toHaveLength(1));
    // A second Enter while the first apply is on its way sends nothing.
    await user.keyboard('{Enter}');
    act(() => answer?.());
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(applies(calls)).toHaveLength(1);
    expect(applies(calls)[0]?.body).toMatchObject({ numberFrom: 201 });
  });
});

describe('the head of the channel list', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('syncs from the head like «Quellen» and shows the last result until it is closed', async () => {
    let report = true;
    const { routes } = server({
      'GET /admin/live/sources': () =>
        json({
          sources: [
            {
              ...source,
              lastSync: { at: new Date().toISOString(), result: 'ok' },
              ...(report
                ? {
                    syncReport: {
                      at: new Date().toISOString(),
                      scheduled: false,
                      newOther: { channels: 2, groups: ['DE: Kino'] },
                    },
                  }
                : {}),
            },
          ],
        }),
      'POST /admin/live/sources/4/refresh': (call) =>
        (call.body as { force?: boolean } | null)?.force
          ? json({ added: 0, changed: 1, missing: 3 })
          : json({ added: 0, changed: 0, missing: 0, refused: 'shrunk' }),
      'DELETE /admin/live/sources/4/sync-report': () => {
        report = false;
        return new Response(null, { status: 204 });
      },
    });
    const { user, calls } = await openList(routes);
    // The last sync in the head's line, and its result below it.
    expect(screen.getByText(/· Abgleich heute, \d\d:\d\d$/)).toBeVisible();
    expect(screen.getByText(/2 neue Sender in anderen Gruppen/)).toBeVisible();
    // The page itself is the channel list: no «Neue zeigen» there.
    expect(screen.queryByRole('link', { name: /Neue zeigen/ })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Kabel abgleichen' }));
    expect(await screen.findByText('Abgleich von Kabel verworfen')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Trotzdem übernehmen' }));
    await waitFor(() => expect(screen.queryByText('Abgleich von Kabel verworfen')).toBeNull());
    expect(
      screen.getByText('Kabel ist abgeglichen: 0 neu, 1 geändert, 3 fehlen in der Quelle.'),
    ).toBeInTheDocument();
    // The pressed button went with its notice: the focus is on the title of the list.
    const head = screen.getByRole('heading', { level: 2, name: 'Senderliste von «Kabel»' });
    await waitFor(() => expect(head).toHaveFocus());
    const refreshes = calls.filter((call) => call.path === '/admin/live/sources/4/refresh');
    expect(refreshes.map((call) => call.body)).toEqual([{}, { force: true }]);
    await user.click(
      screen.getByRole('button', { name: 'Ergebnis des Abgleichs von Kabel schliessen' }),
    );
    await waitFor(() => expect(screen.queryByText(/2 neue Sender in anderen Gruppen/)).toBeNull());
    // «Schliessen» went with its notice too (the click took the focus to it): the title again.
    await waitFor(() => expect(head).toHaveFocus());
  });
});

describe('keepRowInView', () => {
  /** A box in a row that the header covers half (above the scroll padding of 0). */
  function coveredBox(focusVisible: boolean) {
    const table = document.createElement('table');
    const row = table.insertRow();
    const box = document.createElement('input');
    row.insertCell().append(box);
    document.body.append(table);
    vi.spyOn(row, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, -20, 100, 40));
    const scroll = vi.fn();
    row.scrollIntoView = scroll;
    vi.spyOn(box, 'matches').mockImplementation(
      (selector: string) => selector === ':focus-visible' && focusVisible,
    );
    return { box, scroll, done: () => table.remove() };
  }

  it('brings a half covered row into view for a focus by keyboard', () => {
    const { box, scroll, done } = coveredBox(true);
    keepRowInView(box);
    expect(scroll).toHaveBeenCalledWith({ block: 'nearest' });
    done();
  });

  it('leaves the page where it is for a click', () => {
    const { box, scroll, done } = coveredBox(false);
    keepRowInView(box);
    expect(scroll).not.toHaveBeenCalled();
    done();
  });
});
