import type { APIRequestContext } from '@playwright/test';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  focused,
  resetFocus,
} from './keyboard';
import {
  addListFile,
  addToGroup,
  groupIdOf,
  minutesFromNow,
  mockPlaylist,
  mockProgrammeData,
  placeInGroup,
  removeSources,
  type E2EProgramme,
} from './livetv';

// A TV channel in full screen (concept 31, 11.3 to 11.5) by keyboard (rule 8), without a stream
// (build plan B.32): the HLS playlist answers with the server's refusals instead of a picture, so
// the states and messages of 11.5 show. The overlay (the library player's frame, variant A of
// 15 December 2026) names the channel in its heading; ↑/↓ switch within the
// group, digits pick a number, ← and Enter open the list over the picture, a line switches and
// closes it, Escape closes the overlay and then leaves. Every request names the same player.

const SOURCE = 'E2E Vollbild';

// The playlist answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

interface Channel {
  id: number;
  name: string;
  number: number;
  scarce: boolean;
}

async function channelsByName(owner: APIRequestContext): Promise<Record<string, Channel>> {
  const response = await owner.get('/api/v1/live/channels');
  expect(response.status(), await response.text()).toBe(200);
  const { channels } = (await response.json()) as { channels: Channel[] };
  return Object.fromEntries(channels.map((channel) => [channel.name, channel]));
}

test('↑ and ↓ walk the group of the address; a channel in two groups is in its ring @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    // «E2E Zwei» is in «E2E Nachrichten» from its list and in «E2E Sport» too (package 10), and
    // so is «E2E Eins», which the administrator puts first (package 12): Eins, Drei, Zwei.
    const sportId = await groupIdOf(owner, 'E2E Sport');
    await addToGroup(owner, ['E2E Zwei', 'E2E Eins'], sportId);
    await placeInGroup(owner, sportId, ['E2E Eins'], 'E2E Drei');
    const channels = await channelsByName(owner);
    const eins = channels['E2E Eins'];
    const zwei = channels['E2E Zwei'];
    const drei = channels['E2E Drei'];
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));

    // The ring of «E2E Sport» in the administrator's order Eins, Drei, Zwei (by number it would
    // be Eins, Zwei, Drei): from Zwei on around to Eins, then Drei, and back to Eins; the group
    // stays in the address by its id.
    await page.goto(`/tv/${zwei.id}?group=${sportId}`);
    const listButton = page.getByRole('button', { name: 'Senderliste' });
    await expect(listButton).toBeVisible();
    await listButton.focus();
    await page.keyboard.press('ArrowUp');
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}\\?group=${sportId}$`));
    await page.keyboard.press('ArrowUp');
    await expect(page).toHaveURL(new RegExp(`/tv/${drei.id}\\?group=${sportId}$`));
    await page.keyboard.press('ArrowDown');
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}\\?group=${sportId}$`));

    // The list over the picture shows the same group in the same order.
    await page.keyboard.press('ArrowLeft');
    const layer = page.getByRole('region', { name: 'Senderliste' });
    await expect(layer).toBeVisible();
    await expect(layer.getByRole('button', { name: 'E2E Sport' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    const lines = layer.getByRole('link', { name: /E2E (Eins|Zwei|Drei)/ });
    await expect(lines).toHaveCount(3);
    expect(
      (await lines.allTextContents()).map((line) => /E2E (Eins|Zwei|Drei)/.exec(line)?.[1]),
    ).toEqual(['Eins', 'Drei', 'Zwei']);
    await expectVisibleFocus(page);
    await page.keyboard.press('Escape');
    await expect(layer).toBeHidden();

    // An old address with a group's name walks «Alle»: from Eins ↑ to Zwei.
    await page.goto(`/tv/${eins.id}?group=E2E%20Sport`);
    await expect(listButton).toBeVisible();
    await listButton.focus();
    await page.keyboard.press('ArrowUp');
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));
  } finally {
    await removeSources(owner);
  }
});

