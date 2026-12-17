import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveUnderway } from './queries';

// «Unterwegs» on «Sender» (concept 31 package 14, 20.3.5): one line of what the server still
// prepares for the channels new in the offer, with «Einzelheiten» collapsed at first; nothing
// without new channels.

const underway: LiveUnderway = {
  since: '2026-12-16T08:00:00Z',
  channels: 12,
  logos: { ok: 6, pending: 4, none: 1, failed: 1 },
  logosOutstanding: 4,
  guides: [{ sourceId: 2, name: 'Programm A', state: 'loading', progress: 0.42 }],
};

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources: [] }),
  'GET /admin/live/groups': () => json({ groups: [] }),
  'POST /admin/live/channels/search': () => json({ total: 0, matching: 0, channels: [] }),
  'GET /admin/live/underway': () => json(underway),
  ...extra,
});

describe('admin live TV underway (concept 31 package 14)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('sums up in one line and opens the details on «Einzelheiten»', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('Unterwegs: 12 Sender neu im Angebot')).toBeVisible();
    expect(screen.getByText('Logos 8 von 12, «Programm A» 42 %')).toBeVisible();
    const details = screen.getByRole('button', { name: 'Einzelheiten' });
    expect(details).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText('«Programm A» wird geladen, 42 %')).not.toBeVisible();
    await userEvent.setup().click(details);
    expect(details).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText('«Programm A» wird geladen, 42 %')).toBeVisible();
    expect(screen.getByText('1 Sender liefert in der Quelle keins')).toBeVisible();
  });

  it('says it is ready when nothing is under way, and stands not without new channels', async () => {
    mockApi(
      routes({
        'GET /admin/live/underway': () =>
          json({
            ...underway,
            logos: { ok: 11, pending: 0, none: 1, failed: 0 },
            logosOutstanding: 0,
            guides: [{ sourceId: 2, name: 'Programm A', state: 'done' }],
          }),
      }),
    );
    const view = renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('Fertig vorbereitet: 12 Sender neu im Angebot')).toBeVisible();
    expect(screen.getByText('Logos 12 von 12, Programmdaten zugeordnet')).toBeVisible();
    view.unmount();

    mockApi(routes({ 'GET /admin/live/underway': () => json({ ...underway, channels: 0 }) }));
    renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('Noch kein Sender.')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Einzelheiten' })).toBeNull();
  });
});
