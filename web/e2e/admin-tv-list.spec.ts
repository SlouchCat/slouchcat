import type { Locator, Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { TABS_TO_PAGE_ACTION } from './admin';
import {
  BIG_GROUPS,
  BIG_LIST,
  BIG_PER_GROUP,
  addBigListFile,
  bigGroup,
  removeSources,
} from './livetv';

// «Senderliste» of one source (concept 31 package 14, 20.3.8) by keyboard (rule 8) against the
// real administration API: a list file of 600 invented channels in 30 groups goes up with
// «Auswählen …», which leads into the channel list of the new source; nothing is in the offer yet.
// The groups are one Tab stop with ↑/↓, Home and End inside; Space chooses a group, Enter on its
// name opens its channels, Space there makes an exception; «Übernehmen …» opens the dialog, Escape
// closes it onto its button, the confirming button names the action with its count, and the focus
// lands on «Unterwegs» after it. Below 1100 px the channels are a step of their own with «Alle
// Gruppen» back. Back leaves for «Quellen»; visible focus, no focus trap. Every address is a
// `.example` name: nothing is received.

const NAME = 'E2E Gross';
const TOTAL = BIG_GROUPS * BIG_PER_GROUP;

/** The box of group `n` in the groups table. */
const groupBox = (page: Page, n: number): Locator =>
  page.getByRole('checkbox', { name: `${bigGroup(n)} wählen: alle Sender, auch neue` });

/** Whether the focus is inside `locator`. */
const focusIn = (locator: Locator) =>
  locator.evaluate((element) => element.contains(document.activeElement));

test('choose a group of a big source, make an exception and take it by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  await page.setViewportSize({ width: 1440, height: 900 });
  try {
    await page.goto('/admin');
    await page.goto('/admin/tv?tab=quellen');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    // «Quelle hinzufügen», a name, the file; the file has no count, so the form asks what comes in.
    const add = page.getByRole('button', { name: 'Quelle hinzufügen' });
    await resetFocus(page);
    await tabTo(page, add, TABS_TO_PAGE_ACTION + 4);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Name/ }));
    await page.keyboard.type(NAME);
    await tabTo(page, dialog.getByRole('button', { name: 'Datei wählen …' }), 4);
    const chooser = page.waitForEvent('filechooser');
    await page.keyboard.press('Enter');
    await (
      await chooser
    ).setFiles({
      name: 'e2e-gross.m3u',
      mimeType: 'audio/x-mpegurl',
      buffer: Buffer.from(BIG_LIST),
    });
    await expect(dialog.getByText(/^e2e-gross\.m3u \(\d+ kB\): /)).toBeVisible();
    // The choice is one Tab stop; ↓ takes «Auswählen …», and the button says where it leads.
    const takeAll = dialog.getByRole('radio', { name: /^Alles übernehmen/ });
    const choose = dialog.getByRole('radio', { name: /^Auswählen …/ });
    await tabTo(page, takeAll, 8);
    await page.keyboard.press('ArrowDown');
    await expect(choose).toBeChecked();
    await tabTo(page, dialog.getByRole('button', { name: 'Hinzufügen und auswählen' }), 8);
    await page.keyboard.press('Enter');

    // The channel list of the new source: nothing in the offer yet.
    await expect(page).toHaveURL(/\/admin\/tv\/sources\/\d+$/);
    await expect(
      page.getByRole('heading', { level: 2, name: `Senderliste von «${NAME}»` }),
    ).toBeVisible();
    await expect(page.getByText('Noch nichts im Angebot.')).toBeVisible();
    await expect(page.getByText(`0 von ${TOTAL} Sendern im Angebot`).first()).toBeVisible();
    const groups = page.getByRole('table', { name: 'Gruppen der Quelle' });
    const channels = page.getByRole('table', { name: 'Sender der Quelle' });
    await expect(groupBox(page, 1)).toBeVisible();
    // At 1440 × 900 the first rows of both lists stand in the window without scrolling.
    for (const row of [groups.getByRole('row').nth(1), channels.getByRole('row').nth(1)]) {
      const box = await row.boundingBox();
      expect(box).not.toBeNull();
      expect(box!.y + box!.height).toBeLessThanOrEqual(900);
    }

    // The groups are one Tab stop: ↓, End and Home move inside, Tab leaves after the row.
    await resetFocus(page);
    await tabTo(page, groupBox(page, 1), 60);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, groupBox(page, 2));
    await page.keyboard.press('End');
    await expectFocusOn(page, groupBox(page, BIG_GROUPS));
    await page.keyboard.press('Home');
    await expectFocusOn(page, groupBox(page, 1));

    // Space chooses the group: all its channels, new ones come along; nothing is applied yet.
    await page.keyboard.press('Space');
    await expect(groupBox(page, 1)).toBeChecked();
    await expect(groups.getByText('Entwurf: alle, neue kommen dazu')).toBeVisible();
    const bar = page.getByRole('region', { name: 'Entwurf der Senderliste' });
    await expect(bar.getByText(`${BIG_PER_GROUP} kommen dazu`)).toBeVisible();

    // Tab reaches the group's name, the next Tab leaves the table.
    await page.keyboard.press('Tab');
    const name1 = groups.getByRole('button', { name: new RegExp(`^${bigGroup(1)}`) });
    await expectFocusOn(page, name1);
    await page.keyboard.press('Tab');
    expect(await focusIn(groups)).toBe(false);

    // Enter on the name opens its channels; the pane's title takes the focus.
    await name1.focus();
    await page.keyboard.press('Enter');
    const title = page.getByRole('heading', { level: 3, name: `«${bigGroup(1)}»` });
    await expect(title).toBeFocused();
    const inGroup = page.getByRole('table', { name: `Sender in ${bigGroup(1)}` });
    const first = inGroup.getByRole('checkbox', { name: 'E2E Kanal 01-01 markieren' });
    await tabTo(page, first, 40);
    await expect(first).toBeChecked();
    // Space takes one channel out: an exception of the chosen group, which keeps following.
    await page.keyboard.press('Space');
    await expect(first).not.toBeChecked();
    await expect(inGroup.getByRole('cell', { name: 'ausgenommen' })).toBeVisible();
    // The group's head lists it with «Wieder markieren».
    await expect(page.getByText('Ausgenommen (1)')).toBeVisible();
    await expect(
      page.getByRole('button', { name: 'Wieder markieren: E2E Kanal 01-01' }),
    ).toBeVisible();
    await expect(bar.getByText(`${BIG_PER_GROUP - 1} kommen dazu`)).toBeVisible();
    await expect(groups.getByText('Entwurf: alle ausser 1, neue kommen dazu')).toBeVisible();

    // «Übernehmen …»: Escape closes the dialog onto its button.
    const applyOpen = bar.getByRole('button', { name: 'Übernehmen …' });
    await tabTo(page, applyOpen, 60);
    await page.keyboard.press('Enter');
    const apply = page.getByRole('dialog', { name: `Senderliste von «${NAME}» übernehmen` });
    await expect(apply.getByText(`${BIG_PER_GROUP - 1} Sender kommen ins Angebot`)).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(apply).toHaveCount(0);
    await expectFocusOn(page, applyOpen);

    // Enter again: the suggested group without the prefix, and the button names the action.
    await page.keyboard.press('Enter');
    await expect(apply.getByRole('combobox', { name: `Gruppe für ${bigGroup(1)}` })).toHaveValue(
      'Neue Gruppe «E2E Gruppe 01»',
    );
    const confirm = apply.getByRole('button', {
      name: `${BIG_PER_GROUP - 1} Sender ins Angebot nehmen`,
    });
    await tabTo(page, confirm, 20);
    await page.keyboard.press('Enter');
    await expect(apply).toHaveCount(0);
    await expect(
      page.getByText(
        `Übernommen: ${BIG_PER_GROUP - 1} Sender neu im Angebot. Logos und Programmdaten sind unterwegs.`,
      ),
    ).toBeVisible();
    // The focus lands on «Unterwegs» (or the list's title when nothing is under way any more).
    await expect
      .poll(() =>
        page.evaluate(() => {
          const element = document.activeElement;
          // Not the page itself, whose text also holds the sentence.
          if (!element || element === document.body || element.id === 'content') return false;
          return (
            element.id === 'source-list-title' ||
            element.textContent?.includes('Sender neu im Angebot') === true
          );
        }),
      )
      .toBe(true);
    await expectVisibleFocus(page);
    await expect(
      page.getByText(`${BIG_PER_GROUP - 1} von ${TOTAL} Sendern im Angebot`).first(),
    ).toBeVisible();

    // Below 1100 px the channels are a step of their own: «Alle Gruppen» leads back to the group.
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(groups).toBeHidden();
    const back = page.getByRole('button', { name: 'Alle Gruppen' });
    await resetFocus(page);
    await tabTo(page, back, 60);
    await page.keyboard.press('Enter');
    await expect(groups).toBeVisible();
    await expectFocusOn(page, name1);
    await page.keyboard.press('Enter');
    await expect(title).toBeFocused();
    await expect(groups).toBeHidden();
    await expect(page.locator('#content')).not.toContainText('{{');
    await expect(page.locator('#content')).not.toContainText('tv.example');

    await resetFocus(page);
    await expectNoFocusTrap(page, 120);

    // Back leaves for «Quellen», where the dialog led from.
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);
  } finally {
    await removeSources(owner);
  }
});

