import type { APIRequestContext } from '@playwright/test';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
import { addListFile, adminChannels, minutesFromNow, removeSources } from './livetv';

// /admin/tv «Programmdaten» (concept 31, 11.6 and 13) by keyboard (rule 8), without a programme
// source (build plan B.32: no real guide address): the channels come from a list file through
// the API, the overview of the programme data and the mapping from page.route. ←/→ reach the tab
// (and the address follows); the tiles show the server's counts and lead into «Sender» with
// `?epg=` (Enter on one shows the list filtered, its chip included, and Back returns); the programme source with its last fetch shows what the server says; «Alle laden»
// starts the loads, «Nochmals laden» of the row the load of that source (the row says it waits);
// in the band of the suggestions (collapsed at first, Enter opens it) «Bestätigen» stores the
// first candidate, «Anderer …» another one (Escape returns the focus), «Keine» no programme data;
// «Zuordnen …» of a channel without programme data (its band shows the first six from the server)
// searches them (mocked: no real guide); each of the two lists is one Tab stop with ↑/↓ inside;
// «Programmquelle hinzufügen» opens the source dialog. Visible focus, no focus trap, Back leaves.

const SOURCE = 'E2E Programmdaten';
const GUIDE_ID = 9001;

// The answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

async function channelIds(owner: APIRequestContext): Promise<Record<string, number>> {
  const channels = await adminChannels(owner);
  return Object.fromEntries(channels.map((channel) => [channel.name, channel.id]));
}

const candidate = (epgChannelId: string, name: string, title?: string) => ({
  epgSourceId: GUIDE_ID,
  epgChannelId,
  name,
  ...(title ? { now: { title, start: minutesFromNow(-10), end: minutesFromNow(20) } } : {}),
});

