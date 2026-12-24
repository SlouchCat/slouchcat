import type { APIRequestContext, Page } from '@playwright/test';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, E2E_LIST, removeSources } from './livetv';

// «Kanäle hinzufügen» and the tab «Kanallisten» (concept 34) by keyboard (rule 8) against the real
// administration API. The source is the list file of livetv.ts: its addresses use the reserved
// name `.example`, so nothing is ever received. Step 1 takes the file, step 2 fills a list on the
// wall of tiles (one Tab stop, arrows inside), the draft is there again after a reload and goes
// only after a question. In «Kanallisten» a channel changes its place, and one that would leave
// television is asked about first. No focus trap, visible focus.

const NAME = 'E2E Schritte';
const LIST = 'E2E Abend';

test.use({ serviceWorkers: 'block' });

const step = (page: Page, name: string) => page.getByRole('heading', { level: 2, name });
const tile = (page: Page, name: string) =>
  page.getByRole('list', { name: `Kanäle für «${LIST}»` }).getByRole('button', {
    name: new RegExp(`^${name}`),
  });

const listButton = (page: Page) =>
  page
    .getByRole('list', { name: 'Deine Kanallisten' })
    .getByRole('button', { name: new RegExp(`^${LIST}`) });

/** A source from the list file with a draft, as step 1 makes it. */
async function draftSource(owner: APIRequestContext): Promise<number> {
  const response = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name: NAME,
      setup: 'true', // before the file: the server reads the parts in order
      file: { name: 'e2e-liste.m3u', mimeType: 'audio/x-mpegurl', buffer: Buffer.from(E2E_LIST) },
    },
  });
  expect(response.status(), await response.text()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}

test('take a file through the first steps, leave the draft and discard it @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await page.goto('/admin/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    await resetFocus(page);
    await tabTo(page, page.getByRole('link', { name: 'Kanäle hinzufügen' }), 40);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv\/neu$/);
    await expect(step(page, 'Woher kommen deine Kanäle?')).toBeVisible();
    await resetFocus(page);
    await expectNoFocusTrap(page);

    // The file by its button; the name is proposed from the file.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Datei wählen …' }));
    const chooser = page.waitForEvent('filechooser');
    await page.keyboard.press('Enter');
    await (
      await chooser
    ).setFiles({
      name: 'e2e-liste.m3u',
      mimeType: 'audio/x-mpegurl',
      buffer: Buffer.from(E2E_LIST),
    });
    const name = page.getByRole('textbox', { name: /^Name der Quelle/ });
    await expect(name).toHaveValue('e2e-liste');
    await tabTo(page, name, 6);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(NAME);
    await page.keyboard.press('Enter');

    // Step 2 starts at its title: a list with its own name, then the wall.
    await expectFocusOn(page, step(page, 'Welche Kanallisten möchtest du?'));
    await expect(page).toHaveURL(/\/admin\/tv\/quelle\/\d+\/einrichten\?schritt=2$/);
    const next = page.getByRole('button', { name: 'Weiter: Programm' });
    await expect(next).toBeDisabled();
    await resetFocus(page);
    await tabTo(page, page.getByRole('textbox', { name: 'Name der neuen Kanalliste' }));
    await page.keyboard.type(LIST);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, listButton(page));

    // One stop of Tab for the wall; the arrows walk it, Enter puts a channel in and takes it out.
    await tabTo(page, tile(page, 'E2E Eins'));
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, tile(page, 'E2E Zwei'));
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(tile(page, 'E2E Zwei')).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Home');
    await expectFocusOn(page, tile(page, 'E2E Eins'));
    await page.keyboard.press('Space');
    await expect(tile(page, 'E2E Eins')).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Space');
    await expect(tile(page, 'E2E Eins')).toHaveAttribute('aria-pressed', 'false');
    await page.keyboard.press('Tab');
    await expect(tile(page, 'E2E Zwei')).not.toBeFocused();

    // On to step 3 and back; the browser's Back does the same.
    await tabTo(page, next);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, step(page, 'Was läuft auf deinen Kanälen?'));
    await page.goBack();
    await expectFocusOn(page, step(page, 'Fülle deine Kanallisten'));

    // The draft is at the server: a reload finds it.
    await page.reload();
    await expect(tile(page, 'E2E Zwei')).toHaveAttribute('aria-pressed', 'true');
    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back to step 1: the source as it is, a new name, and no second source on the way on.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Zurück' }), 40);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, step(page, 'Deine Quelle'));
    await tabTo(page, page.getByRole('textbox', { name: /^Name der Quelle/ }), 6);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(`${NAME} neu`);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, step(page, 'Fülle deine Kanallisten'));
    const named = (await (await owner.get('/api/v1/admin/live/sources')).json()) as {
      sources: { name: string }[];
    };
    expect(named.sources.map((source) => source.name)).toEqual([`${NAME} neu`]);

    // «Entwurf verwerfen» asks; «Abbrechen» has the focus and keeps it.
    // Back from the title, not from the top: without a focus, the row of chips that went with step 2
    // may take it back 300 ms later (guardAutoRestore), in the middle of the walk.
    const discard = page.getByRole('button', { name: 'Entwurf verwerfen' });
    await tabTo(page, discard, 6, 'Shift+Tab');
    await page.keyboard.press('Enter');
    const question = page.getByRole('alertdialog', { name: 'Entwurf verwerfen?' });
    await expectFocusOn(page, question.getByRole('button', { name: 'Abbrechen' }));
    await page.keyboard.press('Enter');
    await expect(question).toHaveCount(0);
    await expectFocusOn(page, discard);
    await page.keyboard.press('Enter');
    await tabTo(page, question.getByRole('button', { name: 'Entwurf verwerfen' }), 3);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv$/);
    const { sources } = (await (await owner.get('/api/v1/admin/live/sources')).json()) as {
      sources: { name: string }[];
    };
    expect(sources.filter((source) => source.name.startsWith(NAME))).toHaveLength(0);
  } finally {
    await removeSources(owner);
  }
});

