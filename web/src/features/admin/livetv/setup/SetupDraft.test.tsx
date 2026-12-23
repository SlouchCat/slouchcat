import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Call, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type { LiveSource } from '../queries';
import type { LiveEntryTile, LiveList, LiveListMember, LiveListsSaved, LiveSetup } from './queries';

// What may happen at the same time as a change (concept 34, 5.1 and 5.2): another window, another
// administrator, a save under way. Nothing is lost and nothing is overwritten without a word.

const source = (change: Partial<LiveSource> = {}): LiveSource => ({
  id: 7,
  name: 'anbieter',
  kind: 'multicast',
  origin: 'https://tv.anbieter.example',
  state: 'idle',
  createdAt: '2026-12-01T08:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 3,
  onlyAtHome: false,
  userAgent: '',
  setup: true,
  ...change,
});
const tile = (id: number, name: string, change: Partial<LiveEntryTile> = {}): LiveEntryTile => ({
  ref: { entryId: id },
  name,
  sourceGroupTitle: 'Sport',
  quality: 'HD',
  qualities: [{ entryId: id, quality: 'HD' }],
  groupIds: [],
  missing: false,
  new: false,
  hasLogo: false,
  ...change,
});
const member = (id: number, name: string): LiveListMember => ({
  ref: { entryId: id },
  channelId: 100 + id,
  name,
  number: id,
  sourceId: 7,
  sourceName: 'anbieter',
  quality: 'HD',
  epgMode: 'none',
  enabled: true,
  multicast: true,
  missing: false,
  hasLogo: false,
});
const kids: LiveList = { id: 3, name: 'Kinder', hidden: false, count: 0, first: [] };
const draft: LiveSetup = {
  revision: 4,
  step: 2,
  changes: { lists: [{ key: 'a', name: 'Sport', add: [{ entryId: 1 }] }] },
  guide: { kind: 'none' },
  mappings: [],
};
const saved: LiveListsSaved = {
  created: [{ key: 'a', groupId: 11 }],
  added: 1,
  removed: 0,
  networkOpen: [],
};
const PUT = 'PUT /admin/live/sources/7/setup';
const GET = 'GET /admin/live/sources/7/setup';

const routes = (extra: Routes): Routes => ({
  ...signedIn,
  ...noGuideData,
  'GET /admin/live/sources': () => json({ sources: [source()] }),
  'GET /admin/live/lists': () => json({ lists: [], withoutList: 0 }),
  'GET /admin/live/sources/7/suggestions': () => json({ suggestions: [] }),
  'POST /admin/live/sources/7/entries/search': () =>
    json({
      matching: 3,
      entries: [tile(1, 'Arena 1'), tile(2, 'Arena 2'), tile(3, 'Kinderkanal')],
      refs: [{ entryId: 1 }, { entryId: 2 }, { entryId: 3 }],
      groups: [],
    }),
  'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
  'GET /admin/live/multicast': () =>
    json({
      companion: 'running',
      interfaces: [{ name: 'eth0', isDefault: true }],
      configured: 'yes',
      switch: { state: 'ready' },
    }),
  ...extra,
});

/** The server's draft, refused like there when it is not the one read. */
function draftServer(start: LiveSetup = draft) {
  const state = { stored: start };
  const routes = {
    [GET]: () => json(state.stored),
    [PUT]: (call: Call) => {
      const body = call.body as LiveSetup;
      if (body.revision !== state.stored.revision) return problem(409, 'live_setup_changed');
      state.stored = { ...body, revision: body.revision + 1 };
      return json({ revision: state.stored.revision });
    },
  };
  return { state, routes };
}

function open(extra: Routes, at: number | string = 2) {
  const api = mockApi(routes(extra));
  const view = renderApp(
    typeof at === 'string' ? at : `/admin/tv/quelle/7/einrichten?schritt=${at}`,
  );
  return { ...api, ...view, user: userEvent.setup() };
}
const of = (calls: readonly Call[], route: string) =>
  calls.filter((call) => `${call.method} ${call.path}` === route);
const bodies = <T,>(calls: readonly Call[], route: string) =>
  of(calls, route).map((call) => call.body as T);
