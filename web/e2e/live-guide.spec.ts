import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  channel,
  channelPage,
  dayProgramme,
  facets,
  guidePage,
  liveRight,
  MINUTE,
  programme,
  reminder,
  reminderPage,
  stubViewer,
  type Schedule,
  type StubChannel,
  type StubProgramme,
} from './live-stubs';

// LS-04, the programme guide (concept 28, 14 sections 4.1, 4.2 and 4.4; stage 2) by keyboard
// (rule 8, AK-L-189): the grid is one Tab stop, the arrows walk the programmes and keep the time
// across rows, Enter opens the details, Space tunes a running programme, E reminds (LD-05), Pos1
// is now, Strg+→ two hours, Alt+Bild↓ a day, Tab leaves the grid; «Keine Programmdaten» for a
// stretch and a channel without data; the line of the current time; on a phone a list «Jetzt und
// danach» (14 section 4.2); not a single request to a foreign host (AK-L-110). Against stubs of
// contract 1.49.0 at a fixed clock (Saturday, 28 November 2026, 20:41 in Zurich).

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
/** A time of Saturday 28 November in Zurich; 24 and more run into Sunday. */
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;

const channels: StubChannel[] = [channel(1), channel(2), channel(3), channel(4, { hasEpg: false })];
const schedule: Schedule = new Map<number, StubProgramme[]>([
  [
    1,
    [
      programme(1, 'Abendnachrichten', at(19, 30), at(20, 10)),
      programme(1, 'Beispielshow', at(20, 10), at(22), { subtitle: 'Folge mit Gästen' }),
      programme(1, 'Spätnachrichten', at(22), at(22, 15)),
      programme(1, 'Sport am Abend', at(22, 15), at(23, 30)),
    ],
  ],
  [
    2,
    [
      programme(2, 'Eishockey: Beispiel – Muster', at(19), at(21, 45)),
      programme(2, 'Sport aktuell', at(21, 45), at(22, 15)),
      programme(2, 'Der Beispielfilm', at(22, 15), at(24, 35)),
    ],
  ],
  // Data only until 20:00 (14 section 0.1, «phoenix»).
  [3, [programme(3, 'Der Tag', at(19, 30), at(20))]],
]);

const sportAmAbend = schedule.get(1)![3];

/** The guide, the reminders and the facets; records every call. */
async function stubGuide(page: Page) {
  await liveRight(page, true, channels.length);
  const reminders: ReturnType<typeof reminder>[] = [];
  const calls = await stubViewer(page, (method, path, url, body) => {
    if (method === 'GET' && path === '/guide') return guidePage(channels, schedule, url);
    if (method === 'GET' && path === '/channels') return channelPage(channels, url);
    if (method === 'GET' && path === '/channels/facets') return facets(channels);
    if (method === 'GET' && path === '/reminders') return reminderPage(reminders);
    if (method === 'POST' && path === '/reminders') {
      const { programmeRef, leadMinutes } = body as {
        programmeRef: string;
        leadMinutes: 0 | 5 | 15 | 30;
      };
      const item = [...schedule.values()].flat().find((entry) => entry.ref === programmeRef)!;
      const created = reminder('01JD0000000000000000000001', channels[0], item, leadMinutes);
      reminders.push(created);
      return created;
    }
    if (method === 'GET' && path.startsWith('/programmes/')) return 404;
    const one = /^\/channels\/(\d+)$/.exec(path);
    if (method === 'GET' && one) return channels.find((entry) => entry.id === Number(one[1]));
    const day = /^\/channels\/(\d+)\/programmes$/.exec(path);
    if (method === 'GET' && day) {
      const of = channels.find((entry) => entry.id === Number(day[1]))!;
      return dayProgramme(of, schedule, url.searchParams.get('day')!, at(0));
    }
    return undefined;
  });
  return calls;
}

/** The origins the page sends requests to (AK-L-110: only its own, 0 to a foreign host). */
function watchOrigins(page: Page): Set<string> {
  const origins = new Set<string>();
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.protocol === 'http:' || url.protocol === 'https:') origins.add(url.origin);
  });
  return origins;
}

const grid = (page: Page) => page.getByRole('grid', { name: 'Programm' });
const cell = (page: Page, name: string | RegExp) => grid(page).getByRole('gridcell', { name });

