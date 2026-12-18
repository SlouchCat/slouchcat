import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Call, type Routes } from '@/test/api';
import type { LiveAdminChannel, LiveAdminGroup, LiveGroupPlace } from './queries';

/** An answer of `searchLiveAdminChannels` with every channel on one page. */
const searchPage = (list: readonly unknown[]) =>
  json({ total: list.length, matching: list.length, channels: list });

/** The search of the channels is a POST too; the changes are the other POST calls. */
const SEARCH = '/admin/live/channels/search';

// «Sender ordnen» in /admin/tv «Gruppen» (concept 31 package 12, D10/D11): a group on the left,
// a second group or «Alle Sender» on the right, kept in the address; the buttons move, also add,
// remove and order the selected channels, each stored at once; a keyboard drag into the other
// column moves; a refusal reloads the columns and names the reason.

const channel = (id: number, name: string, number: number): LiveAdminChannel => ({
  id,
  sourceId: 1,
  addedAt: '2026-12-01T08:00:00Z',
  logo: 'none',
  sourceName: 'Liste',
  name,
  number,
  groupIds: [],
  enabled: true,
  groupHidden: false,
  keepWarm: false,
  epgMode: 'none',
  generationsPerHour: 0,
  entriesWithoutIdr: 0,
});

const all = [
  channel(1, 'SRF 1', 1),
  channel(2, 'SRF zwei', 2),
  channel(3, 'RTS 1', 3),
  channel(4, 'Sport Eins', 4),
  channel(5, 'Arte', 5),
];

/** A server with two groups; `place` follows placeLiveGroupChannels. */
function server(extra: Routes = {}) {
  const members = new Map<number, number[]>([
    [4, [3, 1, 2]],
    [7, [4]],
  ]);
  const groups = (): LiveAdminGroup[] => [
    { id: 4, name: 'Schweiz', channelCount: members.get(4)!.length, hidden: false, recreatedBy: 0 },
    { id: 7, name: 'Sport', channelCount: members.get(7)!.length, hidden: true, recreatedBy: 0 },
  ];
  const list = (id: number) => members.get(id)!.map((member) => all.find((c) => c.id === member)!);
  const groupOf = (call: Call) => Number(/groups\/(\d+)/.exec(call.path)![1]);
  const routes: Routes = {
    ...signedIn,
    'GET /admin/live/sources': () => json({ sources: [] }),
    'GET /admin/live/groups': () => json({ groups: groups() }),
    'GET /admin/live/groups/*/channels': (call) => json({ channels: list(groupOf(call)) }),
    'POST /admin/live/channels/search': () => searchPage(all),
    'POST /admin/live/groups/*/channels': (call) => {
      const id = groupOf(call);
      const body = call.body as LiveGroupPlace;
      if (body.fromGroupId !== undefined && body.fromGroupId !== id)
        members.set(
          body.fromGroupId,
          members.get(body.fromGroupId)!.filter((m) => !body.channelIds.includes(m)),
        );
      const rest = members.get(id)!.filter((m) => !body.channelIds.includes(m));
      const at =
        body.beforeChannelId === undefined ? rest.length : rest.indexOf(body.beforeChannelId);
      rest.splice(at, 0, ...body.channelIds);
      members.set(id, rest);
      return new Response(null, { status: 204 });
    },
    'PATCH /admin/live/channels': (call) => {
      const body = call.body as { ids: number[]; removeGroupId: number };
      members.set(
        body.removeGroupId,
        members.get(body.removeGroupId)!.filter((m) => !body.ids.includes(m)),
      );
      return json({ updated: body.ids.length });
    },
    ...extra,
  };
  return { routes, members };
}

const rows = (name: string) =>
  within(screen.getByRole('grid', { name }))
    .getAllByRole('row')
    .map((row) => row.querySelector('[class*="clip"]')?.textContent);

/** Selects the rows by their checkbox (react-aria names it «Select» in jsdom's en-US). */
async function choose(user: ReturnType<typeof userEvent.setup>, list: string, names: string[]) {
  const grid = screen.getByRole('grid', { name: list });
  for (const name of names) {
    const row = within(grid)
      .getAllByRole('row')
      .find((entry) => entry.textContent?.includes(name))!;
    await user.click(within(row).getByRole('checkbox'));
  }
}

