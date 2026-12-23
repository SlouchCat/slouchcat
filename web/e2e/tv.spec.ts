import type { Locator } from '@playwright/test';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';
import {
  addListFile,
  addToGroup,
  groupIdOf,
  minutesFromNow,
  mockPlaylist,
  mockProgrammeData,
  removeSources,
  type E2EProgramme,
} from './livetv';

// «Fernsehen» (concept 31, 11.5) by keyboard (rule 8) against the real API, without a stream
// (build plan B.32): a list file with three channels under `.example` names comes in through the
// administration API. The side navigation has «Fernsehen» before «Radio»; on /tv the first arrow
// lands on the first channel, ↑ goes to the group choice, a group narrows the list (and the
// address follows with the group's id; a channel in two groups is in both), digits jump to a number, Enter opens the channel in full screen, the
// browser's Back returns. Visible focus, no focus trap. A group lists its channels in the
// administrator's order (package 12): «E2E Zwei», added to «E2E Sport» last, comes after «E2E
// Drei» there, while «Alle» stays by number.

const SOURCE = 'E2E Fernsehen';

// The playlist answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

test('the channel list by keyboard @keyboard', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    // «E2E Zwei» is in «E2E Nachrichten» from its list and in «E2E Sport» too (package 10).
    const sportId = await groupIdOf(owner, 'E2E Sport');
    await addToGroup(owner, ['E2E Zwei'], sportId);
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));

    await page.goto('/');
    const media = page.getByRole('list', { name: 'Meine Medien' });
    const links = media.getByRole('link');
    await expect(media.getByRole('link', { name: 'Fernsehen' })).toBeVisible();
    const names = await links.evaluateAll((all) => all.map((link) => link.textContent ?? ''));
    const tv = names.findIndex((name) => name.startsWith('Fernsehen'));
    const radio = names.findIndex((name) => name.startsWith('Radio'));
    expect(tv).toBeGreaterThanOrEqual(0);
    if (radio >= 0) expect(tv).toBe(radio - 1);

    await page.goto('/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    const eins = page.getByRole('link', { name: /E2E Eins/ });
    const zwei = page.getByRole('link', { name: /E2E Zwei/ });
    const drei = page.getByRole('link', { name: /E2E Drei/ });
    await expect(drei).toBeVisible();

    // The first arrow lands on the first line of the list (no other channels in the e2e data).
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, zwei);

    // ↑ from the first line goes to the group choice; → picks «E2E Sport», Enter shows it.
    await page.keyboard.press('ArrowUp');
    await page.keyboard.press('ArrowUp');
    const all = page.getByRole('button', { name: 'Alle' });
    await expectFocusOn(page, all);
    await expect(all).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const sport = page.getByRole('button', { name: 'E2E Sport' });
    await expectFocusOn(page, sport);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/tv\\?group=${sportId}$`));
    await expect(sport).toHaveAttribute('aria-pressed', 'true');
    await expect(eins).toHaveCount(0);
    await expect(zwei).toBeVisible();
    await expect(drei).toBeVisible();
    // The group's order: a new member comes at the end (Drei, then Zwei), not by number.
    expect((await drei.boundingBox())!.y).toBeLessThan((await zwei.boundingBox())!.y);

    // ← on a line goes back to the group chosen; «Alle» shows every channel again.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, drei);
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, sport);
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, all);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv$/);
    await expect(eins).toBeVisible();

    // ↓ returns to the line left last; digits jump to the channel with that number.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, drei);
    const number = await eins.getAttribute('data-channel-number');
    expect(number).toBeTruthy();
    await page.keyboard.type(number ?? '');
    await expectFocusOn(page, eins);

    // Enter opens it in full screen; the browser's Back returns to the list.
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/\d+$/);
    await expect(page.getByText('E2E Eins', { exact: true })).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/\/tv$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    await page.keyboard.press('ArrowDown');
    await expectVisibleFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});

/** The programmes of the guide tests: two channels with data, «E2E Drei» without. */
function programmeData() {
  const evening: E2EProgramme = {
    title: 'E2E Abendnachrichten',
    start: minutesFromNow(-20),
    end: minutesFromNow(25),
    description: 'E2E Die Meldungen des Tages.',
  };
  const film: E2EProgramme = {
    title: 'E2E Spielfilm',
    start: minutesFromNow(25),
    end: minutesFromNow(145),
    subtitle: 'E2E Teil eins',
    description: 'E2E Ein langer Film.',
  };
  const late: E2EProgramme = {
    title: 'E2E Spätprogramm',
    start: minutesFromNow(145),
    end: minutesFromNow(205),
  };
  const sport: E2EProgramme = {
    title: 'E2E Sportschau',
    start: minutesFromNow(-50),
    end: minutesFromNow(40),
  };
  const talk: E2EProgramme = {
    title: 'E2E Talk',
    start: minutesFromNow(40),
    end: minutesFromNow(100),
  };
  return {
    extras: {
      'E2E Eins': { logoVersion: 'e2e-logo-1', now: evening, next: film },
      'E2E Zwei': { logoVersion: 'e2e-logo-2', now: sport, next: talk },
    },
    programmes: { 'E2E Eins': [evening, film, late], 'E2E Zwei': [sport, talk] },
    logos: ['E2E Eins'],
  };
}

test('now and next, logos and the programme guide by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    const asked = await mockProgrammeData(page, programmeData());

    // The list: now with its progress and next; a logo where the cache has one, nothing where
    // its request fails (no broken picture), number and name as before without programme data.
    await page.goto('/tv');
    const eins = page.getByRole('link', { name: /E2E Eins/ });
    await expect(eins).toContainText('E2E Abendnachrichten');
    await expect(eins).toContainText('E2E Spielfilm');
    await expect(eins.getByRole('progressbar')).toBeVisible();
    await expect(eins.locator('img')).toHaveCount(1);
    await expect
      .poll(() => eins.locator('img').evaluate((image: HTMLImageElement) => image.naturalWidth))
      .toBe(1);
    const zwei = page.getByRole('link', { name: /E2E Zwei/ });
    await expect(zwei).toContainText('E2E Sportschau');
    await expect(zwei.locator('img')).toHaveCount(0);
    const drei = page.getByRole('link', { name: /E2E Drei/ });
    await expect(drei.getByRole('progressbar')).toHaveCount(0);
    // The names line up: a line without a logo keeps the logo's place while another has one.
    const left = async (name: string) =>
      (await page.getByText(name, { exact: true }).first().boundingBox())?.x;
    expect(await left('E2E Zwei')).toBe(await left('E2E Eins'));
    expect(await left('E2E Drei')).toBe(await left('E2E Eins'));

    // `g` opens the guide as the page's view; the mark is the programme running now in the
    // first row, its description above the grid.
    await resetFocus(page);
    await page.keyboard.press('g');
    await expect(page).toHaveURL(/\/tv\?view=guide$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Programmführer' })).toBeVisible();
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    const cell = (name: RegExp) => grid.getByRole('gridcell', { name });
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    await expect(page.getByText('E2E Die Meldungen des Tages.')).toBeVisible();
    expect(asked.guideWindows.length).toBeGreaterThan(0);

    // → the next programme, ↓ the next channel at that time, ↓ a channel without programme data.
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, cell(/^E2E Spielfilm, /));
    await expect(page.getByText('E2E Teil eins')).toBeVisible();
    // «E2E Sportschau» still runs when «E2E Spielfilm» starts.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, cell(/^E2E Sportschau, /));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, cell(/^E2E Drei: Keine Programmdaten$/));
    await page.keyboard.press('ArrowUp');
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, cell(/^E2E Talk, /));
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, cell(/^E2E Sportschau, /));

    // Tab leaves the grid (one stop), Shift+Tab comes back; before the grid the day bar and the
    // group choice, one stop each, before them «Kanäle»; no trap.
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(
      page,
      page.getByRole('group', { name: 'Tag' }).getByRole('button', { name: 'Heute' }),
    );
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(
      page,
      page.getByRole('group', { name: 'Kanallisten' }).getByRole('button', { name: 'Alle' }),
    );
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, page.getByRole('link', { name: 'Kanäle' }));
    for (let index = 0; index < 3; index += 1) await page.keyboard.press('Tab');
    await expectFocusOn(page, cell(/^E2E Sportschau, /));
    await expectNoFocusTrap(page);

    // Escape returns to the list, the focus on «Programmführer» where the guide was opened.
    await cell(/^E2E Sportschau, /).focus();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv$/);
    const toGuide = page.getByRole('link', { name: 'Programmführer' });
    await expectFocusOn(page, toGuide);

    // Enter on a cell watches its channel.
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\?view=guide$/);
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/\d+$/);

    // The overlay shows now under the channel, its times and progress, and next; `g` opens the guide over the
    // picture at the channel on screen, ↓ and Enter switch, Escape closes it again.
    const player = page.locator('[data-overlay]');
    await expect(player.getByText('Jetzt · E2E Sportschau', { exact: true })).toBeVisible();
    await expect(player.getByText(/^Danach \d\d:\d\d · E2E Talk$/)).toBeVisible();
    await expect(player.getByRole('progressbar')).toBeVisible();
    const zweiUrl = page.url();
    await page.keyboard.press('g');
    const layer = page.getByRole('region', { name: 'Programmführer' });
    await expect(layer).toBeVisible();
    await expectFocusOn(page, layer.getByRole('gridcell', { name: /^E2E Sportschau, / }));
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, layer.getByRole('gridcell', { name: /^E2E Abendnachrichten, / }));
    await page.keyboard.press('Enter');
    await expect(layer).toHaveCount(0);
    await expect(page).not.toHaveURL(zweiUrl);
    await expect(player.getByText('Jetzt · E2E Abendnachrichten', { exact: true })).toBeVisible();
    await page.keyboard.press('g');
    await expect(layer).toBeVisible();
    // The guide takes the focus at once; the cell has it once the programmes are there.
    await expectFocusOn(page, layer.getByRole('gridcell', { name: /^E2E Abendnachrichten, / }));
    await page.keyboard.press('Escape');
    await expect(layer).toHaveCount(0);
    await expectFocusOn(page, page.getByRole('button', { name: 'Kanäle' }));
  } finally {
    await removeSources(owner);
  }
});

test('the group choice of the guide page by keyboard @keyboard', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const sportId = await groupIdOf(owner, 'E2E Sport');
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    await mockProgrammeData(page, programmeData());

    // The guide opened from the list with `g`: the mark in the grid, the chips above it. A page
    // before the list, to go back to (Firefox keeps no entry of its first, empty page).
    await page.goto('/');
    await page.goto('/tv');
    await expect(page.getByRole('link', { name: /E2E Eins/ })).toBeVisible();
    await resetFocus(page);
    await page.keyboard.press('g');
    await expect(page).toHaveURL(/\/tv\?view=guide$/);
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    const cell = (name: RegExp) => grid.getByRole('gridcell', { name });
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    const chips = page.getByRole('group', { name: 'Kanallisten' });
    const all = chips.getByRole('button', { name: 'Alle' });
    const sport = chips.getByRole('button', { name: 'E2E Sport' });
    await expect(all).toHaveAttribute('aria-pressed', 'true');

    // Shift+Tab from the grid passes the day bar to the chosen chip with a ring; End goes to the
    // last one, Home back to «Alle», → and ← walk; ↑ and ↓ on a chip go nowhere (the grid's keys stay its
    // own), the address stays.
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, all);
    await expectVisibleFocus(page);
    await page.keyboard.press('End');
    await expectFocusOn(page, sport);
    await page.keyboard.press('Home');
    await expectFocusOn(page, all);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, all);
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, all);
    await expect(page).toHaveURL(/\/tv\?view=guide$/);

    // → to «E2E Sport», Enter shows it: the guide stays, the address has the group, the grid
    // shows the group's channels, the focus stays on the chip.
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, sport);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/tv\\?group=${sportId}&view=guide$`));
    await expect(sport).toHaveAttribute('aria-pressed', 'true');
    await expect(cell(/^E2E Drei: Keine Programmdaten$/)).toBeVisible();
    await expect(cell(/^E2E Abendnachrichten, /)).toHaveCount(0);
    await expectFocusOn(page, sport);
    await expect(page.getByRole('link', { name: 'Kanäle' })).toHaveAttribute(
      'href',
      `/tv?group=${sportId}`,
    );

    // Tab goes on past the day bar into the grid at the group's first channel; no trap.
    await page.keyboard.press('Tab');
    await page.keyboard.press('Tab');
    await expectFocusOn(page, cell(/^E2E Drei: Keine Programmdaten$/));
    await expectVisibleFocus(page);
    await expectNoFocusTrap(page);

    // Escape on a chip goes back to the list, now of the group chosen, the focus on
    // «Programmführer»; the list stands in the history once (M-3).
    const length = await page.evaluate(() => history.length);
    await sport.focus();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(new RegExp(`/tv\\?group=${sportId}$`));
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    await expect(page.getByRole('link', { name: /E2E Eins/ })).toHaveCount(0);
    await expectFocusOn(page, page.getByRole('link', { name: 'Programmführer' }));
    expect(await page.evaluate(() => history.length)).toBe(length);
    await page.goBack();
    await expect(page).not.toHaveURL(/\/tv/);
  } finally {
    await removeSources(owner);
  }
});

