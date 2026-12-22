import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Call, type Routes } from '@/test/api';
import { renderPart } from '@/test/steps';
import type {
  LiveChannelCheck,
  LiveGrant,
  LiveGrantProposal,
  LiveMulticast,
  LiveSource,
} from '../queries';
import { StepNetwork } from './StepNetwork';
import type { LiveList, LiveListMember, LiveListsSaved } from './queries';

// Step 4, «Netzwerk» (concept 34, 4.5): one press saves, grants what is shown, switches the
// companion on and checks one channel per list, each part only after the one before it; what is
// still open comes from the server, so the step goes on after the restart and in a new window.

const ID = 7;
const source = (setup: boolean): LiveSource => ({
  id: ID,
  kind: 'list',
  name: 'TV7',
  origin: 'https://list.example',
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 0,
  onlyAtHome: true,
  userAgent: 'Slouchcat/1.62.0',
  ...(setup ? { setup: true } : {}),
});
const target = (n: number) => ({
  target: `239.77.0.${n}`,
  port: 5000,
  scheme: 'udp' as const,
  channels: 1,
});
const proposal = (more: Partial<LiveGrantProposal> = {}): LiveGrantProposal => ({
  sourceId: ID,
  kind: 'multicast',
  summary: '239.77.0.0/24, Port 5000',
  count: 2,
  items: [target(1), target(2)],
  ...more,
});
const local: LiveGrantProposal = {
  sourceId: ID,
  kind: 'local',
  summary: '192.168.1.5',
  count: 1,
  items: [{ target: '192.168.1.5', port: 80, scheme: 'http', channels: 1 }],
};
const grant = (n: number): LiveGrant => ({
  id: n,
  sourceId: ID,
  kind: 'multicast',
  state: 'granted',
  target: `239.77.0.${n}`,
  port: 5000,
  scheme: 'udp',
  decidedAt: '2026-12-10T10:05:00Z',
});
const off: LiveMulticast = {
  companion: 'missing',
  interfaces: [],
  configured: 'no',
  switch: { state: 'ready' },
};
const on: LiveMulticast = {
  companion: 'running',
  interfaces: [{ name: 'eth0', isDefault: true }],
  configured: 'yes',
  switch: { state: 'ready' },
};
const two: LiveMulticast = {
  ...on,
  interfaces: [
    { name: 'eth0', isDefault: true },
    { name: 'eth1', isDefault: false },
  ],
};
const member = (channelId: number, name: string): LiveListMember => ({
  ref: { entryId: channelId },
  channelId,
  name,
  number: channelId,
  sourceId: ID,
  sourceName: 'TV7',
  quality: 'HD',
  epgMode: 'none',
  enabled: true,
  multicast: true,
  missing: false,
  hasLogo: false,
});
const list = (id: number, name: string, first: LiveListMember[]): LiveList => ({
  id,
  name,
  hidden: false,
  count: first.length,
  first,
});
const saved: LiveListsSaved = { created: [], added: 2, removed: 0, networkOpen: [] };

interface State {
  setup: boolean;
  proposals: LiveGrantProposal[];
  grants: LiveGrant[];
  multicast: LiveMulticast | null;
  lists: LiveList[];
  /** What a channel's check ends with. */
  outcome: Record<number, Pick<LiveChannelCheck, 'state' | 'problem'>>;
  checks: LiveChannelCheck[];
}