test("the browser's Back leads out of the full screen to the list @keyboard", async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const playlist = await mockPlaylist(page, () => ({
      status: 409,
      body: { code: 'live_conversions_busy' },
    }));
    // Into the full screen from the list (Enter on a line, the keyboard's click), so the browser
    // has the list behind it; a page entered by page.goto has none.
    await page.goto('/tv');
    const zwei = page.getByRole('link', { name: /E2E Zwei/ });
    await expect(zwei).toBeVisible();
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, zwei);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/\d+$/);
    await expect(page.locator('[data-overlay] h1').filter({ hasText: 'E2E Zwei' })).toBeVisible();
    await expectFocusOn(page, page.getByRole('button', { name: 'Senderliste' }));
    await expect.poll(() => playlist.channels.length).toBeGreaterThan(0);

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

test('switch channels, pick a number and use the list over the picture by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const channels = await channelsByName(owner);
    const eins = channels['E2E Eins'];
    const zwei = channels['E2E Zwei'];
    const drei = channels['E2E Drei'];
    const playlist = await mockPlaylist(page, () => ({
      status: 409,
      body: { code: 'live_conversions_busy' },
    }));

    await page.goto('/tv');
    await expect(page.getByRole('link', { name: /E2E Eins/ })).toBeVisible();
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, page.getByRole('link', { name: /E2E Eins/ }));
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}$`));

    // The overlay names the channel in its heading; the refusal shows its message with «Nochmals».
    const overlayName = page.locator('[data-overlay] h1').filter({ hasText: 'E2E Eins' });
    await expect(overlayName).toBeVisible();
    await expect(
      page.getByText('Der Server wandelt gerade so viele Sender um, wie er darf.', {
        exact: false,
      }),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: 'Nochmals' })).toBeVisible();
    // The first focus is on «Senderliste», with a ring.
    const listButton = page.getByRole('button', { name: 'Senderliste' });
    await expectFocusOn(page, listButton);

    // ↑ the next channel, ↓ the previous one; the address follows.
    // (A source of one slot is scarce: each channel loads 0.4 s after the last key, 6.4.)
    await page.keyboard.press('ArrowUp');
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));
    await expect(page.locator('[data-overlay] h1').filter({ hasText: 'E2E Zwei' })).toBeVisible();
    await expect.poll(() => playlist.channels.at(-1)).toBe(zwei.id);
    await page.keyboard.press('ArrowDown');
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}$`));
    await expect.poll(() => playlist.channels.at(-1)).toBe(eins.id);

    // Digits pick a channel by its number: at once when no other number starts with them,
    // otherwise Enter ends the entry.
    await page.keyboard.type(String(drei.number));
    if (
      (await page
        .getByRole('status')
        .filter({ hasText: /^Direktwahl/ })
        .count()) > 0
    ) {
      await page.keyboard.press('Enter');
    }
    await expect(page).toHaveURL(new RegExp(`/tv/${drei.id}$`));
    await expect(page.locator('[data-overlay] h1').filter({ hasText: 'E2E Drei' })).toBeVisible();

    // One player: every request carries the same X-Slouchcat-Player value.
    await expect.poll(() => playlist.channels.at(-1)).toBe(drei.id);
    expect(playlist.channels.slice(0, 4)).toEqual([eins.id, zwei.id, eins.id, drei.id]);
    const players = new Set(playlist.players);
    expect(players.size).toBe(1);
    expect([...players][0]).toMatch(/^[A-Za-z0-9_-]{1,64}$/);

    // ← opens the list over the picture on the channel on screen; ↓ and Enter switch and close it.
    await page.keyboard.press('ArrowLeft');
    const layer = page.getByRole('region', { name: 'Senderliste' });
    await expect(layer).toBeVisible();
    await expectFocusOn(page, layer.getByRole('link', { name: /E2E Drei/ }));
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, layer.getByRole('link', { name: /E2E Zwei/ }));
    await page.keyboard.press('Enter');
    await expect(layer).toBeHidden();
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));
    await expectFocusOn(page, listButton);

    // Enter on «Senderliste» opens the list again; Escape closes it and gives the focus back.
    await page.keyboard.press('Enter');
    await expect(layer).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(layer).toBeHidden();
    await expectFocusOn(page, listButton);

    // No focus trap in the full screen.
    await expectNoFocusTrap(page);

    // Escape closes the overlay first, then leaves for the list.
    await listButton.focus();
    await page.keyboard.press('Escape');
    await expect(page.locator('[data-overlay="hidden"]')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv$/);
  } finally {
    await removeSources(owner);
  }
});