const HOUR = 3_600_000;

/**
 * A programme every hour for five days on «E2E Eins», for three hours only on «E2E Zwei», with the
 * reach a server names (E-M25).
 */
function fiveDays() {
  const start = Math.floor(Date.now() / HOUR) * HOUR;
  const at = (hours: number) => new Date(start + hours * HOUR).toISOString();
  return {
    programmes: {
      'E2E Zwei': [{ title: 'E2E Kurz', start: at(0), end: at(3) }],
      'E2E Eins': Array.from({ length: 120 }, (_, hour) => ({
        title: `E2E Stunde ${hour}`,
        start: at(hour),
        end: at(hour + 1),
      })),
    },
    dataUntil: at(120),
  };
}

test('the days of the guide by keyboard: a jump loads its part only @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const asked = await mockProgrammeData(page, fiveDays());
    await page.goto('/tv?view=guide');
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    const cell = (name: RegExp) => grid.getByRole('gridcell', { name });
    await expectFocusOn(page, cell(/^E2E Stunde 0, /));
    const days = page.getByRole('group', { name: 'Tag' }).getByRole('button');
    // «Jetzt» and each calendar day the data reach.
    await expect(days.nth(0)).toHaveText('Jetzt');
    await expect(days.nth(1)).toHaveText('Heute');
    await expect(days.nth(2)).toHaveText('Morgen');
    await expect(days.nth(3)).toHaveText(/^(Mo|Di|Mi|Do|Fr|Sa|So) \d+\.\d+\.$/);
    await expect(days.nth(1)).toHaveAttribute('aria-pressed', 'true');

    // One stop of Tab before the grid; → walks, Enter jumps by whole days to the same time. The
    // focus stays on the day, which is marked and announced; nothing between is asked for.
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, days.nth(1));
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, days.nth(3));
    const before = asked.guideWindows.length;
    await page.keyboard.press('Enter');
    await expect(days.nth(3)).toHaveAttribute('aria-pressed', 'true');
    await expect(cell(/^E2E Stunde 48, /)).toBeInViewport();
    await expectFocusOn(page, days.nth(3));
    await expect(page.getByRole('status').filter({ hasText: 'Programm von' })).toHaveText(
      `Programm von ${await days.nth(3).textContent()}`,
    );
    const between = asked.guideWindows
      .slice(before)
      .map((window) => Date.parse(window.split('/')[0]) - Date.now())
      .filter((away) => away < 40 * HOUR);
    expect(between).toEqual([]);

    // Tab goes on to the first programme in view; ← and → go on from there.
    await page.keyboard.press('Tab');
    await expectFocusOn(page, cell(/^E2E Stunde 48, /));
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, cell(/^E2E Stunde 49, /));
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, cell(/^E2E Stunde 48, /));
    // The part before loads by now, asked for by ← and → near its end.
    await expect(cell(/^E2E Stunde 47, /)).toHaveCount(1);
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, cell(/^E2E Stunde 47, /));

    // A channel whose data end before that day has a cell there too: ↓ and ↑ keep the day (M-4).
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, cell(/^E2E Zwei: Keine Programmdaten$/));
    await expect(cell(/^E2E Zwei: Keine Programmdaten$/)).toBeInViewport();
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, cell(/^E2E Stunde 47, /));

    // In the first hour after midnight «E2E Stunde 47» is on the day before.
    const localDay = (away: number) => new Date(Date.now() + away * HOUR).toDateString();
    const shown = days.nth(localDay(47) === localDay(48) ? 3 : 2);
    // Another group keeps the day; «Jetzt» returns to the running programme; no trap.
    await page
      .getByRole('group', { name: 'Kanallisten' })
      .getByRole('button', { name: 'Alle' })
      .focus();
    await page.keyboard.press('End');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/group=\d+&view=guide$/);
    await expect(shown).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Home');
    await page.keyboard.press('Enter');
    await expect(cell(/^E2E Stunde 48, /)).toBeInViewport();
    await page.keyboard.press('Tab');
    await expectFocusOn(page, shown);
    await page.keyboard.press('Home');
    await expectFocusOn(page, days.nth(0));
    await page.keyboard.press('Enter');
    await expect(days.nth(1)).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Tab');
    await expectFocusOn(page, cell(/^E2E Stunde 0, /));
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});

