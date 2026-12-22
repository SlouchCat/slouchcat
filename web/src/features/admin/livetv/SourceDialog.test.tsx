import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type { LiveSource } from './queries';
import { hasLogin, PROBE_DELAY_MS } from './SourceDialog';

// «Programmquelle hinzufügen» and «Quelle bearbeiten» (concept 31, 9.1 and 11.6): the address is
// checked by itself once typing pauses and one sentence says what it is or why it cannot become a
// source; an address with channels leads into the guided steps (concept 34). The reception slots
// sit in a collapsed section. In «Quellen» a list syncs by hand, and a sync the protection rule
// refuses offers «Trotzdem übernehmen».

/** The check waits for typing to pause (PROBE_DELAY_MS); the answer comes after it. */
const AFTER_PAUSE = { timeout: 3000 };

const stream: LiveSource = {
  id: 1,
  kind: 'stream',
  name: 'SRF 1',
  origin: 'https://stream.example',
  channelId: 11,
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 1,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 1,
  onlyAtHome: false,
  userAgent: 'Slouchcat/1.59.0',
};

const list: LiveSource = {
  ...stream,
  id: 2,
  kind: 'list',
  name: 'Kabel',
  origin: 'https://list.example',
  channelId: undefined,
  channelCount: 248,
  slots: 2,
};

const fileList: LiveSource = { ...list, id: 3, name: 'Aus Datei', origin: '' };

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  ...noGuideData,
  'GET /admin/live/sources': () => json({ sources: [stream, list, fileList] }),
  ...extra,
});

async function openAdd() {
  renderApp('/admin/tv?tab=programmdaten');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Programmquelle hinzufügen' }));
  const dialog = await screen.findByRole('dialog', { name: 'Programmquelle hinzufügen' });
  return { user, dialog };
}

const creates = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources');
const probes = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.path === '/admin/live/sources/probe');

