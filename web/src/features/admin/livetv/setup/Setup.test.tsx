import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Call, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type { LiveGrantProposal, LiveProbe, LiveRemovalFacts, LiveSource } from '../queries';
import type { LiveEntryTile, LiveList, LiveListMember, LiveListsSaved, LiveSetup } from './queries';
import { suggestedName } from './StepSource';

// «Kanäle hinzufügen» and the tab «Kanallisten» (concept 34, 4.1, 4.2, 5 and 6): what step 1
// recognises and sends, where a login may stand, the draft that is stored and ended, and what is
// asked before channels leave television. Steps 3 to 5 have their own tests with their files.

const source = (change: Partial<LiveSource> = {}): LiveSource => ({
  id: 7,
  name: 'anbieter',
  kind: 'list',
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
const tiles = [tile(1, 'Arena 1'), tile(2, 'Arena 2'), tile(3, 'Kinderkanal')];

const emptySetup: LiveSetup = { revision: 0, step: 2, changes: {}, mappings: [] };
/** The draft stored: every save makes the next revision. */
const storedDraft = (call: Call) => json({ revision: (call.body as LiveSetup).revision + 1 });
const nothingSaved: LiveListsSaved = { created: [], added: 0, removed: 0, networkOpen: [] };
const facts: LiveRemovalFacts = {
  channels: 1,
  recordingRules: 2,
  recordings: 1,
  watching: [],
  watchingCount: 0,
  numbers: 0,
  ownGroups: [],
  ownGroupsCount: 0,
  keepWarm: 0,
  favorites: 0,
  favoriteProfiles: 0,
  keptNames: 0,
  keptMappings: 0,
  remaining: [],
};

/** The search of the tiles, answered like the server: by text, references only on request. */
const search = (all: readonly LiveEntryTile[]) => (call: Call) => {
  const body = call.body as { q?: string; idsOnly?: boolean; offset?: number };
  const hits = all.filter((one) => one.name.toLowerCase().includes((body.q ?? '').toLowerCase()));
  if (body.idsOnly) {
    return json({ matching: hits.length, entries: [], refs: hits.map((one) => one.ref) });
  }
  return json({
    total: all.length,
    matching: hits.length,
    entries: hits.slice(body.offset ?? 0),
    ...(body.offset ? {} : { groups: [{ id: 5, title: 'Sport', count: hits.length }] }),
  });
};

function routes(extra: Routes = {}): Routes {
  return {
    ...signedIn,
    ...noGuideData,
    'GET /admin/live/sources': () => json({ sources: [source()] }),
    'GET /admin/live/lists': () => json({ lists: [], withoutList: 0 }),
    'GET /admin/live/sources/7/setup': () => json(emptySetup),
    'PUT /admin/live/sources/7/setup': storedDraft,
    'GET /admin/live/sources/7/suggestions': () => json({ suggestions: [] }),
    'POST /admin/live/sources/7/entries/search': search(tiles),
    ...extra,
  };
}

const of = (calls: readonly Call[], method: string, path: string) =>
  calls.filter((call) => call.method === method && call.path === path);

/** Everything the page shows or keeps, apart from the password field itself. */
const traces = (href: string) => {
  const copy = document.body.cloneNode(true) as HTMLElement;
  copy.querySelectorAll('input[type="password"]').forEach((input) => input.remove());
  const values = [...document.querySelectorAll('input')]
    .filter((input) => input.type !== 'password')
    .map((input) => input.value);
  return [
    copy.outerHTML,
    ...values,
    href,
    JSON.stringify({ ...localStorage }),
    JSON.stringify({ ...sessionStorage }),
  ].join('\n');
};

afterEach(() => {
  vi.useRealTimers();
});

describe('step 1 of «Kanäle hinzufügen»', () => {
  async function open(probe: LiveProbe | Response, extra: Routes = {}) {
    const api = mockApi(
      routes({
        'GET /admin/live/sources': () => json({ sources: [] }),
        'POST /admin/live/sources/probe': () =>
          probe instanceof Response ? probe.clone() : json(probe),
        ...extra,
      }),
    );
    const view = renderApp('/admin/tv/neu');
    const user = userEvent.setup();
    const link = await screen.findByRole('textbox', { name: /^Link zur Quelle/ });
    return { ...api, ...view, user, link };
  }
  const next = () => screen.getByRole('button', { name: 'Weiter: Kanallisten' });

  it('is reached from «Fernsehen» with «Kanäle hinzufügen»', async () => {
    mockApi(routes());
    const { history } = renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Kanäle hinzufügen' }));
    expect(
      await screen.findByRole('heading', { level: 1, name: 'Kanäle hinzufügen' }),
    ).toBeVisible();
    expect(history.location.pathname).toBe('/admin/tv/neu');
  });

  it('says what an address needs, and why there is no way on yet', async () => {
    const { user, link } = await open({ kind: 'list', channels: 3 });
    const wrong = /^Das ist noch keine gültige Adresse\. Sie beginnt mit http/;
    expect(screen.getByText('Füge zuerst einen Link ein oder wähle eine Datei.')).toBeVisible();
    expect(next()).toBeDisabled();
    await user.type(link, 'tv.anbieter.example');
    await user.tab();
    expect(await screen.findByText(wrong)).toBeVisible();
    expect(screen.getByText('Der Link ist noch nicht vollständig.')).toBeVisible();
    await user.clear(link);
    await user.type(link, 'https://tv.anbieter.example/liste.m3u');
    expect(screen.queryByText(wrong)).toBeNull();
    expect(
      await screen.findByRole('heading', { name: 'M3U-Liste mit 3 Kanälen' }, { timeout: 3000 }),
    ).toBeVisible();
    expect(next()).toBeEnabled();
    expect(screen.queryByText('Der Link ist noch nicht vollständig.')).toBeNull();
  });

  it('says of a wrong file only that it holds no channels', async () => {
    const { user, fetchMock } = await open({ kind: 'list' });
    // The mock reads JSON; a file goes as a form.
    const answer = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((request) =>
      request.url.endsWith('/sources/file')
        ? Promise.resolve(problem(422, 'not_tv_data'))
        : answer(request),
    );
    const input = document.querySelector<HTMLInputElement>('input[type="file"]')!;
    await user.upload(input, new File(['x'], 'notizen.m3u', { type: 'audio/x-mpegurl' }));
    await user.click(next());
    expect(await screen.findByText(/^In «notizen\.m3u» stehen keine Kanäle/)).toBeVisible();
    expect(screen.queryByRole('heading', { level: 3 })).toBeNull();
    expect(next()).toBeDisabled();
    expect(screen.getByText('Wähle eine andere Datei.')).toBeVisible();
  });

  it('starts step 2 at its title when step 1 led there', async () => {
    let made = false;
    const { user, link } = await open(
      { kind: 'list', channels: 3 },
      {
        'GET /admin/live/sources': () => json({ sources: made ? [source()] : [] }),
        'POST /admin/live/sources': () => {
          made = true;
          return json(source(), 201);
        },
      },
    );
    await user.type(link, 'https://tv.anbieter.example/liste.m3u');
    await screen.findByRole('heading', { name: 'M3U-Liste mit 3 Kanälen' }, { timeout: 3000 });
    await user.click(next());
    await waitFor(
      () =>
        expect(
          screen.getByRole('heading', { level: 2, name: 'Welche Kanallisten möchtest du?' }),
        ).toHaveFocus(),
      { timeout: 3000 },
    );
  });

  it('says how many channels come by multicast and unicast, and makes a source with a draft', async () => {
    const { calls, user, link, history } = await open(
      { kind: 'list', channels: 300, multicastChannels: 200 },
      { 'POST /admin/live/sources': () => json(source(), 201) },
    );
    expect(next()).toBeDisabled();
    await user.type(link, 'https://tv.anbieter.example/liste.m3u');
    expect(
      await screen.findByRole('heading', { name: 'M3U-Liste mit 300 Kanälen' }, { timeout: 3000 }),
    ).toBeVisible();
    expect(screen.getByText('200 Multicast')).toBeVisible();
    expect(screen.getByText('100 Unicast')).toBeVisible();
    expect(screen.getByRole('textbox', { name: /^Name der Quelle/ })).toHaveValue('anbieter');
    await user.click(next());
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv/quelle/7/einrichten'));
    expect(of(calls, 'POST', '/admin/live/sources')[0]?.body).toEqual({
      name: 'anbieter',
      setup: true,
      address: 'https://tv.anbieter.example/liste.m3u',
    });
  });

  it('reads an address in the home network only after a yes', async () => {
    const { calls, user, link } = await open(
      { kind: 'list', localRead: true },
      {
        'POST /admin/live/sources': () => json(source(), 201),
      },
    );
    await user.type(link, 'http://192.168.1.5/tv.m3u');
    const yes = await screen.findByRole(
      'button',
      { name: 'Ja, diese Adresse lesen' },
      { timeout: 3000 },
    );
    expect(next()).toBeDisabled();
    await user.click(yes);
    await user.type(screen.getByRole('textbox', { name: /^Name der Quelle/ }), 'Zu Hause');
    await user.click(next());
    await waitFor(() => expect(of(calls, 'POST', '/admin/live/sources')).toHaveLength(1));
    expect(of(calls, 'POST', '/admin/live/sources')[0]?.body).toMatchObject({
      address: 'http://192.168.1.5/tv.m3u',
      allowLocal: true,
    });
  });

  it('sends a programme source to the programme data', async () => {
    const { user, link } = await open({ kind: 'guide' });
    await user.type(link, 'https://epg.example/guide.xml');
    expect(
      await screen.findByRole('link', { name: 'Zu den Programmdaten' }, { timeout: 3000 }),
    ).toHaveAttribute('href', '/admin/tv?tab=programmdaten');
    expect(next()).toBeDisabled();
  });

  it('names a source of the same provider that is there already', async () => {
    const { user, link } = await open(
      { kind: 'list', channels: 3 },
      {
        'GET /admin/live/sources': () =>
          json({ sources: [source({ id: 4, name: 'Schon da', setup: false })] }),
      },
    );
    await user.type(link, 'https://tv.anbieter.example/andere.m3u');
    expect(
      await screen.findByText(
        'Von diesem Anbieter gibt es schon «Schon da»',
        {},
        { timeout: 3000 },
      ),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Kanallisten ändern' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten',
    );
    expect(next()).toBeEnabled();
  });

  it('checks an address with a login only after the field is left, and keeps no password', async () => {
    const { calls, user, link, history } = await open(
      {
        kind: 'xtream',
        xtream: { server: 'http://panel.example:8080', username: 'lena' },
      },
      { 'POST /admin/live/sources': () => problem(502, 'live_source_failed') },
    );
    await user.type(link, 'http://panel.example:8080/get.php?username=lena&password=pw-FAKE');
    await act(() => new Promise((resolve) => setTimeout(resolve, 900)));
    expect(of(calls, 'POST', '/admin/live/sources/probe')).toHaveLength(0);
    await user.tab();
    expect(await screen.findByRole('heading', { name: 'Zugang von lena (Xtream)' })).toBeVisible();
    expect(traces(history.location.href)).not.toContain('pw-FAKE');
    await user.click(next());
    await waitFor(() => expect(of(calls, 'POST', '/admin/live/sources')).toHaveLength(1));
    expect(of(calls, 'POST', '/admin/live/sources')[0]?.body).toMatchObject({ asXtream: true });
    // Refused: the reason is said, without the login.
    await waitFor(() => expect(next()).toBeEnabled());
    expect(traces(history.location.href)).not.toContain('pw-FAKE');
  });

  it('takes a login from its three fields; the password stands only in its field', async () => {
    const { calls, user, history } = await open(
      { kind: 'list' },
      {
        'POST /admin/live/sources': () => json(source({ kind: 'xtream' }), 201),
      },
    );
    await user.click(screen.getByRole('button', { name: 'Mit Benutzer und Passwort anmelden' }));
    await user.type(screen.getByRole('textbox', { name: /^Server/ }), 'http://panel.example:8080');
    await user.type(screen.getByRole('textbox', { name: /^Benutzer/ }), 'lena');
    await user.type(screen.getByLabelText(/^Passwort/), 'pw-FAKE');
    expect(traces(history.location.href)).not.toContain('pw-FAKE');
    await user.click(next());
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv/quelle/7/einrichten'));
    expect(of(calls, 'POST', '/admin/live/sources')[0]?.body).toEqual({
      name: 'panel',
      setup: true,
      xtream: { server: 'http://panel.example:8080', username: 'lena', password: 'pw-FAKE' },
    });
  });

  it('proposes a name from the address, the number of a server without a name', () => {
    expect(suggestedName('https://tv.anbieter.example/x')).toBe('anbieter');
    expect(suggestedName('udp://@239.1.1.1:5000')).toBe('239.1.1.1');
    expect(suggestedName('http://[2001:db8::1]:8080/x')).toBe('2001:db8::1');
    expect(suggestedName('nichts')).toBe('');
  });
});

describe('the draft of a source', () => {
  function open(extra: Routes = {}, path = '/admin/tv/quelle/7/einrichten?schritt=2') {
    const api = mockApi(routes(extra));
    const view = renderApp(path);
    return { ...api, ...view, user: userEvent.setup() };
  }
  const withArena: LiveSetup = {
    ...emptySetup,
    step: 3,
    changes: { lists: [{ key: 'a', name: 'Sport', add: [{ entryId: 1 }], remove: [] }] },
  };

  it('puts a channel into a new list by a press and stores the draft with it', async () => {
    const { calls, user } = open();
    expect(
      await screen.findByRole('heading', { level: 2, name: 'Welche Kanallisten möchtest du?' }),
    ).toBeVisible();
    const on = screen.getByRole('button', { name: 'Weiter: Programm' });
    expect(on).toBeDisabled();
    await user.type(screen.getByRole('textbox', { name: 'Name der neuen Kanalliste' }), 'Abend');
    await user.click(screen.getByRole('button', { name: 'Erstellen' }));
    // With the first list the step is about its channels.
    expect(
      screen.getByRole('heading', { level: 2, name: 'Fülle deine Kanallisten' }),
    ).toBeVisible();
    await user.click(await screen.findByRole('button', { name: /^Arena 1/ }));
    expect(screen.getByRole('button', { name: /^Arena 1/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(on).toBeEnabled();
    await waitFor(
      () => {
        const last = of(calls, 'PUT', '/admin/live/sources/7/setup').at(-1)?.body as LiveSetup;
        expect(last.changes.lists?.[0]).toMatchObject({ name: 'Abend', add: [{ entryId: 1 }] });
      },
      { timeout: 3000 },
    );
  });

  it('puts in everything the search finds, and takes it back', async () => {
    const { user } = open({ 'GET /admin/live/sources/7/setup': () => json(withArena) });
    await user.type(await screen.findByRole('searchbox', { name: 'Kanal suchen' }), 'arena');
    await user.click(await screen.findByRole('button', { name: 'Übrige 1 hinzufügen' }));
    expect(screen.getByRole('button', { name: /^Sport 2 Kanäle/ })).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Rückgängig' }));
    expect(screen.getByRole('button', { name: /^Sport 1 Kanal/ })).toBeVisible();
  });

  it('sends a change right before a reload at once, and does not send it twice', async () => {
    const { user, calls } = open({ 'GET /admin/live/sources/7/setup': () => json(withArena) });
    await user.click(await screen.findByRole('button', { name: /^Arena 2/ }));
    const puts = () => of(calls, 'PUT', '/admin/live/sources/7/setup');
    const before = puts().length;
    act(() => {
      window.dispatchEvent(new PageTransitionEvent('pagehide'));
    });
    await waitFor(() => expect(puts()).toHaveLength(before + 1));
    expect(puts().at(-1)).toMatchObject({
      keepalive: true,
      body: { changes: { lists: [{ add: [{ entryId: 1 }, { entryId: 2 }] }] } },
    });
    act(() => {
      window.dispatchEvent(new PageTransitionEvent('pagehide'));
    });
    expect(puts()).toHaveLength(before + 1);
  });

  it('says when the draft could not be stored, and tries again', async () => {
    let fail = true;
    const { user, calls } = open({
      'GET /admin/live/sources/7/setup': () => json(withArena),
      'PUT /admin/live/sources/7/setup': (call) =>
        fail ? problem(500, 'internal') : storedDraft(call),
    });
    await user.click(await screen.findByRole('button', { name: /^Arena 2/ }));
    const said = await screen.findByText(
      'Der Entwurf liess sich nicht sichern',
      {},
      { timeout: 3000 },
    );
    expect(said).toBeVisible();
    fail = false;
    const before = of(calls, 'PUT', '/admin/live/sources/7/setup').length;
    await user.click(screen.getByRole('button', { name: 'Erneut versuchen' }));
    await waitFor(() => expect(said).not.toBeInTheDocument());
    expect(of(calls, 'PUT', '/admin/live/sources/7/setup').length).toBeGreaterThan(before);
  });

  it('is discarded only after a question, and only as a draft', async () => {
    const { calls, fetchMock, user, history } = open({
      'DELETE /admin/live/sources/7': () => new Response(null, { status: 204 }),
    });
    await user.click(await screen.findByRole('button', { name: 'Entwurf verwerfen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Entwurf verwerfen?' });
    expect(of(calls, 'DELETE', '/admin/live/sources/7')).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: 'Entwurf verwerfen' }));
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv'));
    const sent = fetchMock.mock.calls
      .map(([input]) => input)
      .find((one) => one.method === 'DELETE');
    expect(new URL(sent!.url).searchParams.get('onlySetup')).toBe('true');
  });

  it('keeps a source that was saved elsewhere meanwhile', async () => {
    const { user, history } = open({
      'DELETE /admin/live/sources/7': () => problem(409, 'live_setup_done'),
    });
    await user.click(await screen.findByRole('button', { name: 'Entwurf verwerfen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Entwurf verwerfen?' });
    await user.click(within(dialog).getByRole('button', { name: 'Entwurf verwerfen' }));
    expect(await screen.findByText('«anbieter» ist schon eingerichtet')).toBeVisible();
    expect(history.location.pathname).toBe('/admin/tv/quelle/7/einrichten');
  });

  it('shows the way to the channel lists once the draft is gone', async () => {
    open({ 'GET /admin/live/sources/7/setup': () => problem(409, 'live_setup_done') });
    expect(await screen.findByText('«anbieter» ist schon eingerichtet')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Kanallisten öffnen' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten',
    );
  });

  it('says that the source is gone when it was discarded in another window', async () => {
    let gone = false;
    const { user } = open({
      'GET /admin/live/sources': () => json({ sources: gone ? [] : [source()] }),
      'GET /admin/live/sources/7/setup': () => json(withArena),
      'PUT /admin/live/sources/7/setup': (call) =>
        gone ? problem(404, 'not_found') : storedDraft(call),
    });
    const other = await screen.findByRole('button', { name: /^Arena 2/ });
    gone = true;
    await user.click(other);
    expect(
      await screen.findByText('Diese Quelle gibt es nicht mehr', {}, { timeout: 3000 }),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Zu Fernsehen' })).toHaveAttribute('href', '/admin/tv');
  });

  it('works the programme out without the channels that lose their last list', async () => {
    const member = { ref: { entryId: 3 }, channelId: 103, name: 'Kinderkanal', number: 3 };
    const { calls } = open(
      {
        'GET /admin/live/lists': () =>
          json({
            lists: [{ id: 3, name: 'Kinder', hidden: false, count: 1, first: [] }],
            withoutList: 0,
          }),
        'GET /admin/live/lists/3/members': () => json({ members: [member] }),
        'GET /admin/live/sources/7/setup': () =>
          json({
            ...withArena,
            changes: {
              lists: [
                ...(withArena.changes.lists ?? []),
                { groupId: 3, add: [], remove: [{ entryId: 3 }] },
              ],
            },
            guide: { kind: 'source', sourceId: 50 },
          }),
        'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
        'POST /admin/live/epg/match': () => json({ matches: [], loading: false, needsLoad: false }),
      },
      '/admin/tv/quelle/7/einrichten?schritt=3',
    );
    await waitFor(() =>
      expect(of(calls, 'POST', '/admin/live/epg/match').map((call) => call.body)).toEqual([
        { refs: [{ entryId: 1 }], removed: [{ entryId: 3 }], guideSourceId: 50 },
      ]),
    );
  });

  it('leaves the focus alone when the page is opened from outside', async () => {
    open();
    const title = await screen.findByRole('heading', { level: 2, name: /^Welche Kanallisten/ });
    await screen.findByRole('textbox', { name: 'Name der neuen Kanalliste' });
    expect(title).not.toHaveFocus();
  });

  it('goes back to step 1, renames the source there and makes no second one', async () => {
    let name = 'anbieter';
    const { calls, user, history } = open(
      {
        'GET /admin/live/sources': () => json({ sources: [source({ name })] }),
        'GET /admin/live/sources/7/setup': () => json(withArena),
        'PATCH /admin/live/sources/7': (call) => {
          name = (call.body as { name: string }).name;
          return json(source({ name }));
        },
      },
      '/admin/tv/quelle/7/einrichten?schritt=2',
    );
    await user.click(await screen.findByRole('button', { name: 'Zurück' }));
    const title = await screen.findByRole('heading', { level: 2, name: 'Deine Quelle' });
    await waitFor(() => expect(title).toHaveFocus());
    expect(history.location.search).toContain('schritt=1');
    // Its address may carry a login: only what it is called and how much it has.
    expect(document.body.textContent).not.toContain(source().origin);
    const field = screen.getByRole('textbox', { name: /^Name der Quelle/ });
    await user.clear(field);
    await user.type(field, 'Zu Hause');
    await user.click(screen.getByRole('button', { name: 'Weiter: Kanallisten' }));
    expect(await screen.findByRole('button', { name: /^Arena 1/ })).toBeVisible();
    expect(of(calls, 'PATCH', '/admin/live/sources/7').map((call) => call.body)).toEqual([
      { name: 'Zu Hause' },
    ]);
    expect(of(calls, 'POST', '/admin/live/sources')).toHaveLength(0);
  });

  it('says that the new name was not stored when step 1 is left already', async () => {
    let refuse: (answer: Response) => void = () => undefined;
    const { user } = open(
      {
        'GET /admin/live/sources/7/setup': () => json(withArena),
        'PATCH /admin/live/sources/7': () =>
          new Promise<Response>((resolve) => {
            refuse = resolve;
          }),
      },
      '/admin/tv/quelle/7/einrichten?schritt=1',
    );
    const field = await screen.findByRole('textbox', { name: /^Name der Quelle/ });
    await user.clear(field);
    await user.type(field, 'Zu Hause');
    // Leaving the field stores the name; the step is gone before the answer.
    const steps = screen.getByRole('navigation', { name: 'Schritte' });
    await user.click(within(steps).getByRole('button', { name: /Kanallisten/ }));
    await screen.findByRole('button', { name: /^Arena 1/ });
    refuse(problem(500, 'internal'));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Der neue Name der Quelle wurde nicht gespeichert',
    );
    await user.click(screen.getByRole('button', { name: 'Name ändern' }));
    expect(await screen.findByRole('heading', { level: 2, name: 'Deine Quelle' })).toBeVisible();
    expect(screen.queryByText('Der neue Name der Quelle wurde nicht gespeichert')).toBeNull();
  });

  it('stays with «Später weitermachen» until the new name is stored, and says a refusal', async () => {
    const answers: ((answer: Response) => void)[] = [];
    const { user, history } = open(
      {
        'GET /admin/live/sources/7/setup': () => json(withArena),
        'PATCH /admin/live/sources/7': () =>
          new Promise<Response>((resolve) => answers.push(resolve)),
      },
      '/admin/tv/quelle/7/einrichten?schritt=1',
    );
    const field = await screen.findByRole('textbox', { name: /^Name der Quelle/ });
    await user.clear(field);
    await user.type(field, 'Zu Hause');
    const later = screen.getByRole('button', { name: /^Später weitermachen/ });
    await user.click(later);
    expect(answers).toHaveLength(1);
    expect(history.location.pathname).toBe('/admin/tv/quelle/7/einrichten');
    answers[0]?.(problem(500, 'internal'));
    expect(await screen.findByRole('alert')).toBeVisible();
    expect(history.location.pathname).toBe('/admin/tv/quelle/7/einrichten');
    // Said once: the next press leaves with the old name.
    await user.click(screen.getByRole('button', { name: /^Später weitermachen/ }));
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv'));
    expect(answers).toHaveLength(1);
  });

  it.each([
    ['leaves once the new name is stored', false, '/admin/tv'],
    ['stays when the reader went on to another step', true, '/admin/tv/quelle/7/einrichten'],
  ])('with «Später weitermachen» %s', async (_, goesOn, path) => {
    let answer: (answer: Response) => void = () => undefined;
    const { user, history } = open(
      {
        'GET /admin/live/sources/7/setup': () => json(withArena),
        'PATCH /admin/live/sources/7': () =>
          new Promise<Response>((resolve) => {
            answer = resolve;
          }),
      },
      '/admin/tv/quelle/7/einrichten?schritt=1',
    );
    const field = await screen.findByRole('textbox', { name: /^Name der Quelle/ });
    await user.clear(field);
    await user.type(field, 'Zu Hause');
    await user.click(screen.getByRole('button', { name: /^Später weitermachen/ }));
    if (goesOn) {
      const steps = screen.getByRole('navigation', { name: 'Schritte' });
      await user.click(within(steps).getByRole('button', { name: /Kanallisten/ }));
      await screen.findByRole('button', { name: /^Arena 1/ });
    }
    answer(json(source({ name: 'Zu Hause' })));
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    await waitFor(() => expect(history.location.pathname).toBe(path));
  });

  it('takes the word of a refused name back once the next one is on its way', async () => {
    const answers: ((answer: Response) => void)[] = [];
    const { user } = open(
      {
        'GET /admin/live/sources/7/setup': () => json(withArena),
        'PATCH /admin/live/sources/7': () =>
          new Promise<Response>((resolve) => answers.push(resolve)),
      },
      '/admin/tv/quelle/7/einrichten?schritt=1',
    );
    const said = 'Der neue Name der Quelle wurde nicht gespeichert';
    const steps = () => within(screen.getByRole('navigation', { name: 'Schritte' }));
    const rename = async (name: string) => {
      const field = await screen.findByRole('textbox', { name: /^Name der Quelle/ });
      await user.clear(field);
      await user.type(field, name);
      await user.click(steps().getByRole('button', { name: /Kanallisten/ }));
      await screen.findByRole('button', { name: /^Arena 1/ });
    };
    await rename('Zu Hause');
    answers[0]?.(problem(500, 'internal'));
    expect(await screen.findByText(said)).toBeVisible();
    // Back by the steps, not by the button of the message: only the next try ends it.
    await user.click(steps().getByRole('button', { name: /Quelle/ }));
    expect(await screen.findByText(said)).toBeVisible();
    await rename('Daheim');
    expect(answers).toHaveLength(2);
    expect(screen.queryByText(said)).toBeNull();
    answers[1]?.(json(source({ name: 'Daheim' })));
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    expect(screen.queryByText(said)).toBeNull();
  });

  it('says why there are fewer channels than the provider counts', async () => {
    const { user } = open({
      'GET /admin/live/sources': () =>
        json({
          sources: [source({ offer: { total: 5, offered: 5, newGroups: 0, newEntries: 0 } })],
        }),
      'GET /admin/live/sources/7/setup': () => json(withArena),
    });
    const merged = /^5 Einträge, 3 Kanäle: gleiche Kanäle in mehreren Qualitäten/;
    expect(await screen.findByText(merged)).toBeVisible();
    // Of a search it would be wrong: fewer hits are no merged qualities.
    await user.type(screen.getByRole('searchbox'), 'Arena');
    await waitFor(() => expect(screen.queryByText(merged)).toBeNull());
    await user.click(await screen.findByRole('button', { name: 'Zurück' }));
    await screen.findByRole('heading', { level: 2, name: 'Deine Quelle' });
    expect(await screen.findByText(merged)).toBeVisible();
  });

  it('says nothing of merged qualities when both numbers are the same', async () => {
    open({
      'GET /admin/live/sources': () =>
        json({
          sources: [source({ offer: { total: 3, offered: 3, newGroups: 0, newEntries: 0 } })],
        }),
      'GET /admin/live/sources/7/setup': () => json(withArena),
    });
    await screen.findByRole('button', { name: /^Arena 1/ });
    expect(screen.queryByText(/sind zusammengefasst/)).toBeNull();
  });

  it('leads back to step 1 by its mark in the steps as well', async () => {
    const { user } = open({ 'GET /admin/live/sources/7/setup': () => json(withArena) });
    const steps = await screen.findByRole('navigation', { name: 'Schritte' });
    await user.click(within(steps).getByRole('button', { name: /Quelle/ }));
    expect(await screen.findByRole('heading', { level: 2, name: 'Deine Quelle' })).toBeVisible();
  });

  it('takes another source only after a question, and starts over', async () => {
    let gone = false;
    const { calls, user, history } = open(
      {
        'GET /admin/live/sources': () => json({ sources: gone ? [] : [source()] }),
        'GET /admin/live/sources/7/setup': () => json(withArena),
        'DELETE /admin/live/sources/7': () => {
          gone = true;
          return new Response(null, { status: 204 });
        },
      },
      '/admin/tv/quelle/7/einrichten?schritt=1',
    );
    await user.click(await screen.findByRole('button', { name: 'Andere Quelle nehmen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Andere Quelle nehmen?' });
    expect(of(calls, 'DELETE', '/admin/live/sources/7')).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: 'Verwerfen und neu beginnen' }));
    await waitFor(() => expect(history.location.pathname).toBe('/admin/tv/neu'));
    expect(await screen.findByRole('textbox', { name: /^Link zur Quelle/ })).toHaveValue('');
  });

  it('says that it saves only after the yes to «Was wegfällt»', async () => {
    const { calls, user } = open(
      {
        'GET /admin/live/lists': () =>
          json({
            lists: [{ id: 3, name: 'Kinder', hidden: false, count: 1, first: [] }],
            withoutList: 0,
          }),
        'GET /admin/live/lists/3/members': () => json({ members: [] }),
        'GET /admin/live/sources/7/setup': () =>
          json({
            ...withArena,
            changes: { ...withArena.changes, deletedGroupIds: [3] },
            guide: { kind: 'none' },
          }),
        'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
        'POST /admin/live/lists': (call) =>
          (call.body as { dryRun?: boolean }).dryRun
            ? json({ ...nothingSaved, removal: facts })
            : new Promise<Response>(() => undefined),
      },
      '/admin/tv/quelle/7/einrichten?schritt=3',
    );
    await user.click(await screen.findByRole('button', { name: 'Speichern und fertigstellen' }));
    const dialog = await screen.findByRole('dialog');
    expect(screen.queryByText('Wird gespeichert …')).toBeNull();
    const buttons = within(dialog).getAllByRole('button');
    await user.click(buttons.at(-1)!);
    expect(await screen.findByText('Wird gespeichert …')).toBeVisible();
    expect(of(calls, 'POST', '/admin/live/lists')).toHaveLength(2);
  });

  it('says in plain words that the changes are too many, before «Was wegfällt»', async () => {
    const { user } = open(
      {
        'GET /admin/live/lists': () =>
          json({
            lists: [{ id: 3, name: 'Kinder', hidden: false, count: 1, first: [] }],
            withoutList: 0,
          }),
        'GET /admin/live/lists/3/members': () => json({ members: [] }),
        'GET /admin/live/sources/7/setup': () =>
          json({
            ...withArena,
            changes: { ...withArena.changes, deletedGroupIds: [3] },
            guide: { kind: 'none' },
          }),
        'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
        'POST /admin/live/lists': () =>
          problem(422, 'validation_failed', { errors: [{ field: 'changes', code: 'too_many' }] }),
      },
      '/admin/tv/quelle/7/einrichten?schritt=3',
    );
    await user.click(await screen.findByRole('button', { name: 'Speichern und fertigstellen' }));
    expect(await screen.findByText(/^Zu viele Änderungen auf einmal/)).toBeVisible();
  });

  it('saves lists, mappings and the end of the draft in one request', async () => {
    const { calls, user, history } = open(
      {
        'GET /admin/live/sources': () => json({ sources: [source({ kind: 'xtream' })] }),
        'GET /admin/live/sources/7/setup': () => json({ ...withArena, guide: { kind: 'none' } }),
        'POST /admin/live/lists': (call) =>
          json({
            ...nothingSaved,
            ...((call.body as { dryRun?: boolean }).dryRun
              ? {}
              : { created: [{ key: 'a', groupId: 11 }] }),
          }),
      },
      '/admin/tv/quelle/7/einrichten?schritt=3',
    );
    await user.click(await screen.findByRole('button', { name: 'Speichern und fertigstellen' }));
    expect(
      await screen.findByRole('heading', { level: 2, name: 'Deine Kanäle sind bereit' }),
    ).toBeVisible();
    expect(history.location.search).toContain('schritt=5');
    const last = of(calls, 'POST', '/admin/live/lists').at(-1)?.body;
    expect(last).toMatchObject({ sourceId: 7, mappings: [] });
    expect((last as { dryRun?: boolean }).dryRun).not.toBe(true);
  });
});

describe('whether the draft needs the network step', () => {
  const draft: LiveSetup = {
    revision: 0,
    step: 3,
    changes: { lists: [{ key: 'a', name: 'Sport', add: [{ entryId: 1 }], remove: [] }] },
    guide: { kind: 'none' },
    mappings: [],
  };
  const multicast: LiveGrantProposal = {
    sourceId: 7,
    kind: 'multicast',
    summary: '239.77.0.0/24, Port 5000',
    count: 1,
    items: [{ target: '239.77.0.1', port: 5000, scheme: 'udp', channels: 1 }],
    draft: true,
  };
  const open = (extra: Routes, step = 3) => {
    const api = mockApi(
      routes({
        'GET /admin/live/sources/7/setup': () => json(draft),
        'GET /admin/live/multicast': () =>
          json({
            companion: 'running',
            interfaces: [{ name: 'eth0', isDefault: true }],
            configured: 'yes',
            switch: { state: 'ready' },
          }),
        ...extra,
      }),
    );
    const view = renderApp(`/admin/tv/quelle/7/einrichten?schritt=${step}`);
    return { ...api, ...view, user: userEvent.setup() };
  };

  it('knows it from the proposals of the stored draft, and waits for them', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { user, history } = open({
      'GET /admin/live/grants': () => new Promise<Response>((resolve) => (answer = resolve)),
    });
    await screen.findByRole('heading', { level: 2, name: 'Was läuft auf deinen Kanälen?' });
    // Neither «Netzwerk» nor «Speichern» is said before the server knows.
    expect(await screen.findByRole('button', { name: /^Weiter$/ })).toHaveAttribute(
      'aria-disabled',
      'true',
    );
    expect(screen.queryByRole('button', { name: 'Speichern und fertigstellen' })).toBeNull();
    act(() => answer(json({ proposals: [multicast], grants: [] })));
    await user.click(await screen.findByRole('button', { name: 'Weiter: Netzwerk' }));
    expect(history.location.search).toContain('schritt=4');
  });

  it('offers no way on before the programme is chosen', async () => {
    open({
      'GET /admin/live/sources/7/setup': () => json({ ...draft, guide: undefined }),
      'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
    });
    expect(await screen.findByRole('button', { name: 'Zurück' })).toBeVisible();
    expect(screen.queryByRole('button', { name: /^(Weiter|Speichern)/ })).toBeNull();
  });

  it('leads from «Ohne Programm» straight to the network, or saves when nothing waits there', async () => {
    const undecided = {
      'GET /admin/live/sources/7/setup': () => json({ ...draft, guide: undefined }),
    };
    const first = open({
      ...undecided,
      'GET /admin/live/grants': () => json({ proposals: [multicast], grants: [] }),
    });
    await first.user.click(await screen.findByRole('radio', { name: /^Ohne Programm/ }));
    await first.user.click(await screen.findByRole('button', { name: 'Ohne Programm weiter' }));
    expect(await screen.findByText('239.77.0.0/24, Port 5000')).toBeVisible();
    expect(of(first.calls, 'POST', '/admin/live/lists')).toHaveLength(0);
    first.unmount();

    const { user, calls } = open({
      ...undecided,
      'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
      'POST /admin/live/lists': () => json(nothingSaved),
    });
    await user.click(await screen.findByRole('radio', { name: /^Ohne Programm/ }));
    await user.click(await screen.findByRole('button', { name: 'Speichern und fertigstellen' }));
    expect(
      await screen.findByRole('heading', { level: 2, name: 'Deine Kanäle sind bereit' }),
    ).toBeVisible();
    expect(of(calls, 'POST', '/admin/live/lists').at(-1)?.body).toMatchObject({ mappings: [] });
  });

  it('stays at the network step after a reload', async () => {
    open({ 'GET /admin/live/grants': () => json({ proposals: [multicast], grants: [] }) }, 4);
    expect(await screen.findByText('239.77.0.0/24, Port 5000')).toBeVisible();
  });

  it('saves at the end of step 3 when only another source waits', async () => {
    open({
      'GET /admin/live/grants': () =>
        json({ proposals: [{ ...multicast, sourceId: 8 }], grants: [] }),
    });
    expect(
      await screen.findByRole('button', { name: 'Speichern und fertigstellen' }),
    ).toBeVisible();
  });

  it('goes to the network by what the save says when the server does not answer', async () => {
    const { user, history } = open({
      'GET /admin/live/grants': () => problem(500, 'internal'),
      'POST /admin/live/lists': () =>
        json({ ...nothingSaved, networkOpen: [{ sourceId: 7, kind: 'multicast', count: 1 }] }),
    });
    await user.click(await screen.findByRole('button', { name: 'Speichern und fertigstellen' }));
    await waitFor(() => expect(history.location.search).toContain('schritt=4'));
  });
});

describe('the tab «Kanallisten»', () => {
  const member = (id: number, name: string): LiveListMember => ({
    ref: { entryId: id },
    channelId: 100 + id,
    name,
    number: id,
    sourceId: 7,
    sourceName: 'anbieter',
    quality: 'HD',
    epgMode: 'id',
    enabled: id !== 2,
    multicast: false,
    missing: false,
    hasLogo: false,
  });
  const members = [member(1, 'Arena 1'), member(2, 'Arena 2')];
  const list: LiveList = {
    id: 3,
    name: 'Sport',
    hidden: false,
    count: 2,
    first: members,
  };

  async function open(extra: Routes = {}, path = '/admin/tv?tab=kanallisten') {
    const api = mockApi(
      routes({
        'GET /admin/live/sources': () => json({ sources: [source({ setup: false })] }),
        'GET /admin/live/lists': () => json({ lists: [list], withoutList: 0 }),
        'GET /admin/live/lists/3/members': () => json({ members }),
        'POST /admin/live/sources/7/entries/search': search([
          tile(1, 'Arena 1', { groupIds: [3], channelId: 101 }),
          tile(2, 'Arena 2', { groupIds: [3], channelId: 102 }),
          tile(3, 'Kinderkanal'),
        ]),
        ...extra,
      }),
    );
    const view = renderApp(path);
    const user = userEvent.setup();
    await screen.findByRole('button', { name: /^Sport 2 Kanäle/ });
    return { ...api, ...view, user };
  }
  const takeArenaOut = async (user: ReturnType<typeof userEvent.setup>) => {
    await user.click(await screen.findByRole('button', { name: /^Arena 1/ }));
    return screen.findByRole('button', { name: 'Änderungen speichern' });
  };

  it('asks before channels leave television; a no keeps the changes', async () => {
    const { calls, user } = await open({
      'POST /admin/live/lists': (call) =>
        json({
          ...nothingSaved,
          removed: 1,
          ...((call.body as { dryRun?: boolean }).dryRun ? { removal: facts } : {}),
        }),
    });
    const save = await takeArenaOut(user);
    await user.click(save);
    const dialog = await screen.findByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    expect(within(dialog).getByText('2 Aufnahmeregeln nehmen dort nichts mehr auf.')).toBeVisible();
    expect(within(dialog).getByText('1 geplante Aufnahme fällt aus.')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Abbrechen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(save).toBeVisible();
    expect(of(calls, 'POST', '/admin/live/lists')).toHaveLength(1);

    await user.click(save);
    await user.click(await screen.findByRole('button', { name: 'Speichern und herausnehmen' }));
    expect(await screen.findByText('Kanallisten gespeichert.')).toBeVisible();
    expect(of(calls, 'POST', '/admin/live/lists').at(-1)?.body).toMatchObject({
      changes: { lists: [{ groupId: 3, remove: [{ entryId: 1 }] }] },
    });
  });

  it('goes on to the network step when the saved channels need it', async () => {
    const { user, history } = await open({
      'GET /admin/live/sources/7/setup': () => problem(409, 'live_setup_done'),
      'POST /admin/live/lists': (call) =>
        json({
          ...nothingSaved,
          networkOpen: (call.body as { dryRun?: boolean }).dryRun
            ? []
            : [{ sourceId: 7, kind: 'multicast', count: 1 }],
        }),
    });
    await user.click(await screen.findByRole('button', { name: /^Kinderkanal/ }));
    await user.click(await screen.findByRole('button', { name: 'Änderungen speichern' }));
    expect(
      await screen.findByRole('heading', { level: 2, name: 'Netzwerk freigeben' }),
    ).toBeVisible();
    expect(history.location.pathname).toBe('/admin/tv/quelle/7/einrichten');
  });

  it('discards the changes with another tab and brings them back on request', async () => {
    const { user } = await open();
    await takeArenaOut(user);
    await user.click(screen.getByRole('tab', { name: 'Programmdaten' }));
    expect(
      await screen.findByText('Die Änderungen an den Kanallisten sind verworfen.'),
    ).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Rückgängig' }));
    expect(await screen.findByRole('button', { name: /^Sport 1 Kanal/ })).toBeVisible();
  });

  it('marks a channel switched off by hand, and moves a channel by the number of its place', async () => {
    const { user } = await open();
    await user.click(screen.getByRole('button', { name: /^In der Liste/ }));
    const rows = await screen.findByRole('list', { name: 'Kanäle in «Sport»' });
    expect(within(rows).getByText('Ausgeschaltet')).toBeVisible();
    const place = within(rows).getByRole('textbox', { name: 'Platz von Arena 2' });
    await user.clear(place);
    await user.type(place, '1{Enter}');
    await waitFor(() =>
      expect(within(rows).getAllByRole('textbox')[0]).toHaveAccessibleName('Platz von Arena 2'),
    );
  });

  it('keeps the changes and says why when the save is refused', async () => {
    const { user } = await open({
      'POST /admin/live/lists': () =>
        problem(422, 'validation_failed', {
          errors: [{ field: 'changes.lists.0.name', code: 'taken' }],
        }),
    });
    const save = await takeArenaOut(user);
    await user.click(save);
    expect(await screen.findByText('Nicht gespeichert')).toBeVisible();
    expect(screen.getByText(/^Ein Name geht nicht oder ist inzwischen vergeben\./)).toBeVisible();
    expect(save).toBeEnabled();
  });

  it('answers the old page of a source with its search, until the reader searches', async () => {
    const { calls, user, history } = await open({}, '/admin/tv/sources/7?q=arena');
    expect(history.location.href).toBe('/admin/tv?tab=kanallisten&quelle=7&suche=arena');
    const search = await screen.findByRole('searchbox', { name: 'Kanal suchen' });
    expect(search).toHaveValue('arena');
    expect(await screen.findByRole('button', { name: /^Arena 1/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: /^Kinderkanal/ })).toBeNull();
    expect(
      of(calls, 'POST', '/admin/live/sources/7/entries/search').map((call) => call.body),
    ).toContainEqual(expect.objectContaining({ q: 'arena' }));
    // With changes too: the link goes without the question about unsaved changes.
    await user.click(screen.getByRole('button', { name: /^Arena 1/ }));
    await user.clear(search);
    await user.type(search, 'kinder');
    expect(await screen.findByRole('button', { name: /^Kinderkanal/ })).toBeVisible();
    expect(history.location.href).toBe('/admin/tv?tab=kanallisten');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(screen.getByRole('button', { name: 'Änderungen speichern' })).toBeVisible();
  });

  it('shows the channels new since a sync from the link of the report', async () => {
    const { user, history } = await open(
      {
        'POST /admin/live/sources/7/entries/search': (call) =>
          search(
            (call.body as { onlyNew?: boolean }).onlyNew
              ? [tile(3, 'Kinderkanal', { new: true })]
              : tiles,
          )(call),
      },
      '/admin/tv/sources/7?new=true',
    );
    expect(history.location.href).toBe('/admin/tv?tab=kanallisten&quelle=7&neue=true');
    expect(await screen.findByRole('button', { name: /^Kinderkanal/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: /^Arena 1/ })).toBeNull();
    expect(screen.getByRole('button', { name: /^Neue 1/ })).toHaveAttribute('aria-pressed', 'true');
    await user.click(screen.getByRole('button', { name: /^Alle 3/ }));
    expect(await screen.findByRole('button', { name: /^Arena 1/ })).toBeVisible();
    expect(history.location.href).toBe('/admin/tv?tab=kanallisten');
  });

  it('starts with the source the link names, not with the first one', async () => {
    const { calls } = await open(
      {
        'GET /admin/live/sources': () =>
          json({
            sources: [source({ setup: false }), source({ id: 8, name: 'zweite', setup: false })],
          }),
        'POST /admin/live/sources/8/entries/search': (call) =>
          search(
            (call.body as { onlyNew?: boolean }).onlyNew
              ? [tile(3, 'Kinderkanal', { new: true })]
              : tiles,
          )(call),
        'GET /admin/live/sources/8/suggestions': () => json({ suggestions: [] }),
      },
      '/admin/tv?tab=kanallisten&quelle=8&neue=true',
    );
    expect(await screen.findByRole('button', { name: /^Kinderkanal/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /^Neue 1/ })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('combobox', { name: 'Kanäle aus' })).toHaveValue('8');
    expect(of(calls, 'POST', '/admin/live/sources/7/entries/search')).toHaveLength(0);
  });

  it.each(['/admin/tv?tab=gruppen', '/admin/tv/sources/gone'])(
    'answers the old address %s',
    async (path) => {
      const { history } = await open({}, path);
      expect(history.location.href).toBe('/admin/tv?tab=kanallisten');
      expect(screen.getByRole('tab', { name: 'Kanallisten', selected: true })).toBeVisible();
    },
  );
});