test('the guide fills a wide screen and loads on by the pointer', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockProgrammeData(page, fiveDays());
    await page.setViewportSize({ width: 2560, height: 1440 });
    await page.goto('/tv?view=guide');
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    const cell = (hour: number) =>
      grid.getByRole('gridcell', { name: new RegExp(`^E2E Stunde ${hour}, `) });
    const scroller = grid.locator('xpath=..');
    // More than one window fits: the programmes reach the right edge without a scroll or a key.
    await expect(cell(6)).toBeInViewport();
    const edges = async () => {
      const box = (await scroller.boundingBox())!;
      const last = (await cell(7).boundingBox())!;
      return last.x + last.width - (box.x + box.width);
    };
    expect(await edges()).toBeGreaterThan(-256);

    // The page stands still; the grid scrolls and loads what comes into view, the day follows.
    expect(
      await page.evaluate(
        () => document.documentElement.scrollHeight - document.documentElement.clientHeight,
      ),
    ).toBe(0);
    await cell(3).hover();
    for (let step = 0; step < 4; step += 1) await page.mouse.wheel(1600, 0);
    await expect(cell(26)).toBeInViewport();
    const days = page.getByRole('group', { name: 'Tag' }).getByRole('button');
    // 6400 px are 25 hours from the running half hour: tomorrow, or the day after late at night.
    const midnight = (at: number) => new Date(at).setHours(0, 0, 0, 0);
    const away = Math.round(
      (midnight(Date.now() + 25 * HOUR) - midnight(Date.now())) / (24 * HOUR),
    );
    await expect(days.nth(1 + away)).toHaveAttribute('aria-pressed', 'true');

    // A click on the last day shows the end of the data at the right edge. From «Jetzt»: a day keeps
    // the time at the left edge, and 25 hours on that is early in the night from 23:00 on.
    await days.first().click();
    await expect(cell(0)).toBeInViewport();
    await days.last().click();
    await expect(cell(119)).toBeInViewport();
    await expect(days.last()).toHaveAttribute('aria-pressed', 'true');
  } finally {
    await removeSources(owner);
  }
});

