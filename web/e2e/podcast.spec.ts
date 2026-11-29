import { createProfile, loginOwner } from './accounts';
import {
  audioPlayer,
  audioState,
  episodeTitle,
  feedEpisodes,
  feedKey,
  feedUrl,
  openPodcastRow,
  PODCAST_TITLE,
  playAudio,
  podcastRow,
  subscribeFeed,
  unsubscribe,
  visibleEpisodes,
  waitForEpisodes,
} from './audio';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// H-2: a podcast subscribed by feed URL shows its episodes; the feed gets a third episode, the
// admin's "Jetzt abrufen" fetches it, and it appears. The third episode is flagged explicit: a
// profile with FSK 12 sees it neither in the list nor by id (404). An episode plays through the
// server (the enclosure proxy), never from the feed's host. Every test subscribes a feed of its
// own (feed-server.mjs /f/<key>/), so the specs do not depend on each other's order.

test('H-2: the new episode appears after "Jetzt abrufen"; explicit stays hidden from FSK 12', async ({
  page,
  owner,
  browser,
  baseURL,
  extraHTTPHeaders,
}, testInfo) => {
  test.setTimeout(120_000);
  const key = feedKey(testInfo);
  const podcast = await subscribeFeed(owner, key, 2);
  try {
    expect(podcast).toMatchObject({ title: PODCAST_TITLE, feedUrl: feedUrl(key), episodeCount: 2 });
    await page.goto(`/items/${podcast.id}`);
    await expect(page.getByRole('heading', { level: 1, name: PODCAST_TITLE })).toBeVisible();
    // The container has no play button of its own; every episode has one.
    await expect(page.getByRole('link', { name: /^(Abspielen|Weiterhören)/ })).toHaveCount(0);
    const list = page.getByRole('list', { name: 'Episoden' });
    const plays = list.getByRole('link', { name: / abspielen$/ });
    await expect(plays).toHaveCount(2);
    // Newest first, with date and duration.
    await expect(plays.first()).toHaveAccessibleName(`${episodeTitle(2)} abspielen`);
    await expect(list.getByText('13.10.2025 · 10 s')).toBeVisible();
    await expect(list.getByText('06.10.2025 · 8 s')).toBeVisible();

    // The feed gets episode 3; the admin fetches it now (keyboard on /admin/podcasts).
    await feedEpisodes(key, 3);
    await page.goto('/admin/podcasts');
    const row = podcastRow(page, podcast.id);
    await expect(row).toBeVisible();
    // The row folds out (Enter on its title) into the feed address and «Jetzt abrufen».
    const detail = await openPodcastRow(page, podcast.id);
    await expect(detail.getByText(feedUrl(key), { exact: true })).toBeVisible();
    // Past the row's link to the page of the podcast (concept 19 part A, 12.2).
    await tabTo(page, detail.getByRole('button', { name: `${PODCAST_TITLE} jetzt abrufen` }));
    await expectFocusOn(
      page,
      detail.getByRole('button', { name: `${PODCAST_TITLE} jetzt abrufen` }),
    );
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${PODCAST_TITLE} wird abgerufen.`)).toBeVisible();
    const episodes = await waitForEpisodes(owner, podcast.id, 3);
    expect(episodes.map((episode) => episode.title)).toEqual([
      episodeTitle(3),
      episodeTitle(2),
      episodeTitle(1),
    ]);
    await expect(row.getByText('3', { exact: true })).toBeVisible({
      timeout: 15_000,
    });

    await page.goto(`/items/${podcast.id}`);
    await expect(plays).toHaveCount(3);
    await expect(plays.first()).toHaveAccessibleName(`${episodeTitle(3)} abspielen`);
    const explicitId = episodes[0].id;

    // A profile with FSK 12: the explicit episode is in neither the list nor reachable by id.
    const profile = await createProfile(owner, { name: 'E2E Zwoelf', maxRating: 12 });
    const kid = await browser.newContext({
      baseURL,
      locale: 'de-CH',
      extraHTTPHeaders,
      storageState: { cookies: [], origins: [] },
    });
    try {
      await loginOwner(kid.request);
      const selected = await kid.request.post(`/api/v1/auth/profiles/${profile.id}/select`, {
        headers: CSRF,
      });
      expect(selected.status(), await selected.text()).toBe(200);
      const seen = await visibleEpisodes(kid.request, podcast.id);
      expect(seen.total).toBe(2);
      expect(seen.episodes.map((episode) => episode.title)).toEqual([
        episodeTitle(2),
        episodeTitle(1),
      ]);
      expect((await kid.request.get(`/api/v1/items/${explicitId}`)).status()).toBe(404);
      const view = await kid.newPage();
      await view.goto(`/items/${podcast.id}`);
      await expect(
        view.getByRole('list', { name: 'Episoden' }).getByRole('link', { name: / abspielen$/ }),
      ).toHaveCount(2);
      await expect(view.getByText(episodeTitle(3))).toHaveCount(0);
      await view.goto(`/items/${explicitId}`);
      await expect(view.getByText('Titel nicht gefunden')).toBeVisible();
    } finally {
      await kid.close();
    }
  } finally {
    await unsubscribe(owner, podcast.id);
  }
});

test('an episode plays through the server, not from the feed host', async ({
  page,
  owner,
  baseURL,
}, testInfo) => {
  test.setTimeout(60_000);
  const key = feedKey(testInfo);
  const podcast = await subscribeFeed(owner, key, 2);
  try {
    const [newest, older] = await waitForEpisodes(owner, podcast.id, 2);
    const info = await playAudio(page, newest.id);
    expect(info.previousEpisode?.id).toBe(older.id);
    expect(info.nextEpisode).toBeUndefined();
    expect(info.streamUrl).toMatch(/^\/(api\/v1\/)?items\/[^/]+\/stream\?st=/);
    await expect
      .poll(async () => (await audioState(page)).time, { timeout: 15_000 })
      .toBeGreaterThan(0.5);
    const { src } = await audioState(page);
    expect(src.startsWith(`${baseURL}/api/v1/items/`), src).toBe(true);
    const player = audioPlayer(page);
    await expect(player.getByRole('heading', { name: episodeTitle(2) })).toBeVisible();
    await expect(player.getByText(PODCAST_TITLE)).toBeVisible();
    // No chapters in an episode: the chapter buttons greyed in place (concept 23, F-2).
    const forward = player.getByRole('button', { name: 'Nächstes Kapitel' });
    await expect(forward).toHaveAttribute('aria-disabled', 'true');
    await expect(forward).toHaveAccessibleDescription('Keine Kapitel');
    // The newest episode: «Nächste Folge» greyed, «Vorherige Folge» the older one (F-5), with its
    // card on focus; Enter plays it.
    const next = player.getByRole('button', { name: 'Nächste Folge' });
    await expect(next).toHaveAccessibleDescription('Keine weitere Folge');
    const previous = player.getByRole('button', {
      name: `Vorherige Folge: ${episodeTitle(1)}`,
    });
    await expect(previous).not.toHaveAttribute('aria-disabled');
    // Shift+Tab from play/pause: −15 s, the greyed chapter button (focusable), the episode.
    await expectFocusOn(page, player.getByRole('button', { name: /^(Pause|Abspielen)$/ }));
    for (let presses = 0; presses < 3; presses += 1) await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, previous);
    await expectVisibleFocus(page);
    await expect(previous.locator('xpath=following-sibling::*[1]')).toHaveCSS('opacity', '1');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/play/${older.id}$`));
    await expect(player.getByRole('heading', { name: episodeTitle(1) })).toBeVisible();
    await expect(
      player.getByRole('button', { name: `Nächste Folge: ${episodeTitle(2)}` }),
    ).toBeVisible();
    await expect(
      player.getByRole('button', { name: 'Vorherige Folge' }),
    ).toHaveAccessibleDescription('Keine frühere Folge');
    // N goes back to the newer one.
    await page.keyboard.press('n');
    await expect(page).toHaveURL(new RegExp(`/play/${newest.id}$`));
  } finally {
    await unsubscribe(owner, podcast.id);
  }
});

