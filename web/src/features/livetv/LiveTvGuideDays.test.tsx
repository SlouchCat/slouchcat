import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session } from '@/test/api';
import type { LiveProgramme } from './programme';
import type { LiveChannel, LiveChannelList } from './queries';

// The programme guide over seven days (concept 32, E-M24 and E-M25; acceptance on dev): the axis
// reaches to `dataUntil`, the day bar jumps to a day at the time of the left edge, windows of six
// hours load as they come into view, and a change of the group keeps the time. The clock stands
// at 14:10 on Monday, 21 December 2026, in the zone of the test run; every channel has a programme
// for every full hour, named by its day and hour.

const HOUR = 3_600_000;
const NOW = new Date(2026, 11, 21, 14, 10).getTime();
const AXIS = new Date(2026, 11, 21, 14, 0).getTime();

const channel = (id: number, name: string, groupIds: number[]): LiveChannel => ({
  id,
  name,
  number: id,
  groupIds,
  scarce: false,
  favorite: false,
});
const list: LiveChannelList = {
  channels: [channel(1, 'Eins', [7]), channel(2, 'Zwei', [7, 9]), channel(3, 'Drei', [9])],
  groups: [
    { id: 9, name: 'Sport', channelIds: [3, 2] },
    { id: 7, name: 'Nachrichten', channelIds: [1, 2] },
  ],
};

/** «Eins 24/14»: the programme of a channel that starts at 14:00 on the 24th. */
const titleOf = (name: string, start: number) => {
  const date = new Date(start);
  return `${name} ${date.getDate()}/${date.getHours()}`;
};

interface Setup {
  dataUntil?: number | null;
  /** A window (its place in the sequence of six hours) that fails while this is true. */
  fails?: (window: number) => boolean;
  /** Channels without programme data. */
  silent?: number[];
}

/** The windows asked for, as their place in the sequence of six hours from the opening. */
let windows: number[] = [];

function setup({ dataUntil = NOW + 5 * 24 * HOUR, fails = () => false, silent = [] }: Setup = {}) {
  windows = [];
  const mock = mockApi({
    'GET /auth/session': () => json({ ...session, liveTv: true }),
    'GET /live/channels': () => json(list),
    'GET /live/guide': () => {
      // The query is not part of the recorded call: read from the request itself.
      const url = new URL(mock.fetchMock.mock.calls.at(-1)![0].url);
      const from = Date.parse(url.searchParams.get('from')!);
      const hours = Number(url.searchParams.get('hours'));
      const window = (from - AXIS) / (hours * HOUR);
      windows.push(window);
      if (fails(window)) return problem(503, 'unavailable');
      return json({
        channels: list.channels
          .filter((entry) => !silent.includes(entry.id))
          .map((entry) => ({
            id: entry.id,
            programmes: Array.from({ length: hours }, (_, index): LiveProgramme => {
              const start = from + index * HOUR;
              return {
                title: titleOf(entry.name, start),
                start: new Date(start).toISOString(),
                end: new Date(start + HOUR).toISOString(),
              };
            }),
          })),
        ...(dataUntil === null ? {} : { dataUntil: new Date(dataUntil).toISOString() }),
      });
    },
  });
  return mock;
}

/** The grid as a browser lays it out: `width` px wide, an hour 256 px, the channels 208 px. */
const restore: (() => void)[] = [];
function layOut(width: number) {
  const stub = (key: 'clientWidth' | 'offsetWidth', of: (element: HTMLElement) => number) => {
    const before = Object.getOwnPropertyDescriptor(HTMLElement.prototype, key);
    Object.defineProperty(HTMLElement.prototype, key, {
      configurable: true,
      get(this: HTMLElement) {
        return of(this);
      },
    });
    restore.push(() => {
      if (before) Object.defineProperty(HTMLElement.prototype, key, before);
      else delete (HTMLElement.prototype as unknown as Record<string, unknown>)[key];
    });
  };
  stub('clientWidth', (element) => (element.className.includes('guideScroller') ? width : 0));
  stub('offsetWidth', (element) => {
    if (element.className.includes('guideCorner')) return 208;
    if (!element.className.includes('guideAxis')) return 0;
    const hours = element
      .closest<HTMLElement>('[class*="guideScroller"]')
      ?.style.getPropertyValue('--guide-hours');
    return Number(hours) * 256;
  });
}