test.describe('the ways into the channel list', () => {
  // The result of a sync comes from page.route (a list from a file is never synced); requests
  // through the service worker would pass it by.
  test.use({ serviceWorkers: 'block' });

  test('«Neue zeigen» starts it with the filter «Neu», the hint of «Sender» with its search @keyboard', async ({
    page,
    owner,
  }) => {
    await removeSources(owner);
    await page.setViewportSize({ width: 1440, height: 900 });
    try {
      const id = await addBigListFile(owner, NAME);
      await page.route('**/api/v1/admin/live/sources', async (route) => {
        const response = await route.fetch();
        const body = (await response.json()) as { sources: { id: number }[] };
        await route.fulfill({
          response,
          json: {
            sources: body.sources.map((source) =>
              source.id === id
                ? {
                    ...source,
                    syncReport: {
                      at: new Date().toISOString(),
                      scheduled: true,
                      newOther: { channels: 3, groups: [bigGroup(2)] },
                    },
                  }
                : source,
            ),
          },
        });
      });
      await page.goto('/admin/tv?tab=quellen');
      await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

      // «Neue zeigen» below the result of the sync: the channels of every group, only the new.
      const showNew = page.getByRole('link', { name: `Neue in ${NAME} zeigen` });
      await resetFocus(page);
      await tabTo(page, showNew, 60);
      await expectVisibleFocus(page);
      await page.keyboard.press('Enter');
      await expect(page).toHaveURL(new RegExp(`/admin/tv/sources/${id}\\?new=true$`));
      await expect(
        page.getByRole('heading', { level: 3, name: 'Alle Sender der Quelle' }),
      ).toBeVisible();
      await expect(
        page.getByRole('button', { name: 'Filter Neu: Ja, seit einem Abgleich entfernen' }),
      ).toBeVisible();
      await page.goBack();
      await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);

      // «Sender» by arrows; nothing of the source is in the offer, so a search names the matches
      // in its channel list, and the address keeps the search.
      const sources = page.getByRole('tab', { name: 'Quellen' });
      await resetFocus(page);
      await tabTo(page, sources, 30);
      await page.keyboard.press('ArrowRight');
      await expectFocusOn(page, page.getByRole('tab', { name: 'Sender' }));
      const search = page.getByRole('searchbox', { name: /^Suchen/ });
      await tabTo(page, search, 10);
      await page.keyboard.type('Kanal 07-1');
      await expect(page).toHaveURL(/\/admin\/tv\?tab=sender&q=Kanal(%20|\+)07-1$/);
      const hint = page.getByRole('link', {
        name: new RegExp(`Sender mit «Kanal 07-1» bei «${NAME}»$`),
      });
      await tabTo(page, hint, 20);
      await expectVisibleFocus(page);
      await page.keyboard.press('Enter');

      // The channel list starts with that search across all groups; each hit names its group.
      await expect(page).toHaveURL(new RegExp(`/admin/tv/sources/${id}\\?q=Kanal(%20|\\+)07-1$`));
      await expect(
        page.getByRole('heading', { level: 3, name: 'Alle Sender der Quelle' }),
      ).toBeVisible();
      await expect(
        page.getByRole('searchbox', { name: /In der ganzen Senderliste suchen/ }),
      ).toHaveValue('Kanal 07-1');
      const hits = page.getByRole('table', { name: 'Sender der Quelle' });
      await expect(hits.getByText('E2E Kanal 07-10')).toBeVisible();
      await expect(hits.getByText(bigGroup(7)).first()).toBeVisible();
      await expect(page.locator('#content')).not.toContainText('{{');
      await resetFocus(page);
      await expectNoFocusTrap(page, 120);

      // Back returns to «Sender» with its search.
      await page.goBack();
      await expect(page).toHaveURL(/\/admin\/tv\?tab=sender&q=Kanal(%20|\+)07-1$/);
      await expect(page.getByRole('searchbox', { name: /^Suchen/ })).toHaveValue('Kanal 07-1');
    } finally {
      await removeSources(owner);
    }
  });
});
