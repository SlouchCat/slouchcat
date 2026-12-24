import type { BrowseRoot, DirectoryListing } from '@slouchcat/api-client';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session, type Routes } from '@/test/api';
import type {
  LiveRecordingAccount,
  LiveRecordingActivity,
  LiveRecordingActivityEntry,
  LiveRecordingSettings,
  LiveStatus,
} from './queries';

// «Aufnahmen» in the TV administration (concept 32, 6.1, 8.1, 13.2 and 14.7; package 6 step B8;
// `#web/verwaltung…` of the Ergänzung): the folder chosen below a configured root (N-13) and
// stored at once, its state, the six checks and the warnings in plain text, the default quota and
// the quota per account saved together (only changed rows, errors at the row), «Physischer
// Speicher» and «Aktuelle Lage» without titles. DVR-015: the state «nicht festgelegt».

// Noon: the recordings below start within hours of now and are named «Heute», which they are not
// when the suite runs around midnight.
vi.setSystemTime(new Date(2026, 11, 10, 12));

const GIB = 2 ** 30;

// In the afternoon, so that the hour before and after it is «Heute» whenever the tests run.
const NOW = new Date(2026, 11, 21, 14, 10).getTime();
beforeEach(() => vi.setSystemTime(NOW));
afterEach(() => vi.useRealTimers());

const passed = (
  ['below_root', 'not_reserved', 'not_library', 'directory', 'empty_or_marked', 'writable'] as const
).map((check) => ({ check, result: 'passed' as const }));

const settingsOf = (patch: Partial<LiveRecordingSettings> = {}): LiveRecordingSettings => ({
  folder: {
    rootId: 'r1',
    rootPath: '/srv/medien',
    rel: 'Aufnahmen',
    path: '/srv/medien/Aufnahmen',
  },
  state: 'ok',
  checks: passed,
  warnings: [],
  freeBytes: 1100 * GIB,
  totalBytes: 2000 * GIB,
  quotaDefaultGb: 50,
  usedBytes: 92 * GIB,
  unknownFiles: 3,
  unknownBytes: 1.2 * GIB,
  ...patch,
});

const unsetSettings: LiveRecordingSettings = {
  state: 'unset',
  checks: [],
  warnings: [],
  quotaDefaultGb: 50,
  usedBytes: 0,
};

const accounts: LiveRecordingAccount[] = [
  {
    accountId: 1,
    email: 'familie@example.org',
    quotaGb: 50,
    quotaCustom: false,
    usedBytes: 46 * GIB,
    recordings: 12,
    rules: 2,
  },
  {
    accountId: 2,
    email: 'gast@example.org',
    quotaGb: 20,
    quotaCustom: true,
    usedBytes: 19 * GIB,
    recordings: 3,
    rules: 0,
  },
];

const entry = (patch: Partial<LiveRecordingActivityEntry>): LiveRecordingActivityEntry => ({
  channelName: 'Föhnwelle',
  channelNumber: 4,
  accountId: 1,
  email: 'familie@example.org',
  start: new Date(NOW - 10 * 60_000).toISOString(),
  end: new Date(NOW + 40 * 60_000).toISOString(),
  state: 'recording',
  notRunHere: false,
  ...patch,
});

const activity: LiveRecordingActivity = {
  active: [
    entry({}),
    entry({
      channelName: 'Seewil TV',
      channelNumber: undefined,
      state: 'waiting',
      waitReason: 'no_slot',
    }),
  ],
  planned: [
    entry({
      channelName: 'Bergsicht',
      state: 'planned',
      start: new Date(NOW + 60 * 60_000).toISOString(),
      end: new Date(NOW + 105 * 60_000).toISOString(),
    }),
  ],
  problems: [
    entry({
      channelName: 'Kufe TV',
      state: 'failed',
      reason: 'source_failed',
      email: 'gast@example.org',
      accountId: 2,
    }),
  ],
};

const roots: BrowseRoot[] = [
  { id: 'r1', path: '/srv/medien', source: 'configured', browsable: true, fsType: 'ext4' },
  {
    id: 'lib1',
    path: '/srv/medien/Filme',
    source: 'library',
    browsable: true,
    fsType: 'ext4',
    libraryName: 'Filme',
  },
];

