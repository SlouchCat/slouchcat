import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveSource } from './queries';

// What «Fernsehen» begins with (concept 34, section 6): nothing yet, a draft, new channels, the
// lists and the sources with a network that waits.

const source = (more: Partial<LiveSource> = {}): LiveSource => ({
  id: 7,
  kind: 'list',
  name: 'TV7',
  origin: 'https://list.example',
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 4,
  onlyAtHome: true,
  userAgent: 'Slouchcat/1.62.0',
  listVersion: 5,
  offer: {
    total: 300,
    offered: 40,
    newGroups: 0,
    newEntries: 0,
  },
  ...more,
});
const lists = {
  lists: [
    { id: 1, name: 'Schweiz', hidden: false, count: 40, first: [] },
    { id: 2, name: 'Kinder', hidden: true, count: 0, first: [] },
  ],
  withoutList: 3,
};

function server(sources: LiveSource[], extra: Routes = {}) {
  const state = { sources };
  const api = mockApi({
    ...signedIn,
    'GET /admin/live/sources': () => json({ sources: state.sources }),
    'GET /admin/live/lists': () =>
      json(state.sources.some((entry) => !entry.setup) ? lists : { lists: [], withoutList: 0 }),
    'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
    'GET /admin/live/multicast': () =>
      json({ companion: 'running', interfaces: [], configured: 'yes', switch: { state: 'ready' } }),
    'GET /admin/live/sources/*/setup': () => json({ step: 3, changes: {}, mappings: [] }),
    'GET /admin/live/status': () =>
      json({ sources: [], viewers: [], warm: [], openGrants: 0, problems: [] }),
    ...extra,
  });
  return { ...api, state };
}

afterEach(() => vi.unstubAllGlobals());

