import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { channel, recording, recordingsApi, rule } from '@/test/recordings';

// «Aufnehmen» right after a change of programme (H-1 of the final review of the web guide): the
// page's clock ticks every 15 s, so at 20:15:05 it may still say 20:14:55. The key, the button and
// the dialog mean the programme that runs at the press, not the one just over.

const local = (hour: number, minute: number, second = 0) =>
  new Date(2026, 11, 21, hour, minute, second).getTime();
const programme = (title: string, start: number, end: number) => ({
  title,
  start: new Date(start).toISOString(),
  end: new Date(end).toISOString(),
});
const NEWS = programme('Abendnachrichten', local(19, 30), local(20, 15));
const FILM = programme('Spätfilm', local(20, 15), local(22, 0));

function setup(routes: Record<string, () => Response> = {}) {
  return recordingsApi({
    channels: [channel(7, 'Sieben', { now: NEWS, next: FILM })],
    routes: {
      'GET /live/guide': () => json({ channels: [{ id: 7, programmes: [NEWS, FILM] }] }),
      'POST /live/recordings': () =>
        json(recording('n1', { kind: 'instant', state: 'recording', programme: FILM }), 201),
      'POST /live/recordings/rules': () => json(rule('u1', 'Spätfilm'), 201),
      ...routes,
    },
  });
}

/** Ten seconds later the programme has changed, the page's clock has not ticked. */
const change = () => vi.setSystemTime(local(20, 15, 5));

type Calls = ReturnType<typeof setup>['calls'];
const posts = (calls: Calls) =>
  calls.filter((call) => call.method === 'POST').map(({ path, body }) => ({ path, body }));
const NOW = {
  path: '/live/recordings',
  body: { channelId: 7, instant: true, programmeStart: FILM.start },
};
const PLANNED = { path: '/live/recordings', body: { channelId: 7, programmeStart: FILM.start } };
const RULE = {
  path: '/live/recordings/rules',
  body: { channelId: 7, programmeStart: FILM.start },
};

async function recordsTheFilm(calls: Calls) {
  const dialog = await screen.findByRole('dialog', { name: 'Sendung aufnehmen' });
  expect(within(dialog).getByText('Spätfilm')).toBeVisible();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
  expect(await screen.findByText('«Spätfilm» wird aufgenommen.')).toBeInTheDocument();
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(posts(calls)).toEqual([NOW]);
}

describe('«Aufnehmen» between a change of programme and the next tick of the page', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(local(20, 14, 55));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it.each(['key', 'button'])('records the new programme in the player: %s', async (how) => {
    const { calls } = setup();
    renderApp('/tv/7');
    const button = await screen.findByRole('button', { name: 'Aufnehmen' });
    change();
    if (how === 'button') await userEvent.click(button);
    else {
      act(() => document.body.focus());
      await userEvent.keyboard('r');
    }
    await recordsTheFilm(calls);
  });

  it('records the new programme from the list of «Fernsehen»', async () => {
    const { calls } = setup();
    renderApp('/tv');
    const button = await screen.findByRole('button', { name: 'Sieben aufnehmen' });
    change();
    await userEvent.click(button);
    await recordsTheFilm(calls);
  });

  it.each([
    ['«Fernsehen»', '/tv?view=guide'],
    ['the player', '/tv/7'],
  ])('records a programme that just began from the guide of %s', async (_, path) => {
    const { calls } = setup();
    renderApp(path);
    if (path === '/tv/7') {
      await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    }
    const cell = await screen.findByRole('gridcell', { name: /Spätfilm/ });
    act(() => cell.focus());
    change();
    await userEvent.keyboard('r');
    await recordsTheFilm(calls);
  });

  it('records a programme that just began from the choice at its cell', async () => {
    const { calls } = setup();
    renderApp('/tv?view=guide');
    const cell = await screen.findByRole('gridcell', { name: /Spätfilm/ });
    await userEvent.click(cell);
    const record = await screen.findByRole('menuitem', { name: /Aufnehmen/ });
    change();
    await userEvent.click(record);
    await recordsTheFilm(calls);
  });
});