test('a title longer than its cell keeps its beginning and its start in view after a jump @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const start = Math.floor(Date.now() / HOUR) * HOUR;
    const at = (hours: number) => new Date(start + hours * HOUR).toISOString();
    // The day after, the left edge stands in the middle of it.
    const long = {
      title: `E2E Langer Titel ${'mit vielen weiteren Worten '.repeat(12)}`.trim(),
      start: at(22),
      end: at(26),
    };
    await mockProgrammeData(page, {
      programmes: { 'E2E Eins': [{ title: 'E2E Jetzt', start: at(0), end: at(1) }, long] },
      // Without it the first half hour after midnight has no «Morgen»: 24 hours end with the day.
      dataUntil: at(30),
    });
    for (const [width, height] of [
      [1280, 720],
      [390, 844],
    ] as const) {
      await page.setViewportSize({ width, height });
      await page.goto('/tv?view=guide');
      const grid = page.getByRole('grid', { name: 'Programmführer' });
      await expectFocusOn(page, grid.getByRole('gridcell', { name: /^E2E Jetzt, / }));
      await page.keyboard.press('Shift+Tab');
      await page.keyboard.press('m');
      await page.keyboard.press('Enter');
      const cell = grid.getByRole('gridcell', { name: /^E2E Langer Titel / });
      await expect(cell).toHaveAttribute('aria-selected', 'true');
      const edge = (await grid.getByRole('rowheader').first().boundingBox())!;
      const seen = await cell.evaluate((element) =>
        ['Title', 'Time'].map((part) => {
          const text = element.querySelector(`[class*="guideCell${part}"]`)!.firstChild!;
          const range = document.createRange();
          range.setStart(text, 0);
          range.setEnd(text, 5);
          const { left, right } = range.getBoundingClientRect();
          return { left, right, end: element.getBoundingClientRect().right };
        }),
      );
      for (const { left, right, end } of seen) {
        expect(left).toBeGreaterThanOrEqual(edge.x + edge.width);
        expect(right).toBeLessThanOrEqual(end);
      }
      await page.keyboard.press('g');
      await expect(page).toHaveURL(/\/tv$/);
    }
  } finally {
    await removeSources(owner);
  }
});