function server(start: Partial<State> = {}, extra: Routes = {}) {
  const state: State = {
    setup: true,
    proposals: [proposal({ draft: true })],
    grants: [],
    multicast: on,
    lists: [list(1, 'Schweiz', [member(11, 'Eins')]), list(2, 'Sport', [member(12, 'Zwei')])],
    outcome: {},
    checks: [],
    ...start,
  };
  let checkId = 0;
  const order: string[] = [];
  const api = mockApi({
    'GET /admin/live/sources': () => json({ sources: [source(state.setup)] }),
    'GET /admin/live/grants': () => json({ proposals: state.proposals, grants: state.grants }),
    'GET /admin/live/lists': () => json({ lists: state.lists, withoutList: 0 }),
    'GET /admin/live/multicast': () => {
      if (!state.multicast) throw new TypeError('Failed to fetch');
      return json(state.multicast);
    },
    [`POST /admin/live/sources/${ID}/grants`]: (call: Call) => {
      order.push('grant');
      const { kind } = call.body as { kind: string };
      const decided = state.proposals.filter((entry) => entry.kind === kind);
      state.proposals = state.proposals.filter((entry) => entry.kind !== kind);
      if (kind === 'multicast') {
        state.grants = decided.flatMap((entry) => entry.items.map((_, n) => grant(n + 1)));
      }
      return new Response(null, { status: 204 });
    },
    [`PUT /admin/live/sources/${ID}/grants/interface`]: () => new Response(null, { status: 204 }),
    'POST /admin/live/multicast/enable': () => {
      order.push('companion');
      state.multicast = { ...off, order: { direction: 'on', phase: 'starting' } };
      return json({ direction: 'on', phase: 'preparing' }, 202);
    },
    'POST /admin/live/channels/*/check': (call: Call) => {
      const channelId = Number(call.path.split('/')[4]);
      order.push(`check ${channelId}`);
      const check: LiveChannelCheck = {
        id: ++checkId,
        channelId,
        state: 'queued',
        requestedAt: '2026-12-22T08:00:00Z',
      };
      state.checks = [
        ...state.checks.filter((entry) => entry.channelId !== channelId),
        { ...check, ...(state.outcome[channelId] ?? { state: 'ok' }) },
      ];
      return json(check, 202);
    },
    'GET /admin/live/status': () =>
      json({
        sources: [],
        viewers: [],
        warm: [],
        openGrants: 0,
        problems: [],
        checks: state.checks,
      }),
    ...extra,
  });
  const save = vi.fn(() => {
    order.push('save');
    state.setup = false;
    // The same targets, now without the mark of the draft.
    state.proposals = state.proposals.map((entry) => ({ ...entry, draft: undefined }));
    return Promise.resolve(saved);
  });
  const onDone = vi.fn();
  return { ...api, state, order, save, onDone };
}