const wait = (ms: number) => act(() => new Promise((resolve) => setTimeout(resolve, ms)));
const press = (name: RegExp) => screen.findByRole('button', { name });
/** An answer given by hand, and how often it was asked for. */
function gate() {
  const waiting: ((answer: Response) => void)[] = [];
  return {
    waiting,
    reply: () => new Promise<Response>((resolve) => waiting.push(resolve)),
    answer: (response: Response) =>
      act(() => {
        waiting.shift()?.(response);
        return Promise.resolve();
      }),
  };
}

afterEach(() => vi.unstubAllGlobals());

describe('the draft in two windows', () => {
  it('stores nothing by being opened, and each change on the revision before it', async () => {
    const { state, routes: server } = draftServer();
    const { calls, user } = open(server);
    await user.click(await press(/^Arena 2/));
    await waitFor(() => expect(state.stored.revision).toBe(5), { timeout: 3000 });
    await user.click(await press(/^Kinderkanal/));
    await waitFor(() => expect(state.stored.revision).toBe(6), { timeout: 3000 });
    expect(bodies<LiveSetup>(calls, PUT).map((body) => body.revision)).toEqual([4, 5]);
    expect(state.stored.changes.lists?.[0]?.add).toHaveLength(3);
  });

  it('sends one save after the other while an answer takes long', async () => {
    const put = gate();
    const { calls, user } = open({ ...draftServer().routes, [PUT]: put.reply });
    await user.click(await press(/^Arena 2/));
    await waitFor(() => expect(put.waiting).toHaveLength(1), { timeout: 3000 });
    await user.click(await press(/^Kinderkanal/));
    await wait(1000);
    expect(of(calls, PUT)).toHaveLength(1);
    await put.answer(json({ revision: 5 }));
    await waitFor(() => expect(of(calls, PUT)).toHaveLength(2));
    expect(bodies<LiveSetup>(calls, PUT)[1]?.revision).toBe(5);
    await put.answer(json({ revision: 6 }));
  });

  it('stops storing when it was changed elsewhere, says so, and loads that state', async () => {
    const { state, routes: server } = draftServer();
    const { calls, user } = open(server);
    const other = await press(/^Arena 2/);
    // Another window put another channel in.
    state.stored = {
      ...draft,
      revision: 9,
      changes: { lists: [{ key: 'a', name: 'Sport', add: [{ entryId: 3 }] }] },
    };
    await user.click(other);
    expect(
      await screen.findByText('Der Entwurf wurde anderswo geändert', {}, { timeout: 3000 }),
    ).toBeVisible();
    await user.click(await press(/^Arena 1/));
    await wait(1200);
    expect(of(calls, PUT)).toHaveLength(1);
    expect(state.stored.revision).toBe(9);
    await user.click(screen.getByRole('button', { name: 'Neu laden' }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /^Kinderkanal/ })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    );
    expect(screen.getByRole('button', { name: /^Arena 2/ })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
    expect(screen.queryByText('Der Entwurf wurde anderswo geändert')).toBeNull();
    // From here on it is stored again.
    await user.click(screen.getByRole('button', { name: /^Arena 2/ }));
    await waitFor(() => expect(state.stored.revision).toBe(10), { timeout: 3000 });
  });

  it('knows its own save again whose answer was lost', async () => {
    const { state, routes: server } = draftServer();
    let lost = true;
    const { user } = open({
      ...server,
      [PUT]: (call: Call) => {
        const answer = server[PUT](call);
        if (!lost) return answer;
        lost = false;
        throw new TypeError('Failed to fetch');
      },
    });
    await user.click(await press(/^Arena 2/));
    await screen.findByText('Der Entwurf liess sich nicht sichern', {}, { timeout: 3000 });
    await user.click(await press(/^Kinderkanal/));
    await waitFor(() => expect(state.stored.changes.lists?.[0]?.add).toHaveLength(3), {
      timeout: 3000,
    });
    expect(screen.queryByText('Der Entwurf wurde anderswo geändert')).toBeNull();
  });

  it('names the revision when it saves, and overwrites nothing changed elsewhere', async () => {
    const { calls, user } = open(
      {
        'GET /admin/live/sources': () => json({ sources: [source({ kind: 'xtream' })] }),
        ...draftServer({ ...draft, step: 3 }).routes,
        'POST /admin/live/lists': () => problem(409, 'live_setup_changed'),
      },
      3,
    );
    await user.click(await press(/^Speichern und fertigstellen/));
    expect(await screen.findByText('Der Entwurf wurde anderswo geändert')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Neu laden' })).toBeVisible();
    expect(of(calls, 'POST /admin/live/lists').at(-1)?.body).toMatchObject({
      sourceId: 7,
      setupRevision: 4,
    });
  });
});

describe('saving while the draft is stored', () => {
  const ready = { level: 2, name: 'Deine Kanäle sind bereit' };
  /** The state of a check is asked for every so often. */
  const polled = { timeout: 3000 };
  const proposal = {
    sourceId: 7,
    kind: 'multicast',
    summary: '239.77.0.0/24, Port 5000',
    count: 1,
    items: [{ target: '239.77.0.1', port: 5000, scheme: 'udp', channels: 1 }],
  };
  /** A source whose grant is made after the save, and a check without an end. */
  function network(extra: Routes = {}) {
    const state = { isSaved: false, isGranted: false };
    const put = gate();
    const grant = { ...proposal.items[0], id: 1, sourceId: 7, kind: 'multicast', state: 'granted' };
    const api = open(
      {
        ...draftServer({ ...draft, step: 3 }).routes,
        [PUT]: put.reply,
        'GET /admin/live/sources': () => json({ sources: [source({ setup: !state.isSaved })] }),
        'GET /admin/live/lists': () =>
          json({
            lists: state.isSaved ? [{ ...kids, count: 1, first: [member(1, 'Arena 1')] }] : [],
            withoutList: 0,
          }),
        'POST /admin/live/lists': () => {
          state.isSaved = true;
          return json(saved);
        },
        'GET /admin/live/grants': () =>
          json({
            proposals: state.isGranted ? [] : [{ ...proposal, draft: !state.isSaved }],
            grants: state.isGranted ? [grant] : [],
          }),
        'POST /admin/live/sources/7/grants': () => {
          state.isGranted = true;
          return new Response(null, { status: 204 });
        },
        'POST /admin/live/channels/101/check': () =>
          json(
            { id: 1, channelId: 101, state: 'queued', requestedAt: '2026-12-22T08:00:00Z' },
            202,
          ),
        'GET /admin/live/status': () =>
          json({
            sources: [],
            viewers: [],
            warm: [],
            openGrants: 0,
            problems: [],
            checks: [{ id: 1, channelId: 101, state: 'ok', requestedAt: '2026-12-22T08:00:00Z' }],
          }),
        ...extra,
      },
      3,
    );
    return { ...api, state, put };
  }

  it('waits for the draft on its way, then saves on its revision and goes on to the end', async () => {
    const { calls, user, put, state } = network();
    // Going to step 4 stores the draft at once.
    await user.click(await press(/^Weiter: Netzwerk/));
    await waitFor(() => expect(put.waiting).toHaveLength(1));
    await user.click(await press(/^Speichern und freigeben/));
    await wait(100);
    expect(of(calls, 'POST /admin/live/lists')).toHaveLength(0);
    await put.answer(json({ revision: 5 }));
    await waitFor(() => expect(state.isGranted).toBe(true));
    expect(of(calls, 'POST /admin/live/lists')[0]?.body).toMatchObject({ setupRevision: 5 });
    expect(await screen.findByRole('heading', ready, polled)).toBeVisible();
    expect(of(calls, PUT)).toHaveLength(1);
  });

  it('keeps the network step although the draft on its way says that all is saved', async () => {
    const { user, put, state } = network({
      'POST /admin/live/lists': () => problem(409, 'live_setup_done'),
    });
    await user.click(await press(/^Weiter: Netzwerk/));
    await waitFor(() => expect(put.waiting).toHaveLength(1));
    await user.click(await press(/^Speichern und freigeben/));
    // Another window saved it: the grant is still to be made here.
    state.isSaved = true;
    await put.answer(problem(409, 'live_setup_done'));
    await waitFor(() => expect(state.isGranted).toBe(true));
    expect(screen.queryByText('«anbieter» ist schon eingerichtet')).toBeNull();
    expect(await screen.findByRole('heading', ready, polled)).toBeVisible();
  });

  it('offers nothing to save on the way back from the end to the network', async () => {
    const { user, put, history } = network();
    await user.click(await press(/^Weiter: Netzwerk/));
    await waitFor(() => expect(put.waiting).toHaveLength(1));
    await user.click(await press(/^Speichern und freigeben/));
    await put.answer(json({ revision: 5 }));
    await screen.findByRole('heading', ready, polled);
    act(() => history.back());
    await screen.findByRole('heading', { level: 2, name: 'Empfang wird geprüft' });
    await screen.findByText('Arena 1');
    expect(screen.queryByRole('button', { name: /^Speichern/ })).toBeNull();
  });

  it('takes no choice of the programme while it saves', async () => {
    const save = gate();
    const { user } = open(
      {
        ...draftServer({ ...draft, step: 3 }).routes,
        'GET /admin/live/sources': () => json({ sources: [source({ kind: 'xtream' })] }),
        'POST /admin/live/lists': save.reply,
      },
      3,
    );
    const other = await press(/^Andere Programmquelle/);
    await user.click(await press(/^Speichern und fertigstellen/));
    await waitFor(() => expect(save.waiting).toHaveLength(1));
    expect(other.closest('[inert]')).not.toBeNull();
    expect(screen.getByText('Wird gespeichert …')).toBeVisible();
    await save.answer(problem(500, 'internal'));
    expect(await screen.findByText('Nicht gespeichert')).toBeVisible();
    expect(other.closest('[inert]')).toBeNull();
  });

  it('stores what was left when the discarding failed', async () => {
    const remove = gate();
    const { state, routes: server } = draftServer();
    const { user, calls } = open({ ...server, 'DELETE /admin/live/sources/7': remove.reply });
    await user.click(await press(/^Arena 2/));
    await user.click(await press(/^Entwurf verwerfen/));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: 'Entwurf verwerfen' }));
    await waitFor(() => expect(remove.waiting).toHaveLength(1));
    await wait(1000);
    expect(of(calls, PUT)).toHaveLength(0);
    await remove.answer(problem(500, 'internal'));
    await waitFor(() => expect(state.stored.changes.lists?.[0]?.add).toHaveLength(2));
  });
});