test('the states of 11.5: busy slots with channels to watch along, not playable here @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const channels = await channelsByName(owner);
    const eins = channels['E2E Eins'];
    const zwei = channels['E2E Zwei'];
    await mockPlaylist(page, (id) =>
      id === eins.id
        ? {
            status: 409,
            body: { code: 'live_slots_busy', channels: [{ id: zwei.id, name: zwei.name }] },
          }
        : { status: 415, body: { code: 'live_not_playable' } },
    );

    await page.goto(`/tv/${eins.id}`);
    await expect(
      page.getByText(
        'Alle Empfangsplätze sind belegt. Diese Sender laufen schon und lassen sich mitschauen:',
      ),
    ).toBeVisible();
    const along = page.getByRole('link', { name: 'E2E Zwei' });
    await expect(along).toBeVisible();

    // The running channel by keyboard: Tab from the start of the page reaches it (headless
    // Firefox does not wrap around from the last control), Enter switches to it.
    await resetFocus(page);
    for (let presses = 0; presses < 10; presses += 1) {
      if (await along.evaluate((element) => element === document.activeElement)) break;
      await page.keyboard.press('Tab');
    }
    await expectFocusOn(page, along);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));

    // 415: «hier nicht abspielbar», without «Nochmals».
    await expect(
      page.getByText('Dieser Sender lässt sich auf diesem Gerät nicht abspielen.'),
    ).toBeVisible();
    await expect(page.getByText('Hier nicht abspielbar')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Nochmals' })).toHaveCount(0);
    await page.keyboard.press('Tab');
    await expectVisibleFocus(page);
  } finally {
    await removeSources(owner);
  }
});

test('the switching rules of 6.4: a held key and a scarce source @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const channels = await channelsByName(owner);
    const eins = channels['E2E Eins'];
    const zwei = channels['E2E Zwei'];
    const drei = channels['E2E Drei'];
    // A list from a file has one reception slot: its channels are scarce (6.4 point 3).
    expect(eins.scarce).toBe(true);
    const playlist = await mockPlaylist(page, () => ({
      status: 409,
      body: { code: 'live_conversions_busy' },
    }));

    await page.goto(`/tv/${eins.id}`);
    await expect.poll(() => playlist.channels).toEqual([eins.id]);
    await expect(page.getByRole('button', { name: 'Senderliste' })).toBeFocused();

    // A held key shows every channel it passes at once and asks for none before it goes up.
    // (The second keydown of a key not let go is a repeat.)
    await page.keyboard.down('ArrowUp');
    await page.keyboard.down('ArrowUp');
    await expect(page.locator('[data-overlay] h1').filter({ hasText: 'E2E Drei' })).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/tv/${drei.id}$`));
    expect(playlist.channels).toEqual([eins.id]);
    await page.keyboard.up('ArrowUp');
    await expect.poll(() => playlist.channels).toEqual([eins.id, drei.id]);

    // Two quick presses on a scarce source ask only for the channel the second one reached.
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}$`));
    await expect.poll(() => playlist.channels).toEqual([eins.id, drei.id, eins.id]);
    expect(playlist.channels).not.toContain(zwei.id);
  } finally {
    await removeSources(owner);
  }
});