test('the guide on a small screen: rows that overflow, days at the top, grid in view @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockProgrammeData(page, fiveDays());
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    const cell = (hour: number) =>
      grid.getByRole('gridcell', { name: new RegExp(`^E2E Stunde ${hour}, `) });
    const bar = page.getByRole('group', { name: 'Tag' });
    const days = bar.getByRole('button');
    // The grid stands wholly on the screen under the days (D-3, L-2).
    const fits = async (height: number) => {
      const box = (await grid.locator('xpath=..').boundingBox())!;
      expect(box.y + box.height).toBeLessThanOrEqual(height);
      expect(box.height).toBeGreaterThan(180);
      await expect(bar).toBeInViewport({ ratio: 0.9 });
    };
    const allChip = page
      .getByRole('group', { name: 'Kanallisten' })
      .getByRole('button', { name: 'Alle' });
    const below = async (head: Locator, locator: Locator) => {
      const box = (await head.boundingBox())!;
      // 5 px: the focus ring and its offset.
      expect((await locator.boundingBox())!.y - 5).toBeGreaterThanOrEqual(box.y + box.height);
    };
    const belowHeader = (locator: Locator) => below(page.getByRole('banner'), locator);
    // Upright there is room for the groups above the days as well (N-2).
    const groupsStay = async (head: Locator) => {
      await expect(allChip).toBeInViewport({ ratio: 1 });
      await below(head, allChip);
    };
    for (const [width, height] of [
      [390, 664],
      [844, 390],
    ] as const) {
      await page.setViewportSize({ width, height });
      await page.goto('/tv?view=guide');
      await expectFocusOn(page, cell(0));
      await fits(height);
      if (height > 600) await groupsStay(page.getByRole('banner'));

      // The days overflow at 390 px: still one stop of Tab for each row, also in Firefox (M-1).
      await page.keyboard.press('Shift+Tab');
      await expectFocusOn(page, days.nth(1));
      await page.keyboard.press('Shift+Tab');
      await expectFocusOn(page, allChip);
      await belowHeader(allChip);
      await page.keyboard.press('Shift+Tab');
      await expectFocusOn(page, page.getByRole('link', { name: 'Kanäle' }));
      // The page scrolled back for them, and their ring is not under its header.
      await belowHeader(page.getByRole('link', { name: 'Kanäle' }));
      for (let index = 0; index < 3; index += 1) await page.keyboard.press('Tab');
      await expectFocusOn(page, cell(0));

      // A letter leads to a chip; the last one stands wholly inside the row; the jump leaves the
      // days at the top and the programmes of that day in view.
      await page.keyboard.press('Shift+Tab');
      await page.keyboard.press('m');
      await expectFocusOn(page, days.nth(2));
      await page.keyboard.press('End');
      await expectFocusOn(page, days.last());
      const row = (await bar.boundingBox())!;
      const last = (await days.last().boundingBox())!;
      expect(last.x + last.width).toBeLessThanOrEqual(row.x + row.width);
      await page.keyboard.press('Home');
      await page.keyboard.press('m');
      await page.keyboard.press('Enter');
      await expectFocusOn(page, days.nth(2));
      await expect(cell(24)).toBeInViewport();
      await fits(height);
      if (height > 600) await groupsStay(page.getByRole('banner'));
      await page.keyboard.press('g');
      await expect(page).toHaveURL(/\/tv$/);
    }

    // Over the picture the layer scrolls at this height: it is no stop of Tab either, and its head
    // stays.
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    await page.getByRole('link', { name: /E2E Eins/ }).press('Enter');
    await expectFocusOn(page, page.getByRole('button', { name: 'Kanäle' }));
    // The message of the player goes under the guide and comes back with the picture.
    const again = page.getByRole('button', { name: 'Nochmals' });
    await expect(again).toBeVisible();
    await page.keyboard.press('g');
    await expectFocusOn(page, cell(0));
    await expect(again).toBeHidden();
    await fits(390);
    const close = page.getByRole('button', { name: 'Programmführer schliessen' });
    await expect(close).toBeInViewport({ ratio: 0.9 });
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, allChip);
    await below(close, allChip);
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, close);
    await page.keyboard.press('Shift+Tab');
    await expect(page.getByRole('region', { name: 'Programmführer' })).not.toBeFocused();
    await close.press('Enter');
    await expect(again).toBeVisible();

    // The same upright: groups, days and grid on opening and after a jump (N-2).
    await page.setViewportSize({ width: 390, height: 664 });
    await page.getByRole('button', { name: 'Kanäle' }).focus();
    await page.keyboard.press('g');
    await expectFocusOn(page, cell(0));
    await fits(664);
    await groupsStay(close);
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('m');
    await page.keyboard.press('Enter');
    await expect(cell(24)).toBeInViewport();
    await fits(664);
    await groupsStay(close);
  } finally {
    await removeSources(owner);
  }
});

