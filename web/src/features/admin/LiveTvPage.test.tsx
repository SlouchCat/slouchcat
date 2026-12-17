import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveAdminChannel, LiveAdminGroup, LiveSettings, LiveSource } from './livetv/queries';

/** An answer of `searchLiveAdminChannels` with every channel on one page. */
const searchPage = (list: readonly unknown[]) =>
  json({ total: list.length, matching: list.length, channels: list });

// /admin/tv (concept 31, 11.6): the tabs «Quellen», «Sender» and «Einstellungen» in `?tab=`; the
// TV sources with kind, origin, channels, reception slots, state and problem class, «Quelle
// hinzufügen» with name and address, editing with an empty address that keeps the stored one,
// removing after a confirmation. The server checks the address; its refusal stands at the field.

const sources: LiveSource[] = [
  {
    id: 1,
    kind: 'stream',
    name: 'SRF 1',
    origin: 'https://stream.example',
    channelId: 11,
    state: 'receiving',
    createdAt: '2026-12-10T10:00:00Z',
    slots: 1,
    slotsInUse: 1,
    lockSeconds: 0,
    channelCount: 1,
    onlyAtHome: false,
    userAgent: 'Slouchcat/1.59.0',
  },
  {
    id: 2,
    kind: 'stream',
    name: 'Arte',
    origin: 'http://tv.example:8080',
    channelId: 12,
    state: 'disturbed',
    problem: 'auth_rejected',
    createdAt: '2026-12-10T11:00:00Z',
    slots: 1,
    slotsInUse: 0,
    lockSeconds: 0,
    channelCount: 1,
    onlyAtHome: false,
    userAgent: 'Slouchcat/1.59.0',
  },
];

const channel = (overrides: Partial<LiveAdminChannel> = {}): LiveAdminChannel => ({
  id: 11,
  sourceId: 1,
  addedAt: '2026-12-01T08:00:00Z',
  logo: 'none',
  sourceName: 'SRF 1',
  name: 'SRF 1',
  number: 1,
  groupIds: [],
  enabled: true,
  groupHidden: false,
  keepWarm: false,
  epgMode: 'none',
  generationsPerHour: 0,
  entriesWithoutIdr: 0,
  ...overrides,
});

const channels: LiveAdminChannel[] = [
  channel({ groupIds: [4] }),
  channel({ id: 12, sourceId: 2, sourceName: 'Arte', name: 'Arte', number: 2, enabled: false }),
  channel({
    id: 13,
    sourceId: 2,
    sourceName: 'Arte HD',
    name: 'Arte HD',
    number: 3,
    enabled: false,
    unplayable: 'drm',
  }),
];

const groups: LiveAdminGroup[] = [
  { id: 4, name: 'Schweiz', channelCount: 1, hidden: false, recreatedBy: 0 },
  { id: 5, name: 'Sport', channelCount: 0, hidden: false, recreatedBy: 0 },
];

const settings: LiveSettings = {
  lingerSeconds: 60,
  maxWarm: 8,
  maxConversions: 4,
  homeNetworks: [],
  zapping: 'both',
  pauseMinutes: 30,
  pauseBudgetGb: 10,
  pauseStore: { dir: '/cache/live-pause', state: 'ok', usedBytes: 0, freeBytes: 0, active: 0 },
};

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources }),
  'POST /admin/live/channels/search': () => searchPage(channels),
  'GET /admin/live/settings': () => json(settings),
  'GET /admin/live/groups': () => json({ groups }),
  'POST /admin/live/sources/probe': () => json({ kind: 'stream' }),
  'GET /admin/live/status': () =>
    json({ sources: [], viewers: [], warm: [], openGrants: 0, problems: [] }),
  ...extra,
});

