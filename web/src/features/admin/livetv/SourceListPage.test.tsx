import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type {
  LiveListEntry,
  LiveListGroup,
  LiveListStep,
  LiveListSummary,
  LiveRemovalFacts,
  LiveSource,
} from './queries';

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
  renderApp(path);
  const user = userEvent.setup();
  expect(
    await screen.findByRole('heading', { level: 2, name: 'Senderliste von «Kabel»' }),
  ).toBeVisible();
  return { user, ...api };
}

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
