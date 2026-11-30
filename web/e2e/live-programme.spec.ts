import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
import {
  card,
  channel,
  channelPage,
  dayProgramme,
  facets,
  liveRight,
  MINUTE,
  programme,
  programmeDetails,
  reminder,
  reminderPage,
  stubViewer,
  type Call,
  type StubProgramme,
} from './live-stubs';

// The pages around the guide (concept 28, stage 2) by keyboard (rule 8): LS-05 the search of the
// guide (AK-L-190), LS-06 the details of a programme (AK-L-191), LS-13 the reminders (AK-L-198),
// LS-15 the programme of a channel (AK-L-200) and the rows of LS-01 (AK-L-186). Against stubs of
// contract 1.49.0 at a fixed clock (Saturday, 28 November 2026, 20:41 in Zurich); P10 runs the
// pages against the real server.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;

const one = channel(1);
const two = channel(2);
const noData = channel(4, { hasEpg: false });
const show = programme(1, 'Beispielshow', at(20, 10), at(22), { subtitle: 'Folge mit Gästen' });
const krimi = programme(2, 'Beispielkrimi', at(21, 45), at(23, 15), { subtitle: 'Die Spur' });
const krimiSunday = programme(1, 'Beispielkrimi', at(44, 5), at(45, 35));
const late = programme(1, 'Spätnachrichten', at(22), at(22, 15));

const ids = ['01JD0000000000000000000001', '01JD0000000000000000000002'] as const;

/** The viewer API of the programme pages, with reminders that change; records every call. */
async function stubProgrammes(page: Page, options: { reminders?: boolean } = {}) {
  await liveRight(page, true, 3);
  let reminders =
    options.reminders === false
      ? []
      : [
          reminder(ids[0], two, krimi, 5),
          reminder(ids[1], one, krimiSunday, 0, { matchState: 'moved_auto' }),
        ];
  let next = 3;
  const calls: Call[] = await stubViewer(page, (method, path, url, body) => {
    if (method === 'GET' && path === '/channels') return channelPage([one, two, noData], url);
    if (method === 'GET' && path === '/channels/facets') return facets([one, two, noData]);
    if (method === 'GET' && path === '/home') {
      return {
        recent: [one],
        favorites: [],
        epgAvailable: true,
        now: [card(one, show)],
        soon: [card(two, krimi)],
        genres: [
          { name: 'Krimi', count: 2 },
          { name: 'Show', count: 1 },
        ],
      } satisfies components['schemas']['LiveHome'];
    }
    if (method === 'GET' && path === '/reminders') return reminderPage(reminders);
    if (method === 'POST' && path === '/reminders') {
      const { programmeRef, leadMinutes } = body as { programmeRef: string; leadMinutes: 0 | 5 };
      const item = [show, krimi, krimiSunday, late].find((entry) => entry.ref === programmeRef)!;
      const created = reminder(`01JD000000000000000000000${next}`, one, item, leadMinutes);
      next += 1;
      reminders = [...reminders, created];
      return created;
    }
    const change = /^\/reminders\/(\w+)$/.exec(path);
    if (change && method === 'PATCH') {
      const lead = (body as { leadMinutes: 0 | 5 | 15 | 30 }).leadMinutes;
      reminders = reminders.map((entry) =>
        entry.id === change[1] ? { ...entry, leadMinutes: lead } : entry,
      );
      return reminders.find((entry) => entry.id === change[1]);
    }
    if (change && method === 'DELETE') {
      reminders = reminders.filter((entry) => entry.id !== change[1]);
      return 204;
    }
    if (method === 'GET' && path === '/programmes') {
      const q = url.searchParams.get('q')?.toLowerCase();
      const genre = url.searchParams.get('genre');
      const hits = [card(two, krimi, ['Krimi']), card(one, krimiSunday, ['Krimi'])].filter(
        (hit) =>
          (!q || hit.title.toLowerCase().includes(q)) && (!genre || hit.genres?.includes(genre)),
      );
      return {
        items: hits,
        total: hits.length,
        offset: 0,
        genres: [{ name: 'Krimi', count: hits.length }],
        missingEpgChannels: 1,
      } satisfies components['schemas']['LiveProgrammeSearchPage'];
    }
    const details = /^\/programmes\/(.+)$/.exec(path);
    if (method === 'GET' && details) {
      const ref = decodeURIComponent(details[1]);
      const item = [show, krimi, krimiSunday].find((entry) => entry.ref === ref);
      if (!item) return undefined;
      const of = item === krimi ? two : one;
      const mine = reminders.find((entry) => entry.programme.ref === ref);
      return programmeDetails(of, item, NOW, {
        description: 'Eine erfundene Beschreibung.',
        genres: ['Krimi'],
        flags: ['new'],
        episode: { season: 6, number: 3 },
        ...(mine && { mine: { reminderId: mine.id } }),
        ...(item === krimi && { moreAirings: [card(one, krimiSunday)] }),
      });
    }
    const day = /^\/channels\/(\d+)\/programmes$/.exec(path);
    if (method === 'GET' && day) {
      const of = [one, two, noData].find((entry) => entry.id === Number(day[1]))!;
      const schedule = new Map<number, StubProgramme[]>([
        [1, [programme(1, 'Frühnachrichten', at(6), at(6, 30)), show, late]],
      ]);
      return dayProgramme(of, schedule, url.searchParams.get('day')!, at(0));
    }
    const single = /^\/channels\/(\d+)$/.exec(path);
    if (method === 'GET' && single) {
      return [one, two, noData].find((entry) => entry.id === Number(single[1]));
    }
    return undefined;
  });
  return calls;
}