// The page of «Alle Sender» (100 in the product), made small for the test of its pages: the paging
// is the same at any size, and a page of 100 rows of the column, each with its drag handle and
// box, is what made the test slow in jsdom (round 6).
const page = vi.hoisted(() => ({ size: 100 }));
vi.mock('./queries', async (importOriginal) => {
  const original = await importOriginal<typeof import('./queries')>();
  return {
    ...original,
    get LIVE_CHANNELS_PAGE() {
      return page.size;
    },
  };
});

describe('arranging channels in groups (concept 31 package 12)', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    page.size = 100;
  });

  it('opens from a group row with the address and shows the group in its own order', async () => {
    mockApi(server().routes);
    const { router } = renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    const tile = screen.getByRole('button', { name: /^Sender ordnen(?!:)/ });
    expect(tile).toHaveAttribute('aria-expanded', 'false');
    await user.click(within(table).getByRole('button', { name: 'Sender ordnen: Schweiz' }));
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({ links: 4, rechts: 'alle' }),
    );
    expect(tile).toHaveAttribute('aria-expanded', 'true');
    await screen.findByRole('grid', { name: 'Sender in Schweiz' });
    await waitFor(() => expect(rows('Sender in Schweiz')).toEqual(['RTS 1', 'SRF 1', 'SRF zwei']));
    // «Alle Sender» by number; the hidden group says so in the choice.
    expect(rows('Alle Sender')).toEqual(['SRF 1', 'SRF zwei', 'RTS 1', 'Sport Eins', 'Arte']);
    const choice = screen.getByRole('combobox', { name: 'Rechte Spalte' });
    expect(
      within(choice).getByRole('option', { name: 'Sport (ausgeblendet)' }),
    ).toBeInTheDocument();
    expect(within(choice).queryByRole('option', { name: 'Schweiz' })).toBeNull();
  });

  it('orders with «Nach unten» and keeps the selection; at the end the focus goes up', async () => {
    const { routes } = server();
    const { calls } = mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=4&rechts=alle');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Sender in Schweiz' });
    await waitFor(() => expect(rows('Sender in Schweiz')).toHaveLength(3));
    await choose(user, 'Sender in Schweiz', ['SRF 1']);
    const column = screen.getByRole('region', { name: 'Sender in Schweiz' });
    const down = within(column).getByRole('button', { name: 'Nach unten' });
    await user.click(down);
    expect(await screen.findByText('Die Reihenfolge von Schweiz ist gespeichert.')).toBeVisible();
    expect(calls.find((call) => call.method === 'POST' && call.path !== SEARCH)?.body).toEqual({
      channelIds: [1],
      fromGroupId: 4,
    });
    await waitFor(() => expect(rows('Sender in Schweiz')).toEqual(['RTS 1', 'SRF zwei', 'SRF 1']));
    // At the end «Nach unten» turns off: the focus goes to «Nach oben».
    await waitFor(() =>
      expect(within(column).getByRole('button', { name: 'Nach oben' })).toHaveFocus(),
    );
    expect(within(column).getByRole('button', { name: 'Nach unten' })).toBeDisabled();
  });

  it('says its result above the bar while groups of the list stay selected', async () => {
    const { routes } = server();
    mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=4&rechts=7');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Sender in Sport' });
    await waitFor(() => expect(rows('Sender in Schweiz')).toHaveLength(3));
    // A group of the list stands selected: the bar holds the place at the bottom.
    await user.click(screen.getByRole('checkbox', { name: 'Schweiz auswählen' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' });
    await choose(user, 'Sender in Schweiz', ['SRF 1']);
    const left = screen.getByRole('region', { name: 'Sender in Schweiz' });
    await user.click(within(left).getByRole('button', { name: 'Nach rechts verschieben' }));
    // The message is not lost: a line of the dock above the bar, in its status (said once).
    const status = document.querySelector('[data-bulk-dock] p[role="status"]')!;
    await waitFor(() => expect(status).toHaveTextContent('1 Sender nach Sport verschoben.'));
    expect(screen.getAllByText('1 Sender nach Sport verschoben.')).toHaveLength(1);
    expect(bar).toBeVisible();
    expect(status.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // «Schliessen» of the line takes it away; the bar stays.
    const line = status.parentElement as HTMLElement;
    // The column's controls stand in the window, the group rows do not (the list is scrolled
    // away): the focus goes back into the column, without a scroll, not to the search.
    const box = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(function (this: HTMLElement) {
        return left.contains(this) ? new DOMRect(0, 300, 200, 30) : new DOMRect();
      });
    await user.click(within(line).getByRole('button', { name: 'Schliessen' }));
    expect(status).toHaveTextContent('');
    expect(bar).toBeVisible();
    await waitFor(() => expect(left).toContainElement(document.activeElement as HTMLElement));
    box.mockRestore();
    // Said again, the next change of the selection takes it away.
    await choose(user, 'Sender in Schweiz', ['SRF zwei']);
    await user.click(within(left).getByRole('button', { name: 'Nach rechts verschieben' }));
    await waitFor(() => expect(status).toHaveTextContent('1 Sender nach Sport verschoben.'));
    await user.click(screen.getByRole('checkbox', { name: 'Schweiz auswählen' }));
    expect(status).toHaveTextContent('');
  });

  it('moves, also adds and removes the selected channels between two groups', async () => {
    const { routes, members } = server();
    const { calls } = mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=4&rechts=7');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Sender in Sport' });
    await waitFor(() => expect(rows('Sender in Schweiz')).toHaveLength(3));
    const left = screen.getByRole('region', { name: 'Sender in Schweiz' });
    const right = screen.getByRole('region', { name: 'Sender in Sport' });

    await choose(user, 'Sender in Schweiz', ['SRF 1', 'SRF zwei']);
    expect(within(left).getByText('2 ausgewählt')).toBeVisible();
    await user.click(within(left).getByRole('button', { name: 'Nach rechts verschieben' }));
    expect(await screen.findByText('2 Sender nach Sport verschoben.')).toBeVisible();
    expect(
      calls.filter((call) => call.method === 'POST' && call.path !== SEARCH).at(-1)?.body,
    ).toEqual({
      channelIds: [1, 2],
      fromGroupId: 4,
    });
    await waitFor(() =>
      expect(rows('Sender in Sport')).toEqual(['Sport Eins', 'SRF 1', 'SRF zwei']),
    );
    expect(members.get(4)).toEqual([3]);

    await choose(user, 'Sender in Sport', ['Sport Eins']);
    await user.click(within(right).getByRole('button', { name: 'Links zusätzlich aufnehmen' }));
    expect(await screen.findByText('1 Sender in Schweiz aufgenommen.')).toBeVisible();
    expect(
      calls.filter((call) => call.method === 'POST' && call.path !== SEARCH).at(-1)?.body,
    ).toEqual({
      channelIds: [4],
    });
    await waitFor(() => expect(rows('Sender in Schweiz')).toEqual(['RTS 1', 'Sport Eins']));
    expect(members.get(7)).toEqual([4, 1, 2]);

    await choose(user, 'Sender in Sport', ['SRF zwei']);
    await user.click(within(right).getByRole('button', { name: 'Aus Gruppe entfernen' }));
    expect(await screen.findByText('1 Sender aus Sport entfernt.')).toBeVisible();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      ids: [2],
      removeGroupId: 7,
    });
  });

  it('adds channels from «Alle Sender» to the left group', async () => {
    const { routes, members } = server();
    const { calls } = mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=7&rechts=alle');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Alle Sender' });
    await waitFor(() => expect(rows('Alle Sender')).toHaveLength(5));
    await choose(user, 'Alle Sender', ['Arte']);
    const right = screen.getByRole('region', { name: 'Alle Sender' });
    await user.click(within(right).getByRole('button', { name: 'In Sport aufnehmen' }));
    expect(await screen.findByText('1 Sender in Sport aufgenommen.')).toBeVisible();
    expect(calls.find((call) => call.method === 'POST' && call.path !== SEARCH)?.body).toEqual({
      channelIds: [5],
    });
    expect(members.get(7)).toEqual([4, 5]);
  });

  it('moves a channel by a keyboard drag into the other group', async () => {
    const { routes } = server();
    const { calls } = mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=4&rechts=7');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Sender in Sport' });
    await waitFor(() => expect(rows('Sender in Schweiz')).toHaveLength(3));
    const grid = screen.getByRole('grid', { name: 'Sender in Schweiz' });
    // The grip of «RTS 1» (first row): → from the row reaches it, Enter starts the drag.
    act(() => within(grid).getAllByRole('row')[0]!.focus());
    await user.keyboard('{ArrowRight}');
    expect(document.activeElement).toHaveAccessibleName('Drag 3 RTS 1');
    await user.keyboard('{Enter}');
    await act(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
    const place = within(screen.getByRole('grid', { name: 'Sender in Sport' })).getByRole(
      'button',
      { name: 'Insert before 4 Sport Eins' },
    );
    act(() => place.focus());
    await user.keyboard('{Enter}');
    expect(await screen.findByText('1 Sender nach Sport verschoben.')).toBeVisible();
    expect(calls.find((call) => call.method === 'POST' && call.path !== SEARCH)?.body).toEqual({
      channelIds: [3],
      beforeChannelId: 4,
      fromGroupId: 4,
    });
  });

  it('names a refusal and shows what the server has', async () => {
    const { routes } = server({
      'POST /admin/live/groups/*/channels': () =>
        problem(422, 'validation_failed', {
          errors: [{ field: 'beforeChannelId', code: 'invalid' }],
        }),
    });
    const { calls } = mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=4&rechts=alle');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Sender in Schweiz' });
    await waitFor(() => expect(rows('Sender in Schweiz')).toHaveLength(3));
    await choose(user, 'Sender in Schweiz', ['SRF zwei']);
    const column = screen.getByRole('region', { name: 'Sender in Schweiz' });
    const loads = () =>
      calls.filter((call) => call.method === 'GET' && call.path === '/admin/live/groups/4/channels')
        .length;
    const before = loads();
    await user.click(within(column).getByRole('button', { name: 'Nach oben' }));
    expect(await screen.findByRole('alert')).toBeVisible();
    // The column is loaded again and keeps the order of the server.
    await waitFor(() => expect(loads()).toBeGreaterThan(before));
    expect(rows('Sender in Schweiz')).toEqual(['RTS 1', 'SRF 1', 'SRF zwei']);
  });

  it('reads «Alle Sender» a page at a time with its own search, never the whole offer', async () => {
    page.size = 20;
    const offer = Array.from({ length: 26 }, (_, index) =>
      channel(100 + index, `Kanal ${index + 1}`, index + 1),
    );
    const { routes } = server({
      'POST /admin/live/channels/search': (call) => {
        const body = call.body as { offset: number; limit: number; filter?: { q?: string } };
        const hits = offer.filter((entry) => entry.name.includes(body.filter?.q ?? ''));
        return json({
          total: offer.length,
          matching: hits.length,
          channels: hits.slice(body.offset, body.offset + body.limit),
        });
      },
    });
    const { calls } = mockApi(routes);
    renderApp('/admin/tv?tab=gruppen&links=4&rechts=alle');
    const user = userEvent.setup();
    await screen.findByRole('grid', { name: 'Alle Sender' });
    await waitFor(() => expect(rows('Alle Sender')).toHaveLength(20));
    const searches = () => calls.filter((call) => call.path === SEARCH).map((call) => call.body);
    expect(searches()).toEqual([{ offset: 0, limit: 20 }]);
    expect(screen.getByText('20 von 26 geladen.')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Weitere 6 laden' }));
    await waitFor(() => expect(rows('Alle Sender')).toHaveLength(26));
    expect(screen.getByText('Alle 26 geladen.')).toBeVisible();
    expect(searches().at(-1)).toEqual({ offset: 20, limit: 20 });
  });
});