describe('admin live TV (concept 31 package 1)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('lists the sources with kind, origin, slots, state and problem, never an address', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=quellen');
    expect(await screen.findByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    expect(screen.getByRole('tab', { name: 'Quellen' })).toHaveAttribute('aria-selected', 'true');
    const table = await screen.findByRole('table', { name: 'Quellen' });
    const row = within(table).getByRole('rowheader', { name: 'Arte' }).closest('tr')!;
    expect(
      within(row)
        .getAllByRole('cell')
        .map((cell) => cell.textContent),
    ).toEqual([
      'Streamhttp://tv.example:8080',
      '1 Sender',
      '–',
      '0 von 1 belegt',
      'GestörtAnmeldung abgelehnt',
      'BearbeitenEntfernen',
    ]);
    const first = within(table).getByRole('rowheader', { name: 'SRF 1' }).closest('tr')!;
    expect(within(first).getByText('Empfängt')).toBeVisible();
    expect(within(first).getByText('1 von 1 belegt')).toBeVisible();
  });

  it('names a list from a file by its kind, without an origin', async () => {
    mockApi(
      routes({
        'GET /admin/live/sources': () =>
          json({
            sources: [
              {
                ...sources[0],
                id: 5,
                kind: 'list',
                name: 'Meine Liste',
                origin: '',
                channelId: undefined,
                state: 'idle',
                channelCount: 248,
                slotsInUse: 0,
              },
            ],
          }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const table = await screen.findByRole('table', { name: 'Quellen' });
    const row = within(table).getByRole('rowheader', { name: 'Meine Liste' }).closest('tr')!;
    // The kind, and «Senderliste» leads into the channel list of the source (package 14.5).
    expect(within(row).getAllByText('Senderliste')).toHaveLength(2);
    expect(within(row).getByRole('link', { name: 'Senderliste von Meine Liste' })).toHaveAttribute(
      'href',
      '/admin/tv/sources/5',
    );
    expect(within(row).getByText('Aus einer Datei')).toBeVisible();
    expect(within(row).getByText('248 Sender')).toBeVisible();
  });

  it('keeps the tab in the address: «Sender» lists every channel by number', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    expect(await screen.findByRole('tab', { name: 'Sender' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    const table = await screen.findByRole('table', { name: 'Sender' });
    expect(screen.getByText('3 Sender')).toBeVisible();
    const arte = within(table)
      .getByRole('rowheader', { name: /^Arte HD/ })
      .closest('tr')!;
    expect(within(arte).getByText('Nicht abspielbar')).toBeVisible();
    const srf = within(table).getByRole('rowheader', { name: 'SRF 1' }).closest('tr')!;
    expect(within(srf).getByText('Schweiz')).toBeVisible();
    expect(within(srf).getByRole('switch', { name: 'SRF 1 eingeschaltet' })).toBeChecked();
    expect(within(srf).getByRole('switch', { name: 'SRF 1 bereithalten' })).not.toBeChecked();
  });

  it('switches a channel off and keeps another warm, each at once', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels/*': (call) =>
          json({ ...channels[0], ...(call.body as object) }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('switch', { name: 'SRF 1 eingeschaltet' }));
    expect(await screen.findByText('SRF 1 ist ausgeschaltet.')).toBeInTheDocument();
    await user.click(screen.getByRole('switch', { name: 'Arte bereithalten' }));
    expect(await screen.findByText('Arte wird bereitgehalten.')).toBeInTheDocument();
    expect(
      calls.filter((call) => call.method === 'PATCH').map((call) => [call.path, call.body]),
    ).toEqual([
      ['/admin/live/channels/11', { enabled: false }],
      ['/admin/live/channels/12', { keepWarm: true }],
    ]);
  });

  it('says why keeping warm is refused', async () => {
    mockApi(
      routes({
        'PATCH /admin/live/channels/12': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'keepWarm', code: 'too_many' }],
          }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('switch', { name: 'Arte bereithalten' }));
    expect(
      await screen.findByText(
        'Bereithalten geht je Zugang nur für so viele Sender, wie er Empfangsplätze hat, weniger einen.',
      ),
    ).toBeVisible();
  });

  it('switches the selected channels together', async () => {
    const { calls } = mockApi(routes({ 'PATCH /admin/live/channels': () => json({ updated: 2 }) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Arte auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Arte HD auswählen' }));
    expect(screen.getByText('2 ausgewählt')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Einschalten' }));
    expect(await screen.findByText('2 Sender geändert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      ids: [12, 13],
      enabled: true,
    });
    await waitFor(() => expect(screen.queryByText('2 ausgewählt')).toBeNull());
  });

  it('names «Gruppe ausgeblendet» at a channel whose groups are all hidden', async () => {
    mockApi(
      routes({
        'POST /admin/live/channels/search': () =>
          searchPage([channel({ groupIds: [4], groupHidden: true })]),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const table = await screen.findByRole('table', { name: 'Sender' });
    const srf = within(table)
      .getByRole('rowheader', { name: /^SRF 1/ })
      .closest('tr')!;
    expect(within(srf).getByText('Gruppe ausgeblendet')).toBeVisible();
    // Its own switch stays as it is.
    expect(within(srf).getByRole('switch', { name: 'SRF 1 eingeschaltet' })).toBeChecked();
  });

  it('searches and narrows the channels on the server', async () => {
    const { calls } = mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await screen.findByRole('table', { name: 'Sender' });
    await user.type(screen.getByRole('textbox', { name: /^Suchen/ }), 'arte');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Zeigen' }), [
      'Nicht abspielbar',
    ]);
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.method === 'POST' &&
            call.path === '/admin/live/channels/search' &&
            JSON.stringify((call.body as { filter?: unknown }).filter) ===
              JSON.stringify({ q: 'arte', states: ['unplayable'] }),
        ),
      ).toBe(true),
    );
  });

  it('edits name, number and groups of a channel; a taken number stays at its field', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels/11': () => {
          tries += 1;
          // The server of package 3 answers `validation_failed` with the field code `taken`.
          return tries === 1
            ? problem(422, 'validation_failed', { errors: [{ field: 'number', code: 'taken' }] })
            : json({ ...channels[0], ownName: 'SRF eins', name: 'SRF eins', number: 7 });
        },
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'SRF 1 bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'SRF 1 bearbeiten' });
    expect(within(dialog).getByText('Leer: der Name aus der Quelle, «SRF 1».')).toBeVisible();
    await user.type(within(dialog).getByRole('textbox', { name: /^Eigener Name/ }), 'SRF eins');
    const number = within(dialog).getByRole('textbox', { name: /^Nummer/ });
    await user.clear(number);
    await user.type(number, '2');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(
      await within(dialog).findByText('Diese Nummer hat schon ein anderer Sender.'),
    ).toBeVisible();
    await user.clear(number);
    await user.type(number, '7');
    // The groups are a choice of several, in the order of the administration.
    const choice = within(dialog).getByRole('group', { name: /^Gruppen/ });
    expect(
      within(choice)
        .getAllByRole('checkbox')
        .map((box) => box.closest('label')?.textContent),
    ).toEqual(['Schweiz', 'Sport']);
    expect(within(choice).getByRole('checkbox', { name: 'Schweiz' })).toBeChecked();
    await user.click(within(choice).getByRole('checkbox', { name: 'Schweiz' }));
    await user.click(within(choice).getByRole('checkbox', { name: 'Sport' }));
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('SRF eins ist gespeichert.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'PATCH').at(-1)?.body).toEqual({
      name: 'SRF eins',
      number: 7,
      groupIds: [5],
    });
  });

  it('sends no groups when they are unchanged', async () => {
    const { calls } = mockApi(
      routes({ 'PATCH /admin/live/channels/11': () => json({ ...channels[0], number: 8 }) }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'SRF 1 bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'SRF 1 bearbeiten' });
    const number = within(dialog).getByRole('textbox', { name: /^Nummer/ });
    await user.clear(number);
    await user.type(number, '8');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await screen.findByText('SRF 1 ist gespeichert.');
    expect(calls.filter((call) => call.method === 'PATCH').at(-1)?.body).toEqual({ number: 8 });
  });

  it('puts the selected channels into a group and takes them out of one', async () => {
    const { calls } = mockApi(routes({ 'PATCH /admin/live/channels': () => json({ updated: 2 }) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Arte auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Arte HD auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Zu Gruppe hinzufügen …' }));
    let dialog = await screen.findByRole('dialog', {
      name: '2 Sender zu einer Gruppe hinzufügen',
    });
    await user.selectOptions(within(dialog).getByRole('combobox', { name: 'Gruppe' }), ['Sport']);
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(await screen.findByText('2 Sender geändert.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'PATCH').at(-1)?.body).toEqual({
      ids: [12, 13],
      addGroupId: 5,
    });

    await user.click(screen.getByRole('checkbox', { name: 'SRF 1 auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Aus Gruppe entfernen …' }));
    dialog = await screen.findByRole('dialog', { name: '1 Sender aus einer Gruppe entfernen' });
    await user.click(within(dialog).getByRole('button', { name: 'Entfernen' }));
    await waitFor(() =>
      expect(calls.filter((call) => call.method === 'PATCH').at(-1)?.body).toEqual({
        ids: [11],
        removeGroupId: 4,
      }),
    );
  });

  it('names the groups of a channel in its row', async () => {
    mockApi(
      routes({
        'POST /admin/live/channels/search': () =>
          searchPage([channel({ groupIds: [5, 4] }), channels[1]]),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const table = await screen.findByRole('table', { name: 'Sender' });
    const srf = within(table).getByRole('rowheader', { name: 'SRF 1' }).closest('tr')!;
    expect(within(srf).getByText('Sport, Schweiz')).toBeVisible();
    const arte = within(table).getByRole('rowheader', { name: 'Arte' }).closest('tr')!;
    expect(within(arte).getByText('–')).toBeVisible();
  });

  it('saves run-on and the limit of channels without viewers', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/settings': (call) => json({ ...settings, ...(call.body as object) }),
      }),
    );
    const { router } = renderApp('/admin/tv?tab=einstellungen');
    const user = userEvent.setup();
    const linger = await screen.findByRole('textbox', { name: 'Nachlauf in Sekunden' });
    expect(linger).toHaveValue('60');
    await user.clear(linger);
    await user.type(linger, '400');
    expect(await screen.findByText('Eine ganze Zahl von 0 bis 300.')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
    await user.clear(linger);
    await user.type(linger, '120');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ lingerSeconds: 120 });

    await user.click(screen.getByRole('tab', { name: 'Übersicht' }));
    expect(await screen.findByText('Keine Probleme.')).toBeVisible();
    // The default tab drops the parameter: the page's plain address stays the default.
    await waitFor(() => expect(router.state.location.search).toEqual({}));
  });

  it('saves the limit of conversions for the browser (20.2)', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/settings': (call) => json({ ...settings, ...(call.body as object) }),
      }),
    );
    renderApp('/admin/tv?tab=einstellungen');
    const user = userEvent.setup();
    const conversions = await screen.findByRole('textbox', {
      name: 'Umwandlungen für den Browser, höchstens',
    });
    expect(conversions).toHaveValue('4');
    await user.clear(conversions);
    await user.type(conversions, '17');
    expect(await screen.findByText('Eine ganze Zahl von 0 bis 16.')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
    await user.clear(conversions);
    await user.type(conversions, '0');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ maxConversions: 0 });
    // The field shows what the server returned.
    expect(conversions).toHaveValue('0');
  });

  describe('«Schnelles Zappen» in «Einstellungen» (owner, 15.12.2026)', () => {
    const levels = [
      ['off', 'Aus'],
      ['next', 'Nur nächster Sender der Liste'],
      ['direction', 'Nächster Sender in Zapprichtung'],
      ['both', 'Nächster und vorheriger Sender'],
    ] as const;

    it('shows the stored level first in «Empfang ohne Zuschauer», with its help', async () => {
      mockApi(routes({ 'GET /admin/live/settings': () => json({ ...settings, zapping: 'next' }) }));
      renderApp('/admin/tv?tab=einstellungen');
      const select = await screen.findByRole('combobox', { name: 'Schnelles Zappen' });
      expect(select).toHaveValue('next');
      expect(
        within(select)
          .getAllByRole('option')
          .map((option) => option.textContent),
      ).toEqual(levels.map(([, label]) => label));
      expect(screen.getByRole('group', { name: 'Schnelles Zappen' })).toHaveAccessibleDescription(
        /^Diese Nachbarn des laufenden Senders empfängt der Server im Voraus/,
      );
      // The first row of the card, before «Nachlauf».
      const rows = screen
        .getAllByRole('group')
        .map((group) => group.getAttribute('aria-labelledby'))
        .map((id) => (id ? document.getElementById(id)?.textContent : null))
        .filter(Boolean);
      expect(rows.indexOf('Schnelles Zappen')).toBe(rows.indexOf('Nachlauf in Sekunden') - 1);
    });

    it.each(levels)('saves the level %s alone', async (level, label) => {
      // Each level is chosen from another stored one.
      const stored = level === 'both' ? 'off' : 'both';
      const { calls } = mockApi(
        routes({
          'GET /admin/live/settings': () => json({ ...settings, zapping: stored }),
          'PATCH /admin/live/settings': (call) => json({ ...settings, ...(call.body as object) }),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const select = await screen.findByRole('combobox', { name: 'Schnelles Zappen' });
      expect(select).toHaveValue(stored);
      await user.selectOptions(select, label);
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
      expect(calls.filter((call) => call.method === 'PATCH').map((call) => call.body)).toEqual([
        { zapping: level },
      ]);
      expect(select).toHaveValue(level);
    });

    it('sends no zapping when it is unchanged, and «Verwerfen» restores it', async () => {
      const { calls } = mockApi(
        routes({
          'GET /admin/live/settings': () => json({ ...settings, zapping: 'direction' }),
          'PATCH /admin/live/settings': (call) =>
            json({ ...settings, zapping: 'direction', ...(call.body as object) }),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const select = await screen.findByRole('combobox', { name: 'Schnelles Zappen' });
      await user.selectOptions(select, 'Aus');
      expect(select).toHaveValue('off');
      await user.click(screen.getByRole('button', { name: 'Verwerfen' }));
      expect(select).toHaveValue('direction');
      // Chosen and chosen back: nothing is dirty.
      await user.selectOptions(select, 'Aus');
      await user.selectOptions(select, 'Nächster Sender in Zapprichtung');
      expect(screen.queryByRole('button', { name: 'Verwerfen' })).toBeNull();
      const linger = screen.getByRole('textbox', { name: 'Nachlauf in Sekunden' });
      await user.clear(linger);
      await user.type(linger, '90');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
      expect(calls.filter((call) => call.method === 'PATCH').map((call) => call.body)).toEqual([
        { lingerSeconds: 90 },
      ]);
    });

    it('shows a refusal of the level at its field until it changes', async () => {
      mockApi(
        routes({
          'PATCH /admin/live/settings': () =>
            problem(422, 'validation_failed', {
              errors: [{ field: 'zapping', code: 'invalid_value' }],
            }),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const select = await screen.findByRole('combobox', { name: 'Schnelles Zappen' });
      await user.selectOptions(select, 'Aus');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      const row = screen.getByRole('group', { name: 'Schnelles Zappen' });
      const refusal = 'Bitte prüfe die markierten Felder.';
      expect(await within(row).findByText(refusal)).toBeVisible();
      // At the field, not as a notice below the save bar.
      expect(screen.getAllByText(refusal)).toHaveLength(1);
      expect(select).toHaveValue('off');
      await user.selectOptions(select, 'Nur nächster Sender der Liste');
      await waitFor(() => expect(within(row).queryByText(refusal)).toBeNull());
    });
  });

  describe('«Pause» in «Einstellungen» (package 11)', () => {
    /** Opens the folded band «Pause». */
    const openPause = async (user: ReturnType<typeof userEvent.setup>) => {
      const band = await screen.findByRole('button', { name: 'Pause' });
      expect(band).toHaveAttribute('aria-expanded', 'false');
      await user.click(band);
      expect(band).toHaveAttribute('aria-expanded', 'true');
    };

    it('saves the longest pause and the storage, refuses a value out of range at its field', async () => {
      const { calls } = mockApi(
        routes({
          'GET /admin/live/settings': () =>
            json({
              ...settings,
              pauseStore: {
                dir: '/cache/live-pause',
                state: 'ok',
                usedBytes: 2_500_000_000,
                freeBytes: 40_000_000_000,
                active: 2,
              },
            }),
          'PATCH /admin/live/settings': (call) => json({ ...settings, ...(call.body as object) }),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      await openPause(user);
      const minutes = screen.getByRole('textbox', { name: 'Höchstdauer der Pause in Minuten' });
      const budget = screen.getByRole('textbox', { name: 'Speicher für Pausen in GB' });
      expect(minutes).toHaveValue('30');
      expect(budget).toHaveValue('10');
      // Read-only: the folder from the environment, the state, the use and the running pauses.
      expect(screen.getByText('/cache/live-pause')).toBeVisible();
      expect(screen.getAllByText('In Ordnung').length).toBeGreaterThan(0);
      expect(screen.getByText('2,5 GB belegt, 40 GB frei')).toBeVisible();
      expect(screen.getByText('Laufende Pausen')).toBeVisible();

      await user.clear(minutes);
      await user.type(minutes, '241');
      await user.clear(budget);
      await user.type(budget, '0');
      expect(await screen.findByText('Eine ganze Zahl von 0 bis 240.')).toBeVisible();
      expect(screen.getByText('Eine ganze Zahl von 1 bis 2000.')).toBeVisible();
      expect(minutes).toHaveAttribute('aria-invalid', 'true');
      expect(budget).toHaveAttribute('aria-invalid', 'true');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(calls.some((call) => call.method === 'PATCH')).toBe(false);

      await user.clear(minutes);
      await user.type(minutes, '0');
      await user.clear(budget);
      await user.type(budget, '50');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
      expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
        pauseMinutes: 0,
        pauseBudgetGb: 50,
      });
    });

    it('says what to do with a folder that is not usable, in the band as well', async () => {
      mockApi(
        routes({
          'GET /admin/live/settings': () =>
            json({
              ...settings,
              pauseStore: { dir: 'cache', state: 'unusable', usedBytes: 0, active: 0 },
            }),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      // The band names the state while folded.
      expect(await screen.findByRole('button', { name: 'Pause' })).toHaveAccessibleDescription(
        'Nicht brauchbar',
      );
      await openPause(user);
      expect(screen.getByText(/Prüfe den Ordner in compose/)).toBeVisible();
      // Without free bytes only the use.
      expect(screen.getByText('0 Byte belegt')).toBeVisible();
    });
  });

  describe('«Empfangsplätze» in «Einstellungen» (owner, 15.12.2026)', () => {
    const guide: LiveSource = {
      id: 3,
      kind: 'guide',
      name: 'Programm',
      origin: 'https://epg.example',
      state: 'receiving',
      createdAt: '2026-12-10T12:00:00Z',
      slots: 0,
      slotsInUse: 0,
      lockSeconds: 0,
      channelCount: 0,
      onlyAtHome: false,
      userAgent: 'Slouchcat/1.59.0',
    };
    const patches = (calls: { method: string; path: string; body?: unknown }[]) =>
      calls
        .filter((call) => call.method === 'PATCH')
        .map((call) => ({ path: call.path, body: call.body }));

    it('shows a row per source with its use; a programme source has no slots', async () => {
      mockApi(routes({ 'GET /admin/live/sources': () => json({ sources: [...sources, guide] }) }));
      renderApp('/admin/tv?tab=einstellungen');
      const srf = await screen.findByRole('textbox', { name: 'Plätze von SRF 1' });
      expect(srf).toHaveValue('1');
      expect(screen.getByRole('textbox', { name: 'Plätze von Arte' })).toHaveValue('1');
      expect(screen.queryByRole('textbox', { name: 'Plätze von Programm' })).toBeNull();
      const row = screen.getByRole('group', { name: 'SRF 1' });
      expect(row).toHaveAccessibleDescription('1 von 1 belegt');
      expect(screen.getByRole('group', { name: 'Arte' })).toHaveAccessibleDescription(
        '0 von 1 belegt',
      );
      // The card comes first and tells the three limits apart.
      const headings = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent);
      expect(headings[0]).toBe('Empfangsplätze');
      expect(
        screen.getByText(/^Empfangsplätze: so viele Sender empfängt der Server/),
      ).toBeVisible();
    });

    it('says so without a source and points to «Quellen»', async () => {
      mockApi(routes({ 'GET /admin/live/sources': () => json({ sources: [guide] }) }));
      renderApp('/admin/tv?tab=einstellungen');
      expect(
        await screen.findByText(
          'Keine Quelle mit Empfangsplätzen. Quellen fügst du unter «Quellen» hinzu.',
        ),
      ).toBeVisible();
      expect(screen.queryByRole('textbox', { name: /^Plätze von/ })).toBeNull();
    });

    it('refuses a value out of range and sends nothing', async () => {
      const { calls } = mockApi(routes());
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const arte = await screen.findByRole('textbox', { name: 'Plätze von Arte' });
      await user.clear(arte);
      await user.type(arte, '65');
      expect(await screen.findByText('Eine ganze Zahl von 1 bis 64.')).toBeVisible();
      expect(arte).toHaveAttribute('aria-invalid', 'true');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      await user.clear(arte);
      await user.type(arte, '0');
      expect(await screen.findByText('Eine ganze Zahl von 1 bis 64.')).toBeVisible();
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(patches(calls)).toEqual([]);
    });

    it('saves the settings and the changed slots with one «Speichern»', async () => {
      const { calls } = mockApi(
        routes({
          'PATCH /admin/live/settings': (call) => json({ ...settings, ...(call.body as object) }),
          'PATCH /admin/live/sources/2': () => json({ ...sources[1]!, slots: 3 }),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const arte = await screen.findByRole('textbox', { name: 'Plätze von Arte' });
      await user.clear(arte);
      await user.type(arte, '3');
      const linger = screen.getByRole('textbox', { name: 'Nachlauf in Sekunden' });
      await user.clear(linger);
      await user.type(linger, '120');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
      // Only what changed: «SRF 1» kept its value and sends nothing.
      expect(patches(calls)).toEqual(
        expect.arrayContaining([
          { path: '/admin/live/settings', body: { lingerSeconds: 120 } },
          { path: '/admin/live/sources/2', body: { slots: 3 } },
        ]),
      );
      expect(patches(calls)).toHaveLength(2);
      // Both queries are asked again after the save.
      await waitFor(() =>
        expect(
          calls.filter((call) => call.method === 'GET' && call.path === '/admin/live/sources'),
        ).toHaveLength(2),
      );
      expect(
        calls.filter((call) => call.method === 'GET' && call.path === '/admin/live/settings'),
      ).toHaveLength(2);
    });

    it('sends slots alone when only they change; an emptied field goes back to the default', async () => {
      let own = [{ ...sources[0]!, slots: 2 }, sources[1]!];
      const { calls } = mockApi(
        routes({
          'GET /admin/live/sources': () => json({ sources: own }),
          'PATCH /admin/live/sources/1': () => {
            own = [{ ...own[0]!, slots: 1 }, own[1]!];
            return json(own[0]);
          },
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const srf = await screen.findByRole('textbox', { name: 'Plätze von SRF 1' });
      expect(srf).toHaveValue('2');
      await user.clear(srf);
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      expect(await screen.findByText('Die Einstellungen sind gespeichert.')).toBeInTheDocument();
      expect(patches(calls)).toEqual([{ path: '/admin/live/sources/1', body: { slots: 0 } }]);
      // The field shows what the server answered: the default of the kind.
      await waitFor(() => expect(srf).toHaveValue('1'));
    });

    it('keeps the others as the server answered when one source is refused', async () => {
      let stored = sources;
      const { calls } = mockApi(
        routes({
          'GET /admin/live/sources': () => json({ sources: stored }),
          'PATCH /admin/live/sources/1': () => {
            stored = [{ ...sources[0]!, slots: 4 }, sources[1]!];
            return json(stored[0]);
          },
          'PATCH /admin/live/sources/2': () => problem(404, 'not_found'),
        }),
      );
      renderApp('/admin/tv?tab=einstellungen');
      const user = userEvent.setup();
      const srf = await screen.findByRole('textbox', { name: 'Plätze von SRF 1' });
      const arte = screen.getByRole('textbox', { name: 'Plätze von Arte' });
      await user.clear(srf);
      await user.type(srf, '4');
      await user.clear(arte);
      await user.type(arte, '5');
      await user.click(screen.getByRole('button', { name: 'Speichern' }));
      // The refusal stands at its field; the typed value stays for another try.
      const arteRow = screen.getByRole('group', { name: 'Arte' });
      expect(await within(arteRow).findByText('Nicht gefunden.')).toBeVisible();
      expect(arte).toHaveAttribute('aria-invalid', 'true');
      expect(arte).toHaveValue('5');
      await waitFor(() =>
        expect(screen.getByRole('group', { name: 'SRF 1' })).toHaveAccessibleDescription(
          '1 von 4 belegt',
        ),
      );
      expect(srf).toHaveValue('4');
      expect(srf).not.toHaveAttribute('aria-invalid');
      expect(screen.queryByText('Die Einstellungen sind gespeichert.')).toBeNull();
      expect(patches(calls)).toHaveLength(2);
      // A new value takes the refusal away.
      await user.type(arte, '6');
      await waitFor(() => expect(within(arteRow).queryByText('Nicht gefunden.')).toBeNull());
      expect(arte).not.toHaveAttribute('aria-invalid');
    });
  });

  it('falls back to «Übersicht» for an unknown tab', async () => {
    mockApi(routes());
    const { router } = renderApp('/admin/tv?tab=gibts-nicht');
    expect(await screen.findByRole('tab', { name: 'Übersicht', selected: true })).toBeVisible();
    await waitFor(() => expect(router.state.location.search).toEqual({}));
  });

  it('shows the empty state without a source', async () => {
    mockApi(routes({ 'GET /admin/live/sources': () => json({ sources: [] }) }));
    renderApp('/admin/tv?tab=quellen');
    expect(await screen.findByText('Noch keine Quelle.')).toBeVisible();
    expect(screen.queryByRole('table', { name: 'Quellen' })).toBeNull();
  });

  it('adds a source; a local address is refused at the field', async () => {
    let refused = false;
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources': (call) => {
          const body = call.body as { address: string };
          if (body.address.includes('127.0.0.1')) {
            refused = true;
            return problem(422, 'validation_failed', {
              errors: [{ field: 'address', code: 'local_not_allowed' }],
            });
          }
          return json({ ...sources[0], id: 3, name: 'Neu', state: 'idle' }, 201);
        },
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Quelle hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Neu');
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    await user.type(address, 'http://127.0.0.1:9/x.ts');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(
      await within(dialog).findByText(
        'Diese Adresse ist nie freigebbar: der Server selbst, sein Docker-Netz oder Link-local.',
      ),
    ).toBeVisible();
    expect(refused).toBe(true);

    await user.clear(address);
    await user.type(address, 'https://stream.example/live.ts');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    // The dialog ends in the step «ist hinzugefügt»; «Schliessen» says it on the page.
    const done = await screen.findByRole('dialog', { name: '«Neu» ist hinzugefügt' });
    await user.click(within(done).getByRole('button', { name: 'Schliessen' }));
    expect(await screen.findByText('Neu ist hinzugefügt.')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    // A single address takes no choice of what comes in.
    expect(
      calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources').at(-1)
        ?.body,
    ).toEqual({
      name: 'Neu',
      address: 'https://stream.example/live.ts',
    });
  });

  it("leaves the address check to the server: its own texts, not the browser's", async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'address', code: 'scheme_not_supported' }],
          }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Quelle hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    expect(address).toHaveAttribute('type', 'text');
    expect(address).toHaveAttribute('inputmode', 'url');
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Eins');
    // Not a URL to the browser either: it reaches the server, whose text stands at the field.
    await user.type(address, 'rtsp tv eins');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(
      await within(dialog).findByText('Nur Adressen mit http, https, udp oder rtp sind möglich.'),
    ).toBeVisible();
    expect(
      calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources'),
    ).toHaveLength(1);
  });

  it('sends a source once while its save runs', async () => {
    let answer: (response: Response) => void = () => {};
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources': () =>
          new Promise<Response>((resolve) => {
            answer = resolve;
          }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Quelle hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Eins');
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    await user.type(address, 'https://203.0.113.10/eins.ts{Enter}');
    await waitFor(() =>
      expect(
        calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources'),
      ).toHaveLength(1),
    );
    // A second submit while the first save runs sends nothing (the pending button already blocks a
    // click and Enter; the dialog ignores a submit of the form itself).
    fireEvent.submit(address.closest('form')!);
    expect(
      calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources'),
    ).toHaveLength(1);
    answer(json({ ...sources[0], id: 3, name: 'Eins', state: 'idle' }, 201));
    expect(await screen.findByRole('dialog', { name: '«Eins» ist hinzugefügt' })).toBeVisible();
    expect(
      calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources'),
    ).toHaveLength(1);
  });

  it('edits a source: an empty address keeps the stored one', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/sources/1': () => json({ ...sources[0], name: 'SRF eins' }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'SRF 1 bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    const name = within(dialog).getByRole('textbox', { name: /^Name/ });
    expect(name).toHaveValue('SRF 1');
    expect(within(dialog).getByRole('textbox', { name: /^Adresse/ })).toHaveValue('');
    await user.clear(name);
    await user.type(name, 'SRF eins');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('SRF eins ist gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ name: 'SRF eins' });
  });

  it('removes a source after the confirmation', async () => {
    const { calls } = mockApi(
      routes({ 'DELETE /admin/live/sources/2': () => new Response(null, { status: 204 }) }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Arte entfernen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Arte entfernen?' });
    expect(calls.some((call) => call.method === 'DELETE')).toBe(false);
    await user.click(within(dialog).getByRole('button', { name: 'Entfernen' }));
    expect(await screen.findByText('Arte ist entfernt.')).toBeInTheDocument();
    expect(
      calls.some((call) => call.method === 'DELETE' && call.path === '/admin/live/sources/2'),
    ).toBe(true);
  });
});
