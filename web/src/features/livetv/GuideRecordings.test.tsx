import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, page, recording, recordingsApi, storageOf } from '@/test/recordings';
import type { LiveProgramme } from './programme';

// The programme guide with recordings (concept 32, 14.3, E-M1, E-M9, E-M11, E-M5;
// `#web/programm`, `#web/programm-auswahl-*`, `#web/programm-ohne-aufnahmen`,
// `#web/weiche-serie-laufend`, `#web/kontingent-planen`): marks in words, a legend, the choice at
// a cell with «Schauen» first, `r`, and without a recording folder the guide as it was.

const news: LiveProgramme = { title: 'Abendnachrichten', start: at(-10), end: at(20) };
const film: LiveProgramme = {
  title: 'Spielfilm',
  subtitle: 'Zweiter Teil',
  start: at(20),
  end: at(110),
};
const doku: LiveProgramme = {
  title: 'Doku',
  start: at(-15),
  end: at(30),
  recording: { id: 'r1', state: 'recording', canEdit: true },
  seriesRule: { id: 's1', canEdit: true },
};
const quiz: LiveProgramme = {
  title: 'Quiz',
  start: at(30),
  end: at(60),
  recording: { id: 'p1', state: 'planned', canEdit: false },
};
const krimi: LiveProgramme = {
  title: 'Krimi',
  start: at(-5),
  end: at(40),
  recording: { id: 'w1', state: 'waiting', canEdit: true },
};
const folge: LiveProgramme = {
  title: 'Bergdoktor',
  start: at(40),
  end: at(90),
  recording: { id: 'p2', state: 'planned', canEdit: true },
  seriesRule: { id: 's2', canEdit: true },
};

const channels = [
  channel(1, 'Eins', { now: { title: news.title, start: news.start, end: news.end } }),
  channel(2, 'Zwei'),
  channel(3, 'Drei'),
];
const guide = {
  channels: [
    { id: 1, programmes: [news, film] },
    { id: 2, programmes: [doku, quiz] },
    { id: 3, programmes: [krimi, folge] },
  ],
};

function setup(options: Parameters<typeof recordingsApi>[0]['routes'] = {}, folder = true) {
  return recordingsApi({
    channels,
    storage: () => json(storageOf(folder ? {} : { state: 'unset' })),
    views: {
      upcoming: () =>
        json(
          page([
            recording('w1', {
              state: 'waiting',
              waitReason: 'no_slot',
              createdByProfile: 'Luca',
              programme: krimi,
              start: krimi.start,
              windowStart: at(-10),
            }),
          ]),
        ),
    },
    routes: { 'GET /live/guide': () => json(guide), ...options },
  });
}

const cell = (name: RegExp) => screen.findByRole('gridcell', { name });

async function choose(name: RegExp) {
  const target = await cell(name);
  target.focus();
  await userEvent.keyboard('{Enter}');
  const menu = await screen.findByRole('menu');
  await waitFor(() => expect(within(menu).getAllByRole('menuitem')[0]).toHaveFocus());
  return { target, menu };
}

const labels = (menu: HTMLElement) =>
  within(menu)
    .getAllByRole('menuitem')
    .map((item) => within(item).getAllByText(/./)[0]?.textContent);

