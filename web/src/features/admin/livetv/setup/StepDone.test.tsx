import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Routes } from '@/test/api';
import { renderPart } from '@/test/steps';
import { StepDone } from './StepDone';
import { StepFrame } from './StepFrame';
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
  const refused = { ...granted, id: 2, state: 'refused', target: '239.77.0.2' };
  const checked = (
    state: 'ok' | 'failed' | null,
    grants: object[] = [granted],
    channelId = 11,
  ): Routes => ({
    'GET /admin/live/grants': () => json({ proposals: [], grants }),
    'GET /admin/live/status': () =>
      json({
        sources: [],
        viewers: [],
        warm: [],
        openGrants: 0,
        problems: [],
        checks: state ? [{ id: 1, channelId, state, requestedAt: '2026-12-22T08:00:00Z' }] : [],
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

  it('never says ready of a source whose network is refused', async () => {
    server(checked(null, [refused]));
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(
      await screen.findByRole('heading', { level: 2, name: 'Gespeichert, Netzwerk abgelehnt' }),
    ).toBeVisible();
    expect(screen.getByText(/^Die Netzwerk-Freigabe ist abgelehnt\./)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Netzwerk ansehen' })).toHaveAttribute(
      'href',
      '/admin/tv/quelle/7/einrichten?schritt=4',
    );
    expect((await screen.findByRole('link', { name: 'Fernsehen starten' })).className).toMatch(
      /secondary/,
    );
  });

  it.each([
    // No answer says which channels are in the refused network: one that arrives proves the others not.
    ['ok', 'Fast geschafft'],
    ['failed', 'Gespeichert, noch kein Empfang'],
    [null, 'Deine Kanäle sind gespeichert'],
  ] as const)('stays careful when a part of the networks is refused: %s', async (state, title) => {
    server(checked(state, [granted, refused]));
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(await screen.findByRole('heading', { level: 2, name: title })).toBeVisible();
    expect(screen.queryByText('Deine Kanäle sind bereit')).toBeNull();
  });

  it('looks for the result where the check looked: a new list at place 11', async () => {
    const unicast = (id: number) => ({ ...member(id, `Internet ${id}`), multicast: false });
    const others = Array.from({ length: 10 }, (_, n) => list(20 + n, `L${n}`, [unicast(30 + n)]));
    server({
      ...checked('ok', [granted], 50),
      'GET /admin/live/lists': () =>
        json({ lists: [...others, list(1, 'Neu', [member(50, 'Eins')])], withoutList: 0 }),
    });
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(await screen.findByRole('heading', { name: 'Deine Kanäle sind bereit' })).toBeVisible();
  });

  it('asks for no check when an old grant has no channel in the lists', async () => {
    server({
      ...checked(null),
      'GET /admin/live/lists': () =>
        json({ lists: [list(1, 'Schweiz', [{ ...eins, multicast: false }])], withoutList: 0 }),
    });
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(await screen.findByRole('heading', { name: 'Deine Kanäle sind bereit' })).toBeVisible();
    expect(screen.queryByRole('link', { name: /prüfen/ })).toBeNull();
  });

  it.each([
    ['off', { enabled: false }],
    ['gone from the source', { missing: true }],
  ])('claims nothing when the multicast channels are %s, and asks for no check', async (_, how) => {
    server({
      ...checked(null),
      'GET /admin/live/lists': () =>
        json({ lists: [list(1, 'Schweiz', [{ ...eins, ...how }])], withoutList: 0 }),
    });
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(await screen.findByText('Ob sie ankommen, ist noch nicht geprüft.')).toBeVisible();
    expect(screen.queryByText('Deine Kanäle sind bereit')).toBeNull();
    expect(screen.queryByRole('link', { name: /prüfen|ansehen/ })).toBeNull();
  });

  it.each([
    ['all of it', [refused]],
    ['a part of it', [granted, refused]],
  ])('keeps an old refusal out of lists without multicast: %s', async (_, grants) => {
    server({
      ...checked(null, grants),
      'GET /admin/live/lists': () =>
        json({ lists: [list(1, 'Schweiz', [{ ...eins, multicast: false }])], withoutList: 0 }),
    });
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(await screen.findByRole('heading', { name: 'Deine Kanäle sind bereit' })).toBeVisible();
    expect(screen.queryByText(/abgelehnt/)).toBeNull();
  });

  it('finds a refused multicast channel behind the first ones of a list', async () => {
    const first = { ...eins, multicast: false };
    server({
      ...checked(null, [refused]),
      'GET /admin/live/lists': () =>
        json({ lists: [{ ...list(1, 'Schweiz', [first]), count: 2 }], withoutList: 0 }),
      'GET /admin/live/lists/1/members': () => json({ members: [first, member(13, 'Drei')] }),
    });
    renderPart(<StepDone sourceId={7} groupIds={[1]} />);
    expect(
      await screen.findByRole('heading', { name: 'Gespeichert, Netzwerk abgelehnt' }),
    ).toBeVisible();
  });

  const waiting: Routes = {
    'GET /admin/live/grants': () =>
      json({
        proposals: [{ sourceId: 7, kind: 'multicast', summary: 'x', count: 1, items: [] }],
        grants: [],
      }),
  };
  it.each([
    ['open', waiting, 'Gespeichert, Netzwerk noch offen', false],
    ['refused', checked(null, [refused]), 'Gespeichert, Netzwerk abgelehnt', false],
    ['no reception', checked('failed'), 'Gespeichert, noch kein Empfang', false],
    ['not checked', checked(null), 'Deine Kanäle sind gespeichert', true],
    ['ready', checked('ok'), 'Deine Kanäle sind bereit', true],
  ] as const)('marks the network as done in the steps only when it is: %s', async (...row) => {
    const [, routes, title, isDone] = row;
    server(routes);
    const steps = ['Quelle', 'Kanallisten', 'Programm', 'Netzwerk', 'Fertig'].map((label, n) => ({
      label,
      state: n === 4 ? ('now' as const) : ('done' as const),
    }));
    renderPart(
      <StepFrame step={5} steps={steps} title="Deine Kanäle sind gespeichert">
        <StepDone sourceId={7} groupIds={[1]} />
      </StepFrame>,
    );
    expect(await screen.findByRole('heading', { level: 2, name: title })).toBeVisible();
    const step = within(screen.getByRole('navigation', { name: 'Schritte' }))
      .getByText('Netzwerk')
      .closest('li');
    // The words are in the page at every width, so a screen reader has them as well.
    await waitFor(() =>
      expect(step).toHaveTextContent(isDone ? /^Netzwerk erledigt$/ : /^4Netzwerk noch offen$/),
    );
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
