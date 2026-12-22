import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveAdminChannel, LiveSettings, LiveSource, LiveStatus } from './queries';

/** An answer of `searchLiveAdminChannels` with every channel on one page. */
const searchPage = (list: readonly unknown[]) =>
  json({ total: list.length, matching: list.length, channels: list });

// «Übersicht» and the last settings of live TV (concept 31, 11.6, 8.6, 5.6): the problems with
// label and hint by kind (a kind the page does not know gets a neutral label), viewers with
// «Beenden» after a confirmation, the device's fallback, open grants with the way to them;
// «Prüfen» in «Alle Kanäle»; «Nur im Heimnetz» and the identifier in the source dialog; the home
// networks in «Einstellungen».

const status: LiveStatus = {
  sources: [
    { id: 1, name: 'Kabel', kind: 'multicast', state: 'receiving', slots: 2, slotsInUse: 1 },
  ],
  viewers: [
    {
      id: 7,
      channelId: 11,
      channelName: 'Eins',
      profileName: 'Lena',
      since: '2026-12-11T08:00:00Z',
      form: 'original',
      paused: false,
      behindSeconds: 0,
    },
  ],
  warm: [{ channelId: 12, channelName: 'Zwei', reason: 'neighbour' }],
  openGrants: 1,
  problems: [
    {
      kind: 'proxy_names_no_device',
      since: '2026-12-11T07:00:00Z',
      channels: 3,
      detail: 'proxy_names_no_device',
    },
    {
      kind: 'guide_failed',
      since: '2026-12-11T06:00:00Z',
      sourceId: 1,
      channels: 0,
      detail: 'timeout',
    },
    { kind: 'something_new', since: '2026-12-11T05:00:00Z', channels: 1, detail: 'x' },
  ],
};

const source: LiveSource = {
  id: 1,
  name: 'Kabel',
  kind: 'multicast',
  origin: 'udp://239.0.0.1',
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 1,
  onlyAtHome: true,
  userAgent: 'Slouchcat/1.59.0',
};

const channel = {
  id: 11,
  sourceId: 1,
  sourceName: 'Kabel',
  name: 'Eins',
  number: 1,
  groupIds: [] as number[],
  enabled: true,
  keepWarm: false,
} as LiveAdminChannel;

const settings: LiveSettings = {
  lingerSeconds: 60,
  maxWarm: 8,
  maxConversions: 2,
  homeNetworks: [],
  zapping: 'both',
  pauseMinutes: 30,
  pauseBudgetGb: 10,
  pauseStore: { dir: '/cache/live-pause', state: 'ok', usedBytes: 0, freeBytes: 0, active: 0 },
};

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/status': () => json(status),
  'GET /admin/live/sources': () => json({ sources: [source] }),
  'POST /admin/live/channels/search': () => searchPage([channel]),
  'GET /admin/live/settings': () => json(settings),
  'GET /admin/live/groups': () => json({ groups: [] }),
  ...extra,
});

