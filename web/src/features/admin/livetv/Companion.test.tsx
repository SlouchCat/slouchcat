import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type {
  LiveGrant,
  LiveGrantProposal,
  LiveMulticast,
  LiveMulticastOrder,
  LiveSource,
  LiveStatus,
} from './queries';

// The multicast companion in the administration (concept 33, section 7): the card with every row
// of table 7.1, the question where a source needs the companion, the panel of a running order
// that outlives the restart, and how an order ends.

const source: LiveSource = {
  id: 7,
  kind: 'multicast',
  name: 'Kabel Multicast',
  origin: 'udp://239.1.1.1',
  channelId: 70,
  state: 'disturbed',
  problem: 'companion_missing',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 1,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 1,
  onlyAtHome: true,
  userAgent: 'Slouchcat/1.61.0',
};

const proposal: LiveGrantProposal = {
  sourceId: 7,
  kind: 'multicast',
  summary: '239.1.1.1',
  count: 1,
  items: [{ target: '239.1.1.1', port: 5000, scheme: 'udp', channels: 1 }],
};

const grant = (id: number, sourceId: number): LiveGrant => ({
  id,
  sourceId,
  kind: 'multicast',
  state: 'granted',
  target: `239.1.1.${id}`,
  port: 5000,
  scheme: 'udp',
  decidedAt: '2026-12-10T10:05:00Z',
});

const settings = {
  lingerSeconds: 60,
  maxWarm: 8,
  maxConversions: 2,
  homeNetworks: [],
  zapping: 'both',
  pauseMinutes: 30,
  pauseBudgetGb: 10,
  pauseStore: { dir: '/cache/live-pause', state: 'ok', usedBytes: 0, active: 0 },
};

const off: LiveMulticast = {
  companion: 'missing',
  interfaces: [],
  configured: 'no',
  switch: { state: 'ready' },
};
const on: LiveMulticast = {
  companion: 'running',
  interfaces: [
    { name: 'eth0', isDefault: true },
    { name: 'eth1', isDefault: false },
  ],
  configured: 'yes',
  switch: { state: 'ready' },
};
const refuses: LiveMulticast['switch'] = {
  state: 'refuses',
  code: 'env_drift',
  message: 'recreating the server would change its image',
};
const busy: LiveMulticast['switch'] = {
  state: 'refuses',
  code: 'busy',
  message: 'an order ended less than a minute ago',
};
const order = (
  phase: LiveMulticastOrder['phase'],
  more: Partial<LiveMulticastOrder> = {},
): LiveMulticastOrder => ({ direction: 'on', phase, ...more });

/** A server whose companion the test changes through `state.multicast`; null is «away». */
function server(multicast: LiveMulticast, extra: Routes = {}) {
  const state: {
    multicast: LiveMulticast | null;
    grants: LiveGrant[];
    proposals: LiveGrantProposal[];
    sources: LiveSource[];
  } = { multicast, grants: [], proposals: [], sources: [] };
  const api = mockApi({
    ...signedIn,
    'GET /healthz': () => json({ status: 'ok', version: '1.61.0', uptimeSeconds: 100 }),
    'GET /admin/live/sources': () => json({ sources: state.sources }),
    'GET /admin/live/grants': () => json({ proposals: state.proposals, grants: state.grants }),
    'GET /admin/live/lists': () => json({ lists: [], withoutList: 0 }),
    'GET /admin/live/settings': () => json(settings),
    'GET /admin/live/multicast': () => {
      if (!state.multicast) throw new TypeError('Failed to fetch');
      return json(state.multicast);
    },
    ...extra,
  });
  return { ...api, state };
}

const posts = (calls: { method: string; path: string }[]) =>
  calls.filter((call) => call.method === 'POST' && call.path.includes('multicast'));

/** Opens the settings and the card; gives its section. */
async function openCard(user: ReturnType<typeof userEvent.setup>) {
  renderApp('/admin/tv?tab=einstellungen');
  const toggle = await screen.findByRole('button', { name: 'Multicast-Begleiter' });
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await user.click(toggle);
  return screen.getByRole('region', { name: 'Multicast-Begleiter' });
}

const groups = (card: HTMLElement) =>
  within(card)
    .queryAllByRole('group')
    .map((group) => group.getAttribute('aria-label'))
    .filter(Boolean);

const STEPS_ON = [
  'Zusatzdatei und Ordner anlegen',
  'Zeile COMPOSE_FILE in .env',
  'Begleiter starten',
];

const SWITCH_HELP =
  'Beim Ein- und Ausschalten startet Slouchcat kurz neu. Laufende Wiedergaben brechen ab.';
const findSwitch = (card: HTMLElement) =>
  within(card).findByRole('switch', { name: 'Multicast-Begleiter' });
const switchOf = (card: HTMLElement) =>
  within(card).getByRole('switch', { name: 'Multicast-Begleiter' });

/** The switch shows how it is; locked, its description goes on with the reason below it. */
function expectSwitch(card: HTMLElement, is: 'on' | 'off', isLocked = false) {
  const control = switchOf(card);
  if (is === 'on') expect(control).toBeChecked();
  else expect(control).not.toBeChecked();
  if (!isLocked) {
    expect(control).not.toHaveAttribute('aria-readonly');
    expect(control).toHaveAccessibleDescription(SWITCH_HELP);
    return;
  }
  expect(control).toHaveAttribute('aria-readonly', 'true');
  expect(control).toHaveAccessibleDescription(/brechen ab\. \S.+/);
  // The reason, never the lines to copy.
  expect(control).not.toHaveAccessibleDescription(/sed -i|docker compose up -d/);
}

/** Moves the switch of the card and says yes to the question. */
async function press(user: ReturnType<typeof userEvent.setup>, card: HTMLElement, name: string) {
  await user.click(await findSwitch(card));
  const confirm = await screen.findByRole('alertdialog');
  await user.click(within(confirm).getByRole('button', { name }));
}

const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const getsOf = (calls: { method: string; path: string }[]) =>
  calls.filter((call) => call.method === 'GET' && call.path === '/admin/live/multicast').length;

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});
const setup = () => userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