describe('lists that change on the server meanwhile', () => {
  const change = { groupId: 3, add: [{ entryId: 2 }] };
  const both: LiveSetup = {
    ...draft,
    changes: { lists: [...(draft.changes.lists ?? []), change] },
  };

  it('takes up a draft only with lists just read', async () => {
    const lists = gate();
    const { state, routes: server } = draftServer(both);
    let asked = 0;
    const { history } = open(
      {
        ...server,
        'GET /admin/live/lists': () => {
          asked += 1;
          // Known from the page before: the list that is gone by now.
          return asked === 1 ? json({ lists: [kids], withoutList: 0 }) : lists.reply();
        },
      },
      '/admin/tv?tab=kanallisten',
    );
    await press(/^Kinder \d/);
    act(() => void history.push('/admin/tv/quelle/7/einrichten?schritt=2'));
    await waitFor(() => expect(lists.waiting.length).toBeGreaterThan(0));
    await wait(100);
    expect(screen.queryByRole('button', { name: /^Kinder \d/ })).toBeNull();
    while (lists.waiting.length > 0) await lists.answer(json({ lists: [], withoutList: 0 }));
    expect(await screen.findByText('Eine Kanalliste gibt es nicht mehr')).toBeVisible();
    await waitFor(() => expect(state.stored.changes.lists).toHaveLength(1), { timeout: 3000 });
  });

  it('drops the changes of a list that is gone after a refused save, and saves then', async () => {
    let gone = false;
    const { user } = open(
      {
        ...draftServer({ ...both, step: 3 }).routes,
        'GET /admin/live/sources': () => json({ sources: [source({ kind: 'xtream' })] }),
        'GET /admin/live/lists': () => json({ lists: gone ? [] : [kids], withoutList: 0 }),
        'POST /admin/live/lists': (call) => {
          const { changes } = call.body as { changes: LiveSetup['changes'] };
          return changes.lists?.some((list) => list.groupId === 3)
            ? problem(404, 'not_found')
            : json(saved);
        },
      },
      3,
    );
    const save = await press(/^Speichern und fertigstellen/);
    gone = true;
    await user.click(save);
    expect(await screen.findByText('Eine Kanalliste gibt es nicht mehr')).toBeVisible();
    expect(screen.queryByText('Nicht gespeichert')).toBeNull();
    await user.click(await press(/^Speichern und fertigstellen/));
    expect(
      await screen.findByRole('heading', { level: 2, name: 'Deine Kanäle sind bereit' }),
    ).toBeVisible();
  });

  it('says that a source is gone only when the sources were just read', async () => {
    const sources = gate();
    let asked = 0;
    const { history } = open(
      {
        ...draftServer().routes,
        'GET /admin/live/sources': () => {
          asked += 1;
          return asked === 1 ? json({ sources: [] }) : sources.reply();
        },
      },
      '/admin/tv?tab=kanallisten',
    );
    await screen.findByText('Noch keine Quelle mit Kanälen');
    act(() => void history.push('/admin/tv/quelle/7/einrichten?schritt=2'));
    await wait(100);
    expect(screen.queryByText('Diese Quelle gibt es nicht mehr')).toBeNull();
    while (sources.waiting.length > 0) await sources.answer(json({ sources: [source()] }));
    expect(await press(/^Arena 2/)).toBeVisible();
  });
});

