import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import { liveUnderwayQuery, type LiveUnderway } from './queries';

// «Unterwegs» on «Alle Kanäle» (concept 31 package 14, 20.3.5): one line of what the server still
// prepares for the channels new in the offer, with «Einzelheiten» collapsed at first; nothing
// once nothing is under way, unless the page saw it at work; «Ausblenden» until newer channels;
// «Diese Kanäle zeigen» narrows «Alle Kanäle» to them.

const underway: LiveUnderway = {
  since: '2026-12-16T08:00:00Z',
  channels: 12,
  logos: { ok: 6, pending: 4, none: 1, failed: 1 },
  logosOutstanding: 4,
  guides: [
    { sourceId: 2, name: 'Programm A', state: 'loading', progress: 0.42 },
    { sourceId: 3, name: 'Programm A', state: 'loading', progress: 0.42 },
  ],
};

const done: LiveUnderway = {
  ...underway,
  logos: { ok: 11, pending: 0, none: 1, failed: 0 },
  logosOutstanding: 0,
  guides: [{ sourceId: 2, name: 'Programm A', state: 'done' }],
};

const page = { total: 1, matching: 1, channels: [] };

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources: [] }),
  'GET /admin/live/groups': () => json({ groups: [] }),
  'GET /admin/live/epg': () => json({ sources: [], counts: {}, suggestions: 0 }),
  'POST /admin/live/channels/search': () => json(page),
  'GET /admin/live/underway': () => json(underway),
  ...extra,
});

describe('admin live TV underway (concept 31 package 14)', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    window.sessionStorage.clear();
  });

  it('sums up in one line and opens the details on «Einzelheiten»', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('Unterwegs: 12 Kanäle neu im Fernsehen')).toBeVisible();
    expect(screen.getByText('Logos 8 von 12, «Programm A» 42 %')).toBeVisible();
    const details = screen.getByRole('button', { name: 'Einzelheiten' });
    expect(details).toHaveAttribute('aria-expanded', 'false');
    await userEvent.setup().click(details);
    expect(details).toHaveAttribute('aria-expanded', 'true');
    // Two programme sources with the same line: both stand (keyed by source).
    expect(screen.getAllByText('«Programm A» wird geladen, 42 %')).toHaveLength(2);
    expect(screen.getByText('1 Kanal liefert in der Quelle keins')).toBeVisible();
  });

  it('says it is ready once the work it watched ends, and nothing when opened afterwards', async () => {
    let answer = underway;
    mockApi(routes({ 'GET /admin/live/underway': () => json(answer) }));
    const view = renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('Unterwegs: 12 Kanäle neu im Fernsehen')).toBeVisible();
    answer = done;
    await act(() => view.queryClient.refetchQueries({ queryKey: liveUnderwayQuery.queryKey }));
    expect(await screen.findByText('Fertig vorbereitet: 12 Kanäle neu im Fernsehen')).toBeVisible();
    expect(screen.getByText('Logos 12 von 12, Programmdaten zugeordnet')).toBeVisible();
    view.unmount();

    mockApi(routes({ 'GET /admin/live/underway': () => json(done) }));
    renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('1 Kanal')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Einzelheiten' })).toBeNull();
  });

  it('hides on «Ausblenden» until newer channels are under way', async () => {
    let answer = underway;
    mockApi(routes({ 'GET /admin/live/underway': () => json(answer) }));
    const view = renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    // The name begins with the visible word.
    const hide = await screen.findByRole('button', { name: 'Ausblenden: Hinweis «Unterwegs»' });
    hide.focus();
    await user.keyboard('{Enter}');
    expect(screen.queryByText('Unterwegs: 12 Kanäle neu im Fernsehen')).toBeNull();
    // The button left with the strip: the focus is on the page's title, not on the page.
    expect(screen.getByRole('heading', { level: 1, name: 'Fernsehen' })).toHaveFocus();
    answer = { ...underway, since: '2026-12-17T09:00:00Z', channels: 3 };
    await act(() => view.queryClient.refetchQueries({ queryKey: liveUnderwayQuery.queryKey }));
    expect(await screen.findByText('Unterwegs: 3 Kanäle neu im Fernsehen')).toBeVisible();
  });

  it('narrows «Alle Kanäle» to the new channels on «Diese Kanäle zeigen»', async () => {
    const { calls } = mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: 'Diese Kanäle zeigen' }));
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.path === '/admin/live/channels/search' &&
            (call.body as { filter?: { addedSince?: string } }).filter?.addedSince ===
              underway.since,
        ),
      ).toBe(true),
    );
    expect(
      screen.getByRole('button', { name: /^Filter Neu im Fernsehen seit: .* entfernen$/ }),
    ).toBeVisible();
  });

  it('leads from «Programmdaten» into «Alle Kanäle» narrowed to the new channels', async () => {
    const counts = { automatic: 0, byId: 0, byName: 0, manual: 0, loading: 0, suggested: 0 };
    const { calls } = mockApi(
      routes({
        'GET /admin/live/epg': () =>
          json({ sources: [], counts: { ...counts, none: 0, stale: 0 }, suggestions: [] }),
      }),
    );
    const { router } = renderApp('/admin/tv?tab=programmdaten');
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: 'Diese Kanäle zeigen' }));
    await waitFor(() =>
      expect(router.state.location.search).toEqual({ tab: 'sender', addedSince: underway.since }),
    );
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.path === '/admin/live/channels/search' &&
            (call.body as { filter?: { addedSince?: string } }).filter?.addedSince ===
              underway.since,
        ),
      ).toBe(true),
    );
    expect(
      await screen.findByRole('button', { name: /^Filter Neu im Fernsehen seit: .* entfernen$/ }),
    ).toBeVisible();
  });

  it('stops asking when the server says nothing is pending', async () => {
    const { calls } = mockApi(routes({ 'GET /admin/live/underway': () => json(done) }));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      renderApp('/admin/tv?tab=sender');
      await screen.findByText('1 Kanal');
      const asked = calls.filter((call) => call.path === '/admin/live/underway').length;
      await act(() => vi.advanceTimersByTimeAsync(12_000));
      expect(calls.filter((call) => call.path === '/admin/live/underway').length).toBe(asked);
    } finally {
      vi.useRealTimers();
    }
  });
});