test('change a channel list: order, taking out with the question, undo @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    // A saved source with two channels in one list.
    const sourceId = await draftSource(owner);
    const found = await owner.post(`/api/v1/admin/live/sources/${sourceId}/entries/search`, {
      headers: CSRF,
      data: { idsOnly: true, limit: 100 },
    });
    expect(found.status(), await found.text()).toBe(200);
    const { refs } = (await found.json()) as { refs: { entryId: number }[] };
    expect(refs).toHaveLength(3);
    const stored = await owner.post('/api/v1/admin/live/lists', {
      headers: CSRF,
      data: {
        sourceId,
        changes: { lists: [{ key: 'a', name: LIST, add: refs.slice(0, 2) }] },
        mappings: [],
      },
    });
    expect(stored.status(), await stored.text()).toBe(200);

    await page.goto('/admin');
    await page.goto('/admin/tv');
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Übersicht' }), 30);
    await page.keyboard.press('ArrowRight');
    await expect(page).toHaveURL(/\?tab=kanallisten$/);
    const list = listButton(page);
    await tabTo(page, list, 20);
    await page.keyboard.press('Enter');
    await expect(list).toHaveAttribute('aria-pressed', 'true');

    // «In der Liste»: the number of the place moves the row, and the focus goes with it.
    await tabTo(page, page.getByRole('button', { name: /^Aus Quelle wählen/ }));
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('Enter');
    const rows = page.getByRole('list', { name: `Kanäle in «${LIST}»` });
    const places = rows.getByRole('textbox');
    await expect(places).toHaveCount(2);
    const second = await places
      .nth(1)
      .evaluate((box: HTMLInputElement) => box.labels?.[0]?.textContent);
    await tabTo(page, places.nth(1));
    await page.keyboard.type('1');
    await page.keyboard.press('Enter');
    await expect(places.first()).toHaveAccessibleName(second ?? '');
    await expectFocusOn(page, places.first());

    // Another tab discards the change; «Rückgängig» brings it back with the focus on the list.
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Kanallisten' }), 30);
    await page.keyboard.press('ArrowLeft');
    await expect(page.getByText('Die Änderungen an den Kanallisten sind verworfen.')).toBeVisible();
    await tabTo(page, page.getByRole('button', { name: 'Rückgängig' }), 5, 'Shift+Tab');
    await page.keyboard.press('Enter');
    await expectFocusOn(page, list);
    const save = page.getByRole('button', { name: 'Änderungen speichern' });
    await expect(save).toBeVisible();

    // A channel taken out of its only list leaves television: asked first, «Abbrechen» has the
    // focus and keeps the change; the second time it is saved.
    await expect(tile(page, 'E2E Eins')).toHaveAttribute('aria-pressed', 'true');
    await tabTo(page, tile(page, 'E2E Eins'));
    await page.keyboard.press('Enter');
    await tabTo(page, save);
    await page.keyboard.press('Enter');
    const question = page.getByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    await expectFocusOn(page, question.getByRole('button', { name: 'Abbrechen' }));
    await page.keyboard.press('Escape');
    await expect(question).toHaveCount(0);
    await expectFocusOn(page, save);
    await page.keyboard.press('Enter');
    await tabTo(page, question.getByRole('button', { name: 'Speichern und herausnehmen' }), 3);
    await page.keyboard.press('Enter');
    await expect(page.getByText('Kanallisten gespeichert.')).toBeVisible();
    await expectFocusOn(page, list);
    await expect(save).toHaveCount(0);
    await expect(page.locator('#content')).not.toContainText('{{');
    await resetFocus(page);
    await expectNoFocusTrap(page);
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});

// The page «Senderliste» of a source and the tab «Gruppen» are gone (concept 34, W-1): their old
// addresses lead into «Kanallisten», with the source and the search of the address, and Back
// leaves for the page before.
test('old addresses of the channel list page and the groups lead to «Kanallisten» @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const id = await addListFile(owner, NAME);
    await page.goto('/admin');
    await expect(page.getByRole('heading', { level: 1, name: 'Alles im Blick' })).toBeVisible();
    await page.goto(`/admin/tv/sources/${id}?q=Zwei`);
    await expect(page).toHaveURL(
      new RegExp(`/admin/tv\\?tab=kanallisten&quelle=${id}&suche=Zwei$`),
    );
    const tab = page.getByRole('tab', { name: 'Kanallisten' });
    await expect(tab).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('searchbox', { name: 'Kanal suchen' })).toHaveValue('Zwei');
    await resetFocus(page);
    await tabTo(page, tab, 40);
    await expectVisibleFocus(page);
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);

    await page.goto('/admin/tv?tab=gruppen');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=kanallisten$/);
    await expect(tab).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('tab', { name: 'Gruppen' })).toHaveCount(0);
  } finally {
    await removeSources(owner);
  }
});
