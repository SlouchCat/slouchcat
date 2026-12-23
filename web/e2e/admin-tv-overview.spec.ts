import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, addOfferListFile, removeSources } from './livetv';

// «Übersicht» of /admin/tv and the stars of /tv (concept 31, 11.5 and 11.6, K31-F-52) by keyboard
// (rule 8), without a stream (build plan B.32). The overview is the page's default tab; its
// viewers and problems come from page.route, as nobody can watch in e2e: «Beenden» asks first,
// Escape keeps the viewer, Enter ends it; a problem's row opens its «Details» by Enter; «Zu den
// Quellen» selects «Quellen». On /tv the star of a line is → from the line, Enter stars it at once
// and «Favoriten» comes first; Enter on the chip shows only the starred channels. Back leaves,
// visible focus, no focus trap. Every name is reserved (`.example`, «E2E »).

const SOURCE = 'E2E Übersicht';

// The overview's answers come from page.route; a service worker would let them pass it by.
test.use({ serviceWorkers: 'block' });

interface Viewer {
  id: number;
  channelId: number;
  channelName: string;
  profileName: string;
  device?: string;
  since: string;
  form: 'original' | 'compatible' | 'hls';
}

/** Answers `getLiveStatus` with one viewer and two problems; `DELETE` of the viewer ends it. */
async function mockStatus(page: Page): Promise<{ ended: () => boolean }> {
  let viewers: Viewer[] = [
    {
      id: 7,
      channelId: 1,
      channelName: 'E2E Eins',
      profileName: 'Lena',
      since: new Date(Date.now() - 600_000).toISOString(),
      form: 'original',
    },
  ];
  let ended = false;
  await page.route(/\/api\/v1\/admin\/live\/status(\/viewers\/\d+)?$/, async (route) => {
    const request = route.request();
    if (request.method() === 'DELETE') {
      viewers = [];
      ended = true;
      await route.fulfill({ status: 204 });
      return;
    }
    await route.fulfill({
      json: {
        sources: [
          {
            id: 1,
            name: SOURCE,
            kind: 'list',
            state: 'receiving',
            slots: 2,
            slotsInUse: 1,
          },
        ],
        viewers,
        warm: [{ channelId: 2, channelName: 'E2E Zwei', reason: 'neighbour' }],
        openGrants: 1,
        problems: [
          {
            kind: 'proxy_names_no_device',
            since: new Date(Date.now() - 3_600_000).toISOString(),
            channels: 2,
            detail: 'proxy_names_no_device',
          },
          {
            kind: 'guide_failed',
            since: new Date(Date.now() - 7_200_000).toISOString(),
            sourceId: 1,
            channels: 0,
            detail: 'timeout',
          },
        ],
      },
    });
  });
  return { ended: () => ended };
}

test('the overview of live TV by keyboard: end a viewer, open a problem, go to the grants @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const big = await addOfferListFile(owner, 'E2E Viele', 2000);
    const status = await mockStatus(page);
    await page.goto('/admin');
    await page.goto('/admin/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    await expect(page.getByRole('tab', { name: 'Übersicht' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(page).toHaveURL(/\/admin\/tv$/);
    const problems = page.getByRole('table', { name: 'Probleme' });
    await expect(
      problems.getByText('Anfragen von einem eingetragenen Proxy ohne Angabe des Geräts'),
    ).toBeVisible();
    await expect(
      problems.getByText('Programmdaten nicht geladen: Zeitüberschreitung beim Laden'),
    ).toBeVisible();
    await expect(page.getByText('1 von 2 belegt')).toBeVisible();
    await expect(page.getByText('Gerät unbekannt')).toBeVisible();

    // A source with 2000 channels in the offer: the way into the channel lists, by Enter.
    await expect(
      page.getByText(/^Von «E2E Viele» sind 2.000 Kanäle im Fernsehen\.$/),
    ).toBeVisible();
    const tidy = page.getByRole('link', { name: 'Kanallisten aufräumen' });
    await resetFocus(page);
    await tabTo(page, tidy, 40);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/admin/tv\\?tab=kanallisten&quelle=${big}$`));
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/tv$/);

    // «Beenden» asks first; Escape keeps the viewer and returns to the button.
    const end = page.getByRole('button', { name: 'Fernsehen von Lena auf E2E Eins beenden' });
    await resetFocus(page);
    await tabTo(page, end, 60);
    await page.keyboard.press('Enter');
    const confirm = page.getByRole('alertdialog', { name: 'Fernsehen von Lena beenden?' });
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Fernsehen beenden' }));
    await page.keyboard.press('Escape');
    await expect(confirm).toHaveCount(0);
    await expectFocusOn(page, end);
    expect(status.ended()).toBe(false);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Fernsehen beenden' }));
    await page.keyboard.press('Enter');
    await expect(page.getByText('Fernsehen von Lena auf E2E Eins beendet.')).toBeVisible();
    expect(status.ended()).toBe(true);
    await expect(end).toHaveCount(0);
    await expect(page.getByText('Gerade schaut niemand fern.')).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => document.activeElement !== document.body))
      .toBe(true);

    // A problem's row opens «Details» with the last message by Enter.
    const open = problems.getByRole('button', { name: /Programmdaten nicht geladen/ });
    await resetFocus(page);
    await tabTo(page, open, 40);
    await expect(open).toHaveAttribute('aria-expanded', 'false');
    await page.keyboard.press('Enter');
    await expect(open).toHaveAttribute('aria-expanded', 'true');
    await expect(problems.getByText('Letzte Meldung')).toBeVisible();

    // «Zu den Quellen» selects «Quellen», where the proposals open.
    const grants = page.getByRole('button', { name: 'Zu den Quellen' });
    await resetFocus(page);
    await tabTo(page, grants, 40);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);
    await expect(page.getByRole('table', { name: 'Quellen' })).toBeVisible();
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

test('star a channel on /tv by keyboard; «Favoriten» comes first @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await page.goto('/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    const eins = page.getByRole('link', { name: /E2E Eins/ });
    const star = page.getByRole('button', { name: 'E2E Eins: Favorit' });
    await expect(star).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByRole('button', { name: 'Favoriten' })).toHaveCount(0);

    // → from the line reaches its star; Enter stars it at once.
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, star);
    const stored = page.waitForResponse(
      (response) =>
        response.request().method() === 'PUT' && /\/live\/favorites\//.test(response.url()),
    );
    await page.keyboard.press('Enter');
    await expect(star).toHaveAttribute('aria-pressed', 'true');
    expect((await stored).status()).toBe(204);
    const favorites = page.getByRole('button', { name: 'Favoriten' });
    const chips = page.getByRole('group', { name: 'Kanallisten' }).getByRole('button');
    await expect(chips.first()).toHaveText('Favoriten');

    // ← back to the line, ← to the group choice; «Favoriten» shows the starred channel only.
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowLeft');
    const all = page.getByRole('button', { name: 'Alle' });
    await expectFocusOn(page, all);
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, favorites);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\?favorites=1$/);
    await expect(favorites).toHaveAttribute('aria-pressed', 'true');
    await expect(eins).toBeVisible();
    await expect(page.getByRole('link', { name: /E2E Zwei/ })).toHaveCount(0);

    // The star again takes it away; «Favoriten» stays chosen and says how to star a channel.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, star);
    await page.keyboard.press('Enter');
    await expect(
      page.getByText('Noch keine Favoriten. Markiere einen Kanal mit dem Stern.'),
    ).toBeVisible();
    // The line went with its star: the focus waits on «Favoriten», not on the page's body.
    await expectFocusOn(page, favorites);
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