test("the guide after a reload of the page and by the browser's Back @keyboard", async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const sportId = await groupIdOf(owner, 'E2E Sport');
    await mockProgrammeData(page, programmeData());
    const open = async () => {
      await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
      await expect(page.getByRole('link', { name: /E2E Drei/ })).toBeVisible();
      await resetFocus(page);
      await page.keyboard.press('g');
      await expect(page).toHaveURL(/view=guide$/);
    };
    const sport = page
      .getByRole('group', { name: 'Kanallisten' })
      .getByRole('button', { name: 'E2E Sport' });
    const guideOfSport = new RegExp(`/tv\\?group=${sportId}&view=guide$`);

    // Back without Escape leads to the list as it was left; Forward to the guide of the group.
    await page.goto('/');
    await page.goto('/tv');
    await open();
    await sport.click();
    await expect(page).toHaveURL(guideOfSport);
    await page.goBack();
    await expect(page).toHaveURL(/\/tv$/);
    await expect(page.getByRole('link', { name: /E2E Eins/ })).toBeVisible();
    await page.goForward();
    await expect(page).toHaveURL(guideOfSport);

    // A reload keeps the group and the way back: Escape leads to the list, once in the history.
    await page.reload();
    await expect(sport).toHaveAttribute('aria-pressed', 'true');
    await expectFocusOn(
      page,
      page.getByRole('gridcell', { name: /^E2E Drei: Keine Programmdaten$/ }),
    );
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(new RegExp(`/tv\\?group=${sportId}$`));
    await expect(page.getByRole('link', { name: /E2E Eins/ })).toHaveCount(0);
    await page.goBack();
    await expect(page).not.toHaveURL(/\/tv/);
  } finally {
    await removeSources(owner);
  }
});