describe('the card «Multicast-Begleiter» (concept 33, table 7.1)', () => {
  interface Row {
    name: string;
    data: LiveMulticast;
    state: string;
    ready?: boolean;
    shows?: (string | RegExp)[];
    guide?: boolean;
    commands?: string[];
    folded?: string;
  }
  const rows: Row[] = [
    { name: 'off', data: off, state: 'Aus', ready: true },
    {
      name: 'off, the updater refuses',
      data: { ...off, switch: refuses },
      state: 'Aus',
      shows: [
        'Der Updater kann den Multicast-Begleiter nicht einschalten',
        'recreating the server would change its image',
        /Trage in \.env bei SLOUCHCAT_VERSION die laufende Version ein\. Danach kannst du/,
      ],
    },
    {
      name: 'off, .env names other files than those that run',
      data: { ...off, switch: { state: 'refuses', code: 'compose_file_mismatch' } },
      state: 'Aus',
      shows: [/Trage dort genau die laufenden Dateien ein\. Danach kannst du/],
    },
    {
      name: 'off, another container has the name',
      data: { ...off, switch: { state: 'refuses', code: 'container_name_taken' } },
      state: 'Aus',
      shows: [/Entferne ihn oder benenne ihn um\. Danach kannst du/],
    },
    {
      name: 'off, started with -f',
      data: { ...off, switch: { state: 'refuses', code: 'compose_file_not_in_env' } },
      state: 'Aus',
      shows: [/^In \.env fehlt die Zeile COMPOSE_FILE\./],
      folded: 'Schritte von Hand',
    },
    {
      name: 'off, a reason this client does not know',
      data: { ...off, switch: { state: 'refuses', code: 'brand_new', message: 'a new reason' } },
      state: 'Aus',
      shows: ['a new reason'],
      folded: 'Schritte von Hand',
    },
    {
      name: 'off, the updater is outdated',
      data: { ...off, configured: 'unknown', switch: { state: 'outdated' } },
      state: 'Aus',
      shows: ['Der Updater ist veraltet und kennt den Multicast-Begleiter noch nicht.'],
      commands: ['Im deploy-Ordner ausführen'],
    },
    {
      name: 'off, no updater',
      data: { ...off, configured: 'unknown', switch: { state: 'missing' } },
      state: 'Antwortet nicht',
      shows: [
        'Der Multicast-Begleiter antwortet nicht. Ohne den Updater richtest du ihn von Hand ein. Hast du das schon, nennt docker compose logs multicast den Grund.',
      ],
      folded: 'Schritte von Hand',
    },
    {
      name: 'off, started without Compose',
      data: {
        ...off,
        configured: 'unknown',
        switch: { state: 'refuses', code: 'no_compose_labels', message: 'no labels' },
      },
      state: 'Antwortet nicht',
      shows: ['Der Multicast-Begleiter antwortet nicht.', 'no labels'],
      guide: true,
    },
    {
      name: 'running',
      data: on,
      state: 'Läuft',
      ready: true,
      shows: ['eth0 (Standardroute), eth1'],
    },
    {
      name: 'running, the updater refuses',
      data: { ...on, switch: refuses },
      state: 'Läuft',
      shows: ['Der Updater kann den Multicast-Begleiter nicht ausschalten'],
    },
    {
      name: 'running, started with -f',
      data: { ...on, switch: { state: 'refuses', code: 'compose_file_not_in_env' } },
      state: 'Läuft',
      folded: 'Von Hand ausschalten',
    },
    {
      name: 'running, no updater',
      data: { ...on, configured: 'unknown', switch: { state: 'missing' } },
      state: 'Läuft (von Hand verwaltet)',
      shows: [
        'Der Multicast-Begleiter läuft. Slouchcat kann ihn nicht selbst schalten, weil der Updater fehlt.',
      ],
      folded: 'Von Hand ausschalten',
    },
    {
      name: 'running, the updater is outdated',
      data: { ...on, configured: 'unknown', switch: { state: 'outdated' } },
      state: 'Läuft (von Hand verwaltet)',
      commands: ['Im deploy-Ordner ausführen'],
      folded: 'Von Hand ausschalten',
    },
    {
      name: 'running, started without Compose',
      data: {
        ...on,
        configured: 'unknown',
        switch: { state: 'refuses', code: 'no_compose_labels', message: 'no labels' },
      },
      state: 'Läuft (von Hand verwaltet)',
      shows: ['no labels'],
      guide: true,
    },
    {
      name: 'running, the updater does not say whether it is set up',
      data: { ...on, configured: 'unknown' },
      state: 'Läuft (von Hand verwaltet)',
      shows: [/weil der Updater nicht meldet, ob er in den Compose-Dateien steht\.$/],
      folded: 'Von Hand ausschalten',
    },
    {
      name: 'no answer, the updater does not say whether it is set up',
      data: { ...off, configured: 'unknown' },
      state: 'Antwortet nicht',
      shows: [/weil der Updater nicht meldet, ob er in den Compose-Dateien steht\.$/],
      folded: 'Schritte von Hand',
    },
    {
      name: 'running outside the project',
      data: { ...on, configured: 'no' },
      state: 'Läuft, nicht von Slouchcat eingerichtet',
      commands: ['Begleiter entfernen'],
      guide: true,
    },
    {
      name: 'switched on, does not answer',
      data: { ...off, configured: 'yes' },
      state: 'Eingeschaltet, antwortet nicht',
      ready: true,
      shows: ['docker compose logs multicast'],
      commands: ['Protokoll des Begleiters'],
    },
    {
      name: 'switched on, does not answer, the updater refuses',
      data: { ...off, configured: 'yes', switch: refuses },
      state: 'Eingeschaltet, antwortet nicht',
      shows: ['recreating the server would change its image'],
      commands: ['Protokoll des Begleiters'],
    },
  ];

  it.each(rows)('$name', async (row) => {
    const { data, state, ready = false, shows = [], commands = [], folded, guide = false } = row;
    server(data);
    const user = setup();
    const card = await openCard(user);
    expect(await within(card).findByText(state)).toBeVisible();
    expect(
      within(card).getByText(
        'Nur für Kanäle, die dein Anbieter per Multicast ins Heimnetz liefert. Ihre Adressen beginnen mit udp:// oder rtp://. Für alle anderen Kanäle brauchst du den Begleiter nicht.',
      ),
    ).toBeVisible();
    expect(within(card).getByText(SWITCH_HELP)).toBeVisible();
    expectSwitch(card, /^(Läuft|Eingeschaltet)/.test(state) ? 'on' : 'off', !ready);
    for (const text of shows) expect(await within(card).findByText(text)).toBeVisible();
    if (commands.length > 0) await within(card).findByRole('group', { name: commands[0] });
    expect(groups(card)).toEqual(commands);
    const link = { name: /^Anleitung: Fernsehen über Multicast/ };
    expect(within(card).queryAllByRole('link', link)).toHaveLength(guide ? 1 : 0);
    if (!folded) {
      expect(within(card).queryByRole('button', { name: /von Hand/i })).toBeNull();
      return;
    }
    const steps = within(card).getByRole('button', { name: folded });
    expect(steps).toHaveAttribute('aria-expanded', 'false');
    await user.click(steps);
    const list = within(card).getByRole('list');
    expect(within(list).getAllByRole('listitem')).toHaveLength(3);
    expect(within(card).getByRole('link', link)).toBeVisible();
    if (folded === 'Schritte von Hand') expect(groups(list)).toEqual(STEPS_ON);
    else expect(within(list).getByText('docker rm -f slouchcat-multicast')).toBeVisible();
  });

  const isBefore = (first: HTMLElement, second: HTMLElement) =>
    Boolean(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING);

  it('says before each block what to know when Slouchcat starts with more files or -f', async () => {
    server({ ...off, configured: 'unknown', switch: { state: 'missing' } });
    const user = setup();
    const card = await openCard(user);
    await user.click(await within(card).findByRole('button', { name: 'Schritte von Hand' }));
    const files = within(card).getByText(
      /^Die Zeile muss alle Compose-Dateien nennen, mit denen du Slouchcat startest, auch die bisher mit -f genannten, zum Beispiel compose\.intel\.yaml\./,
    );
    const line = within(card).getByText('COMPOSE_FILE=compose.yaml:compose.multicast.yaml');
    expect(files).toBeVisible();
    expect(isBefore(files, line)).toBe(true);
    const ids = within(card).getByText(/^1000:1000 steht für PUID und PGID\./);
    expect(isBefore(ids, within(card).getByText(/mkdir multicast/))).toBe(true);
  });

  it('says for switching off by hand what is different with -f', async () => {
    server({ ...on, configured: 'unknown', switch: { state: 'missing' } });
    const user = setup();
    const card = await openCard(user);
    await user.click(await within(card).findByRole('button', { name: 'Von Hand ausschalten' }));
    const env = within(card).getByText(/Startest du Slouchcat mit -f, gibt es dort keine solche/);
    const up = within(card).getByText(/und lass nur -f compose\.multicast\.yaml weg\.$/);
    expect(isBefore(env, up)).toBe(true);
    expect(isBefore(up, within(card).getByText('docker compose up -d'))).toBe(true);
  });

  it.each([
    ['off', { ...off, switch: busy }, 'off'],
    ['off, too slow to say more', { ...off, configured: 'unknown', switch: busy }, 'off'],
    ['running', { ...on, switch: busy }, 'on'],
  ] as const)(
    'a busy updater is no fault (%s): a quiet hint without steps, until the page has asked again',
    async (_name, data, is) => {
      const { state } = server(data);
      const user = setup();
      const card = await openCard(user);
      expect(
        await within(card).findByText(
          'Der Updater ist noch beschäftigt. In etwa einer Minute kannst du den Begleiter hier wieder schalten.',
        ),
      ).toBeVisible();
      expectSwitch(card, is, true);
      expect(within(card).queryByText('an order ended less than a minute ago')).toBeNull();
      expect(within(card).queryByRole('button', { name: /von Hand/i })).toBeNull();
      expect(groups(card)).toEqual([]);

      state.multicast = data.companion === 'running' ? on : off;
      await act(() => vi.advanceTimersByTimeAsync(5_000));
      await waitFor(() => expectSwitch(card, is));
      expect(within(card).queryByText(/noch beschäftigt/)).toBeNull();
    },
  );

  it('keeps a failed order above the state: direction, reason and the updater’s message', async () => {
    server({
      ...on,
      configured: 'no',
      order: order('failed', {
        direction: 'off',
        code: 'command_failed',
        message: 'the container is still there: docker rm -f slouchcat-multicast',
        finishedAt: '2026-12-22T09:00:00Z',
      }),
    });
    const card = await openCard(setup());
    expect(
      await within(card).findByText('Ausschalten des Multicast-Begleiters fehlgeschlagen'),
    ).toBeVisible();
    expect(within(card).getByText('Ein Docker-Befehl ist gescheitert.')).toBeVisible();
    expect(
      within(card).getByText('the container is still there: docker rm -f slouchcat-multicast'),
    ).toBeVisible();
    expect(within(card).getByText(/^Beendet: /)).toBeVisible();
    // The server already runs without it: nothing claims that all is as before.
    expect(within(card).queryByText('Slouchcat läuft wieder wie vorher.')).toBeNull();
    expect(within(card).getByText('Läuft, nicht von Slouchcat eingerichtet')).toBeVisible();
  });

  it('shows a failure without code and times with its message, and one without either', async () => {
    const { state } = server({ ...off, order: order('failed', { message: 'interrupted' }) });
    const card = await openCard(setup());
    expect(await within(card).findByText('interrupted')).toBeVisible();
    expect(within(card).queryByText(/^Beendet: /)).toBeNull();
    expectSwitch(card, 'off');

    state.multicast = { ...off, order: order('rolled_back') };
    window.dispatchEvent(new Event('visibilitychange'));
    expect(await within(card).findByText('Der Updater hat keinen Grund genannt.')).toBeVisible();
    expect(within(card).getByText('Slouchcat läuft wieder wie vorher.')).toBeVisible();
  });

  it('shows what the updater adds to an order that is done as a quiet note', async () => {
    server({ ...on, order: order('done', { message: 'your changes were kept' }) });
    const card = await openCard(setup());
    expect(await within(card).findByText('Hinweis des Updaters')).toBeVisible();
    expect(within(card).getByText('your changes were kept')).toBeVisible();
    expect(within(card).queryByText(/fehlgeschlagen/)).toBeNull();
  });
});