// Pause and live (concept 31, 12.1; package 11: the pause over the server) by keyboard (rule 8),
// without a stream (B.32): with no picture there is nothing to pause, so the pause button stays
// disabled and Space and `l` change nothing, and they are the player's keys even on a focused
// button: Space on «Senderliste» does not press it, while Enter still does. No lag and no pause
// state show at live, and the server knows no pause of a player without a running request (404).
// Pausing a running picture through the server, the lag it names, a refusal, the end of the store
// and the jump to live are covered by playback.test.ts and engine.test.ts.
test('Space and `l` are the keys of the pause, also on a focused button @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const eins = (await channelsByName(owner))['E2E Eins'];
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    await page.goto('/tv');
    await page.goto(`/tv/${eins.id}`);
    const listButton = page.getByRole('button', { name: 'Senderliste' });
    await expectFocusOn(page, listButton);
    await expectVisibleFocus(page);
    const pause = page.getByRole('button', { name: 'Pause', exact: true });
    await expect(pause).toBeDisabled();
    const layer = page.getByRole('region', { name: 'Senderliste' });

    await page.keyboard.press('Space');
    await page.keyboard.press('l');
    await expect(layer).toHaveCount(0);
    await expectFocusOn(page, listButton);
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}$`));
    await expect(page.getByText(/^−\d+:\d\d$/)).toHaveCount(0);
    await expect(page.getByText(/^Pausiert/)).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Zu Live' })).toHaveCount(0);
    const pauseRequest = await owner.post(`/api/v1/live/channels/${eins.id}/pause`, {
      headers: { ...CSRF, 'X-Slouchcat-Player': 'e2e-pause' },
      data: { state: 'paused' },
    });
    expect(pauseRequest.status(), await pauseRequest.text()).toBe(404);

    // Enter still presses the focused button; Escape closes the list onto it.
    await page.keyboard.press('Enter');
    await expect(layer).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(layer).toHaveCount(0);
    await expectFocusOn(page, listButton);
    await expect(page.locator('body')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);
    // Escape closes the overlay, then leaves for the list.
    await page.keyboard.press('Escape');
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv$/);
  } finally {
    await removeSources(owner);
  }
});

// Volume and mute (the owner's wish of 15 December 2026) by keyboard (rule 8), without a stream
// (B.32): the library player's control in the bar, `m` mutes, the focused slider takes ←/→ and
// ↑/↓ (no channel step, no list), Tab leaves it. The level is the one the library player stores on
// this device; a mute the viewer chose stays over a channel change and a reload. The checks read
// the element's `muted` and `volume`, not the sound.
test('volume and mute in the bar, `m`, and the slider keeps its arrows @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const channels = await channelsByName(owner);
    const eins = channels['E2E Eins'];
    const zwei = channels['E2E Zwei'];
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    await page.goto(`/tv/${eins.id}`);
    const listButton = page.getByRole('button', { name: 'Senderliste' });
    await expectFocusOn(page, listButton);
    const video = page.locator('[data-overlay] video');
    const sound = () =>
      video.evaluate((element: HTMLVideoElement) => ({
        muted: element.muted,
        volume: element.volume,
      }));
    const mute = page.getByRole('button', { name: 'Ton aus' });
    const slider = page.getByRole('slider', { name: 'Lautstärke' });
    await expect(mute).toHaveAttribute('aria-pressed', 'false');
    // The separate «Ton einschalten» is gone: the mute button says the state.
    await expect(page.getByRole('button', { name: 'Ton einschalten' })).toHaveCount(0);

    // `m` mutes and unmutes wherever the focus is; the focus stays.
    await page.keyboard.press('m');
    await expect(mute).toHaveAttribute('aria-pressed', 'true');
    await expect.poll(sound).toEqual({ muted: true, volume: 1 });
    await page.keyboard.press('m');
    await expect(mute).toHaveAttribute('aria-pressed', 'false');
    await expect.poll(sound).toEqual({ muted: false, volume: 1 });
    await expectFocusOn(page, listButton);

    // Shift+Tab from «Senderliste» reaches the slider, with a ring; its arrows set the volume and
    // neither open the list (←) nor step the channel (↑/↓).
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, slider);
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expect.poll(sound).toEqual({ muted: false, volume: 0.9 });
    await page.keyboard.press('ArrowUp');
    await expect.poll(sound).toEqual({ muted: false, volume: 0.95 });
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expect.poll(sound).toEqual({ muted: false, volume: 0.85 });
    await expect(slider).toHaveAttribute('aria-valuenow', '85');
    await expect(page.getByRole('region', { name: 'Senderliste' })).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}$`));

    // Shift+Tab goes on to the mute button, Tab twice leaves the slider for «Senderliste».
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, mute);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, slider);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, listButton);

    // Muted, ↑ away from the slider steps the channel; the mute and the level stay.
    await page.keyboard.press('m');
    await page.keyboard.press('ArrowUp');
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));
    await expect(mute).toHaveAttribute('aria-pressed', 'true');
    await expect.poll(sound).toEqual({ muted: true, volume: 0.85 });

    // A reload keeps the chosen mute and the stored level.
    await page.reload();
    await expect(mute).toHaveAttribute('aria-pressed', 'true');
    await expect.poll(sound).toEqual({ muted: true, volume: 0.85 });
    // Enter on the focused mute button turns the sound on.
    await mute.focus();
    await page.keyboard.press('Enter');
    await expect(mute).toHaveAttribute('aria-pressed', 'false');
    await expect.poll(sound).toEqual({ muted: false, volume: 0.85 });

    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});