test('the guide over the picture by keyboard while it loads, after a load error and with data @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    await mockProgrammeData(page, programmeData());
    // The guide's answers in three phases: held (loading), refused (503), then the data of
    // mockProgrammeData (route.fallback, registered before).
    let phase: 'hold' | 'fail' | 'data' = 'hold';
    let release = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(
      (url) => url.pathname === '/api/v1/live/guide',
      async (route) => {
        if (phase === 'hold') await held;
        if (phase === 'data') {
          await route.fallback();
          return;
        }
        // A request of a guide closed while it was held is gone already.
        await route
          .fulfill({
            status: 503,
            contentType: 'application/problem+json',
            body: JSON.stringify({ title: 'e2e', status: 503, code: 'unavailable' }),
          })
          .catch(() => {});
      },
    );

    // Into the full screen from the list by keyboard.
    await page.goto('/tv');
    const eins = page.getByRole('link', { name: /E2E Eins/ });
    await expect(eins).toBeVisible();
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, eins);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/\d+$/);
    const einsUrl = page.url();
    const listButton = page.getByRole('button', { name: 'Kanäle' });
    await expectFocusOn(page, listButton);
    const layer = page.getByRole('region', { name: 'Programmführer' });
    const close = layer.getByRole('button', { name: 'Programmführer schliessen' });
    const focusInLayer = () =>
      layer.evaluate((element) => element.contains(document.activeElement));
    const focusInFrame = () =>
      page.evaluate(() => document.activeElement?.closest('[inert]') !== null);

    // While it loads: the guide has the focus at once; Escape, `g` and Backspace close it, and
    // the focus returns to where the guide was opened.
    for (const key of ['Escape', 'g', 'Backspace']) {
      await page.keyboard.press('g');
      await expect(layer).toBeVisible();
      await expect.poll(focusInLayer).toBe(true);
      await page.keyboard.press(key);
      await expect(layer).toHaveCount(0);
      await expectFocusOn(page, listButton);
    }

    // Shift+Tab reaches the group choice, then «Programmführer schliessen», with a ring; Tab never
    // enters the frame behind the layer, and Escape still closes it wherever the focus went.
    const groupChip = layer
      .getByRole('group', { name: 'Kanallisten' })
      .getByRole('button', { name: 'Alle' });
    await page.keyboard.press('g');
    await expect.poll(focusInLayer).toBe(true);
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, groupChip);
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, close);
    await expectNoFocusTrap(page);
    expect(await focusInFrame()).toBe(false);
    await page.keyboard.press('Tab');
    expect(await focusInFrame()).toBe(false);
    await page.keyboard.press('Escape');
    await expect(layer).toHaveCount(0);
    await expectFocusOn(page, listButton);

    // After a load error: «Erneut versuchen» by Tab, the group choice by Shift+Tab; Escape on the
    // button closes the guide.
    phase = 'fail';
    release();
    await page.keyboard.press('g');
    const retry = layer.getByRole('button', { name: 'Erneut versuchen' });
    await expect(retry).toBeVisible();
    await expect.poll(focusInLayer).toBe(true);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, retry);
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, groupChip);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, retry);
    await expectNoFocusTrap(page);
    await retry.focus();
    await page.keyboard.press('Escape');
    await expect(layer).toHaveCount(0);
    await expectFocusOn(page, listButton);

    // With data: the cell of the channel on screen; arrows move by programme and channel, one
    // Tab stop, Shift+Tab over the days and groups (one stop each) to the close button and back,
    // no trap, Enter switches and closes.
    phase = 'data';
    await page.keyboard.press('g');
    const cell = (name: RegExp) => layer.getByRole('gridcell', { name });
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, cell(/^E2E Spielfilm, /));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, cell(/^E2E Sportschau, /));
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(
      page,
      layer.getByRole('group', { name: 'Tag' }).getByRole('button', { name: 'Heute' }),
    );
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, groupChip);
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, close);
    for (let index = 0; index < 3; index += 1) await page.keyboard.press('Tab');
    await expectFocusOn(page, cell(/^E2E Sportschau, /));
    await expectNoFocusTrap(page);
    expect(await focusInFrame()).toBe(false);
    await cell(/^E2E Sportschau, /).focus();
    await page.keyboard.press('Enter');
    await expect(layer).toHaveCount(0);
    await expect(page).not.toHaveURL(einsUrl);
  } finally {
    await removeSources(owner);
  }
});