const cell = (name: string) => screen.findByRole('gridcell', { name: new RegExp(`^${name},`) });
const markedCell = () =>
  screen.getAllByRole('gridcell').find((entry) => entry.getAttribute('tabindex') === '0');
const days = async () => within(await screen.findByRole('group', { name: 'Tag' }));
const scroller = () => document.querySelector<HTMLElement>('[class*="guideScroller"]')!;
/** The left edge of the grid, in hours after the start of the axis. */
const leftEdge = () => scroller().scrollLeft / 256;
const scrollTo = (hours: number) => {
  scroller().scrollLeft = hours * 256;
  fireEvent.scroll(scroller());
};
/** Longer than the guide waits before it loads what a scroll brought into view. */
const settled = () => act(() => new Promise((resolve) => setTimeout(resolve, 250)));

describe('the programme guide over several days', () => {
  beforeEach(() => vi.setSystemTime(NOW));
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    restore.splice(0).forEach((undo) => undo());
  });

  it('loads until a wide screen is full and one window more, without any scrolling', async () => {
    layOut(2560);
    setup();
    renderApp('/tv?view=guide');
    await cell('Eins 21/14');
    // Nine hours in view are the windows 0 and 1; the next one is 2.
    await waitFor(() => expect(windows.toSorted((a, b) => a - b)).toEqual([0, 1, 2]));
    expect(await cell('Eins 21/23')).toBeInTheDocument();
    await settled();
    expect(windows).toHaveLength(3);
  });

  it('loads what the mouse scrolls to, and nothing of what it only passes', async () => {
    layOut(1744);
    setup();
    renderApp('/tv?view=guide');
    await cell('Eins 21/14');
    await waitFor(() => expect(windows.toSorted()).toEqual([0, 1]));
    for (const hours of [10, 30, 50, 70]) scrollTo(hours);
    await settled();
    // 70 to 76 hours: the windows 11 and 12, and the next.
    expect(windows.toSorted((a, b) => a - b)).toEqual([0, 1, 11, 12, 13]);
    expect(await cell('Eins 24/12')).toBeInTheDocument();
    // The day bar follows the left edge: Thursday, 24 December, 12:00.
    expect((await days()).getByRole('button', { name: /24/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  it('names «Jetzt», «Heute», «Morgen» and the days the programme data reach', async () => {
    setup();
    renderApp('/tv?view=guide');
    const bar = await days();
    expect(bar.getAllByRole('button').map((chip) => chip.textContent)).toEqual([
      'Jetzt',
      'Heute',
      'Morgen',
      'Mi 23.12.',
      'Do 24.12.',
      'Fr 25.12.',
      'Sa 26.12.',
    ]);
    expect(bar.getByRole('button', { name: 'Heute' })).toHaveAttribute('aria-pressed', 'true');
    // Under the group choice, above the grid.
    const group = screen.getByRole('group', { name: 'Gruppen' });
    const day = screen.getByRole('group', { name: 'Tag' });
    const grid = screen.getByRole('grid', { name: 'Programmführer' });
    expect(group.compareDocumentPosition(day) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(day.compareDocumentPosition(grid) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('keeps to 24 hours while the server names no reach', async () => {
    setup({ dataUntil: null });
    renderApp('/tv?view=guide');
    const bar = await days();
    expect(bar.getAllByRole('button').map((chip) => chip.textContent)).toEqual([
      'Jetzt',
      'Heute',
      'Morgen',
    ]);
    expect(scroller().style.getPropertyValue('--guide-hours')).toBe('24');
  });

  it('jumps by keyboard to a day at the time of the left edge; the focus stays on the day', async () => {
    layOut(1744);
    setup();
    renderApp('/tv?view=guide');
    await cell('Eins 21/14');
    await waitFor(() => expect(windows).toHaveLength(2));
    const bar = await days();
    bar.getByRole('button', { name: 'Heute' }).focus();
    await userEvent.keyboard('{ArrowRight}{ArrowRight}{ArrowRight}{Enter}');
    const thursday = bar.getByRole('button', { name: 'Do 24.12.' });
    expect(thursday).toHaveAttribute('aria-pressed', 'true');
    // Only the window of that time (72 hours on: 12) and the next, nothing in between.
    await waitFor(() => expect(windows.slice(2).toSorted()).toEqual([12, 13]));
    const target = await cell('Eins 24/14');
    expect(leftEdge()).toBe(72);
    expect(thursday).toHaveFocus();
    expect(markedCell()).toBe(target);
    expect(screen.getByText('Programm von Do 24.12.')).toBeInTheDocument();

    // The time goes along: 16:00 on the 24th leads to 16:00 on the 23rd.
    scrollTo(74);
    await userEvent.click(bar.getByRole('button', { name: 'Mi 23.12.' }));
    expect(leftEdge()).toBe(50);
    await waitFor(async () => expect(markedCell()).toBe(await cell('Eins 23/16')));

    // «Jetzt» is the start of the axis and the programme running now.
    bar.getByRole('button', { name: 'Jetzt' }).focus();
    await userEvent.keyboard('{Enter}');
    expect(leftEdge()).toBe(0);
    expect(bar.getByRole('button', { name: 'Heute' })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(async () => expect(markedCell()).toBe(await cell('Eins 21/14')));
    expect(bar.getByRole('button', { name: 'Jetzt' })).toHaveFocus();
  });

  it('shows the end of the data for a day they do not reach at that time', async () => {
    layOut(1744);
    setup();
    renderApp('/tv?view=guide');
    await cell('Eins 21/14');
    const bar = await days();
    scrollTo(6);
    await userEvent.click(bar.getByRole('button', { name: 'Sa 26.12.' }));
    // dataUntil is 14:10 on Saturday: the axis ends at 15:00, six hours before it at the left.
    expect(leftEdge()).toBe(115);
    const saturday = bar.getByRole('button', { name: 'Sa 26.12.' });
    expect(saturday).toHaveAttribute('aria-pressed', 'true');
    // The browser reports the jump as a scroll: the day stays the one chosen.
    fireEvent.scroll(scroller());
    expect(saturday).toHaveAttribute('aria-pressed', 'true');
    await waitFor(async () => expect(markedCell()).toBe(await cell('Eins 26/9')));
  });

  it('keeps day, time and windows when the group changes, and the group when the day does', async () => {
    layOut(1744);
    setup();
    const { router } = renderApp('/tv?view=guide');
    await cell('Eins 21/14');
    await userEvent.click((await days()).getByRole('button', { name: 'Do 24.12.' }));
    await cell('Eins 24/14');
    const asked = windows.length;
    const groups = within(screen.getByRole('group', { name: 'Gruppen' }));
    await userEvent.click(groups.getByRole('button', { name: 'Sport' }));
    await waitFor(async () => expect(markedCell()).toBe(await cell('Drei 24/14')));
    expect(leftEdge()).toBe(72);
    expect((await days()).getByRole('button', { name: 'Do 24.12.' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(windows).toHaveLength(asked);
    expect(groups.getByRole('button', { name: 'Sport' })).toHaveFocus();
    await userEvent.click((await days()).getByRole('button', { name: 'Morgen' }));
    expect(router.state.location.search).toEqual({ group: 9, view: 'guide' });
    await waitFor(async () => expect(markedCell()).toBe(await cell('Drei 22/14')));
  });

  it('goes on with → and back with ← where nothing is loaded yet', async () => {
    setup();
    renderApp('/tv?view=guide');
    (await cell('Eins 21/14')).focus();
    // Over the edge of the first two windows (12 hours) by arrows alone.
    for (let index = 0; index < 13; index += 1) {
      await userEvent.keyboard('{ArrowRight}');
      await waitFor(() =>
        expect(document.activeElement).toHaveAccessibleName(
          expect.stringMatching(new RegExp(`^${titleOf('Eins', AXIS + (index + 1) * HOUR)},`)),
        ),
      );
    }
    await userEvent.click((await days()).getByRole('button', { name: 'Do 24.12.' }));
    (await cell('Eins 24/14')).focus();
    const before = windows.length;
    await userEvent.keyboard('{ArrowLeft}');
    await waitFor(() => expect(windows.length).toBeGreaterThan(before));
    await cell('Eins 24/13');
    await userEvent.keyboard('{ArrowLeft}');
    expect(await cell('Eins 24/13')).toHaveFocus();
    // Home goes to the start of the axis, Page Down keeps the time.
    await userEvent.keyboard('{Home}');
    await waitFor(async () => expect(await cell('Eins 21/14')).toHaveFocus());
  });

  it('keeps the time of ↓ and ↑ also over a channel without programme data', async () => {
    setup({ silent: [2] });
    renderApp('/tv?view=guide');
    (await cell('Eins 21/14')).focus();
    await userEvent.keyboard('{ArrowRight}{ArrowRight}{ArrowDown}');
    expect(screen.getByRole('gridcell', { name: 'Zwei: Keine Programmdaten' })).toHaveFocus();
    await userEvent.keyboard('{ArrowDown}');
    expect(await cell('Drei 21/16')).toHaveFocus();
    await userEvent.keyboard('{ArrowUp}{ArrowUp}');
    expect(await cell('Eins 21/16')).toHaveFocus();
  });

  it('says that a later day did not load and loads it again on «Erneut versuchen»', async () => {
    let broken = true;
    setup({ fails: (window) => broken && window >= 12 });
    renderApp('/tv?view=guide');
    await cell('Eins 21/14');
    await userEvent.click((await days()).getByRole('button', { name: 'Do 24.12.' }));
    const retry = await screen.findByRole('button', { name: 'Erneut versuchen' });
    // The grid and the day bar stay: another day can be chosen.
    expect(screen.getByRole('grid', { name: 'Programmführer' })).toBeInTheDocument();
    broken = false;
    await userEvent.click(retry);
    expect(await cell('Eins 24/14')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Erneut versuchen' })).toBeNull(),
    );
  });

  it('moves the start of the axis on while it stays open; mark and day stay (nachtrag 2)', async () => {
    vi.useFakeTimers({ now: NOW, shouldAdvanceTime: true });
    layOut(1744);
    setup();
    renderApp('/tv?view=guide');
    (await cell('Eins 21/14')).focus();
    fireEvent.click((await days()).getByRole('button', { name: 'Do 24.12.' }));
    const target = await cell('Eins 24/14');
    expect(leftEdge()).toBe(72);
    // An hour and a half later the axis begins at 15:30; the same time stands at the left edge.
    act(() => {
      vi.advanceTimersByTime(90 * 60_000);
    });
    await waitFor(() => expect(leftEdge()).toBe(70.5));
    expect(scroller().style.getPropertyValue('--guide-hours')).toBe('119.5');
    expect((await days()).getByRole('button', { name: 'Do 24.12.' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(markedCell()).toBe(target);
    fireEvent.click((await days()).getByRole('button', { name: 'Jetzt' }));
    await waitFor(async () => expect(markedCell()).toBe(await cell('Eins 21/15')));
    expect(screen.queryByRole('gridcell', { name: /^Eins 21\/14,/ })).toBeNull();
  });
});
