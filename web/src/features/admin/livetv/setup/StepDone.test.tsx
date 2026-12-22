import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Routes } from '@/test/api';
import { renderPart } from '@/test/steps';
import { StepDone } from './StepDone';
import type { LiveList, LiveListMember } from './queries';

// Step 5, «Fertig» (concept 34, 4.6): the lists with logos and what runs, no moving picture.

const member = (channelId: number, name: string): LiveListMember => ({
  ref: { entryId: channelId },
  channelId,
  name,
  number: channelId,
  sourceId: 7,
  sourceName: 'TV7',
  quality: 'HD',
  epgMode: 'none',
  enabled: true,
  multicast: true,
  missing: false,
  hasLogo: false,
});
const list = (id: number, name: string, first: LiveListMember[]): LiveList => ({
  id,
  name,
  hidden: false,
  count: first.length,
  first,
});
const eins = member(11, 'Eins');
const lists = [
  list(1, 'Schweiz', [eins]),
  list(2, 'Sport', [member(12, 'Zwei')]),
  list(3, 'Leer', []),
];

const server = (extra: Routes = {}) =>
  mockApi({
    'GET /admin/live/lists': () => json({ lists, withoutList: 0 }),
    'GET /admin/live/lists/1/members': () =>
      json({ members: [eins, { ...member(13, 'Weg'), missing: true }] }),
    'GET /admin/live/lists/2/members': () => json({ members: [member(12, 'Zwei')] }),
    'GET /admin/live/grants': () => json({ proposals: [], grants: [] }),
    'GET /admin/live/multicast': () =>
      json({ companion: 'running', interfaces: [], configured: 'yes', switch: { state: 'ready' } }),
    'GET /live/channels': () => problem(403, 'forbidden'),
    ...extra,
  });

afterEach(() => vi.unstubAllGlobals());

describe('the step «Fertig» (concept 34, 4.6)', () => {
  it('shows the lists as television has them and leads into the player', async () => {
    server();
    renderPart(<StepDone sourceId={7} groupIds={[1, 2]} />);
    const rows = await screen.findByRole('list', { name: 'Schweiz' });
    expect(within(rows).getAllByRole('listitem')).toHaveLength(1);
    expect(within(rows).getByText('Eins')).toBeVisible();
    expect(document.querySelector('video')).toBeNull();
    expect(screen.getByRole('link', { name: 'Fernsehen starten' })).toHaveAttribute(
      'href',
      expect.stringContaining('/tv'),
    );
    expect(screen.queryByRole('button', { name: /Leer/ })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /^Sport/ }));
    expect(await screen.findByRole('list', { name: 'Sport' })).toBeVisible();
  });

  it('says that the network waits, with the way back', async () => {
    server({
      'GET /admin/live/grants': () =>
        json({
          proposals: [{ sourceId: 7, kind: 'multicast', summary: 'x', count: 1, items: [] }],
          grants: [],
        }),
    });
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(
      await screen.findByRole('heading', { name: 'Gespeichert, Netzwerk noch offen' }),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Jetzt freigeben' })).toHaveAttribute(
      'href',
      '/admin/tv/quelle/7/einrichten?schritt=4',
    );
  });

  const granted = {
    id: 1,
    sourceId: 7,
    kind: 'multicast',
    state: 'granted',
    target: '239.77.0.1',
    port: 5000,
    scheme: 'udp',
    decidedAt: '2026-12-22T08:00:00Z',
  };
  const checked = (state: 'ok' | 'failed' | null): Routes => ({
    'GET /admin/live/grants': () => json({ proposals: [], grants: [granted] }),
    'GET /admin/live/status': () =>
      json({
        sources: [],
        viewers: [],
        warm: [],
        openGrants: 0,
        problems: [],
        checks: state ? [{ id: 1, channelId: 11, state, requestedAt: '2026-12-22T08:00:00Z' }] : [],
      }),
  });

  it.each([
    ['ok', 'Deine Kanäle sind bereit', null],
    ['failed', 'Gespeichert, noch kein Empfang', 'Empfang nochmals prüfen'],
    // The server keeps results in memory only: after its restart nothing is claimed.
    [null, 'Deine Kanäle sind gespeichert', 'Empfang prüfen'],
  ] as const)('says what is known of the reception: %s', async (state, title, action) => {
    server(checked(state));
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(await screen.findByRole('heading', { level: 2, name: title })).toBeVisible();
    const watch = await screen.findByRole('link', { name: 'Fernsehen starten' });
    expect(watch.className).toMatch(action ? /secondary/ : /primary/);
    if (action) {
      expect(screen.getByRole('link', { name: action }).className).toMatch(/primary/);
    } else {
      expect(screen.queryByRole('link', { name: /prüfen/ })).toBeNull();
    }
  });

  it('shows an empty state and a failed read', async () => {
    server({ 'GET /admin/live/lists': () => json({ lists: [], withoutList: 0 }) });
    const view = renderPart(<StepDone sourceId={7} groupIds={[]} />);
    expect(await screen.findByText('Noch keine Kanalliste mit Kanälen.')).toBeVisible();
    view.unmount();
    server({ 'GET /admin/live/lists': () => problem(500, 'internal') });
    renderPart(<StepDone sourceId={7} groupIds={[]} />);
    expect(await screen.findByRole('button', { name: 'Erneut versuchen' })).toBeVisible();
  });
});