describe('the overview and the last settings of live TV', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('names each problem by its kind with what to do, and a neutral label for a new kind', async () => {
    mockApi(routes());
    renderApp('/admin/tv');
    const table = await screen.findByRole('table', { name: 'Probleme' });
    expect(
      within(table).getByText('Anfragen von einem eingetragenen Proxy ohne Angabe des Geräts'),
    ).toBeVisible();
    expect(within(table).getByText('3 Kanäle nur im Heimnetz')).toBeVisible();
    expect(
      within(table).getByText('Programmdaten nicht geladen: Zeitüberschreitung beim Laden'),
    ).toBeVisible();
    expect(within(table).getByText('Anderes Problem')).toBeVisible();
    expect(within(table).getByText(/X-Forwarded-For/)).toBeVisible();
    expect(screen.getByText('1 von 2 belegt')).toBeVisible();
    expect(screen.getByText('Nachbar des geschauten Kanals')).toBeVisible();
    expect(screen.getByText('Gerät unbekannt')).toBeVisible();
  });

  it('ends a viewer after the confirmation', async () => {
    const { calls } = mockApi(
      routes({ 'DELETE /admin/live/status/viewers/7': () => new Response(null, { status: 204 }) }),
    );
    renderApp('/admin/tv');
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: 'Fernsehen von Lena auf Eins beenden' }),
    );
    const dialog = await screen.findByRole('alertdialog', {
      name: 'Fernsehen von Lena beenden?',
    });
    expect(calls.some((call) => call.method === 'DELETE')).toBe(false);
    await user.click(within(dialog).getByRole('button', { name: 'Fernsehen beenden' }));
    expect(await screen.findByText('Fernsehen von Lena auf Eins beendet.')).toBeInTheDocument();
    expect(
      calls.some(
        (call) => call.method === 'DELETE' && call.path === '/admin/live/status/viewers/7',
      ),
    ).toBe(true);
  });

  it('leads into «Kanallisten» for a source with 2000 or more channels in the offer', async () => {
    const offer = (offered: number) => ({
      total: offered,
      offered,
      chosenGroups: 0,
      markedGroups: 0,
      singles: 0,
      newGroups: 0,
      newEntries: 0,
    });
    const { calls } = mockApi(
      routes({
        'GET /admin/live/sources': () =>
          json({
            sources: [
              { ...source, id: 3, name: 'Anbieter Nord', kind: 'xtream', offer: offer(2000) },
              { ...source, id: 4, name: 'Anbieter Süd', kind: 'xtream', offer: offer(1999) },
            ],
          }),
      }),
    );
    renderApp('/admin/tv');
    const title = await screen.findByText(/^Von «Anbieter Nord» sind 2.000 Kanäle im Fernsehen\.$/);
    expect(title).toBeVisible();
    expect(screen.queryByText(/Anbieter Süd» sind/)).toBeNull();
    expect(screen.getByRole('link', { name: 'Kanallisten aufräumen' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten&quelle=3',
    );
    // From the sources' own counts: no list of channels or groups is read for it.
    expect(calls.some((call) => call.path === '/admin/live/channels/search')).toBe(false);
    expect(calls.some((call) => call.path === '/admin/live/groups')).toBe(false);
  });

  it('leads from the open grants to «Quellen»', async () => {
    mockApi(routes());
    const { router } = renderApp('/admin/tv');
    const user = userEvent.setup();
    expect(await screen.findByText('1 Netzwerkfreigabe wartet auf dich')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Zu den Quellen' }));
    await waitFor(() => expect(router.state.location.search).toEqual({ tab: 'quellen' }));
  });

  it('checks a channel in «Alle Kanäle» and says when it runs', async () => {
    const { calls } = mockApi(
      routes({ 'POST /admin/live/channels/11/check': () => json({ state: 'queued' }, 202) }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    // «Kanal prüfen» stands in the channel's dialog since package 14.
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    await user.click(within(dialog).getByRole('button', { name: 'Kanal prüfen' }));
    expect(
      await screen.findByText('«Eins» wird geprüft, sobald ein Empfangsplatz frei ist.'),
    ).toBeInTheDocument();
    expect(calls.some((call) => call.path === '/admin/live/channels/11/check')).toBe(true);
  });

  it('turns «Nur im Heimnetz» off and empties the identifier of a source', async () => {
    const { calls } = mockApi(
      routes({ 'PATCH /admin/live/sources/1': () => json({ ...source, onlyAtHome: false }) }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Kabel bearbeiten' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: /Heimnetz und Kennung/ }));
    const home = within(dialog).getByRole('switch', { name: 'Nur im Heimnetz' });
    expect(home).toBeChecked();
    await user.click(home);
    await user.clear(within(dialog).getByRole('textbox', { name: 'Kennung (User-Agent)' }));
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
        onlyAtHome: false,
        userAgent: '',
      }),
    );
  });

  it('saves the home networks one per line', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/settings': (call) => json({ ...settings, ...(call.body as object) }),
      }),
    );
    renderApp('/admin/tv?tab=einstellungen');
    const user = userEvent.setup();
    const field = await screen.findByRole('textbox', { name: 'Netze des Heimnetzes' });
    expect(screen.getByText(/Eine eingetragene Liste ersetzt die Vorgabe/)).toBeVisible();
    await user.type(field, '192.168.1.0/24{Enter}fd00::/8');
    await user.click(screen.getByRole('button', { name: 'Speichern' }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
        homeNetworks: ['192.168.1.0/24', 'fd00::/8'],
      }),
    );
  });
});