describe('the start of «Fernsehen» (concept 34, section 6)', () => {
  it('leads to the first channels while there are none', async () => {
    server([]);
    renderApp('/admin/tv');
    expect(await screen.findByRole('heading', { name: 'Noch keine Kanäle' })).toBeVisible();
    expect(screen.getByRole('link', { name: 'Kanäle hinzufügen' })).toHaveAttribute(
      'href',
      '/admin/tv/neu',
    );
    // One way in, and nothing that counts or lists what is not there.
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Kanäle hinzufügen' })).toBeNull(),
    );
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Zuschauer' })).toBeNull());
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('goes on with a draft where it stopped', async () => {
    server([source({ setup: true })]);
    renderApp('/admin/tv');
    const draft = await screen.findByRole('region', { name: 'TV7: angefangen' });
    expect(await within(draft).findByText(/Du warst bei Schritt 3, Programm\./)).toBeVisible();
    expect(within(draft).getByRole('link', { name: 'Mit TV7 weitermachen' })).toHaveAttribute(
      'href',
      '/admin/tv/quelle/7/einrichten?schritt=3',
    );
    // A draft is no source in use, and there is no second beginning beside it.
    expect(screen.queryByRole('heading', { name: 'Quellen in Gebrauch' })).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Noch keine Kanäle' })).toBeNull();
  });

  it('discards a draft after a question, and only as a draft', async () => {
    const { state, fetchMock } = server([source({ setup: true })], {
      'DELETE /admin/live/sources/7': () => {
        state.sources = [];
        return new Response(null, { status: 204 });
      },
    });
    const user = userEvent.setup();
    renderApp('/admin/tv');
    await user.click(await screen.findByRole('button', { name: 'Entwurf von TV7 verwerfen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Entwurf von TV7 verwerfen?' });
    await user.click(within(dialog).getByRole('button', { name: 'Entwurf verwerfen' }));
    expect(await screen.findByText('Der Entwurf von TV7 ist verworfen.')).toBeVisible();
    const deleted = fetchMock.mock.calls.find(([request]) => request.method === 'DELETE');
    expect(new URL(deleted![0].url).searchParams.get('onlySetup')).toBe('true');
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 })).toHaveFocus());
  });

  it('keeps a source that was saved in the meantime', async () => {
    const { state } = server([source({ setup: true })], {
      'DELETE /admin/live/sources/7': () => {
        state.sources = [source()];
        return problem(409, 'live_setup_done');
      },
    });
    const user = userEvent.setup();
    renderApp('/admin/tv');
    await user.click(await screen.findByRole('button', { name: 'Entwurf von TV7 verwerfen' }));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: 'Entwurf verwerfen' }));
    expect(await screen.findByText('TV7 ist inzwischen gespeichert und bleibt.')).toBeVisible();
    expect(await screen.findByRole('region', { name: 'Quellen in Gebrauch' })).toBeVisible();
  });

  it('shows the lists and the sources with their ways', async () => {
    server([source()]);
    renderApp('/admin/tv');
    const section = await screen.findByRole('region', { name: 'Kanallisten' });
    expect(within(section).getByText('40 Kanäle')).toBeVisible();
    expect(
      within(section).getByText('Noch leer, am Fernseher unsichtbar · Ausgeblendet'),
    ).toBeVisible();
    expect(within(section).getByText('3 Kanäle sind in keiner Kanalliste.')).toBeVisible();
    expect(within(section).getByRole('link', { name: 'Kanallisten ändern' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten',
    );
    const used = screen.getByRole('region', { name: 'Quellen in Gebrauch' });
    expect(within(used).getByText(/40 von 300 Kanälen in Gebrauch/)).toBeVisible();
    expect(within(used).queryByRole('link', { name: /Netzwerk/ })).toBeNull();
  });

  it('says that the network of a source waits, but not for what only a draft needs', async () => {
    const proposal = { sourceId: 7, kind: 'multicast', summary: 'x', count: 1, items: [] };
    server([source()], {
      'GET /admin/live/grants': () => json({ proposals: [proposal], grants: [] }),
    });
    const view = renderApp('/admin/tv');
    expect(await screen.findByText('Netzwerk noch nicht freigegeben')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Netzwerk für TV7 jetzt freigeben' })).toHaveAttribute(
      'href',
      '/admin/tv/quelle/7/einrichten?schritt=4',
    );
    view.unmount();
    server([source()], {
      'GET /admin/live/grants': () =>
        json({ proposals: [{ ...proposal, draft: true }], grants: [] }),
    });
    renderApp('/admin/tv');
    await screen.findByRole('region', { name: 'Quellen in Gebrauch' });
    expect(screen.queryByText('Netzwerk noch nicht freigegeben')).toBeNull();
  });

  it('names an open grant once, at its source', async () => {
    const proposal = { sourceId: 7, kind: 'multicast', summary: 'x', count: 1, items: [] };
    server([source()], {
      'GET /admin/live/grants': () => json({ proposals: [proposal], grants: [] }),
      'GET /admin/live/status': () =>
        json({ sources: [], viewers: [], warm: [], openGrants: 1, problems: [] }),
    });
    renderApp('/admin/tv');
    expect(await screen.findByText('Netzwerk noch nicht freigegeben')).toBeVisible();
    await screen.findByRole('heading', { name: 'Zuschauer' });
    await waitFor(() =>
      expect(screen.queryByText('1 Netzwerkfreigabe wartet auf dich')).toBeNull(),
    );
  });

  it('does not call a draft «Bereit»', async () => {
    server([source({ setup: true })], {
      'GET /admin/live/status': () =>
        json({
          sources: [{ id: 7, name: 'TV7', kind: 'list', state: 'idle', slots: 2, slotsInUse: 0 }],
          viewers: [],
          warm: [],
          openGrants: 0,
          problems: [],
        }),
    });
    const view = renderApp('/admin/tv');
    await screen.findByRole('region', { name: 'TV7: angefangen' });
    expect(screen.queryByText('Bereit')).toBeNull();
    view.unmount();
    server([source({ setup: true })]);
    renderApp('/admin/tv?tab=quellen');
    expect(await screen.findByText('Entwurf')).toBeVisible();
    expect(screen.queryByText('Bereit')).toBeNull();
  });

  it('reports new channels until they are seen', async () => {
    const fresh = source();
    fresh.offer!.newEntries = 12;
    const { state, calls } = server([fresh], {
      'POST /admin/live/sources/7/list/seen': () => {
        state.sources = [source()];
        return json({ updated: 12 });
      },
    });
    const user = userEvent.setup();
    renderApp('/admin/tv');
    expect(await screen.findByText('12 neue Kanäle bei TV7')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Ansehen' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten&quelle=7&neue=true',
    );
    await user.click(screen.getByRole('button', { name: 'Nicht mehr zeigen' }));
    await waitFor(() => expect(screen.queryByText('12 neue Kanäle bei TV7')).toBeNull());
    expect(calls.find((call) => call.path.endsWith('/list/seen'))?.body).toEqual({
      listVersion: 5,
      all: true,
    });
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 })).toHaveFocus());
  });
});

describe('a proposal only a draft needs', () => {
  it('has no buttons to decide, but the way to the draft', async () => {
    server([source({ setup: true })], {
      'GET /admin/live/grants': () =>
        json({
          proposals: [
            {
              sourceId: 7,
              kind: 'multicast',
              summary: '239.77.0.1',
              count: 1,
              items: [{ target: '239.77.0.1', port: 5000, scheme: 'udp', channels: 1 }],
              draft: true,
            },
          ],
          grants: [],
        }),
    });
    const user = userEvent.setup();
    renderApp('/admin/tv?tab=quellen');
    await user.click(await screen.findByRole('button', { name: /^Freigabe .*TV7/ }));
    const dialog = await screen.findByRole('dialog');
    expect(
      await within(dialog).findByText(/erst beim Speichern der Kanallisten gebraucht/),
    ).toBeVisible();
    expect(within(dialog).queryByRole('button', { name: /^(Freigeben|Ablehnen)/ })).toBeNull();
    expect(
      await within(dialog).findByRole('link', { name: 'Mit TV7 weitermachen' }),
    ).toHaveAttribute('href', '/admin/tv/quelle/7/einrichten?schritt=2');
  });
});