describe('switching the companion', () => {
  it('asks, waits for the checks, follows the order through the restart and leads back', async () => {
    let accept: (response: Response) => void = () => undefined;
    const { state, calls } = server(off, {
      'POST /admin/live/multicast/enable': () =>
        new Promise<Response>((resolve) => {
          accept = resolve;
        }),
    });
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Multicast-Begleiter einschalten?',
    });
    expect(
      within(confirm).getByText(
        'Slouchcat startet dafür kurz neu. Laufende Wiedergaben brechen ab.',
      ),
    ).toBeVisible();
    expect(posts(calls)).toHaveLength(0);
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));

    // Up to a minute: beside the switch stands that the updater checks. The switch still shows how
    // it is, keeps the focus, and moving it does nothing.
    const control = switchOf(card);
    await waitFor(() => expect(control).toHaveAttribute('aria-readonly', 'true'));
    expect(control).not.toBeChecked();
    expect(
      within(card).getByText('Updater prüft … Das kann bis zu einer Minute dauern.'),
    ).toBeVisible();
    expectSwitch(card, 'off', true);
    expect(control).toHaveAccessibleDescription(
      `${SWITCH_HELP} Updater prüft … Das kann bis zu einer Minute dauern.`,
    );
    await waitFor(() => expect(control).toHaveFocus());
    await user.click(control);
    await user.keyboard(' ');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(control).not.toBeChecked();
    expect(posts(calls)).toHaveLength(1);

    state.multicast = { ...off, order: order('starting') };
    accept(json(order('preparing'), 202));
    const title = await screen.findByText('Der Multicast-Begleiter wird eingeschaltet', {
      selector: '[role=status] p',
    });
    const panel = title.closest<HTMLElement>('[tabindex="-1"]')!;
    await waitFor(() => expect(panel).toHaveFocus());
    expect(within(panel).getByText('Der Updater trägt die Änderung in .env ein.')).toBeVisible();
    expectSwitch(card, 'off', true);
    const current = () => within(panel).getByRole('listitem', { current: 'step' });
    expect(current()).toHaveTextContent('Vorbereitung');
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    await waitFor(() => expect(current()).toHaveTextContent('Begleiter starten'));

    // The server restarts: the page keeps the last phase and asks on.
    state.multicast = null;
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(
      await within(panel).findByText('Der Server antwortet gerade nicht. Warte auf ihn …'),
    ).toBeVisible();
    state.multicast = { ...off, order: order('waiting') };
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    await waitFor(() => expect(current()).toHaveTextContent('Gesundheitsprüfung'));

    // Done, and the updater is busy for a minute; the card must not stay on that.
    state.multicast = { ...on, switch: busy, order: order('done') };
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    expect(panel).not.toBeInTheDocument();
    await waitFor(() => expect(switchOf(card)).toHaveFocus());
    expectSwitch(card, 'on', true);
    expect(within(card).getByText(/noch beschäftigt/)).toBeVisible();
    state.multicast = { ...on, order: order('done') };
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    await waitFor(() => expectSwitch(card, 'on'));
  });

  it('asks on Space, shows how it is meanwhile, and stays as it was on «Abbrechen»', async () => {
    const { calls } = server(on);
    const user = setup();
    const card = await openCard(user);
    const control = await findSwitch(card);
    act(() => control.focus());
    for (const leave of ['Abbrechen', 'Escape']) {
      await user.keyboard(' ');
      const confirm = await screen.findByRole('alertdialog', {
        name: 'Multicast-Begleiter ausschalten?',
      });
      expect(control).toBeChecked();
      if (leave === 'Escape') await user.keyboard('{Escape}');
      else await user.click(within(confirm).getByRole('button', { name: leave }));
      await waitFor(() => expect(confirm).not.toBeInTheDocument());
      await waitFor(() => expect(control).toHaveFocus());
      expectSwitch(card, 'on');
    }
    expect(posts(calls)).toHaveLength(0);
  });

  it('says how many sources receive nothing before switching off', async () => {
    const { state, calls } = server(on, {
      'POST /admin/live/multicast/disable': () =>
        json(order('preparing', { direction: 'off' }), 202),
    });
    state.grants = [grant(1, 7), grant(2, 7), grant(3, 8), { ...grant(4, 9), state: 'refused' }];
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Multicast-Begleiter ausschalten?',
    });
    expect(
      await within(confirm).findByText(
        /Wiedergaben brechen ab\. 2 Quellen empfangen danach nichts mehr\.$/,
      ),
    ).toBeVisible();
    state.multicast = { ...on, order: order('removing', { direction: 'off' }) };
    await user.click(within(confirm).getByRole('button', { name: 'Ausschalten' }));
    expect(await screen.findByText('Begleiter entfernen')).toBeVisible();
    expect(posts(calls).map((call) => call.path)).toEqual(['/admin/live/multicast/disable']);
  });

  it('shows the reason and the steps by hand when the updater refuses after its checks', async () => {
    server(off, {
      'POST /admin/live/multicast/enable': () =>
        problem(422, 'deploy_files', { detail: 'compose.multicast.yaml: no network' }),
    });
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));
    const alert = await within(card).findByRole('alert');
    expect(
      within(alert).getByText('Der Updater hat den Multicast-Begleiter nicht eingeschaltet'),
    ).toBeVisible();
    expect(
      within(alert).getByText(
        'compose.multicast.yaml oder der Ordner multicast liess sich nicht bereitstellen.',
      ),
    ).toBeVisible();
    expect(within(alert).getByText('compose.multicast.yaml: no network')).toBeVisible();
    await user.click(within(alert).getByRole('button', { name: 'Schritte von Hand' }));
    expect(
      within(alert).getByText('COMPOSE_FILE=compose.yaml:compose.multicast.yaml'),
    ).toBeVisible();
    expectSwitch(card, 'off');
  });

  it('keeps the focus on the switch when the refusal locks it, with the reason below', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, switch: refuses };
        return problem(422, 'env_drift', { detail: 'drift' });
      },
    });
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));
    const alert = await within(card).findByRole('alert');
    await waitFor(() => expectSwitch(card, 'off', true));
    expect(within(alert).getByText('drift')).toBeVisible();
    await waitFor(() => expect(switchOf(card)).toHaveFocus());
    await advance(1_000);
    expect(switchOf(card)).toHaveFocus();
    expect(switchOf(card)).toHaveAccessibleDescription(/Mit den Angaben in \.env/);
    // The reason stands there once, not again in the state below. It says what to put right: the
    // steps by hand would start the other version.
    expect(within(card).getAllByText(/^Mit den Angaben in \.env/)).toHaveLength(1);
    expect(within(card).queryByRole('button', { name: /von Hand/i })).toBeNull();
    expect(groups(card)).toEqual([]);
    expect(
      within(card).queryByText('Der Updater kann den Multicast-Begleiter nicht einschalten'),
    ).toBeNull();
  });

  it('takes a second order right after the first as «geht gleich wieder», not as a failure', async () => {
    server(off, {
      'POST /admin/live/multicast/enable': () => problem(409, 'companion_switching'),
    });
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));
    expect(
      await within(card).findByText(
        'Der Multicast-Begleiter wird oder wurde gerade umgeschaltet. Das geht gleich wieder.',
      ),
    ).toBeVisible();
    expect(within(card).queryByRole('alert')).toBeNull();
    expect(within(card).queryByRole('button', { name: 'Schritte von Hand' })).toBeNull();
  });

  it('follows an order whose answer was lost, and says why it failed', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, order: order('restarting') };
        throw new TypeError('Failed to fetch');
      },
    });
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));
    expect(
      await screen.findByText('Slouchcat startet neu; laufende Wiedergaben brechen ab.'),
    ).toBeVisible();
    expect(within(card).queryByRole('alert')).toBeNull();
    state.multicast = { ...off, order: order('rolled_back', { code: 'unhealthy' }) };
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(
      await screen.findByText(
        'Einschalten des Multicast-Begleiters fehlgeschlagen: Slouchcat wurde nach dem Neustart nicht gesund. Mehr dazu steht unter «Einstellungen» auf der Karte «Multicast-Begleiter».',
      ),
    ).toBeVisible();
    await waitFor(() => expect(switchOf(card)).toHaveFocus());
  });

  it('joins an order of another window without moving the focus at its end', async () => {
    const { state } = server({ ...off, order: order('waiting') });
    renderApp('/admin/tv?tab=quellen');
    expect(
      await screen.findByText('Der Updater wartet, bis Slouchcat wieder gesund ist.'),
    ).toBeVisible();
    const add = screen.getByRole('button', { name: 'Kanäle hinzufügen' });
    add.focus();
    state.multicast = { ...on, order: order('done') };
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    await act(() => vi.advanceTimersByTimeAsync(500));
    expect(add).toHaveFocus();
    expect(screen.getByRole('tab', { name: 'Quellen' })).toHaveAttribute('aria-selected', 'true');
  });
});