test('the guide page closes by keyboard while the channel list loads @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    // The list of the guide view stays unanswered: no guide yet, Escape still returns.
    let release = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(
      (url) => url.pathname === '/api/v1/live/channels',
      async (route) => {
        await held;
        await route.fallback().catch(() => {});
      },
    );
    await page.goto('/tv?view=guide');
    await expect(page.getByRole('heading', { level: 1, name: 'Programmführer' })).toBeVisible();
    await expect(page.getByRole('grid', { name: 'Programmführer' })).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv$/);
    release();
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
  } finally {
    await removeSources(owner);
  }
});

test('the guide fits a phone: the grid scrolls, the page does not', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockProgrammeData(page, programmeData());
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto('/tv?view=guide');
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    await expect(grid.getByRole('gridcell', { name: /^E2E Abendnachrichten, / })).toBeFocused();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    const scroller = grid.locator('xpath=..');
    expect(await scroller.evaluate((element) => element.scrollWidth > element.clientWidth)).toBe(
      true,
    );
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await expect(grid.getByRole('gridcell', { name: /^E2E Spätprogramm, / })).toBeFocused();
    await expect(grid.getByRole('gridcell', { name: /^E2E Spätprogramm, / })).toBeInViewport();
  } finally {
    await removeSources(owner);
  }
});