describe('the programme guide with recordings', () => {
  it('asks no more without a recording folder than the guide always did (E-M9, counted)', async () => {
    const requests = (fetchMock: { mock: { calls: unknown[][] } }) =>
      fetchMock.mock.calls.map(([input]) => {
        const url = new URL((input as Request).url);
        return url.pathname.replace(/^\/api\/v1/, '');
      });
    const without = setup({}, false);
    const first = renderApp('/tv?view=guide');
    await cell(/^Doku, /);
    await waitFor(() => expect(requests(without.fetchMock)).toContain('/live/recordings/storage'));
    const plain = requests(without.fetchMock);
    first.unmount();
    vi.unstubAllGlobals();
    const withFolder = setup();
    renderApp('/tv?view=guide');
    await cell(/^Doku, .*, Läuft, Serie$/);
    await waitFor(() => expect(requests(withFolder.fetchMock)).toContain('/live/recordings'));
    const count = (paths: string[], path: string) => paths.filter((entry) => entry === path).length;
    // Without a folder: no list of recordings, no rules; the guide is read as often as with one.
    expect(count(plain, '/live/recordings')).toBe(0);
    expect(count(plain, '/live/recordings/rules')).toBe(0);
    expect(count(plain, '/live/guide')).toBe(count(requests(withFolder.fetchMock), '/live/guide'));
    // The window in view and the next one (E-M25).
    expect(count(plain, '/live/guide')).toBe(2);
  });

  it('stays as it was without a recording folder: no marks, no legend, Enter watches (E-M9)', async () => {
    setup({}, false);
    const { router } = renderApp('/tv?view=guide');
    const target = await cell(/^Doku, /);
    expect(target).toHaveAccessibleName(expect.not.stringContaining('Läuft'));
    expect(screen.queryByRole('list', { name: 'Kennzeichen der Aufnahmen' })).toBeNull();
    expect(screen.queryByRole('link', { name: 'Aufnahmen' })).toBeNull();
    target.focus();
    await userEvent.keyboard('r');
    expect(screen.queryByRole('dialog')).toBeNull();
    await userEvent.keyboard('{Enter}');
    expect(screen.queryByRole('menu')).toBeNull();
    await waitFor(() => expect(router.state.location.pathname).toBe('/tv/2'));
  });

  it('marks the cells in words, shows the legend and «Aufnahmen» in the head (14.3)', async () => {
    setup();
    renderApp('/tv?view=guide');
    expect(await cell(/^Doku, .*, Läuft, Serie$/)).toBeVisible();
    expect(await cell(/^Quiz, .*, Geplant$/)).toBeVisible();
    expect(await cell(/^Krimi, .*, Geplant$/)).toBeVisible();
    expect(await cell(/^Abendnachrichten, [^,]*$/)).toBeVisible();
    const legend = screen.getByRole('list', { name: 'Kennzeichen der Aufnahmen' });
    expect(
      within(legend)
        .getAllByRole('listitem')
        .map((item) => item.textContent),
    ).toEqual(['Geplant', 'Läuft', 'Serie']);
    expect(screen.getByText('Sendung wählen, um zu schauen oder aufzunehmen.')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Aufnahmen' })).toHaveAttribute(
      'href',
      '/tv/recordings?view=upcoming',
    );
  });

  it('opens the choice with «Schauen» first; Enter watches (E-M1)', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const { menu } = await choose(/^Spielfilm, /);
    expect(labels(menu)).toEqual(['Schauen', 'Aufnehmen']);
    expect(screen.getByRole('dialog', { name: 'Auswahl: Spielfilm' })).toHaveTextContent('Eins');
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(router.state.location.pathname).toBe('/tv/1'));
  });

  it('closes the choice on Escape and keeps the guide open with the focus on the cell', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const { target } = await choose(/^Spielfilm, /);
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    await waitFor(() => expect(target).toHaveFocus());
    expect(router.state.location.search).toEqual({ view: 'guide' });
    expect(screen.getByRole('grid', { name: 'Programmführer' })).toBeVisible();
    // Backspace in the choice does not close the guide either.
    await choose(/^Spielfilm, /);
    await userEvent.keyboard('{Backspace}');
    expect(router.state.location.search).toEqual({ view: 'guide' });
  });

  it('plans a future programme: «Aufnahme programmieren», one call, the message (14.5)', async () => {
    const { calls } = setup({
      'POST /live/recordings': () =>
        json(recording('n1', { state: 'planned', programme: film }), 201),
    });
    renderApp('/tv?view=guide');
    const { target } = await choose(/^Spielfilm, /);
    await userEvent.keyboard('{ArrowDown}{Enter}');
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme programmieren' });
    // The episode line of the programme under its title (`#web/kontingent-planen`, B6).
    expect(within(dialog).getByText('Zweiter Teil')).toBeVisible();
    expect(within(dialog).getByText('5 Min. Vorlauf und Nachlauf')).toBeVisible();
    expect(within(dialog).queryByText('Kontingent erreicht')).toBeNull();
    await userEvent.dblClick(within(dialog).getByRole('button', { name: 'Programmieren' }));
    expect(await screen.findByText('«Spielfilm» ist programmiert.')).toBeVisible();
    const posts = calls.filter((call) => call.method === 'POST');
    expect(posts).toHaveLength(1);
    expect(posts[0]?.body).toEqual({ channelId: 1, programmeStart: film.start });
    await waitFor(() => expect(target).toHaveFocus());
  });

  it('plans the series of a future programme with its rule', async () => {
    const { calls } = setup({
      'POST /live/recordings/rules': () => new Response(null, { status: 202 }),
    });
    renderApp('/tv?view=guide');
    await choose(/^Spielfilm, /);
    await userEvent.keyboard('{ArrowDown}{Enter}');
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme programmieren' });
    await userEvent.click(within(dialog).getByRole('radio', { name: /Serie aufnehmen/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Programmieren' }));
    expect(
      await screen.findByText('Serienregel angelegt: «Spielfilm» wird aufgenommen.'),
    ).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST')).toEqual([
      expect.objectContaining({
        path: '/live/recordings/rules',
        body: { channelId: 1, programmeStart: film.start },
      }),
    ]);
  });

  it('warns at a reached quota when planning, and the button stays (E-M5)', async () => {
    recordingsApi({
      channels,
      storage: () => json(storageOf({ level: 'reached', availableBytes: 0 })),
      routes: { 'GET /live/guide': () => json(guide) },
    });
    renderApp('/tv?view=guide');
    (await cell(/^Spielfilm, /)).focus();
    await userEvent.keyboard('r');
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme programmieren' });
    expect(
      await within(dialog).findByText('Die Aufnahme beginnt erst, wenn Platz frei ist.'),
    ).toBeVisible();
    expect(within(dialog).getByRole('button', { name: 'Programmieren' })).toBeEnabled();
  });

  it('records a running programme and its series from now: rule, then instant (E-M11)', async () => {
    const { calls } = setup({
      'POST /live/recordings/rules': () => new Response(null, { status: 202 }),
      'POST /live/recordings': () => problem(409, 'recording_quota_reached'),
    });
    renderApp('/tv?view=guide');
    await choose(/^Abendnachrichten, /);
    expect(labels(await screen.findByRole('menu'))).toEqual(['Schauen', 'Aufnehmen']);
    await userEvent.keyboard('{ArrowDown}{Enter}');
    const dialog = await screen.findByRole('dialog', { name: 'Sendung aufnehmen' });
    await userEvent.click(within(dialog).getByRole('radio', { name: /Serie aufnehmen/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
    expect(
      await screen.findByText(
        /^Serienregel angelegt, aber die laufende Folge wird nicht aufgenommen/,
      ),
    ).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST').map((call) => call.path)).toEqual([
      '/live/recordings/rules',
      '/live/recordings',
    ]);
    expect(calls.find((call) => call.path === '/live/recordings/rules')?.body).toEqual({
      channelId: 1,
      programmeStart: news.start,
    });
  });

  it('offers to open and stop a running recording and its rule (`canEdit`, V-6)', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const { menu } = await choose(/^Doku, /);
    expect(labels(menu)).toEqual([
      'Schauen',
      'Aufnahme öffnen',
      'Aufnahme beenden',
      'Serienregel öffnen',
    ]);
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(ask).not.toBeInTheDocument());
    expect(router.state.location.search).toEqual({ view: 'guide' });
    await choose(/^Doku, /);
    await userEvent.keyboard('{End}{Enter}');
    await waitFor(() => expect(router.state.location.search).toEqual({ view: 'rules' }));
  });

  it('plays a running recording from its start from «Aufnahme öffnen» (B5, B7)', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const { menu } = await choose(/^Doku, /);
    expect(within(menu).getByText('Von Beginn ansehen')).toBeVisible();
    await userEvent.keyboard('{ArrowDown}{Enter}');
    await waitFor(() => expect(router.state.location.pathname).toMatch(/^\/tv\/recordings\/.+/));
    expect(router.state.location.pathname).toBe('/tv/recordings/r1/play');
  });

  it('shows no cancel without `canEdit`, and cancels a planned episode without a question', async () => {
    const { calls } = setup({
      'POST /live/recordings/p2/stop': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv?view=guide');
    const planned = await choose(/^Quiz, /);
    expect(labels(planned.menu)).toEqual(['Schauen', 'Aufnahme öffnen']);
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    const { menu, target } = await choose(/^Bergdoktor, /);
    expect(labels(menu)).toEqual([
      'Schauen',
      'Aufnahme öffnen',
      'Aufnahme absagen',
      'Serienregel öffnen',
    ]);
    expect(within(menu).getByText('Die Serienregel plant diese Folge nicht neu')).toBeVisible();
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    expect(
      await screen.findByText('Planung entfernt. Die Serienregel plant diese Folge nicht neu.'),
    ).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST').map((call) => call.path)).toEqual([
      '/live/recordings/p2/stop',
    ]);
    await waitFor(() => expect(target).toHaveFocus());
  });

  it('names «Wartend» with its reason and the profile that planned it (7.1, V-1)', async () => {
    setup();
    renderApp('/tv?view=guide');
    await choose(/^Krimi, /);
    const head = screen.getByRole('dialog', { name: 'Auswahl: Krimi' });
    const reason = await within(head).findByText('Wartet auf einen freien Platz beim Anbieter.');
    // The chip «Wartend» stands beside the reason in the head; the item «Aufnahme öffnen» names
    // the state as well.
    expect(reason.parentElement).toHaveTextContent(/^Wartend/);
    expect(within(head).getByText('Erstellt von Luca')).toBeVisible();
  });

  it('says so when `r` meets a programme that is planned or recorded already (H-8)', async () => {
    setup();
    renderApp('/tv?view=guide');
    (await cell(/^Quiz, /)).focus();
    await userEvent.keyboard('r');
    expect(await screen.findByText('Diese Sendung ist schon geplant.')).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
    (await cell(/^Doku, /)).focus();
    await userEvent.keyboard('r');
    expect(await screen.findByText('Diese Sendung wird schon aufgenommen.')).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('orders nothing on an empty cell later than now, neither by the choice nor by `r` (C-1)', async () => {
    // «Eins» has data for two hours only; «Zwei» has a gap of days between two programmes.
    const day = 24 * 60;
    const late = { title: 'Rückkehr', start: at(4 * day), end: at(4 * day + 60) };
    const { calls } = setup({
      'GET /live/guide': () =>
        json({
          channels: [
            { id: 1, programmes: [news, film] },
            { id: 2, programmes: [doku, late] },
          ],
          dataUntil: late.start,
        }),
    });
    renderApp('/tv?view=guide');
    // Behind the last programme of today, reached by →.
    (await cell(/^Spielfilm, /)).focus();
    await userEvent.keyboard('{ArrowRight}');
    const rest = document.activeElement as HTMLElement;
    expect(rest).toHaveAccessibleName('Eins: Keine Programmdaten');
    const orders = async (target: HTMLElement) => {
      await userEvent.click(target);
      const menu = await screen.findByRole('menu');
      expect(labels(menu)).toEqual(['Schauen']);
      await userEvent.keyboard('{Escape}');
      await waitFor(() => expect(target).toHaveFocus());
      await userEvent.keyboard('r');
      expect(
        await screen.findByText('Keine Programmdaten', { selector: '[aria-live] *' }),
      ).toBeVisible();
      expect(screen.queryByRole('dialog')).toBeNull();
    };
    await orders(rest);
    // A gap in the middle of the programme that fills the loaded part, after a jump to its day.
    const days = within(screen.getByRole('group', { name: 'Tag' }));
    await userEvent.click(days.getAllByRole('button')[3]!);
    await waitFor(() =>
      expect(screen.getAllByRole('gridcell', { name: 'Zwei: Keine Programmdaten' })).toHaveLength(
        1,
      ),
    );
    await orders(screen.getByRole('gridcell', { name: 'Zwei: Keine Programmdaten' }));
    expect(calls.filter((call) => call.method === 'POST')).toEqual([]);
  });

  it('records from now on an empty cell with the time now, as ever (C-1)', async () => {
    setup({ 'GET /live/guide': () => json({ channels: [{ id: 1, programmes: [news, film] }] }) });
    renderApp('/tv?view=guide');
    const { menu, target } = await choose(/^Drei: Keine Programmdaten$/);
    expect(labels(menu)).toEqual(['Schauen', 'Aufnehmen']);
    // The cell may reach into later days: the words say when it begins (R-1).
    expect(within(menu).getByText('Ab sofort, ohne Programmdaten: Dauer wählen')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(target).toHaveFocus());
    await userEvent.keyboard('r');
    expect(await screen.findByRole('dialog', { name: 'Sendung aufnehmen' })).toBeVisible();
  });

  it('leaves Ctrl+R, Cmd+R and Alt+R to the browser (W-1)', async () => {
    setup();
    renderApp('/tv?view=guide');
    const target = await cell(/^Spielfilm, /);
    target.focus();
    for (const chord of ['{Control>}r{/Control}', '{Meta>}r{/Meta}', '{Alt>}r{/Alt}']) {
      const seen = vi.fn<(prevented: boolean) => void>();
      const listen = (event: KeyboardEvent) => {
        seen(event.defaultPrevented);
      };
      window.addEventListener('keydown', listen);
      await userEvent.keyboard(chord);
      window.removeEventListener('keydown', listen);
      // The key reaches the page unhandled (the browser reloads); no dialog opens.
      expect(seen).toHaveBeenCalledWith(false);
      expect(screen.queryByRole('dialog')).toBeNull();
    }
  });

  it('puts the focus on the marked cell when the chosen one went after programme_changed (H-1)', async () => {
    let gone = false;
    setup({
      'GET /live/guide': () =>
        json(
          gone
            ? { ...guide, channels: [{ id: 1, programmes: [news] }, ...guide.channels.slice(1)] }
            : guide,
        ),
      'POST /live/recordings': () => {
        gone = true;
        return problem(409, 'programme_changed');
      },
    });
    renderApp('/tv?view=guide');
    (await cell(/^Spielfilm, /)).focus();
    await userEvent.keyboard('r');
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme programmieren' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Programmieren' }));
    await within(dialog).findByText('Diese Sendung steht nicht mehr in den Programmdaten.');
    await waitFor(() =>
      expect(screen.queryByRole('gridcell', { name: /^Spielfilm, / })).toBeNull(),
    );
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    const marked = await waitFor(() => {
      const found = screen
        .getAllByRole('gridcell')
        .find((entry) => entry.getAttribute('tabindex') === '0');
      expect(found).toBeDefined();
      return found!;
    });
    await waitFor(() => expect(marked).toHaveFocus());
    expect(document.activeElement).not.toBe(document.body);
  });

  it('leaves the focus outside after a click on an empty spot when the rows are read anew (N-2)', async () => {
    let later = false;
    // One programme for the answers of both windows: `at` counts from the moment it is called.
    const again = { ...film, start: at(110), end: at(150) };
    setup({
      'GET /live/guide': () =>
        json(
          later
            ? {
                ...guide,
                channels: [{ id: 1, programmes: [news, film, again] }, ...guide.channels.slice(1)],
              }
            : guide,
        ),
    });
    const { queryClient } = renderApp('/tv?view=guide');
    (await cell(/^Spielfilm, /)).focus();
    // A click on an empty spot: the cell blurs without a new target and stays in the document.
    await userEvent.click(document.body);
    expect(document.activeElement).toBe(document.body);
    later = true;
    await queryClient.invalidateQueries({ queryKey: ['live', 'guide'] });
    await waitFor(() =>
      expect(screen.getAllByRole('gridcell', { name: /^Spielfilm, / })).toHaveLength(2),
    );
    expect(document.activeElement).toBe(document.body);
  });

  it('reads the guide anew when the server no longer has the programme (409 programme_changed)', async () => {
    let guides = 0;
    setup({
      'GET /live/guide': () => {
        guides += 1;
        return json(guide);
      },
      'POST /live/recordings': () => problem(409, 'programme_changed'),
    });
    renderApp('/tv?view=guide');
    (await cell(/^Spielfilm, /)).focus();
    await userEvent.keyboard('r');
    const dialog = await screen.findByRole('dialog', { name: 'Aufnahme programmieren' });
    const before = guides;
    await userEvent.click(within(dialog).getByRole('button', { name: 'Programmieren' }));
    expect(
      await within(dialog).findByText('Diese Sendung steht nicht mehr in den Programmdaten.'),
    ).toBeVisible();
    await waitFor(() => expect(guides).toBeGreaterThan(before));
  });
});