// The frame of the library player (decision of 15 December 2026, variant A) by keyboard (rule 8),
// without a stream (B.32): Tab walks every control of the frame in its order, with a ring, at
// desktop and at phone width (the film's phone layout: the options at the top right, previous and
// next in the middle); the pause button is disabled without a picture and so not a Tab stop. The
// full-screen button and `f` switch full screen as in the library player, and focus that enters
// the faded frame shows it. While the channel list lies over the picture the frame steps back and
// is out of reach; Escape closes the list, then the overlay, then leaves.
test('the frame of the library player: every control by Tab, full screen, the list in front @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const eins = (await channelsByName(owner))['E2E Eins'];
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));

    /** The names Tab reaches from the start of the page, each with a ring, up to `last`. */
    const walk = async (last: string) => {
      await resetFocus(page);
      const names: string[] = [];
      for (let presses = 0; presses < 20; presses += 1) {
        await page.keyboard.press('Tab');
        await expectVisibleFocus(page);
        const now = await focused(page);
        names.push(now.name);
        if (now.name === last) break;
      }
      return names;
    };

    await page.goto(`/tv/${eins.id}`);
    const listButton = page.getByRole('button', { name: 'Senderliste' });
    await expectFocusOn(page, listButton);
    await expect(page.getByRole('heading', { level: 1, name: /E2E Eins/ })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Pause', exact: true })).toBeDisabled();
    expect(await walk('Programmführer')).toEqual([
      'Nochmals',
      'Zurück',
      'Vollbild',
      'Vorheriger Sender',
      'Nächster Sender',
      'Ton aus',
      'Lautstärke',
      'Senderliste',
      'Programmführer',
    ]);

    // Focus moved by code into the faded frame shows it, as the library player's controls on any
    // focus.
    await resetFocus(page);
    await page.keyboard.press('Escape');
    await expect(page.locator('[data-overlay="hidden"]')).toBeVisible();
    await page.getByRole('button', { name: 'Programmführer' }).focus();
    await expect(page.locator('[data-overlay="shown"]')).toBeVisible();
    await expectVisibleFocus(page);

    // Full screen: the button, then `f`, as in the library player.
    const fullscreen = page.getByRole('button', { name: 'Vollbild', exact: true });
    await fullscreen.focus();
    await page.keyboard.press('Enter');
    await expect.poll(() => page.evaluate(() => document.fullscreenElement !== null)).toBe(true);
    await expectFocusOn(page, page.getByRole('button', { name: 'Vollbild beenden' }));
    await page.keyboard.press('f');
    await expect.poll(() => page.evaluate(() => document.fullscreenElement !== null)).toBe(false);
    await expect(fullscreen).toBeVisible();

    // The list in front: the frame is out of reach (inert) until Escape closes the list.
    await listButton.focus();
    await page.keyboard.press('Enter');
    const layer = page.getByRole('region', { name: 'Senderliste' });
    await expect(layer).toBeVisible();
    await expect(page.locator('[inert]')).toHaveCount(1);
    await expect(page.locator('[inert]').getByRole('button', { name: 'Senderliste' })).toHaveCount(
      1,
    );
    await page.keyboard.press('Escape');
    await expect(layer).toHaveCount(0);
    await expect(page.locator('[inert]')).toHaveCount(0);
    await expectFocusOn(page, listButton);

    // A phone: back, the options at the top right, previous and next in the middle.
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByRole('button', { name: 'Senderliste' })).toBeVisible();
    expect(await walk('Nächster Sender')).toEqual([
      'Nochmals',
      'Zurück',
      'Ton aus',
      'Lautstärke',
      'Senderliste',
      'Programmführer',
      'Vollbild',
      'Vorheriger Sender',
      'Nächster Sender',
    ]);
    await expectNoFocusTrap(page);

    // The back button leaves for the list, as Escape does after closing the overlay.
    await page.getByRole('button', { name: 'Zurück' }).focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv$/);
    await page.goto(`/tv/${eins.id}`);
    await expect(page.getByRole('button', { name: 'Senderliste' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.locator('[data-overlay="hidden"]')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv$/);
  } finally {
    await removeSources(owner);
  }
});