describe('«Aufnahme programmieren» while its programme begins or ends under the open dialog', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(local(20, 14, 40));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  /** The dialog of the film, opened before it began; sent with the choice `what` at `time`. */
  async function order(what: RegExp, time: number) {
    renderApp('/tv?view=guide');
    const cell = await screen.findByRole('gridcell', { name: /Spätfilm/ });
    act(() => cell.focus());
    await userEvent.keyboard('r');
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme programmieren' });
    await userEvent.click(within(dialog).getByRole('radio', { name: what }));
    vi.setSystemTime(time);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Programmieren' }));
    return dialog;
  }
  /** The message has the way to «Aufnahmen» in it. */
  const expectWay = (text: RegExp) => {
    const region = screen.getByText(text).closest<HTMLElement>('[aria-live]')!;
    expect(within(region).getByRole('link', { name: 'Aufnahmen' })).toBeVisible();
  };
  const ONCE = /Nur diese Sendung/;
  const SERIES = /Serie aufnehmen/;
  const BEGUN = local(20, 15, 5);
  const OVER = local(22, 0, 1);

  const film = () =>
    json(recording('n1', { kind: 'instant', state: 'recording', programme: FILM }), 201);
  const HALF = 'Serienregel angelegt, aber die laufende Folge wird nicht aufgenommen: ';

  /** The server plans no programme that has begun: it refuses the first order, then says `next`. */
  function refusesPlanned(next: () => Response = film, onRefusal?: () => void) {
    let first = true;
    return () => {
      if (!first) return next();
      first = false;
      onRefusal?.();
      return problem(409, 'programme_changed');
    };
  }

  // The server decides whether the programme has begun: a clock ahead of it would record from now
  // the programme before.
  it('begun by the clock alone: the server plans it', async () => {
    const { calls } = setup();
    await order(ONCE, BEGUN);
    expect(await screen.findByText('«Spätfilm» ist programmiert.')).toBeVisible();
    expect(posts(calls)).toEqual([PLANNED]);
  });

  it('begun by the clock alone, series: the server plans the episode', async () => {
    const { calls } = setup();
    await order(SERIES, BEGUN);
    expect(
      await screen.findByText('Serienregel angelegt: «Spätfilm» wird aufgenommen.'),
    ).toBeVisible();
    expect(posts(calls)).toEqual([RULE, PLANNED]);
  });

  it('begun: refused by its start, records it from now', async () => {
    const { calls } = setup({ 'POST /live/recordings': refusesPlanned() });
    await order(ONCE, BEGUN);
    expect(await screen.findByText('«Spätfilm» wird aufgenommen.')).toBeVisible();
    expect(posts(calls)).toEqual([PLANNED, NOW]);
  });

  it('begun, series: the rule, then the running episode from now (E-M11)', async () => {
    const { calls } = setup({ 'POST /live/recordings': refusesPlanned() });
    await order(SERIES, BEGUN);
    expect(
      await screen.findByText('Serienregel angelegt; die laufende Folge wird aufgenommen.'),
    ).toBeVisible();
    expect(posts(calls)).toEqual([RULE, PLANNED, NOW]);
  });

  it('over after the refusal: orders nothing from now and says so', async () => {
    const { calls } = setup({
      'POST /live/recordings': refusesPlanned(film, () => vi.setSystemTime(OVER)),
    });
    await order(ONCE, BEGUN);
    expect(await screen.findByText('Diese Sendung ist vorbei.')).toBeVisible();
    expect(posts(calls)).toEqual([PLANNED]);
  });

  it('over after the refusal, series: the rule stands, the message says why', async () => {
    const { calls } = setup({
      'POST /live/recordings': refusesPlanned(film, () => vi.setSystemTime(OVER)),
    });
    await order(SERIES, BEGUN);
    expect(await screen.findByText(`${HALF}Diese Sendung ist vorbei.`)).toBeVisible();
    expect(posts(calls)).toEqual([RULE, PLANNED]);
  });

  it('a series that ran when the dialog opened and ends while the rule is on its way', async () => {
    const { calls } = setup({
      'POST /live/recordings/rules': () => {
        vi.setSystemTime(OVER);
        return json(rule('u1', 'Spätfilm'), 201);
      },
    });
    vi.setSystemTime(BEGUN);
    renderApp('/tv?view=guide');
    const cell = await screen.findByRole('gridcell', { name: /Spätfilm/ });
    act(() => cell.focus());
    await userEvent.keyboard('r');
    const dialog = await screen.findByRole('dialog', { name: 'Sendung aufnehmen' });
    await userEvent.click(within(dialog).getByRole('radio', { name: SERIES }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(await screen.findByText(`${HALF}Diese Sendung ist vorbei.`)).toBeVisible();
    expect(posts(calls)).toEqual([RULE]);
  });

  const quota = () => problem(409, 'recording_quota_reached');

  it('begun, series: says that the running episode is not recorded', async () => {
    const { calls } = setup({ 'POST /live/recordings': refusesPlanned(quota) });
    await order(SERIES, BEGUN);
    expect(await screen.findByText((text) => text.startsWith(HALF))).toBeVisible();
    expectWay(/^Serienregel angelegt, aber/);
    expect(posts(calls)).toEqual([RULE, PLANNED, NOW]);
  });

  it('begun, refused for the quota: the message with its way, as for a running one', async () => {
    setup({ 'POST /live/recordings': refusesPlanned(quota) });
    const dialog = await order(ONCE, BEGUN);
    expect(
      await screen.findByText(/^Das Aufnahmekontingent des Kontos ist erreicht/),
    ).toBeVisible();
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expectWay(/^Das Aufnahmekontingent/);
  });

  // The server records from now only the programme meant: else 409 again, and nothing more.
  const gone = () => problem(409, 'programme_changed');

  it('begun by the clock, but not by the server: nothing more is ordered', async () => {
    const { calls } = setup({ 'POST /live/recordings': gone });
    const dialog = await order(ONCE, BEGUN);
    expect(
      await within(dialog).findByText('Diese Sendung steht nicht mehr in den Programmdaten.'),
    ).toBeVisible();
    expect(within(dialog).queryByRole('radiogroup', { name: 'Dauer' })).toBeNull();
    expect(posts(calls)).toEqual([PLANNED, NOW]);
  });

  it('begun by the clock, but not by the server, series: the rule stands', async () => {
    const { calls } = setup({ 'POST /live/recordings': gone });
    await order(SERIES, BEGUN);
    expect(
      await screen.findByText(`${HALF}Diese Sendung steht nicht mehr in den Programmdaten.`),
    ).toBeVisible();
    expect(posts(calls)).toEqual([RULE, PLANNED, NOW]);
  });

  it.each([
    ['once', ONCE],
    ['series', SERIES],
  ])('over: orders nothing and says so (%s)', async (_, what) => {
    const { calls } = setup();
    const dialog = await order(what, OVER);
    expect(await screen.findByText('Diese Sendung ist vorbei.')).toBeVisible();
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(posts(calls)).toEqual([]);
  });

  it('begins while the order is on its way: the refusal is followed by one from now', async () => {
    const { calls } = setup({
      'POST /live/recordings': refusesPlanned(film, () => vi.setSystemTime(BEGUN)),
    });
    await order(ONCE, local(20, 14, 59));
    expect(await screen.findByText('«Spätfilm» wird aufgenommen.')).toBeVisible();
    expect(posts(calls)).toEqual([PLANNED, NOW]);
  });

  it('begins while the rule is on its way: the running episode follows', async () => {
    const { calls } = setup({
      'POST /live/recordings/rules': () => {
        vi.setSystemTime(BEGUN);
        return json(rule('u1', 'Spätfilm'), 201);
      },
      'POST /live/recordings': refusesPlanned(),
    });
    await order(SERIES, local(20, 14, 59));
    expect(
      await screen.findByText('Serienregel angelegt; die laufende Folge wird aufgenommen.'),
    ).toBeVisible();
    expect(posts(calls)).toEqual([RULE, PLANNED, NOW]);
  });

  it('not begun yet: plans it as before, and shows a real refusal', async () => {
    const { calls } = setup({ 'POST /live/recordings': () => problem(409, 'programme_changed') });
    const dialog = await order(ONCE, local(20, 14, 50));
    expect(
      await within(dialog).findByText('Diese Sendung steht nicht mehr in den Programmdaten.'),
    ).toBeVisible();
    expect(posts(calls)).toEqual([PLANNED]);
  });
});