describe('orders told apart (startedAt), and answers that got lost', () => {
  const T1 = '2026-12-22T08:00:00Z';
  const T2 = '2026-12-22T10:00:00Z';
  const earlier = order('done', { startedAt: T1, finishedAt: '2026-12-22T08:01:00Z' });
  const LOST = 'Keine Antwort auf den Auftrag';
  const lostOrder =
    (state: { multicast: LiveMulticast | null }, next: LiveMulticast | null) => () => {
      state.multicast = next;
      throw new TypeError('Failed to fetch');
    };

  it('keeps the refusal when the checks of the order were seen and the one before comes back', async () => {
    let refuse = () => undefined as void;
    const { state } = server(
      { ...on, order: earlier },
      {
        'POST /admin/live/multicast/disable': () =>
          new Promise<Response>((resolve) => {
            state.multicast = {
              ...on,
              switch: busy,
              order: order('checking', { direction: 'off', startedAt: T2 }),
            };
            refuse = () => {
              state.multicast = { ...on, switch: refuses, order: earlier };
              resolve(problem(422, 'env_drift', { detail: 'drift' }));
            };
          }),
      },
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Ausschalten');
    await advance(500);
    window.dispatchEvent(new Event('visibilitychange'));
    await advance(6_000);
    // The order it only checks yet changes nothing: the card goes on saying that.
    expect(within(card).getByText(/^Updater prüft …/)).toBeVisible();
    expect(screen.queryByRole('list', { name: 'Schritte des Umschaltens' })).toBeNull();
    refuse();
    expect(
      await within(card).findByText('Der Updater hat den Multicast-Begleiter nicht ausgeschaltet'),
    ).toBeVisible();
    await advance(10_000);
    expect(within(card).getByText('drift')).toBeVisible();
    expect(screen.queryByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeNull();
  });

  it('stops quietly in another window when the updater refuses the order it saw checked', async () => {
    const { state } = server({
      ...on,
      switch: busy,
      order: order('checking', { direction: 'off', startedAt: T2 }),
    });
    const card = await openCard(setup());
    expect(await screen.findByText('Der Updater prüft, ob es geht.')).toBeVisible();
    state.multicast = { ...on, order: earlier };
    await advance(2_000);
    await waitFor(() => expectSwitch(card, 'on'));
    await advance(1_000);
    expect(screen.queryByText(/^Der Multicast-Begleiter ist (ein|aus)geschaltet\.$/)).toBeNull();
  });

  it('takes a new order for its own when the answer got lost and it already ended', async () => {
    const lost = server(
      { ...off, order: earlier },
      {
        'POST /admin/live/multicast/enable': () => lostOrder(lost.state, null)(),
      },
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    expect(await within(card).findByText(LOST)).toBeVisible();
    expect(
      within(card).getByText(
        'Der Auftrag kann trotzdem laufen. Die Seite fragt weiter, bis Slouchcat antwortet.',
      ),
    ).toBeVisible();
    expect(within(card).queryByText(/nicht eingeschaltet/)).toBeNull();
    // Longer away than the minute the updater is busy: the page goes on asking, every 5 s.
    await advance(80_000);
    const before = getsOf(lost.calls);
    await advance(20_000);
    expect(getsOf(lost.calls)).toBeGreaterThanOrEqual(before + 3);
    lost.state.multicast = { ...on, order: order('done', { startedAt: T2 }) };
    await advance(5_000);
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    expect(within(card).queryByText(LOST)).toBeNull();
    expect(within(card).getByText('Läuft')).toBeVisible();
    await waitFor(() => expect(switchOf(card)).toHaveFocus());
  });

  it('says that no such order runs when the server answers without one', async () => {
    const app = server(
      { ...off, order: earlier },
      {
        'POST /admin/live/multicast/enable': () => lostOrder(app.state, app.state.multicast)(),
      },
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    await advance(5_000);
    expect(
      await within(card).findByText(
        'Slouchcat meldet keinen neuen Auftrag. Versuche es noch einmal.',
      ),
    ).toBeVisible();
    expectSwitch(card, 'off');
    await advance(20_000);
    expect(within(card).getByText(LOST)).toBeVisible();
    expect(screen.queryByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeNull();
  });

  it('takes a gateway timeout for a lost answer: the panel has the focus, then the way back', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, order: order('checking', { startedAt: T2 }) };
        return new Response('<html>504</html>', {
          status: 504,
          headers: { 'Content-Type': 'text/html' },
        });
      },
    });
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    const title = await screen.findByText('Der Multicast-Begleiter wird eingeschaltet', {
      selector: '[role=status] p',
    });
    await waitFor(() => expect(title.closest('[tabindex="-1"]')).toHaveFocus());
    expect(within(card).queryByText(/nicht eingeschaltet/)).toBeNull();
    state.multicast = { ...on, order: order('done', { startedAt: T2 }) };
    await advance(2_000);
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    await waitFor(() => expect(switchOf(card)).toHaveFocus());
  });

  it('comes back to the notice when the updater refuses an order whose answer got lost', async () => {
    const { state } = server(
      { ...off, order: earlier },
      {
        'POST /admin/live/multicast/enable': () => {
          state.multicast = { ...off, switch: busy, order: order('checking', { startedAt: T2 }) };
          return new Response('<html>504</html>', { status: 504 });
        },
      },
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    expect(await screen.findByText('Der Updater prüft, ob es geht.')).toBeVisible();
    state.multicast = { ...off, switch: refuses, order: earlier };
    await advance(2_000);
    const notice = await within(card).findByText(LOST);
    await waitFor(() => expect(notice.closest('[tabindex="-1"]')).toHaveFocus());
    expect(within(card).getByText('recreating the server would change its image')).toBeVisible();
    // The reason stands above it and the switch is locked: nothing to try again.
    expect(within(card).getByText('Slouchcat meldet keinen neuen Auftrag.')).toBeVisible();
    expect(screen.queryByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeNull();
  });

  it('follows the order although the answer to the click never comes', async () => {
    const { state } = server(
      { ...off, order: earlier },
      { 'POST /admin/live/multicast/enable': () => new Promise<Response>(() => undefined) },
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    expect(await within(card).findByText(/^Updater prüft …/)).toBeVisible();
    state.multicast = { ...off, order: order('restarting', { startedAt: T2 }) };
    await advance(5_000);
    const title = await screen.findByText('Der Multicast-Begleiter wird eingeschaltet', {
      selector: '[role=status] p',
    });
    await waitFor(() => expect(title.closest('[tabindex="-1"]')).toHaveFocus());
    state.multicast = { ...on, order: order('done', { startedAt: T2 }) };
    await advance(2_000);
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    await waitFor(() => expect(switchOf(card)).toHaveFocus());
    expect(within(card).getByText('Läuft')).toBeVisible();
    expectSwitch(card, 'on');
    expect(within(card).queryByText(/Updater prüft/)).toBeNull();
  });

  it('shows the end of an order it never saw run, while the answer to the click hangs', async () => {
    const { state } = server(
      { ...off, order: earlier },
      { 'POST /admin/live/multicast/enable': () => new Promise<Response>(() => undefined) },
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    state.multicast = { ...on, order: order('done', { startedAt: T2 }) };
    await advance(5_000);
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    expectSwitch(card, 'on');
  });

  it('does not go back to an answer that comes after the order ended', async () => {
    let accept = () => undefined as void;
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () =>
        new Promise<Response>((resolve) => {
          accept = () => resolve(json(order('preparing', { startedAt: T2 }), 202));
        }),
    });
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    state.multicast = { ...on, order: order('done', { startedAt: T2 }) };
    await advance(5_000);
    await waitFor(() => expectSwitch(card, 'on'));
    accept();
    await advance(500);
    expect(screen.queryByRole('list', { name: 'Schritte des Umschaltens' })).toBeNull();
    expectSwitch(card, 'on');
  });

  it('gives way to another reason the updater refuses for by now, but not to a busy one', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, switch: refuses };
        return problem(422, 'env_drift', { detail: 'drift' });
      },
    });
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    expect(await within(card).findByText('drift')).toBeVisible();
    state.multicast = { ...off, switch: busy };
    await advance(5_000);
    expect(within(card).getByText('drift')).toBeVisible();
    state.multicast = {
      ...off,
      switch: { state: 'refuses', code: 'container_name_taken', message: 'name taken' },
    };
    await advance(5_000);
    expect(await within(card).findByText('name taken')).toBeVisible();
    expect(within(card).queryByText('drift')).toBeNull();
    expect(within(card).queryByText(/^Mit den Angaben in \.env/)).toBeNull();
  });

  it('asks on when the first question fails, and claims nothing until then', async () => {
    const { state, calls } = server(off);
    state.multicast = null;
    state.sources = [source];
    renderApp('/admin/tv?tab=quellen');
    expect(await screen.findByText('Kabel Multicast: Multicast-Begleiter fehlt')).toBeVisible();
    expect(
      await screen.findByText(
        'Slouchcat hat noch nicht gemeldet, ob der Multicast-Begleiter läuft. Die Seite fragt weiter.',
      ),
    ).toBeVisible();
    expect(screen.queryByText(/^Der Multicast-Begleiter (ist|antwortet)/)).toBeNull();
    const before = getsOf(calls);
    await advance(10_000);
    expect(getsOf(calls)).toBeGreaterThanOrEqual(before + 2);
    state.multicast = { ...off, order: order('waiting') };
    await advance(5_000);
    expect(
      await screen.findByText('Der Updater wartet, bis Slouchcat wieder gesund ist.'),
    ).toBeVisible();
  });

  it('drops a refusal once the companion is as wanted, here switched on by hand', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, switch: { state: 'refuses', code: 'compose_file_not_in_env' } };
        return problem(422, 'compose_file_not_in_env', { detail: 'started with -f' });
      },
    });
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    expect(await within(card).findByText('started with -f')).toBeVisible();
    await user.click(within(card).getByRole('button', { name: 'Schritte von Hand' }));
    expect(within(card).getByText('docker compose up -d')).toBeVisible();
    expectSwitch(card, 'off', true);
    expect(switchOf(card)).toHaveAccessibleDescription(/fehlt die Zeile COMPOSE_FILE/);
    await advance(80_000);
    expect(within(card).getByText('started with -f')).toBeVisible();
    // By now the page asks slowly, and still notices it.
    state.multicast = on;
    await advance(30_000);
    await waitFor(() => expectSwitch(card, 'on'));
    expect(within(card).queryByText('started with -f')).toBeNull();
    expect(within(card).queryByText(/nicht eingeschaltet/)).toBeNull();
  });

  it('drops a calm refusal once the updater is ready again', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, switch: busy };
        return problem(409, 'companion_switching');
      },
    });
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    const calm = /wird oder wurde gerade umgeschaltet/;
    expect(await within(card).findByText(calm)).toBeVisible();
    await advance(10_000);
    expect(within(card).getByText(calm)).toBeVisible();
    state.multicast = off;
    await advance(5_000);
    await waitFor(() => expectSwitch(card, 'off'));
    expect(within(card).queryByText(calm)).toBeNull();
  });

  it('says in the status line that it already is as wanted', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = on;
        return problem(422, 'already_on');
      },
    });
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    expect(
      await screen.findByText('Der Multicast-Begleiter ist schon eingeschaltet.'),
    ).toBeVisible();
    await waitFor(() => expectSwitch(card, 'on'));
    expect(within(card).queryByRole('alert')).toBeNull();
  });

  it('takes an answer that never comes for lost after 90 s, and can be asked again', async () => {
    const { state, calls, fetchMock } = server(
      { ...off, order: earlier },
      { 'POST /admin/live/multicast/enable': () => new Promise<Response>(() => undefined) },
    );
    // Like the real one: a request that is given up fails.
    const answers = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((input) =>
      Promise.race([
        answers(input),
        new Promise<Response>((_, reject) => {
          input.signal.addEventListener('abort', () =>
            reject(new DOMException('Aborted', 'AbortError')),
          );
        }),
      ]),
    );
    const user = setup();
    const card = await openCard(user);
    await press(user, card, 'Einschalten');
    await advance(85_000);
    expect(within(card).getByText(/^Updater prüft …/)).toBeVisible();
    expect(within(card).queryByText(LOST)).toBeNull();
    await advance(10_000);
    expect(within(card).queryByText(/^Updater prüft …/)).toBeNull();
    expect(within(card).getByText(LOST)).toBeVisible();
    expect(
      within(card).getByText('Slouchcat meldet keinen neuen Auftrag. Versuche es noch einmal.'),
    ).toBeVisible();
    expectSwitch(card, 'off');
    expect(posts(calls)).toHaveLength(1);
    // What changes elsewhere shows again.
    state.multicast = on;
    await advance(5_000);
    expectSwitch(card, 'on');
  });

  const GAPS = [
    ['is busy', busy],
    ['does not answer', { state: 'missing' }],
  ] as const;
  it.each(GAPS)(
    'keeps the result of an order while the updater %s after it, for a while',
    async (_name, updater) => {
      const { state } = server({ ...off, order: order('waiting', { startedAt: T2 }) });
      const card = await openCard(setup());
      expectSwitch(card, 'off', true);
      state.multicast = {
        ...off,
        configured: 'unknown',
        switch: updater,
        order: order('done', { startedAt: T2 }),
      };
      await advance(2_000);
      await waitFor(() => expectSwitch(card, 'on', true));
      expect(within(card).getByText('Läuft')).toBeVisible();
      expect(within(card).getByText(/^Der Updater ist noch beschäftigt\./)).toBeVisible();
      await advance(60_000);
      expectSwitch(card, 'on', true);
      expect(within(card).queryByText(/ntwortet nicht/)).toBeNull();
      // It lasts: now that is how it is.
      await advance(45_000);
      expectSwitch(card, 'off', true);
      expect(within(card).getByText('Antwortet nicht')).toBeVisible();
    },
  );

  it('does not move while the updater cannot say for a moment how it is set up', async () => {
    const { state } = server({ ...on, switch: busy });
    const card = await openCard(setup());
    expectSwitch(card, 'on', true);
    state.multicast = { ...off, configured: 'unknown', switch: busy };
    await advance(5_000);
    expectSwitch(card, 'on', true);
    expect(within(card).getByText('Läuft')).toBeVisible();
    state.multicast = on;
    await advance(5_000);
    expectSwitch(card, 'on');
  });

  it('asks slowly without an order, and not at all while the page is out of sight', async () => {
    const { calls } = server(on);
    await openCard(setup());
    const before = getsOf(calls);
    await advance(31_000);
    expect(getsOf(calls)).toBe(before + 1);
    const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    try {
      await advance(120_000);
      expect(getsOf(calls)).toBe(before + 1);
    } finally {
      hidden.mockRestore();
    }
  });

  it('warns in general before switching off until the number of sources is there', async () => {
    server(on, {
      'GET /admin/live/grants': () => problem(500, 'internal'),
    });
    const user = setup();
    const card = await openCard(user);
    await user.click(await findSwitch(card));
    const confirm = await screen.findByRole('alertdialog');
    expect(
      within(confirm).getByText(
        /ab\. Quellen mit Multicast-Kanälen empfangen danach nichts mehr\.$/,
      ),
    ).toBeVisible();
  });
});