test('podcast page by keyboard: episodes, play, "Mehr laden" absent, no focus trap', async ({
  page,
  owner,
}, testInfo) => {
  const key = feedKey(testInfo);
  const podcast = await subscribeFeed(owner, key, 2);
  try {
    await page.goto(`/items/${podcast.id}`);
    const list = page.getByRole('list', { name: 'Episoden' });
    const firstPlay = list.getByRole('link', { name: `${episodeTitle(2)} abspielen` });
    // Past the side navigation (with «Gesehen», and «Live-TV» twice: beside start and search and in
    // «Meine Medien», concept 28 E-28-16 (B)) and the round actions (with «Gehört», concept 20).
    await tabTo(page, firstPlay, 36);
    // ↓ moves to the next episode's play button (arrow navigation of the detail page).
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, list.getByRole('link', { name: `${episodeTitle(1)} abspielen` }));
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(
      page,
      list.getByRole('link', { name: new RegExp(`^${episodeTitle(1)}`) }).first(),
    );
    // Two episodes: everything is there.
    await expect(page.getByRole('button', { name: 'Mehr laden' })).toHaveCount(0);
    await expectNoFocusTrap(page);
    // Enter on an episode opens it; Backspace comes back.
    await list.getByRole('link', { name: `${episodeTitle(2)} abspielen` }).focus();
    await page.keyboard.press('Enter');
    await expect(audioPlayer(page)).toHaveAttribute('data-start-ms', /\d+/, { timeout: 20_000 });
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(new RegExp(`/items/${podcast.id}$`));
  } finally {
    await unsubscribe(owner, podcast.id);
  }
});