test('confirm, choose another and refuse a programme suggestion by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const ids = await channelIds(owner);
    const names = ['E2E Eins', 'E2E Zwei', 'E2E Drei'];
    let open = names.map((name, index) => ({
      channelId: ids[name] ?? 0,
      channelName: name,
      number: 901 + index,
      candidates:
        index === 1
          ? [
              candidate('zwei.e2e', 'E2E Kanal Zwei', 'E2E Sportschau'),
              candidate('zwei.hd.e2e', 'E2E Kanal Zwei HD', 'E2E Sportschau'),
              candidate('zwo.e2e', 'E2E Kanal Zwo'),
            ]
          : [candidate(`${index}.e2e`, `E2E Kanal ${name.slice(4)}`, 'E2E Abendnachrichten')],
    }));
    // The load of the programme source the server reports (`LiveEpgSource.load`).
    let load: 'queued' | undefined;
    await page.route('**/api/v1/admin/live/epg', async (route) => {
      await route.fulfill({
        json: {
          sources: [
            {
              id: GUIDE_ID,
              name: 'E2E Programm',
              channels: 120,
              programmes: 340,
              lastFetch: { at: minutesFromNow(-90), result: 'failed', problem: 'timeout' },
              ...(load ? { load } : {}),
            },
          ],
          counts: {
            automatic: 248,
            byId: 200,
            byName: 48,
            manual: 2,
            loading: 0,
            suggested: open.length,
            none: 33,
            stale: 1,
          },
          suggestions: open,
        },
      });
    });
    const mapped: { channelId: number; body: unknown }[] = [];
    await page.route('**/api/v1/admin/live/channels/*/epg', async (route) => {
      const channelId = Number(/\/channels\/(\d+)\/epg/.exec(route.request().url())?.[1]);
      const body: unknown = route.request().postDataJSON();
      mapped.push({ channelId, body });
      open = open.filter((entry) => entry.channelId !== channelId);
      await route.fulfill({
        json: {
          id: channelId,
          sourceId: 1,
          sourceName: 'E2E',
          name: 'E2E',
          number: 901,
          enabled: true,
          keepWarm: false,
          epgMode: 'manual',
          generationsPerHour: 0,
          entriesWithoutIdr: 0,
        },
      });
    });
    const searched: (string | null)[] = [];
    await page.route('**/api/v1/admin/live/epg/channels?*', async (route) => {
      searched.push(new URL(route.request().url()).searchParams.get('q'));
      await route.fulfill({
        json: {
          channels: [
            {
              sourceId: GUIDE_ID,
              sourceName: 'E2E Programm',
              id: 'eins.alt.e2e',
              name: 'E2E Kanal Eins Alt',
              now: { title: 'E2E Frühstück', start: minutesFromNow(-5), end: minutesFromNow(25) },
            },
          ],
        },
      });
    });
    let refreshed = 0;
    await page.route('**/api/v1/admin/live/epg/refresh', async (route) => {
      refreshed += 1;
      await route.fulfill({ status: 202, body: '' });
    });
    const refreshedOne: number[] = [];
    await page.route('**/api/v1/admin/live/epg/sources/*/refresh', async (route) => {
      refreshedOne.push(Number(/\/sources\/(\d+)\/refresh/.exec(route.request().url())?.[1]));
      load = 'queued';
      await route.fulfill({ status: 202, body: '' });
    });

    await page.goto('/admin');
    await page.goto('/admin/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    // The tab by arrows: «Übersicht», «Kanallisten», «Quellen», «Sender», «Gruppen»,
    // «Programmdaten»; the address follows.
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Übersicht' }), 30);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const tab = page.getByRole('tab', { name: 'Programmdaten' });
    await expectFocusOn(page, tab);
    await expect(tab).toHaveAttribute('aria-selected', 'true');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=programmdaten$/);

    // The tiles and the programme source as the server reports them; `automatic` is already
    // byId + byName, so «Zugeordnet» is 200 + 48 + 2.
    const mappedTile = page.getByRole('link', {
      name: 'Zugeordnet: 250 Sender (200 aus Kennung · 48 aus Namen · 2 von Hand). In «Sender» zeigen',
    });
    await expect(mappedTile).toHaveAttribute('href', '/admin/tv?tab=sender&epg=byId,byName,manual');
    await expect(
      page.getByRole('link', { name: 'Keine: 33 Sender. In «Sender» zeigen' }),
    ).toHaveAttribute('href', '/admin/tv?tab=sender&epg=none');
    const sources = page.getByRole('table', { name: 'Programmquellen' });
    await expect(sources.getByRole('rowheader', { name: 'E2E Programm' })).toBeVisible();
    await expect(sources).toContainText('Fehlgeschlagen');
    await expect(sources).toContainText('Zeitüberschreitung beim Laden');
    await expect(sources).toContainText('340');

    // A tile leads into «Sender» inside the page: Enter on «Keine» shows the list with its filter
    // as a chip, Back returns to «Programmdaten».
    const noneTile = page.getByRole('link', { name: 'Keine: 33 Sender. In «Sender» zeigen' });
    await resetFocus(page);
    await tabTo(page, noneTile, 40);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=sender&epg=none$/);
    await expect(page.getByRole('tab', { name: 'Sender' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(
      page.getByRole('button', { name: 'Filter Programmdaten: Keine entfernen' }),
    ).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/tv\?tab=programmdaten$/);

    // «Alle laden» has the server load every source, one after the other.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Alle laden' }), 40);
    await page.keyboard.press('Enter');
    await expect(page.getByText('Alle Programmquellen werden nacheinander geladen.')).toBeVisible();
    expect(refreshed).toBe(1);

    // «Nochmals laden» of the row loads this source alone. From the start of the page, by Tab;
    // Enter starts the load, the row says it waits, and the button keeps the focus but takes no
    // second press. The load ends (the next answer of the page's polling): the row is as before.
    const loadOne = sources.getByRole('button', { name: 'E2E Programm nochmals laden' });
    const sourceRow = sources.getByRole('row', { name: /E2E Programm/ });
    await resetFocus(page);
    await tabTo(page, loadOne, 40);
    await page.keyboard.press('Enter');
    await expect(page.getByText('«E2E Programm» wird geladen.')).toBeVisible();
    await expect(sourceRow).toContainText('Wartet');
    await expect(loadOne).toHaveAttribute('aria-disabled', 'true');
    await expectFocusOn(page, loadOne);
    await page.keyboard.press('Enter');
    load = undefined;
    await expect(sourceRow).not.toContainText('Wartet');
    await expect(loadOne).not.toHaveAttribute('aria-disabled', 'true');
    expect(refreshedOne).toEqual([GUIDE_ID]);

    // The band of the suggestions opens with Enter; «Bestätigen» stores the first candidate and
    // the row leaves the work list.
    const band = page.getByRole('button', { name: /^Vorschläge und veraltete Zuordnungen/ });
    await resetFocus(page);
    await tabTo(page, band, 40);
    await expect(band).toHaveAttribute('aria-expanded', 'false');
    await page.keyboard.press('Enter');
    await expect(band).toHaveAttribute('aria-expanded', 'true');
    const list = page.getByRole('table', { name: 'Vorschläge' });
    await expect(list.getByRole('rowheader')).toHaveText(names);
    await expect(list).toContainText('Jetzt: E2E Abendnachrichten');
    await expect(list).toContainText('Vorschlag: E2E Kanal Eins');
    const confirm = list.getByRole('button', { name: 'Bestätigen: Vorschlag für E2E Eins' });
    await tabTo(page, confirm, 10);
    // The list is one Tab stop: ↓ and ↑ change the row, Tab goes through the row's three
    // buttons and then out of the list; Shift+Tab comes back to the same row.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(
      page,
      list.getByRole('button', { name: 'Bestätigen: Vorschlag für E2E Zwei' }),
    );
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, confirm);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, list.getByRole('button', { name: 'Anderer Vorschlag für E2E Eins' }));
    await page.keyboard.press('Tab');
    await expectFocusOn(
      page,
      list.getByRole('button', { name: 'Keine Programmdaten für E2E Eins' }),
    );
    await page.keyboard.press('Tab');
    expect(await list.evaluate((element) => element.contains(document.activeElement))).toBe(false);
    for (let back = 0; back < 3; back += 1) await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, confirm);
    await page.keyboard.press('Enter');
    await expect(
      page.getByText('E2E Eins bekommt die Programmdaten von E2E Kanal Eins.'),
    ).toBeVisible();
    expect(mapped.at(-1)).toEqual({
      channelId: ids['E2E Eins'],
      body: { epgSourceId: GUIDE_ID, epgChannelId: '0.e2e' },
    });
    await expect(list.getByRole('rowheader')).toHaveText(['E2E Zwei', 'E2E Drei']);
    // The focus goes on to the next suggestion.
    await expectFocusOn(
      page,
      list.getByRole('button', { name: 'Bestätigen: Vorschlag für E2E Zwei' }),
    );

    // «Anderer …»: the server's candidates; Escape returns the focus, ↓ and Enter pick one.
    const other = list.getByRole('button', { name: 'Anderer Vorschlag für E2E Zwei' });
    await resetFocus(page);
    await tabTo(page, other, 40);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Programmdaten für E2E Zwei' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('radio')).toHaveCount(3);
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, other);
    await page.keyboard.press('Enter');
    const second = dialog.getByRole('radio', { name: /^E2E Kanal Zwei HD/ });
    await expect(second).toBeChecked();
    await second.focus();
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(
      page,
      dialog.getByRole('radio', { name: /^E2E Kanal Zwo · Keine Angabe$/ }),
    );
    await tabTo(page, dialog.getByRole('button', { name: 'Übernehmen' }), 5);
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(
      page.getByText('E2E Zwei bekommt die Programmdaten von E2E Kanal Zwo.'),
    ).toBeVisible();
    expect(mapped.at(-1)).toEqual({
      channelId: ids['E2E Zwei'],
      body: { epgSourceId: GUIDE_ID, epgChannelId: 'zwo.e2e' },
    });

    // «Keine»: no programme data for the channel (neither field).
    const none = list.getByRole('button', { name: 'Keine Programmdaten für E2E Drei' });
    await resetFocus(page);
    await tabTo(page, none, 40);
    await page.keyboard.press('Enter');
    await expect(page.getByText('E2E Drei hat keine Programmdaten.')).toBeVisible();
    expect(mapped.at(-1)).toEqual({ channelId: ids['E2E Drei'], body: {} });
    await expect(page.getByText('Keine offenen Vorschläge.')).toBeVisible();

    // A channel without programme data and without a suggestion: its band opens with Enter and
    // reads the channels from the server; «Zuordnen …» searches every channel of the programme
    // data; Space picks a hit, «Übernehmen» stores it.
    const unmappedBand = page.getByRole('button', { name: /^Ohne Programmdaten/ });
    await resetFocus(page);
    await tabTo(page, unmappedBand, 60);
    await page.keyboard.press('Enter');
    const unmapped = page.getByRole('table', { name: 'Ohne Programmdaten' });
    const assign = unmapped.getByRole('button', { name: 'Programmdaten für E2E Eins wählen' });
    // One Tab stop as well: only one row's button is in the Tab order.
    await expect(unmapped.getByRole('button')).toHaveCount(3);
    await expect(unmapped.locator('button[tabindex="-1"]')).toHaveCount(2);
    await resetFocus(page);
    await tabTo(page, assign, 60);
    await page.keyboard.press('Enter');
    const search = page.getByRole('dialog', { name: 'Programmdaten für E2E Eins' });
    await expect(search).toBeVisible();
    await tabTo(page, search.getByRole('textbox', { name: /^Kanal suchen/ }), 5);
    await page.keyboard.type('al');
    const hit = search.getByRole('radio', { name: /^E2E Kanal Eins Alt · E2E Programm · Jetzt: / });
    await expect(hit).toBeVisible();
    expect(searched).toEqual(['al']);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, hit);
    await page.keyboard.press('Space');
    await expect(hit).toBeChecked();
    await tabTo(page, search.getByRole('button', { name: 'Übernehmen' }), 5);
    await page.keyboard.press('Enter');
    await expect(search).toHaveCount(0);
    await expect(
      page.getByText('E2E Eins bekommt die Programmdaten von E2E Kanal Eins Alt.'),
    ).toBeVisible();
    expect(mapped.at(-1)).toEqual({
      channelId: ids['E2E Eins'],
      body: { epgSourceId: GUIDE_ID, epgChannelId: 'eins.alt.e2e' },
    });
    // The focus goes back to the row of the decision (react-aria, then the page once the lists
    // are fresh; the mocked list keeps the row).
    await expectFocusOn(page, assign);

    // «Programmquelle hinzufügen» opens the dialog of a new source; Escape closes it.
    // From a fresh load of the page: the page's own focus move after the decision comes some
    // frames after the lists are fresh, and in Firefox it came after resetFocus, which moved the
    // start of the walk below the button.
    const add = page.getByRole('button', { name: 'Programmquelle hinzufügen' });
    await page.reload();
    // The bands are collapsed again after the reload.
    await expect(add).toBeVisible();
    await resetFocus(page);
    await tabTo(page, add, 40);
    await page.keyboard.press('Enter');
    const sourceDialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    await expect(sourceDialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(sourceDialog).toHaveCount(0);
    await expectFocusOn(page, add);
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves the page: the tabs replaced their entries.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});
