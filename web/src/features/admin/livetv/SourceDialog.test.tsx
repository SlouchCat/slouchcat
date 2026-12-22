import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type { LiveSource } from './queries';
import { hasLogin, PROBE_DELAY_MS } from './SourceDialog';

// «Quelle hinzufügen» (concept 31, 9.1, 9.3 and 11.6): the address is checked by itself once
// typing pauses and one sentence says what it is or why it cannot become a source; a list, a file
// or a login asks «Alles übernehmen» or «Auswählen …» (package 14.5: preselected from 200 channels,
// «Auswählen …» leads into the channel list, «Alles übernehmen» ends in «Ersten Sender abspielen»);
// the reception slots sit in a collapsed section. In «Quellen» a list syncs by hand, and a sync the
// protection rule refuses offers «Trotzdem übernehmen».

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
  const { history } = renderApp('/admin/tv?tab=programmdaten');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Programmquelle hinzufügen' }));
  const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
  return { user, dialog, history };
}

/** The first watchable channel of a new source, as `searchLiveAdminChannels` gives it. */
const firstChannels = (body: unknown) => {
  const offset = (body as { offset?: number } | null)?.offset ?? 0;
  const channel =
    offset === 0 ? { id: 41, number: 101, name: 'Eins' } : { id: 52, number: 112, name: 'Zwölf' };
  return json({ total: 12, matching: 12, channels: [channel] });
};

const creates = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.method === 'POST' && call.path === '/admin/live/sources');
const probes = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.path === '/admin/live/sources/probe');