test('recording from the live player by keyboard: «Aufnehmen», `r`, «● Aufnahme», the choice in the guide @keyboard', async ({
  page,
  owner,
}) => {
  // Concept 32, 14.5 (package 6 step B7): with a recording folder (from page.route: the e2e server
  // has none) «Aufnehmen» follows «Programmführer»; Enter and `r` open «Aufnahme programmieren»,
  // Escape closes only the dialog and the focus returns. A programme that records shows
  // «● Aufnahme» beside «LIVE» and the button «Aufnahme beenden». In the guide over the picture
  // Enter on a cell opens the choice (E-M1); Escape closes only the choice, then the guide.
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const channels = await channelsByName(owner);
    const eins = channels['E2E Eins'];
    const zwei = channels['E2E Zwei'];
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    const news: E2EProgramme = {
      title: 'E2E Abendnachrichten',
      start: minutesFromNow(-10),
      end: minutesFromNow(20),
    };
    const doku: E2EProgramme = {
      title: 'E2E Doku',
      start: minutesFromNow(-15),
      end: minutesFromNow(30),
      recording: { id: 'e2e-run', state: 'recording', canEdit: true },
    };
    await mockProgrammeData(page, {
      extras: { 'E2E Eins': { now: news }, 'E2E Zwei': { now: doku } },
      programmes: { 'E2E Eins': [news], 'E2E Zwei': [doku] },
    });
    await page.route(
      (url) => url.pathname === '/api/v1/live/recordings/storage',
      (route) =>
        route.fulfill({
          json: {
            usedBytes: 2 ** 30,
            quotaBytes: 50 * 2 ** 30,
            availableBytes: 49 * 2 ** 30,
            level: 'ok',
            state: 'ok',
          },
        }),
    );
    await page.route(
      (url) => url.pathname === '/api/v1/live/recordings',
      (route) => route.fulfill({ json: { items: [], total: 0 } }),
    );

    await page.goto(`/tv/${eins.id}`);
    const heading = page.getByRole('heading', { level: 1, name: /E2E Eins/ });
    await expect(heading).toBeVisible();
    await expectFocusOn(page, page.getByRole('button', { name: 'Senderliste' }));
    // Tab: «Programmführer», then «Aufnehmen».
    const record = page.getByRole('button', { name: 'Aufnehmen', exact: true });
    await page.keyboard.press('Tab');
    await expectFocusOn(page, page.getByRole('button', { name: 'Programmführer' }));
    await page.keyboard.press('Tab');
    await expectFocusOn(page, record);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText(/E2E Abendnachrichten/).first()).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`/tv/${eins.id}$`));
    await expectFocusOn(page, record);
    await expectNoFocusTrap(page);

    // `r` opens it too, wherever the focus is; Ctrl+R stays the browser's (not pressed here).
    await resetFocus(page);
    await page.keyboard.press('r');
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);

    // A programme that records: «● Aufnahme» beside «LIVE», the button ends it after the question.
    await page.goto(`/tv/${zwei.id}`);
    const zweiHeading = page.getByRole('heading', { level: 1, name: /E2E Zwei/ });
    await expect(zweiHeading).toBeVisible();
    // Beside the heading, not in it (H-6 of the design review).
    await expect(zweiHeading.getByText('Aufnahme', { exact: true })).toHaveCount(0);
    await expect(
      zweiHeading.locator('xpath=..').getByText('Aufnahme', { exact: true }),
    ).toBeVisible();
    const stop = page.getByRole('button', { name: 'Aufnahme beenden' });
    await stop.focus();
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    const ask = page.getByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await expect(ask).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(ask).toHaveCount(0);
    await expectFocusOn(page, stop);

    // The guide over the picture: Enter on a cell opens the choice; Escape closes only it.
    await resetFocus(page);
    await page.keyboard.press('g');
    const guide = page.getByRole('region', { name: 'Programmführer' });
    await expect(guide).toBeVisible();
    // Under the open guide the mark is not drawn through it (H-5).
    await expect(page.getByText('Aufnahme', { exact: true })).toHaveCount(0);
    const cell = guide.getByRole('gridcell', { name: /^E2E Doku, / });
    await cell.focus();
    await page.keyboard.press('Enter');
    const menu = page.getByRole('menu', { name: 'Auswahl: E2E Doku' });
    await expect(menu.getByRole('menuitem', { name: /^Schauen/ })).toBeFocused();
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowDown');
    // A recording that runs: «Aufnahme öffnen» plays it from its start (B7).
    await expect(menu.getByRole('menuitem', { name: /^Aufnahme öffnen/ })).toBeFocused();
    await expect(menu.getByText('Von Beginn ansehen')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(menu).toHaveCount(0);
    await expect(guide).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));
    await expectFocusOn(page, cell);
    await page.keyboard.press('Escape');
    await expect(guide).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`/tv/${zwei.id}$`));
  } finally {
    await removeSources(owner);
  }
});