test('LS-05: search the guide by title, «Wann», genre, remind from a hit @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubProgrammes(page, { reminders: false });
  await page.goto('/live/guide/search');
  await expect(page.getByRole('heading', { level: 1, name: 'Programm durchsuchen' })).toBeVisible();
  await expect(page.getByText('Gib einen Titel ein oder wähle ein Genre.')).toBeVisible();
  // The genres of the next hours lead to the search «nach Genre».
  await expect(page.getByRole('link', { name: 'Krimi' })).toHaveAttribute(
    'href',
    '/live/guide/search?genre=Krimi&when=now',
  );

  // The field has the focus; typing searches, the address follows.
  const field = page.getByRole('searchbox', { name: 'Sendungen suchen' });
  await expect(field).toBeFocused();
  await page.keyboard.type('krimi');
  await expect(page).toHaveURL(/q=krimi/);
  await expect(page.getByText('2 Sendungen')).toBeVisible();
  // Hits by day; the channels without programme data are counted (AK-L-190).
  await expect(page.getByRole('heading', { level: 2, name: 'Heute' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Morgen' })).toBeVisible();
  await expect(page.getByText('Für 1 Sender gibt es keine Programmdaten.')).toBeVisible();
  // Over title and episode title only (Z-4): the stub sees `q`, never a description.
  expect(calls.some((call) => call.url.startsWith('/programmes?q=krimi'))).toBe(true);

  // «Wann»: «Morgen» narrows the start.
  await page.getByRole('button', { name: 'Morgen', exact: true }).click();
  await expect(page).toHaveURL(/when=tomorrow/);
  await expect.poll(() => calls.some((call) => call.url.includes('when=tomorrow'))).toBe(true);

  // Keyboard: Tab reaches a hit's «Erinnern»; Enter opens LD-05, the reminder is set.
  await resetFocus(page);
  const remind = page.getByRole('button', { name: 'An Beispielkrimi erinnern' }).first();
  await tabTo(page, remind, 80);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Beispielkrimi»' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText('Du bekommst die Erinnerung in Slouchcat')).toBeVisible();
  await dialog.getByRole('button', { name: 'Erinnern' }).click();
  await expect(page.getByText('Erinnerung gespeichert')).toBeVisible();
  expect(
    calls.find((call) => call.method === 'POST' && call.url === '/reminders')?.body,
  ).toMatchObject({ leadMinutes: 5 });

  // Nothing found says so.
  await field.fill('gibtesnicht');
  await expect(page.getByText('Keine Sendung gefunden.')).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page, 100);
});

test('LS-06: the details, «Erinnern» changed and removed, the programme gone @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubProgrammes(page);
  // A running programme: «Einschalten», its progress, no reminder (the server says so).
  await page.goto(`/live/programs/${show.ref}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Beispielshow' })).toBeVisible();
  await expect(page.getByText('Folge mit Gästen')).toBeVisible();
  await expect(page.getByText('Testkanal 1 · Heute, 20:10–22:00 · 110 Min.')).toBeVisible();
  await expect(page.getByText('Läuft · noch 79 Min.')).toBeVisible();
  await expect(page.getByRole('progressbar', { name: 'noch 79 Min.' })).toBeVisible();
  await expect(page.getByText('Eine erfundene Beschreibung.')).toBeVisible();
  await expect(page.getByText('Staffel 6, Folge 3')).toBeVisible();
  const watch = page.getByRole('link', { name: 'Einschalten' });
  await expect(watch).toHaveAttribute('href', '/live/watch/1');
  await expect(page.getByRole('button', { name: 'Erinnern' })).toHaveCount(0);

  // A coming programme with a reminder: «Erinnerung ändern» opens LD-05 on 5 minutes.
  await page.goto(`/live/programs/${krimi.ref}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Beispielkrimi' })).toBeVisible();
  await expect(page.getByText('Erinnerung um 21:40')).toBeVisible();
  await resetFocus(page);
  const change = page.getByRole('button', { name: 'Erinnerung ändern' });
  await tabTo(page, change, 80);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Beispielkrimi»' });
  await expect(dialog.getByRole('radio', { name: '5 Min. vorher (Standard)' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: '30 Min. vorher' })).toBeChecked();
  await dialog.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByText('Erinnerung gespeichert')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')).toMatchObject({
    url: `/reminders/${ids[0]}`,
    body: { leadMinutes: 30 },
  });
  // Removed in the dialog, with «Rückgängig».
  await change.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Erinnerung entfernen' }).click();
  await expect(page.getByText('Erinnerung entfernt')).toBeVisible();
  await expect.poll(() => calls.some((call) => call.method === 'DELETE')).toBe(true);
  await page.getByRole('button', { name: 'Rückgängig' }).click();
  await expect
    .poll(() => calls.filter((call) => call.method === 'POST' && call.url === '/reminders').length)
    .toBe(1);
  // Further airings.
  await expect(page.getByRole('heading', { level: 2, name: 'Weitere Termine' })).toBeVisible();
  await expect(page.getByRole('link', { name: /Beispielkrimi/ }).last()).toHaveAttribute(
    'href',
    `/live/programs/${krimiSunday.ref}`,
  );
  await resetFocus(page);
  await expectNoFocusTrap(page, 100);

  // Gone from the guide: «nicht mehr im Programm», the way to the channel's day.
  await page.goto('/live/programs/2-1795899600000-00000000');
  await expect(page.getByText('Diese Sendung steht nicht mehr im Programm.')).toBeVisible();
  const toChannel = page.getByRole('link', { name: 'Senderprogramm' });
  await expect(toChannel).toHaveAttribute('href', '/live/guide/channel/2');
  await toChannel.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/guide\/channel\/2$/);
});