const rootDir: DirectoryListing = {
  rootId: 'r1',
  rel: '',
  path: '/srv/medien',
  atRoot: true,
  fsType: 'ext4',
  watch: 'inotify',
  entries: [
    { name: 'Aufnahmen', rel: 'Aufnahmen', path: '/srv/medien/Aufnahmen' },
    { name: 'Filme', rel: 'Filme', path: '/srv/medien/Filme', libraryName: 'Filme' },
  ],
};

const aufnahmenDir: DirectoryListing = {
  ...rootDir,
  rel: 'Aufnahmen',
  path: '/srv/medien/Aufnahmen',
  parentRel: '',
  atRoot: false,
  entries: [],
};

function routes(extra: Routes = {}): Routes {
  return {
    'GET /auth/session': () => json({ ...session, liveTv: true }),
    'GET /admin/live/recordings/settings': () => json(settingsOf()),
    'GET /admin/live/recordings/accounts': () => json(accounts),
    'GET /admin/live/recordings/activity': () => json(activity),
    'GET /live/recordings/storage': () =>
      json({
        usedBytes: 0,
        quotaBytes: 50 * GIB,
        availableBytes: 50 * GIB,
        level: 'ok',
        state: 'ok',
      }),
    'GET /admin/fs/roots': () => json(roots),
    'POST /admin/fs/browse': (call) =>
      json((call.body as { rel?: string }).rel === 'Aufnahmen' ? aufnahmenDir : rootDir),
    ...extra,
  };
}

const open = () => renderApp('/admin/tv?tab=aufnahmen');
const storage = () => screen.findByRole('region', { name: 'Aufnahmespeicher' });