describe('where a source needs the companion', () => {
  it('starts from the question in the dialog without a second one, and returns to the source', async () => {
    const { state, calls } = server(off, {
      'POST /admin/live/multicast/enable': () => json(order('preparing'), 202),
    });
    state.sources = [{ ...source, state: 'idle', problem: undefined }];
    state.proposals = [proposal];
    renderApp('/admin/tv?tab=quellen');
    const user = setup();
    const open = await screen.findByRole('button', {
      name: 'Freigabe für Kabel Multicast ansehen',
    });
    await user.click(open);
    const dialog = await screen.findByRole('dialog', {
      name: 'Netzwerkfreigabe für Kabel Multicast',
    });
    expect(
      await within(dialog).findByText('Diese Quelle braucht den Multicast-Begleiter'),
    ).toBeVisible();
    expect(
      within(dialog).getByText(
        'Ihre Kanäle kommen per Multicast. Der Begleiter empfängt sie im Netz deines Rechners. Slouchcat startet dafür kurz neu. Laufende Wiedergaben brechen ab. Die Freigabe kannst du danach erteilen.',
      ),
    ).toBeVisible();
    state.multicast = { ...off, order: order('starting') };
    await user.click(within(dialog).getByRole('button', { name: 'Begleiter einschalten' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(posts(calls)).toHaveLength(1);
    const title = await screen.findByText('Der Multicast-Begleiter wird eingeschaltet');
    await waitFor(() => expect(title.closest('[tabindex="-1"]')).toHaveFocus());

    state.multicast = { ...on, order: order('done') };
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(await screen.findByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    await waitFor(() => expect(open).toHaveFocus());
  });

  it('keeps the reason in the dialog when the updater refuses', async () => {
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () => {
        state.multicast = { ...off, switch: refuses };
        return problem(422, 'compose_file_not_in_env', { detail: 'drift' });
      },
    });
    state.sources = [{ ...source, state: 'idle', problem: undefined }];
    state.proposals = [proposal];
    renderApp('/admin/tv?tab=quellen');
    const user = setup();
    await user.click(
      await screen.findByRole('button', { name: 'Freigabe für Kabel Multicast ansehen' }),
    );
    const dialog = await screen.findByRole('dialog');
    await user.click(await within(dialog).findByRole('button', { name: 'Begleiter einschalten' }));
    const alert = await within(dialog).findByRole('alert');
    expect(within(alert).getByText('drift')).toBeVisible();
    expect(within(alert).getByRole('button', { name: 'Schritte von Hand' })).toBeVisible();
    expect(within(dialog).getByRole('button', { name: 'Freigeben' })).toBeVisible();
    // The updater refuses from now on: the button goes, and the focus stays in the dialog.
    await waitFor(() =>
      expect(within(dialog).queryByRole('button', { name: /einschalten|prüft/ })).toBeNull(),
    );
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
  });

  it('shows a refusal of the dialog only there, and in the status line once it is closed', async () => {
    let refuse = () => undefined as void;
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () =>
        new Promise<Response>((resolve) => {
          refuse = () => resolve(problem(422, 'deploy_files', { detail: 'no network' }));
        }),
    });
    state.sources = [source];
    state.proposals = [proposal];
    renderApp('/admin/tv?tab=quellen');
    const user = setup();
    const open = await screen.findByRole('button', {
      name: 'Freigabe für Kabel Multicast ansehen',
    });
    await user.click(open);
    const dialog = await screen.findByRole('dialog');
    await user.click(await within(dialog).findByRole('button', { name: 'Begleiter einschalten' }));
    refuse();
    expect(await within(dialog).findByText('no network')).toBeVisible();
    expect(screen.getAllByText('no network')).toHaveLength(1);

    await user.click(within(dialog).getByRole('button', { name: 'Begleiter einschalten' }));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    refuse();
    expect(
      await screen.findByText(
        'Der Updater hat den Multicast-Begleiter nicht eingeschaltet: compose.multicast.yaml oder der Ordner multicast liess sich nicht bereitstellen.',
      ),
    ).toBeVisible();
    expect(screen.queryByText('no network')).toBeNull();
  });

  it('says in the status line of a closed dialog how it stands after a lost answer', async () => {
    let lose = () => undefined as void;
    const { state } = server(off, {
      'POST /admin/live/multicast/enable': () =>
        new Promise<Response>((_resolve, reject) => {
          lose = () => reject(new TypeError('Failed to fetch'));
        }),
    });
    state.sources = [source];
    state.proposals = [proposal];
    renderApp('/admin/tv?tab=quellen');
    const user = setup();
    await user.click(
      await screen.findByRole('button', { name: 'Freigabe für Kabel Multicast ansehen' }),
    );
    const dialog = await screen.findByRole('dialog');
    await user.click(await within(dialog).findByRole('button', { name: 'Begleiter einschalten' }));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    state.multicast = null;
    lose();
    expect(
      await screen.findByText(/^Keine Antwort auf den Auftrag: .* Die Seite fragt weiter/),
    ).toBeVisible();
    state.multicast = off;
    await advance(5_000);
    expect(
      await screen.findByText(
        'Keine Antwort auf den Auftrag: Slouchcat meldet keinen neuen Auftrag. Versuche es noch einmal.',
      ),
    ).toBeVisible();
    expect(screen.queryByText(/Die Seite fragt weiter/)).toBeNull();
  });

  it('asks from the problem line of a source, and leads to the card without an updater', async () => {
    const { state } = server(off);
    state.sources = [source];
    renderApp('/admin/tv?tab=quellen');
    const user = setup();
    expect(await screen.findByText('Kabel Multicast: Multicast-Begleiter fehlt')).toBeVisible();
    await user.click(await screen.findByRole('button', { name: 'Begleiter einschalten' }));
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Multicast-Begleiter einschalten?',
    });
    await user.click(within(confirm).getByRole('button', { name: 'Abbrechen' }));

    state.multicast = { ...off, configured: 'unknown', switch: { state: 'missing' } };
    window.dispatchEvent(new Event('visibilitychange'));
    await user.click(await screen.findByRole('button', { name: 'Begleiter ansehen' }));
    const toggle = await screen.findByRole('button', { name: 'Multicast-Begleiter' });
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    // On the locked switch, which names the reason.
    const control = screen.getByRole('switch', { name: 'Multicast-Begleiter' });
    await waitFor(() => expect(control).toHaveFocus());
    expect(control).toHaveAccessibleDescription(/Ohne den Updater richtest du ihn von Hand ein/);
  });

  it('asks in «Freigaben» while groups are granted, by the same rule', async () => {
    const { state } = server(off);
    state.grants = [grant(1, 7)];
    renderApp('/admin/tv?tab=einstellungen');
    const panel = await screen.findByRole('region', { name: 'Netzwerkfreigaben' });
    expect(
      await within(panel).findByText('Freigegebene Kanäle brauchen den Multicast-Begleiter'),
    ).toBeVisible();
    await setup().click(within(panel).getByRole('button', { name: 'Begleiter einschalten' }));
    expect(
      await screen.findByRole('alertdialog', { name: 'Multicast-Begleiter einschalten?' }),
    ).toBeVisible();
  });

  it('offers the button in the problems of «Übersicht»', async () => {
    const status: LiveStatus = {
      sources: [],
      viewers: [],
      warm: [],
      openGrants: 0,
      problems: [
        { kind: 'companion_missing', sourceId: 7, channels: 1, since: '2026-12-22T08:00:00Z' },
      ],
    };
    server(off, {
      'GET /admin/live/status': () => json(status),
      'POST /admin/live/multicast/enable': () => problem(422, 'env_drift', { detail: 'drift' }),
    });
    renderApp('/admin/tv');
    const user = setup();
    const table = await screen.findByRole('table', { name: 'Probleme' });
    expect(within(table).getByText('Der Multicast-Begleiter ist aus.')).toBeVisible();
    await user.click(within(table).getByRole('button', { name: 'Begleiter einschalten' }));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));
    expect(within(await screen.findByRole('alert')).getByText('drift')).toBeVisible();
  });
});