test('LS-04: the grid by keyboard, details, watch, remind, time and day @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubGuide(page);
  const origins = watchOrigins(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/live/guide');
  await expect(page.getByRole('heading', { level: 1, name: 'Programm' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Programm', exact: true })).toHaveAttribute(
    'aria-current',
    'page',
  );
  // The window starts at 20:00 (half an hour before now, on a half hour), six hours long.
  await expect
    .poll(() => calls.find((call) => call.url.startsWith('/guide?'))?.url)
    .toContain(`from=${at(20)}&to=${at(26)}`);
  await expect(grid(page)).toBeVisible();
  // The line of the current time and its mark.
  await expect(grid(page).getByText('20:41', { exact: true })).toBeVisible();
  // A stretch without data and a channel without any.
  await expect(cell(page, /^3 Testkanal 3, Keine Programmdaten, 20:00–02:00/)).toBeVisible();
  await expect(
    cell(page, /^4 Testkanal 4, Keine Programmdaten · Sender läuft trotzdem/),
  ).toBeVisible();

  // One Tab stop: Tab lands on the running programme of the first channel.
  await resetFocus(page);
  const show = cell(page, '1 Testkanal 1, Beispielshow, 20:10–22:00, läuft');
  await tabTo(page, show, 70);
  await expectVisibleFocus(page);
  await expect(grid(page).locator('[role="gridcell"][tabindex="0"]')).toHaveCount(1);

  // ←/→ walk the row, ↓ keeps the time (20:10) across the rows.
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, cell(page, /^1 Testkanal 1, Spätnachrichten/));
  await page.keyboard.press('ArrowLeft');
  await expectFocusOn(page, show);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, cell(page, /^2 Testkanal 2, Eishockey: Beispiel – Muster/));
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, cell(page, /^3 Testkanal 3, Keine Programmdaten/));
  await page.keyboard.press('ArrowUp');
  await page.keyboard.press('ArrowUp');
  await expectFocusOn(page, show);

  // Enter opens the details of the programme.
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`/live/programs/${schedule.get(1)![1].ref}$`));
  await page.goBack();
  await expect(grid(page)).toBeVisible();

  // Space on a running programme tunes its channel with the guide's list.
  await resetFocus(page);
  await tabTo(page, show, 70);
  await page.keyboard.press('Space');
  await expect(page).toHaveURL(/\/live\/watch\/1\?list=all$/);
  await page.goBack();

  // E on a coming programme: LD-05 with 5 minutes chosen; 15 and «Erinnern» set it.
  await resetFocus(page);
  await tabTo(page, cell(page, /Beispielshow/), 70);
  // Ende: the last cell of the row in the window (no data after 23:30), ← the programme before.
  await page.keyboard.press('End');
  await expectFocusOn(page, cell(page, /^1 Testkanal 1, Keine Programmdaten, 23:30–02:00/));
  await page.keyboard.press('ArrowLeft');
  await expectFocusOn(page, cell(page, /^1 Testkanal 1, Sport am Abend/));
  await page.keyboard.press('e');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Sport am Abend»' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('radio', { name: '5 Min. vorher (Standard)' })).toBeChecked();
  // The focus starts on the chosen lead; ↓ chooses the next one.
  await expect(dialog.getByRole('radio', { name: '5 Min. vorher (Standard)' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: '15 Min. vorher' })).toBeChecked();
  await dialog.getByRole('button', { name: 'Erinnern' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('Erinnerung gespeichert')).toBeVisible();
  const created = calls.find((call) => call.method === 'POST' && call.url === '/reminders');
  expect(created?.body).toEqual({ programmeRef: sportAmAbend.ref, leadMinutes: 15 });
  // The cell carries the reminder in its name.
  await expect(cell(page, /Sport am Abend.*Erinnerung 15 Min\. vorher/)).toBeVisible();

  // Pos1 to now (20:41), Strg+→ two hours later (the focus keeps its time, 22:41), Pos1 back, Alt+Bild↓ the
  // next day: all in the address, the focus comes along. Tab comes back to the cell it left.
  await resetFocus(page);
  await tabTo(page, grid(page).locator('[role="gridcell"][tabindex="0"]'), 70);
  await expect(grid(page).locator('[role="gridcell"][tabindex="0"]')).toHaveAccessibleName(
    /Sport am Abend/,
  );
  await page.keyboard.press('Home');
  await expectFocusOn(page, show);
  await page.keyboard.press('Control+ArrowRight');
  await expect(page).toHaveURL(/day=2026-11-28&time=22%3A00/);
  await expectFocusOn(page, cell(page, /^1 Testkanal 1, Sport am Abend/));
  await page.keyboard.press('Home');
  await expect(page).toHaveURL(/\/live\/guide$/);
  await expectFocusOn(page, show);
  await page.keyboard.press('Alt+PageDown');
  await expect(page).toHaveURL(/day=2026-11-29/);
  await expect(page.getByRole('button', { name: 'Morgen' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // Tab leaves the grid: no trap, the page ends.
  await page.goto('/live/guide');
  // Shift+Tab leaves it backwards to the preview; Tab runs to the end of the page (the grid is
  // its last stop here, where headless Firefox stays).
  await show.focus();
  await page.keyboard.press('Shift+Tab');
  await expect(page.locator('summary')).toBeFocused();
  await expectNoFocusTrap(page, 80);
  expect([...origins]).toEqual([new URL(page.url()).origin]);
});

test('LS-04: the focus preview and the context menu of a cell @keyboard', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubGuide(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/live/guide');
  await expect(grid(page)).toBeVisible();

  // The preview is folded, its head names the cell of the grid's Tab stop (14 section 4.1, 6).
  const preview = page.locator('details');
  const head = preview.locator('summary');
  await expect(preview).not.toHaveAttribute('open');
  await expect(head).toContainText('Vorschau');
  await expect(head).toContainText('Beispielshow · 1 Testkanal 1 · 20:10–22:00');
  // It follows the focus; Enter on the head opens it with the buttons of the programme.
  const show = cell(page, '1 Testkanal 1, Beispielshow, 20:10–22:00, läuft');
  await resetFocus(page);
  await tabTo(page, show, 70);
  await page.keyboard.press('ArrowRight');
  await expect(head).toContainText('Spätnachrichten · 1 Testkanal 1 · 22:00–22:15');
  await page.keyboard.press('Shift+Tab');
  await expectFocusOn(page, head);
  await page.keyboard.press('Enter');
  await expect(preview).toHaveAttribute('open', '');
  await expect(preview.getByRole('link', { name: 'Details' })).toHaveAttribute(
    'href',
    `/live/programs/${schedule.get(1)![2].ref}`,
  );
  await expect(preview.getByRole('link', { name: 'Einschalten' })).toHaveCount(0);

  // Shift+F10 opens the menu of the cell: the actions of the phone's sheet, the first focused.
  await page.keyboard.press('Shift+Tab');
  await tabTo(page, cell(page, /^1 Testkanal 1, Spätnachrichten/), 20);
  await page.keyboard.press('Shift+F10');
  const menu = page.getByRole('menu', { name: 'Aktionen für Spätnachrichten' });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole('menuitem')).toHaveText(['Details', 'Erinnern', 'Senderprogramm']);
  await expect(menu.getByRole('menuitem', { name: 'Details' })).toBeFocused();
  // Esc closes it and the focus is back on the cell.
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  await expectFocusOn(page, cell(page, /^1 Testkanal 1, Spätnachrichten/));
  // The Menu key opens it too; ↓ and Enter pick «Erinnern»: LD-05 opens.
  await page.keyboard.press('ContextMenu');
  await expect(menu).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Spätnachrichten»' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(calls.some((call) => call.method === 'POST')).toBe(false);

  // A right click on a running programme offers «Einschalten» first; it tunes the channel.
  await show.click({ button: 'right' });
  const running = page.getByRole('menu', { name: 'Aktionen für Beispielshow' });
  await expect(running.getByRole('menuitem')).toHaveText([
    'Einschalten',
    'Details',
    'Senderprogramm',
  ]);
  await running.getByRole('menuitem', { name: 'Einschalten' }).click();
  await expect(page).toHaveURL(/\/live\/watch\/1\?list=all$/);
});

test('LS-04: «Jetzt», «Uhrzeit», the day bar and the gap open the day of a channel @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubGuide(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/live/guide');
  await expect(grid(page)).toBeVisible();
  // «Uhrzeit»: Hauptabend 20:15 starts the window at 20:00, «Spätabend» at 22:00.
  await page.getByRole('combobox', { name: 'Uhrzeit' }).selectOption('22:00');
  await expect(page).toHaveURL(/time=22%3A00/);
  await expect.poll(() => calls.some((call) => call.url.includes(`from=${at(22)}`))).toBe(true);
  // The day bar: «Morgen» keeps the time.
  await page.getByRole('button', { name: 'Morgen' }).click();
  await expect(page).toHaveURL(/day=2026-11-29/);
  // «Jetzt» brings back today and now.
  await page.getByRole('button', { name: 'Jetzt' }).first().click();
  await expect(page).toHaveURL(/\/live\/guide$/);
  // Enter on a stretch without data opens the day of the channel.
  await resetFocus(page);
  await tabTo(page, cell(page, /Beispielshow/), 70);
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, cell(page, /^3 Testkanal 3, Keine Programmdaten/));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/guide\/channel\/3\?day=2026-11-28$/);
  await expect(page.getByRole('heading', { level: 1, name: '3 Testkanal 3' })).toBeVisible();
});