describe('the source dialog of live TV', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('checks the address by itself; a big list preselects «Auswählen …» and opens its channel list', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources/probe': () =>
          json({ kind: 'list', channels: 248, groups: ['Schweiz', 'Sport', 'Kinder'] }),
        'POST /admin/live/sources': () => json({ ...list, id: 9, name: 'Neu' }, 201),
      }),
    );
    const { user, dialog, history } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Neu');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ }),
      'https://list.example/tv.m3u',
    );
    expect(
      await within(dialog).findByText(
        'Erkannt: eine Senderliste mit 248 Sendern in 3 Gruppen.',
        {},
        AFTER_PAUSE,
      ),
    ).toBeVisible();
    // Typing without a pause asks once, for the whole address; never in a URL.
    expect(probes(calls)).toHaveLength(1);
    expect(probes(calls)[0]?.body).toEqual({ address: 'https://list.example/tv.m3u' });

    // No group ticks: the form says what the source holds and asks what comes in.
    expect(within(dialog).queryByRole('checkbox')).toBeNull();
    const take = within(dialog).getByRole('radiogroup', { name: 'Was kommt ins Angebot?' });
    expect(within(take).getByRole('radio', { name: /^Auswählen …/ })).toBeChecked();
    expect(within(take).getByText('Ab 200 Sendern ist «Auswählen …» vorgewählt.')).toBeVisible();
    expect(
      within(take).getByText('248 Sender; Logos und Programmdaten holt der Server für alle.'),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen und auswählen' }));
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv/sources/9'));
    expect(creates(calls)[0]?.body).toEqual({
      name: 'Neu',
      address: 'https://list.example/tv.m3u',
      take: 'choose',
    });
  });

  it('forgets a choice of what comes in when another address is checked', async () => {
    mockApi(
      routes({
        'POST /admin/live/sources/probe': () =>
          json({ kind: 'list', channels: 248, groups: ['Schweiz', 'Sport', 'Kinder'] }),
      }),
    );
    const { user, dialog } = await openAdd();
    const field = within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ });
    await user.type(field, 'https://list.example/eins.m3u');
    const choose = await within(dialog).findByRole('radio', { name: /^Auswählen …/ }, AFTER_PAUSE);
    expect(choose).toBeChecked();
    await user.click(within(dialog).getByRole('radio', { name: /^Alles übernehmen/ }));
    expect(choose).not.toBeChecked();

    // Another big list: its preselection again, not the choice made for the first.
    await user.clear(field);
    await user.type(field, 'https://list.example/zwei.m3u');
    await waitFor(
      () => expect(within(dialog).getByRole('radio', { name: /^Auswählen …/ })).toBeChecked(),
      AFTER_PAUSE,
    );
  });

  it('takes a small list whole and ends in «Ersten Sender abspielen»', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources/probe': () =>
          json({ kind: 'list', channels: 12, groups: ['Schweiz', 'Sport'] }),
        'POST /admin/live/sources': () =>
          json(
            {
              ...list,
              id: 9,
              name: 'Klein',
              channelCount: 12,
              offer: {
                total: 12,
                offered: 12,
                chosenGroups: 2,
                markedGroups: 0,
                singles: 0,
                newGroups: 0,
                newEntries: 0,
              },
            },
            201,
          ),
        'POST /admin/live/channels/search': (call) => firstChannels(call.body),
        'GET /admin/live/grants': () => json({ grants: [], proposals: [], interfaces: [] }),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Klein');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ }),
      'https://list.example/klein.m3u',
    );
    const all = await within(dialog).findByRole(
      'radio',
      { name: /^Alles übernehmen/ },
      AFTER_PAUSE,
    );
    expect(all).toBeChecked();
    expect(
      within(dialog).getByText('Unter 200 Sendern ist «Alles übernehmen» vorgewählt.'),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    const done = await screen.findByRole('dialog', { name: '«Klein» ist hinzugefügt' });
    expect(
      within(done).getByText('12 Sender sind im Angebot, in 2 Gruppen. Nummern 101 bis 112.'),
    ).toBeVisible();
    const play = within(done).getByRole('link', { name: 'Ersten Sender abspielen' });
    expect(play).toHaveAttribute('href', '/tv/41');
    await waitFor(() => expect(play).toHaveFocus());
    // Only one channel each, never the whole list (limit 1).
    const searches = calls.filter((call) => call.path === '/admin/live/channels/search');
    expect(searches.map((call) => (call.body as { limit: number }).limit)).toEqual([1, 1]);
    expect(creates(calls)[0]?.body).toMatchObject({ take: 'all' });
    await user.click(within(done).getByRole('button', { name: 'Schliessen' }));
    expect(await screen.findByText('Klein ist hinzugefügt.')).toBeInTheDocument();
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
    const address = within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ });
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
      within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ }),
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

  it('takes an Xtream login the check found, without a password field (proposal, B.18)', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources/probe': () =>
          json({ kind: 'xtream', xtream: { server: 'http://panel.example', username: 'anna' } }),
        'POST /admin/live/sources': () => json({ ...list, id: 9, kind: 'xtream', name: 'X' }, 201),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'X');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ }),
      'http://panel.example/get.php?username=anna&password=pw-FAKE',
    );
    // An address with a password is checked once the focus leaves the field (hasLogin).
    await user.tab();
    expect(
      await within(dialog).findByText(
        /^Server http:\/\/panel\.example, Benutzer anna\. /,
        {},
        AFTER_PAUSE,
      ),
    ).toBeVisible();
    // A login has no count before «Hinzufügen»: «Auswählen …» is preselected (never a big list
    // whole by a hasty «Hinzufügen»); «Alles übernehmen» is a choice of its own.
    expect(within(dialog).getByRole('radio', { name: /^Auswählen …/ })).toBeChecked();
    expect(within(dialog).getByRole('button', { name: 'Hinzufügen und auswählen' })).toBeVisible();
    await user.click(within(dialog).getByRole('radio', { name: /^Alles übernehmen/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    await waitFor(() => expect(creates(calls)).toHaveLength(1));
    expect(creates(calls)[0]?.body).toMatchObject({ asXtream: true, take: 'all' });
  });

  it('checks an address with a password only when the focus leaves the field', async () => {
    const { calls } = mockApi(
      routes({ 'POST /admin/live/sources/probe': () => json({ kind: 'stream' }) }),
    );
    const { user, dialog } = await openAdd();
    const address = within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ });
    // Pauses in the middle of the password ask nothing: a half password is a failed login.
    await user.type(address, 'https://anna:pw-@tv.example/live.ts');
    await new Promise((resolve) => setTimeout(resolve, PROBE_DELAY_MS + 300));
    await user.click(address);
    await user.keyboard('{End}{ArrowLeft>19/}FAKE');
    await new Promise((resolve) => setTimeout(resolve, PROBE_DELAY_MS + 300));
    expect(probes(calls)).toHaveLength(0);
    await user.tab();
    expect(
      await within(dialog).findByText(
        'Erkannt: ein einzelner Stream (MPEG-TS) mit einem Sender.',
        {},
        AFTER_PAUSE,
      ),
    ).toBeVisible();
    expect(probes(calls)).toHaveLength(1);
    expect(probes(calls)[0]?.body).toEqual({ address: 'https://anna:pw-FAKE@tv.example/live.ts' });
  });

  it('sends the reception slots of the collapsed section', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources/probe': () => json({ kind: 'stream' }),
        'POST /admin/live/sources': () => json({ ...stream, id: 9, name: 'Zwei' }, 201),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Zwei');
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ }),
      'https://stream.example/zwei.ts',
    );
    const section = within(dialog).getByRole('button', { name: 'Empfangsplätze' });
    expect(section).toHaveAttribute('aria-expanded', 'false');
    await user.click(section);
    const slots = within(dialog).getByRole('textbox', { name: /^Plätze/ });
    await user.type(slots, '99');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(await within(dialog).findByText('Eine ganze Zahl von 1 bis 64.')).toBeVisible();
    expect(creates(calls)).toHaveLength(0);
    await user.clear(slots);
    await user.type(slots, '2');
    await user.type(within(dialog).getByRole('textbox', { name: /^Sperrzeit/ }), '3');
    await user.selectOptions(within(dialog).getByRole('combobox', { name: 'Teilt Plätze mit' }), [
      'Kabel',
    ]);
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    await waitFor(() => expect(creates(calls)).toHaveLength(1));
    expect(creates(calls)[0]?.body).toEqual({
      name: 'Zwei',
      address: 'https://stream.example/zwei.ts',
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

  it('adds a list from a file: name and file go up, the name from the file', async () => {
    const { fetchMock } = mockApi(routes());
    // The upload is multipart (mockApi reads JSON bodies): this route keeps the parts' names.
    const uploads: string[][] = [];
    const takes: string[] = [];
    vi.stubGlobal('fetch', async (input: Request) => {
      if (input.method === 'POST' && input.url.endsWith('/api/v1/admin/live/sources/file')) {
        const body = await input.text();
        uploads.push([...body.matchAll(/; name="([^"]+)"/g)].map(([, name = '']) => name));
        takes.push(/name="take"\r?\n\r?\n([a-z]+)/.exec(body)?.[1] ?? '');
        return json({ ...fileList, id: 9, name: 'senderliste' }, 201);
      }
      return fetchMock(input);
    });
    const { user, dialog, history } = await openAdd();
    await user.upload(
      within(dialog).getByLabelText('Datei wählen …', { selector: 'input' }),
      new File(['#EXTM3U\n'], 'senderliste.m3u', { type: 'audio/x-mpegurl' }),
    );
    expect(within(dialog).getByRole('textbox', { name: /^Name/ })).toHaveValue('senderliste');
    expect(within(dialog).getByRole('textbox', { name: /^Name/ })).toHaveAccessibleDescription(
      'So heisst die Quelle in der Verwaltung.',
    );
    expect(within(dialog).queryByRole('textbox', { name: /^Adresse/ })).toBeNull();
    expect(
      within(dialog).getByText(/^senderliste\.m3u \(1 kB\): Der Server liest die Datei/),
    ).toBeVisible();
    // A list from a file has no reception slots to set here.
    expect(within(dialog).queryByRole('button', { name: 'Empfangsplätze' })).toBeNull();
    // A file has no count before it goes up: «Auswählen …» is preselected and says why.
    expect(within(dialog).getByRole('radio', { name: /^Auswählen …/ })).toBeChecked();
    expect(
      within(dialog).getByText(
        'Wie viele Sender es sind, zeigt sich erst danach; darum ist «Auswählen …» vorgewählt.',
      ),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen und auswählen' }));
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv/sources/9'));
    expect(uploads).toEqual([['name', 'take', 'file']]);
    expect(takes).toEqual(['choose']);
  });

  it('refuses a file larger than the upload allows without sending it', async () => {
    const { fetchMock } = mockApi(routes());
    const { user, dialog } = await openAdd();
    await user.upload(
      within(dialog).getByLabelText('Datei wählen …', { selector: 'input' }),
      new File([new Uint8Array(51 * 1024 * 1024 + 1)], 'gross.m3u'),
    );
    expect(within(dialog).getByText('Die Datei ist grösser als 50 MB.')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen und auswählen' }));
    expect(
      fetchMock.mock.calls.some(([request]) => request.url.endsWith('/admin/live/sources/file')),
    ).toBe(false);
    // «Datei entfernen» brings the address back, with the focus in it.
    await user.click(within(dialog).getByRole('button', { name: 'Datei entfernen' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ })).toHaveFocus(),
    );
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
        'Die neue Liste hat weniger als die Hälfte der bisherigen Sender. Der alte Stand bleibt.',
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