describe('«Aufnahmen» in the TV administration', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('says «Nicht festgelegt» without a folder and stores the folder chosen below a root (DVR-015, N-13)', async () => {
    let folder = false;
    const { calls } = mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(folder ? settingsOf() : unsetSettings),
        'PUT /admin/live/recordings/settings': () => {
          folder = true;
          return json(settingsOf());
        },
        'GET /live/recordings/storage': () =>
          json({
            usedBytes: 0,
            quotaBytes: 50 * GIB,
            availableBytes: 50 * GIB,
            level: 'ok',
            state: folder ? 'ok' : 'unset',
          }),
      }),
    );
    const { queryClient } = open();
    const panel = await storage();
    expect(within(panel).getAllByText('Nicht festgelegt').length).toBeGreaterThan(0);
    expect(
      within(panel).getByText(/Ohne Aufnahmeordner ist die Aufnahmefunktion aus/),
    ).toBeVisible();
    expect(screen.getByText('Erscheint, sobald ein Aufnahmeordner festgelegt ist.')).toBeVisible();
    // No situation and no reading of it without a folder.
    expect(screen.queryByRole('heading', { name: 'Aktuelle Lage' })).toBeNull();
    expect(calls.some((call) => call.path === '/admin/live/recordings/activity')).toBe(false);

    const user = userEvent.setup();
    await user.click(within(panel).getByRole('button', { name: 'Ordner wählen' }));
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    // Only the configured root: the library root is not offered (N-13).
    await within(picker).findByRole('option', { name: /Aufnahmen/ });
    await user.click(within(picker).getByRole('option', { name: /Aufnahmen/ }));
    await waitFor(() =>
      expect(within(picker).getByLabelText('Ordner')).toHaveValue('/srv/medien/Aufnahmen'),
    );
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    expect(await screen.findByText('Aufnahmeordner festgelegt.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
      folder: { rootId: 'r1', rel: 'Aufnahmen' },
    });
    // The viewer's storage is read again: «Aufnahmen» appears without a reload (14.2).
    await waitFor(() =>
      expect(queryClient.getQueryData(['live', 'recordingStorage'])).toMatchObject({ state: 'ok' }),
    );
    expect(await screen.findByText('/srv/medien/Aufnahmen')).toBeVisible();
    expect(await screen.findByRole('heading', { name: 'Aktuelle Lage' })).toBeVisible();
  });

  it('keeps a path below no configured root in the picker and stores nothing (N-13)', async () => {
    const { calls } = mockApi(
      routes({ 'GET /admin/live/recordings/settings': () => json(unsetSettings) }),
    );
    open();
    const panel = await storage();
    const user = userEvent.setup();
    await user.click(within(panel).getByRole('button', { name: 'Ordner wählen' }));
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    await within(picker).findByRole('option', { name: /Aufnahmen/ });
    const field = within(picker).getByLabelText('Ordner');
    await user.clear(field);
    await user.type(field, '/tmp/anderswo');
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    expect(
      await within(picker).findByText(/Dieser Pfad liegt unter keinem freigegebenen Ordner\./),
    ).toBeVisible();
    expect(screen.getByRole('dialog', { name: 'Ordner auswählen' })).toBeVisible();
    expect(calls.some((call) => call.method === 'PUT')).toBe(false);
  });

  it('names the failed checks of a refused folder, and the sandbox in a sentence', async () => {
    let answer = problem(409, 'recording_folder_invalid', {
      recordingChecks: ['not_library'],
    } as never);
    mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(unsetSettings),
        'PUT /admin/live/recordings/settings': () => answer,
      }),
    );
    open();
    const panel = await storage();
    const user = userEvent.setup();
    const choose = async () => {
      await user.click(within(panel).getByRole('button', { name: 'Ordner wählen' }));
      const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
      await within(picker).findByRole('option', { name: /Aufnahmen/ });
      await user.click(within(picker).getByRole('button', { name: 'OK' }));
    };
    await choose();
    expect(
      await screen.findByText(
        'Dieser Ordner eignet sich nicht als Aufnahmeordner. Nicht bestanden: Nicht in, gleich oder über einer Bibliothek.',
      ),
    ).toBeVisible();
    answer = problem(409, 'sandbox');
    await choose();
    expect(
      await screen.findByText(
        'Im Testbetrieb lässt sich der Ordner von produktiv nicht übernehmen: Eine Kopie schreibt dort nie.',
      ),
    ).toBeVisible();
  });

  it('announces a refused folder at once, as it announces the folder set (W-1 of the final review)', async () => {
    mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(unsetSettings),
        'PUT /admin/live/recordings/settings': () =>
          problem(409, 'recording_folder_invalid', { recordingChecks: ['not_library'] } as never),
      }),
    );
    open();
    const panel = await storage();
    const user = userEvent.setup();
    await user.click(within(panel).getByRole('button', { name: 'Ordner wählen' }));
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    await within(picker).findByRole('option', { name: /Aufnahmen/ });
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    const refusal = await screen.findByText(
      /^Dieser Ordner eignet sich nicht als Aufnahmeordner\./,
    );
    expect(refusal.closest('[role="alert"]')).not.toBeNull();
  });

  it('keeps «Ordner wählen» usable and in focus while the folder is stored (hint 4)', async () => {
    let answer: (() => void) | undefined;
    mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(unsetSettings),
        'PUT /admin/live/recordings/settings': () =>
          new Promise<Response>((resolve) => {
            answer = () => resolve(json(settingsOf()));
          }),
      }),
    );
    open();
    const panel = await storage();
    const user = userEvent.setup();
    const button = within(panel).getByRole('button', { name: 'Ordner wählen' });
    await user.click(button);
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    await within(picker).findByRole('option', { name: /Aufnahmen/ });
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    await waitFor(() => expect(answer).toBeDefined());
    await waitFor(() => expect(button).toHaveFocus());
    expect(button).toBeEnabled();
    answer?.();
    expect(await screen.findByText('Aufnahmeordner festgelegt.')).toBeInTheDocument();
  });

  it('sends the path below the root without a slash at its end (hint 3)', async () => {
    const { calls } = mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(unsetSettings),
        'PUT /admin/live/recordings/settings': () => json(settingsOf()),
      }),
    );
    open();
    const panel = await storage();
    const user = userEvent.setup();
    await user.click(within(panel).getByRole('button', { name: 'Ordner wählen' }));
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    await within(picker).findByRole('option', { name: /Aufnahmen/ });
    const field = within(picker).getByLabelText('Ordner');
    await user.clear(field);
    await user.type(field, '/srv/medien/Aufnahmen/');
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    expect(await screen.findByText('Aufnahmeordner festgelegt.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
      folder: { rootId: 'r1', rel: 'Aufnahmen' },
    });
  });

  it('lets «OK» wait for the roots instead of calling the path foreign (hint 1)', async () => {
    let answerRoots: (() => void) | undefined;
    const { calls } = mockApi(
      routes({
        'GET /admin/fs/roots': () =>
          new Promise<Response>((resolve) => {
            answerRoots = () => resolve(json(roots));
          }),
      }),
    );
    open();
    const panel = await storage();
    const user = userEvent.setup();
    await user.click(within(panel).getByRole('button', { name: 'Anderen Ordner wählen' }));
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    await waitFor(() => expect(answerRoots).toBeDefined());
    // The field names the folder set; the roots have not come yet.
    expect(within(picker).getByLabelText('Ordner')).toHaveValue('/srv/medien/Aufnahmen');
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    expect(within(picker).queryByText(/liegt unter keinem freigegebenen Ordner/)).toBeNull();
    expect(screen.getByRole('dialog', { name: 'Ordner auswählen' })).toBeVisible();
    expect(calls.some((call) => call.method === 'PUT')).toBe(false);
    answerRoots?.();
    await within(picker).findByRole('option');
  });

  it('shows the state, the six checks, a warning and the physical storage of a folder in order', async () => {
    mockApi(
      routes({
        'GET /admin/live/recordings/settings': () =>
          json(settingsOf({ warnings: ['shared_writable'] })),
      }),
    );
    open();
    const panel = await storage();
    expect(within(panel).getByText('In Ordnung')).toBeVisible();
    expect(within(panel).getByText('/srv/medien/Aufnahmen')).toBeVisible();
    expect(within(panel).getByRole('button', { name: 'Anderen Ordner wählen' })).toBeVisible();
    const checks = within(panel).getByRole('list', { name: 'Prüfungen' });
    expect(
      within(checks)
        .getAllByRole('listitem')
        .map((item) => item.textContent),
    ).toEqual([
      'Liegt unter einer freigegebenen Wurzel (Symlinks aufgelöst): bestanden',
      'Nicht Konfigurations-, Cache- oder Pause-Ordner und nicht darüber: bestanden',
      'Nicht in, gleich oder über einer Bibliothek: bestanden',
      'Existiert und ist ein echter Ordner: bestanden',
      'Leer oder mit passender Marke; kein Speicher darüber: bestanden',
      'Nach Rechten und Einhängung beschreibbar: bestanden',
    ]);
    expect(
      within(panel).getByText(/Der Ordner ist für die Gruppe oder andere beschreibbar/),
    ).toBeVisible();
    expect(
      within(panel).getByRole('textbox', { name: 'Vorgabe-Kontingent je Konto (GB)' }),
    ).toHaveValue('50');
    expect(
      within(panel).getByText(
        'Ab Werk 50 GB. Laufende Aufnahmen dürfen das Kontingent überschreiten; neue beginnen erst, wenn Platz frei ist.',
      ),
    ).toBeVisible();
    const physical = screen.getByRole('region', { name: 'Physischer Speicher' });
    expect(within(physical).getByText('Belegt durch Aufnahmen')).toBeVisible();
    expect(within(physical).getByText(/davon .* frei/)).toBeVisible();
    expect(within(physical).getByText(/^3 Einträge, /)).toBeVisible();
    // One recording runs (the waiting one does not count).
    await waitFor(() =>
      expect(within(physical).getByText('Laufende Aufnahmen').nextElementSibling).toHaveTextContent(
        '1',
      ),
    );
  });

  it('says why a folder is unavailable and checks again on «Erneut prüfen»', async () => {
    const { calls } = mockApi(
      routes({
        'GET /admin/live/recordings/settings': () =>
          json(
            settingsOf({
              state: 'unavailable',
              checks: [
                ...passed.slice(0, 3),
                { check: 'directory', result: 'failed' },
                { check: 'empty_or_marked', result: 'skipped' },
                { check: 'writable', result: 'skipped' },
              ],
              freeBytes: undefined,
              totalBytes: undefined,
            }),
          ),
      }),
    );
    open();
    const panel = await storage();
    expect(within(panel).getAllByText('Nicht verfügbar').length).toBeGreaterThan(0);
    expect(within(panel).getByText(/Der Aufnahmeordner ist nicht erreichbar\./)).toBeVisible();
    expect(
      within(panel).getByText('Existiert und ist ein echter Ordner: nicht bestanden'),
    ).toBeVisible();
    expect(
      within(panel).getByText('Nach Rechten und Einhängung beschreibbar: nicht geprüft'),
    ).toBeVisible();
    const reads = () =>
      calls.filter((call) => call.path === '/admin/live/recordings/settings').length;
    const before = reads();
    await userEvent.click(within(panel).getByRole('button', { name: 'Erneut prüfen' }));
    await waitFor(() => expect(reads()).toBeGreaterThan(before));
    expect(screen.getByRole('region', { name: 'Physischer Speicher' })).toHaveTextContent(
      'Nicht erreichbar',
    );
  });

  it.each([
    ['readonly', 'Nur lesbar', 'Ordner von produktiv (Testbetrieb)'],
    ['foreign', 'Andere Installation', 'Ordner einer anderen Installation'],
  ] as const)('says what the state %s means', async (state, word, title) => {
    mockApi(routes({ 'GET /admin/live/recordings/settings': () => json(settingsOf({ state })) }));
    open();
    const panel = await storage();
    expect(within(panel).getAllByText(word).length).toBeGreaterThan(0);
    expect(within(panel).getByText(title)).toBeVisible();
  });

  it('saves the default and only the changed rows together; a refusal stands at its row', async () => {
    // The server keeps what it stored, so the lists read again show it.
    let stored = settingsOf();
    let list = accounts;
    const { calls } = mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(stored),
        'GET /admin/live/recordings/accounts': () => json(list),
        'PUT /admin/live/recordings/settings': () => {
          stored = settingsOf({ quotaDefaultGb: 60 });
          return json(stored);
        },
        'PUT /admin/live/recordings/accounts/1/quota': () => {
          const next = { ...accounts[0]!, quotaGb: 80, quotaCustom: true };
          list = [next, accounts[1]!];
          return json(next);
        },
        'PUT /admin/live/recordings/accounts/2/quota': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'quotaGb', code: 'out_of_range' }],
          }),
      }),
    );
    open();
    const table = await screen.findByRole('table', { name: 'Kontingente je Konto' });
    const user = userEvent.setup();
    const defaultField = screen.getByRole('textbox', { name: 'Vorgabe-Kontingent je Konto (GB)' });
    await user.clear(defaultField);
    await user.type(defaultField, '60');
    const first = within(table).getByRole('textbox', {
      name: 'Kontingent für familie@example.org in GB',
    });
    expect(first).toHaveValue('');
    // The placeholder is the default that an empty field means; the field's description says so
    // (390 px cut the word «Vorgabe»).
    expect(first).toHaveAttribute('placeholder', '50');
    expect(first).toHaveAccessibleDescription(/^Leer heisst Vorgabe \(50 GB\)\./);
    await user.type(first, '80');
    const second = within(table).getByRole('textbox', {
      name: 'Kontingent für gast@example.org in GB',
    });
    expect(second).toHaveValue('20');
    await user.clear(second);
    await user.type(second, '30');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(
      await screen.findByText('Nicht alles gespeichert: Die Fehler stehen an der Zeile.'),
    ).toBeInTheDocument();
    const puts = calls.filter((call) => call.method === 'PUT');
    expect(puts.map((call) => [call.path, call.body])).toEqual([
      ['/admin/live/recordings/settings', { quotaDefaultGb: 60 }],
      ['/admin/live/recordings/accounts/1/quota', { quotaGb: 80 }],
      ['/admin/live/recordings/accounts/2/quota', { quotaGb: 30 }],
    ]);
    await waitFor(() => expect(second).toHaveAttribute('aria-invalid', 'true'));
    expect(first).toHaveValue('80');
    expect(first).not.toHaveAttribute('aria-invalid');
  });

  it('sends one request on a double click while the first is on its way', async () => {
    let answer: (() => void) | undefined;
    const { calls } = mockApi(
      routes({
        'PUT /admin/live/recordings/settings': () =>
          new Promise<Response>((resolve) => {
            answer = () => resolve(json(settingsOf({ quotaDefaultGb: 70 })));
          }),
      }),
    );
    open();
    await screen.findByRole('table', { name: 'Kontingente je Konto' });
    const user = userEvent.setup();
    const defaultField = screen.getByRole('textbox', { name: 'Vorgabe-Kontingent je Konto (GB)' });
    await user.clear(defaultField);
    await user.type(defaultField, '70');
    await user.dblClick(screen.getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(answer).toBeDefined());
    answer?.();
    expect(await screen.findByText('Gespeichert.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'PUT')).toHaveLength(1);
  });

  it('returns a row to the default with an empty field and refuses 0 at the row', async () => {
    const { calls } = mockApi(
      routes({
        'PUT /admin/live/recordings/accounts/2/quota': () =>
          json({ ...accounts[1], quotaGb: 50, quotaCustom: false }),
      }),
    );
    open();
    const table = await screen.findByRole('table', { name: 'Kontingente je Konto' });
    const user = userEvent.setup();
    const first = within(table).getByRole('textbox', {
      name: 'Kontingent für familie@example.org in GB',
    });
    await user.type(first, '0');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(first).toHaveAttribute('aria-invalid', 'true');
    expect(
      within(table).getByText('Ganze Zahl von 1 bis 100 000, oder leer für die Vorgabe.'),
    ).toBeInTheDocument();
    expect(calls.some((call) => call.method === 'PUT')).toBe(false);
    await user.clear(first);
    const second = within(table).getByRole('textbox', {
      name: 'Kontingent für gast@example.org in GB',
    });
    await user.clear(second);
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Gespeichert.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'PUT').map((call) => call.body)).toEqual([
      { quotaGb: null },
    ]);
  });

  it('shows the situation without titles: running and waiting open, planned and problems folded', async () => {
    mockApi(routes());
    open();
    const heading = await screen.findByRole('heading', { name: 'Aktuelle Lage' });
    expect(heading).toBeVisible();
    const active = await screen.findByRole('table', { name: 'Laufend und wartend' });
    const rows = within(active).getAllByRole('row').slice(1);
    expect(rows.map((row) => row.textContent)).toEqual([
      expect.stringMatching(/^4 Föhnwelle.*Aufnahme läuft.*familie@example\.org$/),
      expect.stringMatching(/^Seewil TV.*Wartend.*familie@example\.org$/),
    ]);
    // Folded: the head names the count and the next one.
    const planned = screen.getByRole('button', { name: /Als Nächstes geplant/ });
    expect(planned).toHaveAttribute('aria-expanded', 'false');
    expect(screen.getByText(/^1 · Nächste: Heute \d\d:\d\d auf Bergsicht$/)).toBeVisible();
    const problems = screen.getByRole('button', { name: /Probleme/ });
    expect(problems).toHaveAttribute('aria-expanded', 'false');
    expect(screen.getByText(/^1 · Kufe TV, Heute \d\d:\d\d: Fehlgeschlagen$/)).toBeVisible();
    await userEvent.click(problems);
    const problemTable = await screen.findByRole('table', { name: 'Probleme' });
    expect(within(problemTable).getByText('gast@example.org')).toBeVisible();
    // No action anywhere in the situation (O-13).
    const section = heading.closest('section')!;
    expect(
      within(section)
        .queryAllByRole('button')
        .map((button) => button.textContent),
    ).toEqual([
      expect.stringContaining('Laufend und wartend'),
      expect.stringContaining('Als Nächstes geplant'),
      expect.stringContaining('Probleme'),
    ]);
    expect(within(section).queryByRole('link')).toBeNull();
  });

  it('keeps two equal problems apart and writes their count in the language (hint 9)', async () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    try {
      // The same channel, start and account failed twice (two orders of one account).
      const twice = activity.problems[0]!;
      mockApi(
        routes({
          'GET /admin/live/recordings/activity': () =>
            json({ ...activity, problems: Array.from({ length: 1000 }, () => twice) }),
        }),
      );
      open();
      expect(
        await screen.findByText(/^1[’'.\u202f ]000 · Kufe TV, Heute \d\d:\d\d: Fehlgeschlagen$/),
      ).toBeVisible();
      await userEvent.click(screen.getByRole('button', { name: /Probleme/ }));
      const problemTable = await screen.findByRole('table', { name: 'Probleme' });
      expect(within(problemTable).getAllByRole('row')).toHaveLength(1001);
      expect(
        errors.mock.calls.some((call) => call.some((part) => /same key/.test(String(part)))),
      ).toBe(false);
    } finally {
      errors.mockRestore();
    }
  });

  it('leads to the statistics of the recordings', async () => {
    mockApi(routes());
    open();
    await storage();
    expect(screen.getByRole('link', { name: 'Statistiken' })).toHaveAttribute(
      'href',
      '/admin/stats?tab=aufnahmen',
    );
  });
});