test('episode page by keyboard: play, download, "Zum Podcast", back; no focus trap', async ({
  page,
  owner,
}, testInfo) => {
  test.setTimeout(60_000);
  const key = feedKey(testInfo);
  const podcast = await subscribeFeed(owner, key, 2);
  try {
    const [newest] = await waitForEpisodes(owner, podcast.id, 2);
    // From the podcast page, so that back leads there.
    await page.goto(`/items/${podcast.id}`);
    await page.goto(`/items/${newest.id}`);
    await expect(page.getByRole('heading', { level: 1, name: episodeTitle(2) })).toBeVisible();
    await resetFocus(page);
    const play = page.getByRole('link', {
      name: /^(Abspielen|Weiterhören|Nochmals anhören)( |$)/,
    });
    const back = page.getByRole('button', { name: 'Zurück' });
    const download = page.getByRole('button', { name: 'Herunterladen', exact: true });
    const toPodcast = page.getByRole('link', { name: 'Zum Podcast' });
    await expect(toPodcast).toHaveAttribute('href', `/items/${podcast.id}`);
    // The download button loads with the offline chunk.
    await expect(download).toBeVisible();

    // Arrows: ↓ lands on play, ↑ on the back arrow, ↓ returns; ↓ to the round actions ("Merken",
    // "Gehört" of concept 20 P-5, "Empfehlen", the download, concept 17 E-11 and concept 18 part
    // B), ↓ to "Zum Podcast".
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, play);
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, back);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, play);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, page.getByRole('button', { name: /^(Merken|Gemerkt)$/ }));
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, page.getByRole('button', { name: 'Gehört', exact: true }));
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, download);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, toPodcast);

    // Tab from the top: the header, the back arrow, play, the round actions ("Merken",
    // "Empfehlen", the download, "Verwalten"), then "Zum Podcast"; no trap.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Abmelden' }));
    await tabTo(page, back, 3);
    await tabTo(page, play, 2);
    await tabTo(page, download, 4);
    await tabTo(page, toPodcast, 3);
    await expectNoFocusTrap(page);

    // Enter on "Zum Podcast" opens the podcast; Backspace returns to the episode.
    await toPodcast.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/items/${podcast.id}$`));
    await expect(page.getByRole('heading', { level: 1, name: PODCAST_TITLE })).toBeVisible();
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(new RegExp(`/items/${newest.id}$`));
    // Enter on play starts the episode; Backspace leaves the player for the episode again.
    await play.focus();
    await page.keyboard.press('Enter');
    await expect(audioPlayer(page)).toHaveAttribute('data-start-ms', /\d+/, { timeout: 20_000 });
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(new RegExp(`/items/${newest.id}$`));
  } finally {
    await unsubscribe(owner, podcast.id);
  }
});