test('LS-13: reminders by day, changed and removed, then empty @keyboard', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubProgrammes(page);
  await page.goto('/live/reminders');
  await expect(page.getByRole('heading', { level: 1, name: 'Erinnerungen' })).toBeVisible();
  await expect(page.getByText('2 Erinnerungen')).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Heute' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Morgen' })).toBeVisible();
  await expect(page.getByText('Erinnert 5 Min. vorher')).toBeVisible();
  await expect(page.getByText('Erinnert zum Beginn')).toBeVisible();
  // The programme moved; the reminder followed it.
  await expect(page.getByText('Zeit geändert')).toBeVisible();

  // Keyboard: the tab bar, then the rows; «Ändern» opens LD-05.
  await resetFocus(page);
  const change = page.getByRole('button', { name: 'Erinnerung an Beispielkrimi ändern' }).first();
  await tabTo(page, change, 80);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Beispielkrimi»' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('ArrowUp');
  await expect(dialog.getByRole('radio', { name: 'zum Beginn' })).toBeChecked();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, change);
  expect(calls.some((call) => call.method === 'PATCH')).toBe(false);

  // «Entfernen» twice: the list is empty and says how to set one.
  const remove = page.getByRole('button', { name: /^Erinnerung an .* entfernen$/ });
  await remove.first().click();
  await expect(page.getByText('Erinnerung entfernt')).toBeVisible();
  await expect(remove).toHaveCount(1);
  await remove.first().click();
  await expect(page.getByText('Keine Erinnerungen')).toBeVisible();
  await expect(page.getByText('Öffne eine Sendung und wähle «Erinnern».')).toBeVisible();
  expect(calls.filter((call) => call.method === 'DELETE')).toHaveLength(2);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-15: the day of a channel, gaps, the day bar and a channel without data @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const calls = await stubProgrammes(page);
  await page.goto('/live/guide/channel/1');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  const list = page.getByRole('list', { name: 'Senderprogramm' });
  // From midnight: the stretch without data, the past programme, the running one, a gap at the end.
  await expect(list.getByText('00:00–06:00')).toBeVisible();
  await expect(list.getByRole('link', { name: /Frühnachrichten/ })).toContainText('Vorbei');
  await expect(list.getByRole('link', { name: /Beispielshow/ })).toContainText('Läuft');
  await expect(list.getByText('22:15–00:00')).toBeVisible();
  // «Einschalten» has the focus first; the day bar changes the day.
  await resetFocus(page);
  const watch = page.getByRole('link', { name: 'Einschalten' });
  await tabTo(page, watch, 80);
  await expect(watch).toHaveAttribute('href', '/live/watch/1');
  const tomorrow = page.getByRole('button', { name: 'Morgen' });
  await tabTo(page, tomorrow, 10);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/day=2026-11-29/);
  await expect
    .poll(() => calls.some((call) => call.url.startsWith('/channels/1/programmes?day=2026-11-29')))
    .toBe(true);
  // A channel without programme data says so and stays watchable.
  await page.goto('/live/guide/channel/4');
  await expect(page.getByText('Für diesen Sender gibt es keine Programmdaten.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Einschalten' })).toHaveAttribute(
    'href',
    '/live/watch/4',
  );
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-01: «Jetzt», «Gleich», the genres and the shortcuts of the guide @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await stubProgrammes(page);
  await page.goto('/live');
  const nowRow = page.getByRole('region', { name: 'Jetzt im Fernsehen' });
  const running = nowRow.getByRole('link', { name: /Beispielshow/ });
  await expect(running).toHaveAttribute('href', '/live/watch/1?list=all');
  await expect(running).toContainText('20:10–22:00');
  const soonRow = page.getByRole('region', { name: 'Gleich im Fernsehen' });
  const coming = soonRow.getByRole('link', { name: /Beispielkrimi/ });
  await expect(coming).toContainText('ab 21:45');
  await expect(coming).toHaveAttribute('href', `/live/programs/${krimi.ref}`);
  // «Zuletzt gesehen» names what runs on the channel, with its progress.
  const recent = page.getByRole('region', { name: 'Zuletzt gesehen' });
  await expect(recent.getByRole('link', { name: /1 Testkanal 1/ })).toContainText('Beispielshow');
  await expect(recent.getByRole('progressbar', { name: 'noch 79 Min.' })).toBeVisible();
  // «Nach Genre» leads to the search.
  await expect(page.getByRole('link', { name: /^Krimi/ })).toHaveAttribute(
    'href',
    '/live/guide/search?genre=Krimi&when=now',
  );
  // Keyboard: the first row gets the focus, → walks it, Enter tunes.
  await resetFocus(page);
  await tabTo(page, running, 60);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/watch\/1\?list=all$/);
  await page.goBack();
  await expect(page.getByRole('link', { name: /^Programmzeitschrift/ })).toHaveAttribute(
    'href',
    '/live/guide',
  );
  await expect(page.getByRole('link', { name: /^Erinnerungen/ }).last()).toHaveAttribute(
    'href',
    '/live/reminders',
  );
});

test('LS-01: without programme data the rows of the guide are missing, the channels stay', async ({
  page,
}) => {
  await liveRight(page, true, 2);
  await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/home') {
      return { recent: [one], favorites: [two], epgAvailable: false };
    }
    if (method === 'GET' && path === '/channels') return channelPage([one, two], url);
    return undefined;
  });
  await page.goto('/live');
  await expect(
    page.getByText('Für die Sender gibt es gerade keine Programmdaten. Fernsehen geht trotzdem.'),
  ).toBeVisible();
  await expect(page.getByRole('region', { name: 'Jetzt im Fernsehen' })).toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Gleich im Fernsehen' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: /1 Testkanal 1/ })).toBeVisible();
});