describe('the reason «Aufnahme» in the overview', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('marks a channel received for a recording with the mark of the recordings', async () => {
    const status: LiveStatus = {
      sources: [],
      viewers: [],
      warm: [
        { channelId: 4, channelName: 'Föhnwelle', reason: 'recording' },
        { channelId: 5, channelName: 'Seewil TV', reason: 'neighbour' },
      ],
      openGrants: 0,
      problems: [],
    };
    mockApi(
      routes({
        'GET /admin/live/status': () => json(status),
        'GET /admin/live/sources': () => json([]),
      }),
    );
    renderApp('/admin/tv');
    const warm = await screen.findByRole('table', { name: /Ohne Zuschauer/ });
    const recording = within(warm).getByRole('row', { name: /Föhnwelle/ });
    const chip = within(recording).getByText('Aufnahme');
    expect(chip.closest('[class*="chip"]')).not.toBeNull();
    expect(within(warm).getByRole('row', { name: /Seewil TV/ })).not.toHaveTextContent('Aufnahme');
  });
});

describe('«Aufnahmen» after the design review of B8 and B9', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('fills the load bar by the share and names use and share below it (B-1, W-1)', async () => {
    mockApi(routes());
    open();
    const table = await screen.findByRole('table', { name: 'Kontingente je Konto' });
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((header) => header.textContent),
    ).toEqual(['Konto', 'Kontin\u00adgent (GB)', 'Aus\u00adlastung']);
    // 46 of 50 GB: 92 %.
    expect(
      within(table).getByRole('progressbar', { name: 'Auslastung von familie@example.org' }),
    ).toHaveAttribute('aria-valuenow', '92');
    const row = within(table).getByRole('row', { name: /familie@example\.org/ });
    expect(row).toHaveTextContent(/46\sGB · 92\s?%/);
  });

  it('marks a quota exceeded in the danger colour and in words (W-3)', async () => {
    mockApi(
      routes({
        'GET /admin/live/recordings/accounts': () =>
          json([{ ...accounts[1]!, usedBytes: 25 * GIB }]),
      }),
    );
    open();
    const table = await screen.findByRole('table', { name: 'Kontingente je Konto' });
    // A soft hyphen breaks the visible word in a narrow column; the spoken text has none.
    const over = within(table).getByText(/125\s?% · über\u00adschritten/);
    expect(over).toHaveAttribute('data-over');
    expect(
      within(table).getByRole('progressbar', { name: 'Auslastung von gast@example.org' }),
    ).toHaveAttribute('aria-valuenow', '100');
    // The bar is full, but it says the true share (N-5).
    expect(
      within(table).getByRole('progressbar', { name: 'Auslastung von gast@example.org' }),
    ).toHaveAttribute('aria-valuetext', expect.stringMatching(/^125\s?% · überschritten$/));
  });

  it('keeps every quota field a Tab stop of its own (check of H-3)', async () => {
    mockApi(routes());
    open();
    const table = await screen.findByRole('table', { name: 'Kontingente je Konto' });
    const fields = within(table).getAllByRole('textbox');
    expect(fields).toHaveLength(2);
    const user = userEvent.setup();
    await user.click(fields[0]!);
    await user.tab();
    expect(fields[1]).toHaveFocus();
  });

  it('offers «Erneut versuchen» when the quotas cannot be read (H-2)', async () => {
    let fail = true;
    mockApi(
      routes({
        'GET /admin/live/recordings/accounts': () =>
          fail ? problem(500, 'internal_error') : json(accounts),
      }),
    );
    open();
    const panel = await screen.findByRole('region', { name: 'Kontingente je Konto' });
    const retry = await within(panel).findByRole('button', { name: 'Erneut versuchen' });
    fail = false;
    await userEvent.click(retry);
    expect(await screen.findByRole('table', { name: 'Kontingente je Konto' })).toBeVisible();
  });

  it('counts running and waiting in the head of «Laufend und wartend» (H-1)', async () => {
    mockApi(routes());
    open();
    const panel = await screen.findByRole('region', { name: 'Laufend und wartend' });
    expect(panel).toHaveTextContent('1 läuft, 1 wartend');
  });

  it('says what was done in the line of the page and the link to the statistics last (H-4, H-5)', async () => {
    let folder = false;
    mockApi(
      routes({
        'GET /admin/live/recordings/settings': () => json(folder ? settingsOf() : unsetSettings),
        'PUT /admin/live/recordings/settings': () => {
          folder = true;
          return json(settingsOf());
        },
      }),
    );
    open();
    const panel = await storage();
    // Without a folder the place of the path says so in plain words, not as a path (H-6).
    expect(within(panel).getAllByText('Nicht festgelegt').length).toBeGreaterThan(0);
    expect(panel.querySelector('code')).toBeNull();
    const user = userEvent.setup();
    await user.click(within(panel).getByRole('button', { name: 'Ordner wählen' }));
    const picker = await screen.findByRole('dialog', { name: 'Ordner auswählen' });
    await within(picker).findByRole('option', { name: /Aufnahmen/ });
    await user.click(within(picker).getByRole('button', { name: 'OK' }));
    const said = await screen.findByText('Aufnahmeordner festgelegt.');
    expect(said.closest('[role="tabpanel"]')).toBeNull();
    const situation = await screen.findByRole('heading', { name: 'Aktuelle Lage' });
    const stats = screen.getByRole('link', { name: 'Statistiken' });
    expect(
      situation.compareDocumentPosition(stats) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it('names the first row that was not saved (H-10)', async () => {
    mockApi(
      routes({
        'PUT /admin/live/recordings/accounts/2/quota': () => problem(500, 'internal_error'),
      }),
    );
    open();
    const table = await screen.findByRole('table', { name: 'Kontingente je Konto' });
    const user = userEvent.setup();
    const second = within(table).getByRole('textbox', {
      name: 'Kontingent für gast@example.org in GB',
    });
    await user.clear(second);
    await user.type(second, '30');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Nicht gespeichert: gast@example.org.')).toBeInTheDocument();
  });

  it('writes a big size in TB and the reserve of the warning in GB (H-9)', async () => {
    mockApi(
      routes({
        'GET /admin/live/recordings/settings': () =>
          json(settingsOf({ usedBytes: 1200 * GIB, warnings: ['same_filesystem'] })),
      }),
    );
    open();
    const physical = await screen.findByRole('region', { name: 'Physischer Speicher' });
    expect(within(physical).getByText(/^1[.,]2\sTB$/)).toBeVisible();
    const panel = await storage();
    expect(within(panel).getByText(/die Reserve von 2 GB schützt/)).toBeVisible();
  });
});
