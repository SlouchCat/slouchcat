import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { audio, miniPlayer, playStation, resetRadioPreferences, stopRadio } from './radio';
import {
  channel,
  channelPage,
  facets,
  guidePage,
  liveRight,
  MINUTE,
  programme,
  reminderPage,
  liveSession,
  SESSION,
  stubViewer,
  type Call,
  type StubChannel,
  type StubGroup,
} from './live-stubs';

// LS-07, the live player (concept 28, 14 sections 4.5 to 4.12; stage 1a) by keyboard (rule 8,
// AK-L-192): the session asks with the browser's capabilities in TS (T-14), the channel changes
// with N/P, Page↑/Page↓, digits and the channel list (C, ↓, Enter, Esc), the banner names the
// channel at once, pause and seeking are absent without time shift (0 elements), the subtitles
// button says why it is off (AK-L-353), and the error pictures follow the server (4.12). The
// session runs against stubs; the picture itself plays only against the real server with the
// simulator (P10b): the playlist answers 404 here, which the player reads as «ask the heartbeat».

test.use({ serviceWorkers: 'block' });

const defaultChannels = [1, 2, 3, 11, 12, 120].map((id) => channel(id));

interface Stub {
  calls: Call[];
  tunes: () => number[];
}

async function stubPlayer(
  page: import('@playwright/test').Page,
  options: {
    tuneAnswer?: (channelId: number, tune: number) => Record<string, unknown>;
    channels?: StubChannel[];
    groups?: StubGroup[];
    /** Answers before the player's own stubs (the guide of stage 2). */
    extra?: (method: string, path: string, url: URL, body: unknown) => unknown;
  } = {},
): Promise<Stub> {
  const channels = options.channels ?? defaultChannels;
  await liveRight(page, true);
  let tune = 0;
  const tuned: number[] = [];
  const calls = await stubViewer(page, (method, path, url, body) => {
    const extra = options.extra?.(method, path, url, body);
    if (extra !== undefined) return extra;
    if (method === 'GET' && path === '/channels') return channelPage(channels, url);
    if (method === 'GET' && path === '/channels/facets') return facets(channels, options.groups);
    if (method === 'GET' && path === '/home') return { recent: [], favorites: [] };
    const one = /^\/channels\/(\d+)$/.exec(path);
    if (method === 'GET' && one) return channels.find((entry) => entry.id === Number(one[1]));
    if (method === 'POST' && (path === '/sessions' || path === `/sessions/${SESSION}/tune`)) {
      const id = (body as { channelId: number }).channelId;
      tuned.push(id);
      tune += 1;
      const of = channels.find((entry) => entry.id === id)!;
      return options.tuneAnswer?.(id, tune) ?? liveSession(of, tune);
    }
    if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`) {
      return { state: 'live', expiresInSeconds: 60 };
    }
    if (method === 'PUT' && path === `/sessions/${SESSION}/output`) {
      return liveSession(channels[0], tune);
    }
    if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
    if (path.startsWith('/play/')) return 404;
    return undefined;
  });
  return { calls, tunes: () => tuned };
}

test('zapping by keys and the channel list, one session, no time shift @keyboard', async ({
  page,
}) => {
  const stub = await stubPlayer(page);
  await page.goto('/live/watch/2');
  const player = page.getByTestId('live-player');
  await expect(player).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: '2 Testkanal 2' })).toBeVisible();
  // The banner names the channel at once, without programme data (stage 2).
  await expect(page.getByTestId('live-banner')).toContainText('Testkanal 2');
  await expect(page.getByTestId('live-banner')).toContainText(
    'Keine Programmdaten · Sender läuft trotzdem',
  );

  // The session asks with what the browser plays in TS segments: H.264 and AAC through hls.js.
  await expect.poll(() => stub.calls.some((call) => call.url === '/sessions')).toBe(true);
  const create = stub.calls.find((call) => call.url === '/sessions')!.body as {
    channelId: number;
    capabilities: { video: string[]; audio: string[]; hls: string; interlacedOk?: boolean };
  };
  expect(create.channelId).toBe(2);
  expect(create.capabilities.hls).toBe('mse');
  expect(create.capabilities.video).toEqual(['h264']);
  expect(create.capabilities.audio).toContain('aac');
  expect(create.capabilities.interlacedOk).toBeUndefined();

  // Without time shift: no pause, no −10/+10, no seek bar (AK-L-192: 0 elements).
  await expect(page.getByRole('button', { name: /Pause|Wiedergabe|10 Sekunden/ })).toHaveCount(0);
  await expect(page.getByRole('slider', { name: /Position|Zeit/ })).toHaveCount(0);
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();
  // Space only says so.
  await page.keyboard.press('Space');
  await expect(
    page.getByText('Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben.'),
  ).toBeVisible();

  // N and Page↑: the next channel of the list (every channel by number), one tune each.
  await page.keyboard.press('n');
  await expect(page).toHaveURL(/\/live\/watch\/3$/);
  await expect(page.getByRole('heading', { level: 1, name: '3 Testkanal 3' })).toBeVisible();
  await expect.poll(() => stub.tunes()).toEqual([2, 3]);
  await page.keyboard.press('PageDown');
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
  await expect.poll(() => stub.tunes()).toEqual([2, 3, 2]);
  // One session: one create, the rest are tunes; one hls.js instance on one video element.
  expect(stub.calls.filter((call) => call.url === '/sessions')).toHaveLength(1);
  await expect(page.locator('video')).toHaveCount(1);
  await expect(page.locator('video')).toHaveAttribute('data-live-engines', '1');

  // Digits: 1 and 2 show the entry; 1, 2, 0 tunes at once (no longer number starts with 120).
  await page.keyboard.press('1');
  await expect(page.getByRole('status', { name: 'Sendernummer' })).toContainText('1');
  await page.keyboard.press('2');
  await page.keyboard.press('0');
  await expect(page).toHaveURL(/\/live\/watch\/120$/);
  await expect.poll(() => stub.tunes()).toEqual([2, 3, 2, 120]);
  // 1 and 3: no number starts with 13, so the entry ends at once and says there is none.
  await page.keyboard.press('1');
  await page.keyboard.press('3');
  await expect(page.getByText('Kein Sender mit Nummer 13')).toBeVisible();
  await expect(page).toHaveURL(/\/live\/watch\/120$/);

  // C opens the channel list on the channel that plays; ↓ and Enter tune, the list closes.
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  await expect(list).toBeVisible();
  await expectFocusOn(page, list.getByRole('button', { name: '120 Testkanal 120 einschalten' }));
  await page.keyboard.press('Home');
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, list.getByRole('button', { name: '2 Testkanal 2 einschalten' }));
  await page.keyboard.press('Enter');
  await expect(list).toHaveCount(0);
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
  await expect.poll(() => stub.tunes()).toEqual([2, 3, 2, 120, 2]);
  await expect(page.locator('video')).toHaveAttribute('data-live-engines', '1');
  // Esc closes the list and gives the focus back to its button.
  await page.keyboard.press('c');
  await expect(list).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(list).toHaveCount(0);
  await expectFocusOn(page, page.getByRole('button', { name: 'Senderliste' }));

  // The subtitles button is off in the browser and says why, never silently (AK-L-353).
  const subtitles = page.getByRole('button', { name: 'Untertitel' });
  await expect(subtitles).toHaveAttribute('aria-disabled', 'true');
  await expect(subtitles).toHaveAccessibleDescription(
    'Untertitel kommen mit einer späteren Fassung von Slouchcat.',
  );

  // The toolbar: Tab reaches it, → walks it, focus is visible.
  await resetFocus(page);
  const previous = page.getByRole('button', { name: /^Vorheriger Sender/ });
  await tabTo(page, previous, 10);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, page.getByRole('button', { name: /^Nächster Sender/ }));

  // No focus trap with the channel list, a menu or the key help open (rule 8): Tab goes on to the
  // end of the player.
  await page.keyboard.press('c');
  await expect(list).toBeVisible();
  await expectNoFocusTrap(page);
  await page.keyboard.press('c');
  await expect(list).toHaveCount(0);
  // A menu is a popover of react-aria, as in every player of the app: the arrow keys move inside,
  // Esc closes it and gives the focus back to its button, from where Tab goes on.
  const sound = page.getByRole('button', { name: /^Ton: / });
  await sound.press('Enter');
  await expect(page.getByRole('menu')).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('menu')).toHaveCount(0);
  await expectFocusOn(page, sound);
  await expectNoFocusTrap(page);
  await page.getByRole('button', { name: 'Tastenkürzel' }).press('Enter');
  const help = page.getByRole('region', { name: 'Tasten im Live-Player' });
  await expect(help).toBeVisible();
  await expectNoFocusTrap(page);
  await page.keyboard.press('Escape');
  await expect(help).toHaveCount(0);

  // Esc leaves the player; the session ends.
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/\/live\/watch\//);
  await expect
    .poll(() =>
      stub.calls.some((call) => call.method === 'DELETE' && call.url === `/sessions/${SESSION}`),
    )
    .toBe(true);
});

test('zapping through a group and the choice of the list (stage 1b) @keyboard', async ({
  page,
}) => {
  // The simulator's `group-title`s: 1–6 in «Testgruppe 01», 6–12 in «Testgruppe 02».
  const all = Array.from({ length: 12 }, (_, i) =>
    channel(i + 1, { groupIds: [...(i < 6 ? [1] : []), ...(i >= 5 ? [2] : [])] }),
  );
  const stub = await stubPlayer(page, {
    channels: all,
    groups: [
      { id: 1, name: 'Testgruppe 01' },
      { id: 2, name: 'Testgruppe 02' },
    ],
  });
  await page.goto('/live/watch/11?list=group:2');
  await expect(page.getByRole('heading', { level: 1, name: '11 Testkanal 11' })).toBeVisible();
  // The zapping list is the group: it asks the server for the group's channels.
  await expect
    .poll(() => stub.calls.some((call) => /^\/channels\?group=2&/.test(call.url)))
    .toBe(true);

  // N goes on within the group and round to its start, with a note.
  await page.keyboard.press('n');
  await expect(page).toHaveURL(/\/live\/watch\/12\?list=group%3A2$/);
  // Faster presses tune only the last channel (14 section 4.8): wait for this one first.
  await expect.poll(() => stub.tunes()).toEqual([11, 12]);
  await page.keyboard.press('n');
  await expect(page).toHaveURL(/\/live\/watch\/6\?list=group%3A2$/);
  await expect(page.getByText('Wieder am Anfang: 6 Testkanal 6')).toBeVisible();
  await expect.poll(() => stub.tunes()).toEqual([11, 12, 6]);

  // C: the channel list holds the group, the choice names it.
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  await expect(list).toBeVisible();
  await expect(list.getByRole('button', { name: /einschalten/i })).toHaveCount(7);
  const choice = list.getByRole('combobox', { name: 'Liste wählen' });
  await expect(choice.locator('option:checked')).toHaveText('Testgruppe 02');
  await expect(choice.locator('option')).toHaveText([
    'Alle Sender',
    'Meine Sender',
    'Testgruppe 01',
    'Testgruppe 02',
  ]);
  // Shift+Tab reaches the choice from the list; another group zaps through that one.
  await expectFocusOn(page, list.getByRole('button', { name: '6 Testkanal 6 einschalten' }));
  await page.keyboard.press('Shift+Tab');
  await expectFocusOn(page, choice);
  await choice.selectOption({ label: 'Testgruppe 01' });
  await expect(page).toHaveURL(/\/live\/watch\/6\?list=group%3A1$/);
  await expect(list.getByRole('button', { name: /einschalten/i })).toHaveCount(6);
  await expectFocusOn(page, choice);
  // «Alle Sender»: every channel by number, no list in the address.
  await choice.selectOption({ label: 'Alle Sender' });
  await expect(page).toHaveURL(/\/live\/watch\/6$/);
  await expect(list.getByRole('button', { name: /einschalten/i })).toHaveCount(12);
  await expectNoFocusTrap(page);
  await page.keyboard.press('Escape');
  await expect(list).toHaveCount(0);
  await page.keyboard.press('n');
  await expect(page).toHaveURL(/\/live\/watch\/7$/);
});

test('an unknown group of the address says «Gruppe»', async ({ page }) => {
  await stubPlayer(page, { channels: [channel(1, { groupIds: [3] })], groups: [] });
  await page.goto('/live/watch/1?list=group:3');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await page.keyboard.press('c');
  const choice = page
    .getByRole('region', { name: 'Senderliste' })
    .getByRole('combobox', { name: 'Liste wählen' });
  await expect(choice.locator('option:checked')).toHaveText('Gruppe');
});

test('a filtered list names its entry of «Gruppe», as the apps do', async ({ page }) => {
  const all = Array.from({ length: 4 }, (_, i) =>
    channel(i + 1, { groupIds: [2], favorite: i < 2 }),
  );
  await stubPlayer(page, { channels: all, groups: [{ id: 2, name: 'Testgruppe 02' }] });
  const chosen = async (list: string) => {
    await page.goto(`/live/watch/2?list=${encodeURIComponent(list)}`);
    await expect(page.getByRole('heading', { level: 1, name: '2 Testkanal 2' })).toBeVisible();
    await page.keyboard.press('c');
    return page
      .getByRole('region', { name: 'Senderliste' })
      .getByRole('combobox', { name: 'Liste wählen' })
      .locator('option:checked');
  };
  // A group with another filter: the group by its name, not «Gefilterte Liste».
  await expect(await chosen('group=2&country=DE')).toHaveText('Testgruppe 02');
  // «Meine Sender» with another filter.
  await expect(await chosen('fav=1&country=DE')).toHaveText('Meine Sender');
  // A group the facets do not know: «Gruppe».
  await expect(await chosen('group=7&country=DE')).toHaveText('Gruppe');
  // Without an entry of «Gruppe» the list is a filtered one.
  await expect(await chosen('country=DE')).toHaveText('Gefilterte Liste');
});

test('error pictures of the server, «Anderer Sender» opens the list @keyboard', async ({
  page,
}) => {
  await stubPlayer(page, {
    tuneAnswer: (id, tune) =>
      id === 3
        ? liveSession(channel(3), tune, {
            state: 'start_failed',
            startError: { code: 'live_source_rejected' },
          })
        : liveSession(channel(id), tune, {
            state: 'start_failed',
            decision: { path: 'audio_transcode', reason: 'containment_unavailable' },
            startError: { code: 'transcode_busy' },
          }),
  });
  await page.goto('/live/watch/3');
  const error = page.getByTestId('live-error');
  await expect(error).toContainText(
    'Für diesen Sender ist gerade keine weitere Verbindung möglich. Versuche einen anderen Sender.',
  );
  await expect(error.getByRole('button', { name: 'Erneut versuchen' })).toBeVisible();
  const other = error.getByRole('button', { name: 'Anderer Sender' });
  await other.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const list = page.getByRole('region', { name: 'Senderliste' });
  await expect(list).toBeVisible();
  await list.getByRole('button', { name: '11 Testkanal 11 einschalten' }).press('Enter');
  // Without the containment of ffmpeg a channel that needs a conversion is not playable here.
  await expect(error).toContainText(
    'Dieser Sender lässt sich auf diesem Gerät nur mit Umwandlung abspielen, und die Umwandlung ist auf diesem Server gerade aus.',
  );
});

// Contract 1.46.0: the picture plays on the original path without its sound when the sound needs
// a transcode and containment is off; the player says so, quietly and visibly.
test('a channel whose sound needs a transcode plays without it and says so', async ({ page }) => {
  await stubPlayer(page, {
    tuneAnswer: (id, tune) =>
      liveSession(channel(id), tune, {
        decision: {
          path: 'original',
          reason: 'audio_codec',
          audioOmitted: 'containment_unavailable',
        },
      }),
  });
  await page.goto('/live/watch/2');
  const hint =
    'Der Ton dieses Senders braucht eine Umwandlung, und die Sperre dafür ist auf diesem Server nicht verfügbar. Das Bild läuft ohne Ton.';
  await expect(page.getByTestId('live-banner')).toContainText(hint);
  await expect(page.getByTestId('live-audio-omitted')).toHaveText(hint);
});

test('a busy server and an invisible channel', async ({ page }) => {
  await liveRight(page, true);
  await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/channels') return channelPage(defaultChannels, url);
    return undefined;
  });
  await page.route('**/api/v1/live/sessions', (route) =>
    route.fulfill({
      status: 503,
      contentType: 'application/problem+json',
      headers: { 'Retry-After': '5' },
      json: { type: 'about:blank', title: 'busy', status: 503, code: 'live_capacity' },
    }),
  );
  await page.goto('/live/watch/1');
  await expect(page.getByTestId('live-error')).toContainText(
    'Der Server ist gerade ausgelastet. Versuche es gleich nochmals.',
  );
  await page.unroute('**/api/v1/live/sessions');
  await page.route('**/api/v1/live/sessions', (route) =>
    route.fulfill({
      status: 404,
      contentType: 'application/problem+json',
      json: { type: 'about:blank', title: 'not found', status: 404, code: 'not_found' },
    }),
  );
  await page.goto('/live/watch/999');
  await expect(page.getByText('Nicht gefunden', { exact: true })).toBeVisible();
});

// LS-25 (E-28-65 (a), AK-L-217, AK-L-284): live TV is a third sound. Tuning a channel ends the
// radio before the session starts, and leaving the player leaves no mini player behind.
test('the live player ends the radio and leaves no mini player', async ({ page, owner }) => {
  test.setTimeout(90_000);
  await resetRadioPreferences(owner);
  await stubPlayer(page);
  await playStation(page, 'Testradio Drei');
  await expect(miniPlayer(page)).toBeVisible();
  const ended = page.waitForRequest(
    (request) => request.method() === 'DELETE' && /\/api\/v1\/radio\/listen\//.test(request.url()),
  );
  // Into live TV through the app (no reload): the channel list, then a channel.
  await page
    .getByRole('navigation', { name: 'Hauptnavigation' })
    .getByRole('link', { name: 'Live-TV', exact: true })
    .click();
  await page.getByRole('link', { name: 'Sender', exact: true }).click();
  await page.getByRole('link', { name: '1 Testkanal 1 einschalten' }).click();
  await expect(page.getByTestId('live-player')).toBeVisible();
  await ended;
  await expect(audio(page)).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(page).toHaveURL(/\/live\/channels/);
  await expect(miniPlayer(page)).toHaveCount(0);
  await stopRadio(owner);
});

/**
 * Stage 2 in the player (14 sections 4.9 and 4.10, AK-L-192 part «aktuelle und kommende Sendung»):
 * the banner names now and next; G and «Programm» open the guide over the picture on the running
 * programme of the running channel; a running programme of another channel tunes it in this
 * player, a coming one shows its details beside the grid; Esc closes it and gives the focus back
 * to «Programm».
 */
// The times of this test are written in Europe/Zurich; the runner's browser may run in UTC.
test.describe('in Europe/Zurich', () => {
  test.use({ timezoneId: 'Europe/Zurich' });

  test('the banner with now and next, the guide over the picture @keyboard', async ({ page }) => {
    const now = new Date('2026-11-28T20:41:00+01:00').getTime();
    const at = (hours: number, minutes = 0) =>
      new Date('2026-11-28T00:00:00+01:00').getTime() + (hours * 60 + minutes) * MINUTE;
    await page.clock.setFixedTime(now);
    const show = programme(2, 'Beispielshow', at(20, 10), at(22));
    const next = programme(2, 'Spätnachrichten', at(22), at(22, 15));
    const film = programme(3, 'Der Beispielfilm', at(20), at(21, 30));
    const channels = [
      channel(2, { hasEpg: true, now: show, next }),
      channel(3, { hasEpg: true, now: film }),
      channel(11, { hasEpg: false }),
    ];
    const schedule = new Map([
      [2, [show, next]],
      [3, [film, programme(3, 'Nachtkino', at(21, 30), at(23))]],
    ]);
    const stub = await stubPlayer(page, {
      channels,
      extra: (method, path, url) => {
        if (method === 'GET' && path === '/guide') return guidePage(channels, schedule, url);
        if (method === 'GET' && path === '/reminders') return reminderPage([]);
        return undefined;
      },
    });
    await page.goto('/live/watch/2');
    const banner = page.getByTestId('live-banner');
    await expect(banner).toContainText('Jetzt');
    await expect(banner).toContainText('20:10–22:00 Beispielshow');
    await expect(banner).toContainText('Danach');
    await expect(banner).toContainText('22:00 Spätnachrichten');

    // G opens the guide over the picture, the focus on the running programme of this channel.
    await page.keyboard.press('g');
    const overlay = page.getByRole('dialog', { name: 'Programm' });
    await expect(overlay).toBeVisible();
    const grid = overlay.getByRole('grid', { name: 'Programm' });
    await expectFocusOn(page, grid.getByRole('gridcell', { name: /^2 Testkanal 2, Beispielshow/ }));
    // ↓ to the next channel, → to its coming programme: Enter shows its details beside the grid.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(
      page,
      grid.getByRole('gridcell', { name: /^3 Testkanal 3, Der Beispielfilm/ }),
    );
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('Enter');
    await expect(overlay.getByRole('complementary')).toContainText(
      'Diese Sendung steht nicht mehr',
    );
    // Esc closes the details first, then the guide; the focus is back on «Programm».
    await page.keyboard.press('Escape');
    await expect(overlay.getByRole('complementary')).toHaveCount(0);
    // ← and Enter on the running programme of channel 3: it tunes in this player.
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('Enter');
    await expect(overlay).toHaveCount(0);
    await expect(page).toHaveURL(/\/live\/watch\/3$/);
    await expect.poll(() => stub.tunes()).toEqual([2, 3]);
    await expect(page.locator('video')).toHaveCount(1);

    // The button opens it as well; Esc gives the focus back to it.
    const guideButton = page.getByRole('button', { name: 'Programm' });
    await guideButton.focus();
    await page.keyboard.press('Enter');
    await expect(overlay).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(overlay).toHaveCount(0);
    await expectFocusOn(page, guideButton);
    await resetFocus(page);
    await expectNoFocusTrap(page);
  });
});