describe('«Kanallisten» while something else goes on', () => {
  const sport: LiveList = { ...kids, name: 'Sport', count: 2, first: [member(1, 'Arena 1')] };
  async function openTab(extra: Routes = {}) {
    const api = mockApi(
      routes({
        'GET /admin/live/sources': () => json({ sources: [source({ setup: false })] }),
        'GET /admin/live/lists': () => json({ lists: [sport], withoutList: 0 }),
        'GET /admin/live/lists/3/members': () =>
          json({ members: [member(1, 'Arena 1'), member(2, 'Arena 2')] }),
        ...extra,
      }),
    );
    const view = renderApp('/admin/tv?tab=kanallisten');
    await screen.findByRole('button', { name: /^Sport 2 Kanäle/ });
    return { ...api, ...view, user: userEvent.setup() };
  }

  it('takes no change while it saves, and shows that', async () => {
    const save = gate();
    const { user } = await openTab({ 'POST /admin/live/lists': save.reply });
    await user.click(await press(/^Kinderkanal/));
    await user.click(await press(/^Änderungen speichern/));
    await waitFor(() => expect(save.waiting).toHaveLength(1));
    const other = screen.getByRole('button', { name: /^Sport \d/ });
    expect(other.closest('[inert]')).not.toBeNull();
    expect(screen.getByText('Wird gespeichert …')).toBeVisible();
    await user.click(await press(/^Kinderkanal/));
    expect(await press(/^Kinderkanal/)).toHaveAttribute('aria-pressed', 'true');
    await save.answer(json({ ...saved, created: [] }));
    expect(await screen.findByText('Kanallisten gespeichert.')).toBeVisible();
    expect(screen.getByRole('button', { name: /^Sport \d/ }).closest('[inert]')).toBeNull();
  });

  it('counts a channel once that another administrator put in meanwhile', async () => {
    let members = [member(1, 'Arena 1'), member(2, 'Arena 2')];
    const { user, queryClient } = await openTab({
      'GET /admin/live/lists': () =>
        json({ lists: [{ ...sport, count: members.length }], withoutList: 0 }),
      'GET /admin/live/lists/3/members': () => json({ members }),
    });
    await user.click(await press(/^Kinderkanal/));
    expect(await press(/^Sport 3 Kanäle/)).toBeVisible();
    members = [...members, member(3, 'Kinderkanal')];
    await act(() => queryClient.invalidateQueries());
    expect(await press(/^Sport 3 Kanäle/)).toBeVisible();
  });

  it('drops the changes of a list that is gone, and says so', async () => {
    let gone = false;
    const { user } = await openTab({
      'GET /admin/live/lists': () =>
        json({ lists: gone ? [{ ...kids, id: 4 }] : [sport], withoutList: 0 }),
      'POST /admin/live/lists': () => problem(404, 'not_found'),
    });
    await user.click(await press(/^Kinderkanal/));
    gone = true;
    await user.click(await press(/^Änderungen speichern/));
    expect(await screen.findByText('Eine Kanalliste gibt es nicht mehr')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Änderungen speichern' })).toBeNull();
  });

  it('asks the server for the channels without a list', async () => {
    const { user, calls } = await openTab({
      'GET /admin/live/lists': () => json({ lists: [sport], withoutList: 1 }),
      'POST /admin/live/channels/search': () => json({ total: 0, matching: 0, channels: [] }),
    });
    await user.click(await press(/^Ohne Liste/));
    await waitFor(() =>
      expect(of(calls, 'POST /admin/live/channels/search')[0]?.body).toMatchObject({
        filter: { withoutList: true },
      }),
    );
  });
});