test('LS-04 on a phone: «Jetzt und danach» as a list', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  await stubGuide(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/live/guide');
  await expect(page.getByRole('grid')).toHaveCount(0);
  const show = page.getByRole('link', { name: /Beispielshow/ });
  await expect(show).toBeVisible();
  await expect(show).toContainText('Danach 22:00 Spätnachrichten');
  await expect(show).toHaveAttribute('href', `/live/programs/${schedule.get(1)![1].ref}`);
  await expect(page.getByText('Keine Programmdaten · Sender läuft trotzdem')).toBeVisible();
  await expect(page.getByRole('link', { name: '1 Testkanal 1 einschalten' })).toHaveAttribute(
    'href',
    '/live/watch/1?list=all',
  );
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
  );
  expect(overflow).toBe(false);
});

test('LS-04: no channel in the group, and 404 without the right', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  await liveRight(page, true, 0);
  await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/guide') return guidePage([], schedule, url);
    if (method === 'GET' && path === '/channels/facets') return facets([]);
    if (method === 'GET' && path === '/reminders') return reminderPage([]);
    return undefined;
  });
  await page.goto('/live/guide?fav=true');
  await expect(page.getByText('Keine Sender in dieser Gruppe')).toBeVisible();
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await liveRight(page, false);
  await stubViewer(page, () => undefined);
  await page.goto('/live/guide');
  await expect(page.getByText('Nicht gefunden', { exact: true })).toBeVisible();
});