const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const setup = () => userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
const button = (name: string) => screen.findByRole('button', { name });

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('the step «Netzwerk» (concept 34, 4.5)', () => {
  it('shows the networks and their channels before anything happens', async () => {
    const { save, onDone, order } = server({ multicast: off });
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    expect(await screen.findByText('239.77.0.0/24, Port 5000')).toBeVisible();
    expect(screen.getByText('für 2 Kanäle')).toBeVisible();
    // The companion does not run: no interface is known yet.
    expect(screen.getByText('Wird automatisch gewählt')).toBeVisible();
    expect(screen.queryByText(/eth0/)).toBeNull();
    await button('Speichern und Begleiter starten');
    expect(screen.getByText('Der Multicast-Begleiter startet')).toBeVisible();
    expect(order).toEqual([]);
  });

  it('saves, grants, starts the companion, waits for the restart and checks, in this order', async () => {
    const { save, onDone, order, state } = server({ multicast: off });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.click(await button('Speichern und Begleiter starten'));
    await waitFor(() => expect(order).toEqual(['save', 'grant', 'companion']));
    expect(await screen.findByText('Wird eingerichtet')).toBeVisible();
    // The server is away: nothing is checked and nothing is lost.
    state.multicast = null;
    await advance(4_000);
    expect(order).toEqual(['save', 'grant', 'companion']);
    state.multicast = { ...on, order: { direction: 'on', phase: 'done' } };
    await advance(2_000);
    expect(onDone).not.toHaveBeenCalled();
    await advance(6_000);
    expect(order.slice(3)).toEqual(['check 11', 'check 12']);
    await waitFor(() => expect(onDone).toHaveBeenCalledOnce());
    expect(save).toHaveBeenCalledOnce();
  });

  it('does nothing twice on a double press', async () => {
    const { save, onDone, order } = server({ multicast: off });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.dblClick(await button('Speichern und Begleiter starten'));
    await waitFor(() => expect(order).toContain('companion'));
    await advance(3_000);
    expect(order).toEqual(['save', 'grant', 'companion']);
  });

  it('stops when saving fails: no grant, no restart, and the button stays', async () => {
    const { onDone, order } = server({ multicast: off });
    const save = vi.fn(() => Promise.reject(new TypeError('Failed to fetch')));
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.click(await button('Speichern und Begleiter starten'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Es wurde nichts gespeichert');
    await advance(5_000);
    expect(order).toEqual([]);
    expect(onDone).not.toHaveBeenCalled();
    expect(await button('Speichern und Begleiter starten')).toBeEnabled();
  });

  it('is back where it was after a no in «Was wegfällt»', async () => {
    const { onDone, order } = server({ multicast: off });
    const save = vi.fn(() => Promise.reject(new DOMException('Cancelled', 'AbortError')));
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    const go = await button('Speichern und Begleiter starten');
    await user.click(go);
    await waitFor(() => expect(save).toHaveBeenCalledOnce());
    await advance(5_000);
    expect(order).toEqual([]);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByText('Wird eingerichtet')).toBeNull();
    expect(await button('Speichern und Begleiter starten')).toHaveFocus();
    const later = await button('Nur speichern, Netzwerk später freigeben');
    await user.click(later);
    await advance(5_000);
    expect(onDone).not.toHaveBeenCalled();
    expect(await button('Nur speichern, Netzwerk später freigeben')).toHaveFocus();
  });

  it('takes a draft another window saved for saved, only when the source says so', async () => {
    const { ApiError } = await import('@/api/client');
    const done = new ApiError(409, {
      type: 'about:blank',
      title: 'x',
      status: 409,
      code: 'live_setup_done',
    });
    const save = vi.fn(() => Promise.reject(done));
    const first = server({ setup: false, proposals: [proposal()] });
    const user = setup();
    const view = renderPart(<StepNetwork sourceId={ID} save={save} onDone={first.onDone} />);
    await user.click(await button('Speichern und freigeben'));
    await waitFor(() => expect(first.order).toContain('grant'));
    view.unmount();
    vi.unstubAllGlobals();

    const second = server({ setup: true });
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={second.onDone} />);
    await user.click(await button('Speichern und freigeben'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Es wurde nichts gespeichert');
    expect(second.order).toEqual([]);
  });

  it('receives the first multicast channel of a list; unicast says nothing about the network', async () => {
    const unicast = { ...member(21, 'Aus dem Internet'), multicast: false };
    const { save, onDone, order } = server(
      {
        lists: [
          // The overview names only the first ones: the multicast channel is behind them.
          { ...list(1, 'Gemischt', [unicast]), count: 2 },
          list(2, 'Nur Internet', [{ ...member(23, 'Auch Internet'), multicast: false }]),
        ],
        outcome: { 21: { state: 'no_signal' }, 23: { state: 'no_signal' } },
      },
      {
        'GET /admin/live/lists/1/members': () =>
          json({ members: [unicast, member(22, 'Im Heimnetz')] }),
        'GET /admin/live/lists/2/members': () => json({ members: [] }),
      },
    );
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.click(await button('Speichern und freigeben'));
    await waitFor(() => expect(order.some((entry) => entry.startsWith('check'))).toBe(true));
    await advance(5_000);
    expect(order.filter((entry) => entry.startsWith('check'))).toEqual(['check 22']);
    await waitFor(() => expect(onDone).toHaveBeenCalled());
  });

  it('keeps what is saved when the grant fails, and goes on there', async () => {
    let fails = true;
    const api = server();
    const user = setup();
    vi.unstubAllGlobals();
    const { save, onDone, order, state } = server(
      {},
      {
        [`POST /admin/live/sources/${ID}/grants`]: () => {
          if (fails) return problem(500, 'internal');
          state.proposals = [];
          state.grants = [grant(1)];
          return new Response(null, { status: 204 });
        },
      },
    );
    expect(api.order).toEqual([]);
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.click(await button('Speichern und freigeben'));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Alles ist gespeichert, aber das Netz ist noch nicht freigegeben',
    );
    expect(order).toEqual(['save']);
    fails = false;
    await user.click(await button('Freigeben'));
    await waitFor(() => expect(order).toEqual(['save', 'check 11']));
    expect(save).toHaveBeenCalledOnce();
  });

  it('halts and shows networks that were not there at the press', async () => {
    const { onDone, order, state } = server();
    const save = vi.fn(() => {
      state.proposals = [proposal({ items: [target(1), target(2), target(3)], count: 3 })];
      return Promise.resolve(saved);
    });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.click(await button('Speichern und freigeben'));
    expect(await screen.findByText(/Es sind Netze dazugekommen/)).toBeVisible();
    expect(order).toEqual([]);
    expect(await screen.findByText('für 3 Kanäle')).toBeVisible();
    await user.click(await button('Freigeben'));
    await waitFor(() => expect(order[0]).toBe('grant'));
  });

  it('never restarts unannounced: a companion that went off meanwhile is asked for first', async () => {
    const { save, onDone, order, state } = server();
    const user = setup();
    const { queryClient } = renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    const press = await button('Speichern und freigeben');
    save.mockImplementationOnce(async () => {
      order.push('save');
      state.multicast = off;
      state.proposals = [proposal()];
      await queryClient.invalidateQueries();
      return saved;
    });
    await user.click(press);
    expect(await screen.findByText(/Der Multicast-Begleiter ist noch aus/)).toBeVisible();
    expect(order).toEqual(['save', 'grant']);
    await user.click(await button('Begleiter starten'));
    await waitFor(() => expect(order).toEqual(['save', 'grant', 'companion']));
  });

  it('goes on after a closed window at the next open point', async () => {
    const { onDone, order } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      multicast: { ...off, order: { direction: 'on', phase: 'restarting' } },
    });
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    expect(await screen.findByText('Wird eingerichtet')).toBeVisible();
    expect(order).toEqual([]);
    expect(screen.queryByRole('button', { name: /starten/ })).toBeNull();
  });

  it('checks at once when everything is open, and leaves going on to who only looked in', async () => {
    const { onDone, order } = server({ setup: false, proposals: [], grants: [grant(1)] });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await waitFor(() => expect(order).toEqual(['check 11']));
    expect(screen.getByRole('heading', { name: 'Empfang wird geprüft' })).toBeVisible();
    await advance(2_000);
    await waitFor(() => expect(order).toEqual(['check 11', 'check 12']));
    await advance(2_000);
    expect(await screen.findByText('Alle geprüften Kanäle kommen an.')).toBeVisible();
    expect(onDone).not.toHaveBeenCalled();
    await user.click(await button('Fertigstellen'));
    expect(onDone).toHaveBeenCalledOnce();
  });

  it('misses nothing when an old grant has no channel to check in the lists', async () => {
    const { onDone, order } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      lists: [list(1, 'Internet', [{ ...member(11, 'Eins'), multicast: false }])],
    });
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    expect(
      await screen.findByRole('heading', { name: 'Dein Netzwerk ist eingerichtet' }),
    ).toBeVisible();
    expect(screen.queryByText('Fast geschafft')).toBeNull();
    expect(screen.queryByRole('button', { name: /prüfen/ })).toBeNull();
    expect(order).toEqual([]);
  });

  it('says that a part of the networks is refused, also when the checked channel arrives', async () => {
    const { onDone } = server({
      setup: false,
      proposals: [],
      grants: [grant(1), { ...grant(2), state: 'refused' }],
      lists: [list(1, 'Schweiz', [member(11, 'Eins')])],
    });
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await advance(2_000);
    expect(await screen.findByRole('heading', { name: 'Fast geschafft' })).toBeVisible();
    expect(screen.getByText(/^Ein Teil der Netze ist abgelehnt/)).toBeVisible();
  });

  it('saves only with «später freigeben»', async () => {
    const { save, onDone, order } = server({ multicast: off });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.click(await button('Nur speichern, Netzwerk später freigeben'));
    await waitFor(() => expect(onDone).toHaveBeenCalledOnce());
    expect(order).toEqual(['save']);
  });

  it('offers another interface only when there is more than one, and sends the chosen one', async () => {
    const one = server();
    const view = renderPart(<StepNetwork sourceId={ID} save={one.save} onDone={one.onDone} />);
    await button('Speichern und freigeben');
    expect(screen.queryByRole('combobox', { name: 'Netzwerkanschluss' })).toBeNull();
    view.unmount();
    vi.unstubAllGlobals();

    const { save, onDone, calls } = server({ multicast: two });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await user.selectOptions(
      await screen.findByRole('combobox', { name: 'Netzwerkanschluss' }),
      'eth1',
    );
    await user.click(await button('Speichern und freigeben'));
    await waitFor(() =>
      expect(calls.find((call) => call.path.endsWith('/grants') && call.method === 'POST')?.body)
        // The kind of the body is the contract's.
        .toEqual({ kind: 'multicast', decision: 'grant', interface: 'eth1' }),
    );
  });

  it('decides addresses in the home network apart, after saving, with a button of their own', async () => {
    const { save, onDone, calls } = server({ proposals: [proposal({ draft: true }), local] });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    await screen.findByText(/Einige Kanäle kommen von Adressen in deinem Heimnetz/);
    await user.click(await button('Speichern und freigeben'));
    const kinds = () =>
      calls
        .filter((call) => call.method === 'POST' && call.path.endsWith('/grants'))
        .map((call) => (call.body as { kind: string }).kind);
    await waitFor(() => expect(kinds()).toEqual(['multicast']));
    await advance(4_000);
    expect(await screen.findByText('Alle geprüften Kanäle kommen an.')).toBeVisible();
    // Something waits for a decision: the step stays.
    expect(onDone).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: /^Freigeben/ }));
    await waitFor(() => expect(kinds()).toEqual(['multicast', 'local']));
  });

  it('shows the steps by hand when the updater cannot switch', async () => {
    const { save, onDone, order } = server({
      multicast: { ...off, configured: 'unknown', switch: { state: 'missing' } },
    });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} save={save} onDone={onDone} />);
    expect(await screen.findByText(/Ohne den Updater richtest du ihn von Hand ein/)).toBeVisible();
    // Saving and granting need no updater.
    await user.click(await button('Speichern und freigeben'));
    await waitFor(() => expect(order).toEqual(['save', 'grant']));
    expect(await button('Fertigstellen')).toBeVisible();
  });

  it('names the causes when no channel has a signal, and tries another interface', async () => {
    const { onDone, order, calls, state } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      multicast: two,
      outcome: { 11: { state: 'no_signal' }, 12: { state: 'no_signal' } },
    });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await waitFor(() => expect(order).toHaveLength(1));
    await advance(2_000);
    await waitFor(() => expect(order).toHaveLength(2));
    await advance(2_000);
    expect(await screen.findByText('Kein geprüfter Kanal liefert ein Bild')).toBeVisible();
    expect(screen.getByText(/IGMP-Proxy/)).toBeVisible();
    expect(screen.getAllByText('Kein Signal')).toHaveLength(2);
    state.outcome = {};
    await user.click(await button('Mit eth1 versuchen'));
    await waitFor(() =>
      expect(calls.find((call) => call.path.endsWith('/grants/interface'))?.body).toEqual({
        interface: 'eth1',
      }),
    );
    expect(await screen.findByText('Der Empfang läuft jetzt über eth1.')).toBeVisible();
    await waitFor(() => expect(order).toHaveLength(3));
  });

  it('says that the network is fine when only one channel is silent', async () => {
    const { onDone, order } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      outcome: { 12: { state: 'no_signal' } },
    });
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await waitFor(() => expect(order).toHaveLength(1));
    await advance(2_000);
    await waitFor(() => expect(order).toHaveLength(2));
    await advance(2_000);
    expect(await screen.findByText('«Zwei» liefert kein Bild')).toBeVisible();
    expect(screen.getByText(/dein Netzwerk stimmt also/)).toBeVisible();
  });

  it('tells a missing grant or companion as what it is, never as a missing signal', async () => {
    const { onDone, order } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      lists: [list(1, 'Schweiz', [member(11, 'Eins')])],
      outcome: { 11: { state: 'failed', problem: 'grant_missing' } },
    });
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await waitFor(() => expect(order).toHaveLength(1));
    await advance(2_000);
    expect(await screen.findByText('Nicht alle Kanäle liessen sich empfangen')).toBeVisible();
    expect(screen.getByText(/^Eins: /)).toBeVisible();
    expect(screen.queryByText('Kein geprüfter Kanal liefert ein Bild')).toBeNull();
    expect(screen.queryByText('Kein Signal')).toBeNull();
  });

  it('shows the waiting, lets it be skipped, and gives no verdict without an outcome', async () => {
    const { onDone, order, state } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      lists: [list(1, 'Schweiz', [member(11, 'Eins')])],
      outcome: { 11: { state: 'queued' } },
    });
    const user = setup();
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await waitFor(() => expect(order).toHaveLength(1));
    // A minute in the queue after a restart is no failure.
    await advance(60_000);
    expect(screen.getByText('Wartet auf einen freien Empfangsplatz')).toBeVisible();
    await user.click(await button('Ohne Prüfung fertigstellen'));
    expect(onDone).toHaveBeenCalledOnce();
    // A newer check of the channel took the place of this one.
    state.checks = [];
    await advance(2_000);
    expect(await screen.findByText('Nicht alle Kanäle liessen sich prüfen')).toBeVisible();
    expect(screen.getByText('Kein Ergebnis')).toBeVisible();
  });

  it('checks another channel for the second list when both begin with the same', async () => {
    const both = member(11, 'Eins');
    const { onDone, order } = server({
      setup: false,
      proposals: [],
      grants: [grant(1)],
      lists: [
        list(1, 'Schweiz', [both]),
        list(2, 'Sport', [both, { ...member(13, 'Aus'), enabled: false }, member(14, 'Vier')]),
      ],
    });
    renderPart(<StepNetwork sourceId={ID} onDone={onDone} />);
    await waitFor(() => expect(order).toEqual(['check 11']));
    await advance(2_000);
    await waitFor(() => expect(order).toEqual(['check 11', 'check 14']));
    const results = screen.getByRole('list', { name: 'Empfang je Kanalliste' });
    expect(within(results).getAllByRole('listitem')).toHaveLength(2);
  });
});