test('a refusal for the quota stands over the guide over the picture, its way in reach of Tab @keyboard', async ({
  page,
  owner,
}) => {
  // `r` at a cell of the guide over the picture, the quota refuses: the message is seen under the
  // head of the guide with its way to «Aufnahmen» (N-3 of the design review of the web guide); the
  // focus stays on the cell, and Tab and Shift+Tab reach nothing unseen. It goes with the next move
  // to a cell, a day or a group and with the guide (W-6), also on the two low screens where it
  // lies over the days.
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const eins = (await channelsByName(owner))['E2E Eins'];
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));
    const news: E2EProgramme = {
      title: 'E2E Abendnachrichten',
      start: minutesFromNow(-10),
      end: minutesFromNow(20),
    };
    await mockProgrammeData(page, {
      extras: { 'E2E Eins': { now: news } },
      programmes: { 'E2E Eins': [news] },
    });
    await page.route(
      (url) => url.pathname === '/api/v1/live/recordings/storage',
      (route) =>
        route.fulfill({
          json: {
            usedBytes: 50 * 2 ** 30,
            quotaBytes: 50 * 2 ** 30,
            availableBytes: 0,
            level: 'reached',
            state: 'ok',
          },
        }),
    );
    await page.route(
      (url) => url.pathname === '/api/v1/live/recordings',
      (route) =>
        route.request().method() === 'POST'
          ? route.fulfill({
              status: 409,
              contentType: 'application/problem+json',
              body: JSON.stringify({
                type: 'about:blank',
                title: 'recording_quota_reached',
                status: 409,
                code: 'recording_quota_reached',
              }),
            })
          : route.fulfill({ json: { items: [], total: 0 } }),
    );

    await page.goto(`/tv/${eins.id}`);
    await expect(page.getByRole('heading', { level: 1, name: /E2E Eins/ })).toBeVisible();
    await resetFocus(page);
    await page.keyboard.press('g');
    const guide = page.getByRole('region', { name: 'Programmführer' });
    await expect(guide).toBeVisible();
    const cell = guide.getByRole('gridcell', { name: /^E2E Abendnachrichten, / });
    await cell.focus();
    await page.keyboard.press('r');
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Aufnehmen', exact: true }).focus();
    await page.keyboard.press('Enter');
    const way = page.getByRole('link', { name: 'Aufnahmen', exact: true });
    await expect(way).toBeVisible();
    await expectFocusOn(page, cell);
    // Nothing lies over it, and it covers neither the head nor the cell.
    const message = page.locator('[aria-live]').filter({ hasText: 'Das Aufnahmekontingent' });
    await message.click({ trial: true });
    await expect(message).toHaveCount(1);
    const box = (await message.boundingBox())!;
    const close = guide.getByRole('button', { name: 'Programmführer schliessen' });
    const head = (await close.boundingBox())!;
    expect(box.y).toBeGreaterThanOrEqual(head.y + head.height);
    expect(box.y).toBeLessThanOrEqual(head.y + head.height + 24);
    expect(box.y + box.height).toBeLessThanOrEqual((await cell.boundingBox())!.y);
    // The message of the player behind the guide is unseen, but still there to be said (R-3).
    await expect(page.getByRole('status').filter({ hasText: 'Nochmals' })).toHaveCount(1);
    await expect(page.getByRole('button', { name: 'Nochmals' })).toBeHidden();

    // Every stop of Tab and Shift+Tab is a visible element; the way is one of them.
    let stops = 0;
    const isActive = (element: Element) => element === document.activeElement;
    const unseen = () =>
      page.evaluate(() => {
        const active = document.activeElement;
        if (!(active instanceof HTMLElement) || active === document.body) return false;
        if (active.closest('[data-covered]')) return true;
        return !active.checkVisibility({ opacityProperty: true, visibilityProperty: true });
      });
    for (const key of ['Shift+Tab', 'Shift+Tab', 'Shift+Tab', 'Shift+Tab', 'Tab', 'Tab', 'Tab']) {
      await page.keyboard.press(key);
      expect(await unseen(), key).toBe(false);
      if (key === 'Shift+Tab') stops += (await way.evaluate(isActive)) ? 1 : 0;
    }
    // Days, groups, «Schliessen», then the way: one stop.
    expect(stops).toBe(1);

    // Still there: the way to it and back is no action. The next cell is one.
    await expect(way).toBeVisible();
    await cell.focus();
    await page.keyboard.press('ArrowRight');
    await expect(message).toHaveCount(0);
    await expect(cell).not.toBeFocused();

    const refuse = async () => {
      await cell.focus();
      await page.keyboard.press('r');
      await dialog.getByRole('button', { name: 'Aufnehmen', exact: true }).press('Enter');
      await expect(way).toBeVisible();
      // Its ring is checked above; after the clicks below Firefox draws none.
      await expect(cell).toBeFocused();
    };
    let covered = false;
    for (const [width, height] of [
      [390, 664],
      [844, 390],
    ] as const) {
      await page.setViewportSize({ width, height });
      await refuse();
      // The first press on a cell in view takes it away (and opens the choice, as ever).
      await guide.getByRole('gridcell', { name: /E2E Zwei/ }).click();
      await expect(dialog).toBeVisible();
      await expect(message).toHaveCount(0);
      await page.keyboard.press('Escape');
      await expect(dialog).toHaveCount(0);
      await guide.getByRole('button', { name: 'Morgen', exact: true }).click();
      await guide.getByRole('button', { name: 'Jetzt', exact: true }).click();

      // A message without a way stays for its time, but a press goes through it to the days (H-3).
      await cell.focus();
      await page.keyboard.press('ArrowRight');
      await page.keyboard.press('r');
      const notice = page.locator('[aria-live]').filter({ hasText: 'Keine Programmdaten' });
      await expect(notice).toBeVisible();
      const day = guide.getByRole('button', { name: 'Morgen', exact: true });
      const over = (await notice.boundingBox())!;
      const under = (await day.boundingBox())!;
      const middle = { x: under.x + under.width / 2, y: under.y + under.height / 2 };
      // Where they overlap, the press is one on the message.
      covered ||=
        middle.x > over.x &&
        middle.x < over.x + over.width &&
        middle.y > over.y &&
        middle.y < over.y + over.height;
      await page.mouse.click(middle.x, middle.y);
      await expect(day).toHaveAttribute('aria-pressed', 'true');
      await expect(notice).toBeVisible();
      await guide.getByRole('button', { name: 'Jetzt', exact: true }).click();
    }
    expect(covered).toBe(true);

    await refuse();
    await page.keyboard.press('Escape');
    await expect(guide).toHaveCount(0);
    await expect(message).toHaveCount(0);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