describe('the source dialog of live TV', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('checks the address by itself and adds a programme source with its identifier', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources/probe': () => json({ kind: 'guide' }),
        'POST /admin/live/sources': () =>
          json({ ...stream, id: 9, kind: 'guide', name: 'EPG' }, 201),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'EPG');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse/ }),
      'https://guide.example/epg.xml',
    );
    expect(
      await within(dialog).findByText('Erkannt: Programmdaten (XMLTV).', {}, AFTER_PAUSE),
    ).toBeVisible();
    // Typing without a pause asks once, for the whole address; never in a URL.
    expect(probes(calls)).toHaveLength(1);
    expect(probes(calls)[0]?.body).toEqual({ address: 'https://guide.example/epg.xml' });
    // A programme source receives no channels: no slots, nothing to keep at home, no file.
    expect(within(dialog).queryByRole('button', { name: 'Empfangsplätze' })).toBeNull();
    await user.click(within(dialog).getByRole('button', { name: 'Heimnetz und Kennung' }));
    expect(within(dialog).queryByRole('switch')).toBeNull();
    await user.type(within(dialog).getByRole('textbox', { name: /^Kennung/ }), 'Mein-TV/1');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(await screen.findByText('EPG ist hinzugefügt.')).toBeInTheDocument();
    expect(creates(calls).map((call) => call.body)).toEqual([
      { name: 'EPG', address: 'https://guide.example/epg.xml', userAgent: 'Mein-TV/1' },
    ]);
  });

  it.each([
    ['a list', { kind: 'list', channels: 248, groups: ['Schweiz'] }],
    ['a stream', { kind: 'stream' }],
    ['a login', { kind: 'xtream', xtream: { server: 'http://panel.example', username: 'anna' } }],
  ])('leads %s into the guided steps and adds nothing', async (_case, probe) => {
    const { calls } = mockApi(routes({ 'POST /admin/live/sources/probe': () => json(probe) }));
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Neu');
    // Enter before the check answered: what the address is decides first.
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse/ }),
      'https://list.example/tv{Enter}',
    );
    expect(await within(dialog).findByText('Das sind Kanäle, keine Programmdaten')).toBeVisible();
    expect(within(dialog).getByRole('link', { name: 'Kanäle hinzufügen' })).toHaveAttribute(
      'href',
      '/admin/tv/neu',
    );
    expect(within(dialog).getByRole('button', { name: 'Hinzufügen' })).toBeDisabled();
    expect(creates(calls)).toHaveLength(0);
  });

  it('names the class when the address cannot be reached, also at the field', async () => {
    mockApi(
      routes({
        'POST /admin/live/sources/probe': () => problem(422, 'unreachable'),
        'POST /admin/live/sources': () => problem(422, 'unreachable'),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Weg');
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    await user.type(address, 'https://list.example/tv.m3u');
    const sentence = 'Nicht erreichbar: Der Server bekommt keine Verbindung zu dieser Adresse.';
    expect(await within(dialog).findByText(sentence, {}, AFTER_PAUSE)).toBeVisible();
    expect(address).not.toHaveAttribute('aria-invalid');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    await waitFor(() => expect(address).toHaveAttribute('aria-invalid', 'true'));
    expect(within(dialog).getAllByText(sentence).length).toBeGreaterThan(0);
  });

  it('says when too many checks ran, without blaming the address', async () => {
    mockApi(
      routes({ 'POST /admin/live/sources/probe': () => problem(429, 'live_too_many_requests') }),
    );
    const { user, dialog } = await openAdd();
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse/ }),
      'https://list.example/tv.m3u',
    );
    expect(
      await within(dialog).findByText(
        'Zu viele Prüfungen: In einer Minute geht es wieder.',
        {},
        AFTER_PAUSE,
      ),
    ).toBeVisible();
  });

  it('checks an address with a password only when the focus leaves the field', async () => {
    const { calls } = mockApi(
      routes({ 'POST /admin/live/sources/probe': () => json({ kind: 'guide' }) }),
    );
    const { user, dialog } = await openAdd();
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    // Pauses in the middle of the password ask nothing: a half password is a failed login.
    await user.type(address, 'https://anna:pw-@tv.example/epg.xml');
    await new Promise((resolve) => setTimeout(resolve, PROBE_DELAY_MS + 300));
    await user.click(address);
    await user.keyboard('{End}{ArrowLeft>19/}FAKE');
    await new Promise((resolve) => setTimeout(resolve, PROBE_DELAY_MS + 300));
    expect(probes(calls)).toHaveLength(0);
    await user.tab();
    expect(
      await within(dialog).findByText('Erkannt: Programmdaten (XMLTV).', {}, AFTER_PAUSE),
    ).toBeVisible();
    expect(probes(calls)).toHaveLength(1);
    expect(probes(calls)[0]?.body).toEqual({ address: 'https://anna:pw-FAKE@tv.example/epg.xml' });
  });

  it('sends the reception slots of the collapsed section', async () => {
    const { calls } = mockApi(routes({ 'PATCH /admin/live/sources/1': () => json(stream) }));
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'SRF 1 bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    const section = within(dialog).getByRole('button', { name: 'Empfangsplätze' });
    expect(section).toHaveAttribute('aria-expanded', 'false');
    await user.click(section);
    const slots = within(dialog).getByRole('textbox', { name: /^Plätze/ });
    await user.clear(slots);
    await user.type(slots, '99');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await within(dialog).findByText('Eine ganze Zahl von 1 bis 64.')).toBeVisible();
    expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
    await user.clear(slots);
    await user.type(slots, '2');
    const lock = within(dialog).getByRole('textbox', { name: /^Sperrzeit/ });
    await user.clear(lock);
    await user.type(lock, '3');
    await user.selectOptions(within(dialog).getByRole('combobox', { name: 'Teilt Plätze mit' }), [
      'Kabel',
    ]);
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('SRF 1 ist gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      slots: 2,
      lockSeconds: 3,
      sharesSlotsWith: 2,
    });
  });

  it('goes back to the default slots when the field is emptied on edit', async () => {
    const { calls } = mockApi(
      routes({ 'PATCH /admin/live/sources/2': () => json({ ...list, slots: 1 }) }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Kabel bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    await user.click(within(dialog).getByRole('button', { name: 'Empfangsplätze' }));
    const slots = within(dialog).getByRole('textbox', { name: /^Plätze/ });
    expect(slots).toHaveValue('2');
    await user.clear(slots);
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Kabel ist gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ slots: 0 });
  });

  it('disables «Speichern» while it saves, without a busy announcement', async () => {
    let answer: (response: Response) => void = () => {};
    mockApi(
      routes({
        'PATCH /admin/live/sources/2': () => new Promise<Response>((resolve) => (answer = resolve)),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Kabel bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    const busy = await within(dialog).findByRole('button', { name: 'Wird gespeichert …' });
    expect(busy).toBeDisabled();
    expect(busy).not.toHaveAttribute('aria-busy');
    answer(json({ ...list }));
    expect(await screen.findByText('Kabel ist gespeichert.')).toBeInTheDocument();
  });

  it('syncs a list by hand; a refused sync keeps the old state until «Trotzdem übernehmen»', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources/2/refresh': (call) =>
          (call.body as { force?: boolean } | null)?.force
            ? json({ added: 0, changed: 3, missing: 120 })
            : json({ added: 0, changed: 0, missing: 0, refused: 'shrunk' }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    expect(
      await screen.findByRole('button', { name: 'Neue Datei für Aus Datei' }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'SRF 1 abgleichen' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Kabel abgleichen' }));
    expect(await screen.findByText('Abgleich von Kabel verworfen')).toBeVisible();
    expect(
      screen.getByText(
        'Die neue Liste hat weniger als die Hälfte der bisherigen Kanäle. Der alte Stand bleibt.',
      ),
    ).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Trotzdem übernehmen' }));
    expect(
      await screen.findByText(
        'Kabel ist abgeglichen: 0 neu, 3 geändert, 120 fehlen in der Quelle.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText('Abgleich von Kabel verworfen')).toBeNull();
    const refreshes = calls.filter((call) => call.path === '/admin/live/sources/2/refresh');
    expect(refreshes.map((call) => call.body)).toEqual([{}, { force: true }]);
  });
});

describe('hasLogin', () => {
  it('finds a user and password before the host and a password parameter', () => {
    expect(hasLogin('https://anna:pw@tv.example/live.ts')).toBe(true);
    expect(hasLogin('http://panel.example/get.php?username=anna&password=pw')).toBe(true);
    expect(hasLogin('http://panel.example/get.php?password=')).toBe(true);
  });

  it('leaves an address without a login to the check after a pause', () => {
    expect(hasLogin('https://tv.example/live.ts')).toBe(false);
    expect(hasLogin('https://tv.example/a@b.m3u')).toBe(false);
    // Multicast's empty user before the group is no login.
    expect(hasLogin('udp://@239.0.0.1:1234')).toBe(false);
  });
});
