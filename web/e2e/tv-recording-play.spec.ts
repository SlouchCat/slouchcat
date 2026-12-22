import type { APIRequestContext, Page } from '@playwright/test';
import { CSRF, H264_MKV_LONG_TITLE } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, minutesFromNow, removeSources } from './livetv';
import { itemIdByTitle, player } from './playback';

// The playback of a recording in the library's player (concept 32, 14.5; package 6 step B7) by
// keyboard (rule 8). The e2e server has no recording folder and no tuner: the recording and its
// operations come from page.route, the stream is a real HLS playback of a test title (a remux)
// that the start of the recording hands out as its playlist. So the player plays a real stream
// while start, progress and end go to the recordings' operations.
// The recording's page leads there with «Abspielen». The focus starts on play/pause; Space pauses; ↑ reaches the timeline, ←/→ seek; Tab leaves the
// row, no focus trap; Escape leads back to the recording's page. A running recording shows
// «Laufende Aufnahme» and «Zum aufgezeichneten Ende» (11.3). A recording the server refuses (409)
// says so with the focus on «Zurück».

const SOURCE = 'E2E Aufnahme Wiedergabe';
const SESSION = '0123456789abcdef0123456789abcdef';
const GIB = 2 ** 30;

// The answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

function recording(id: string, patch: Record<string, unknown> = {}) {
  return {
    id,
    kind: 'single',
    state: 'completed',
    channelName: 'E2E Eins',
    start: minutesFromNow(-120),
    end: minutesFromNow(-60),
    windowStart: minutesFromNow(-125),
    windowEnd: minutesFromNow(-55),
    startedAt: minutesFromNow(-125),
    endedAt: minutesFromNow(-55),
    sizeBytes: GIB,
    missingSeconds: 0,
    seams: 0,
    notRunHere: false,
    canEdit: true,
    programme: { title: 'E2E Krimi', start: minutesFromNow(-120), end: minutesFromNow(-60) },
    ...patch,
  };
}

/** A real HLS playback of a test title (a remux to HLS): its playlist plays the recording. */
async function libraryStream(page: Page, owner: APIRequestContext) {
  const itemId = await itemIdByTitle(owner, H264_MKV_LONG_TITLE);
  const response = await page.request.post(`/api/v1/items/${itemId}/play`, {
    headers: CSRF,
    data: {
      capabilities: { containers: ['mp4'], video: ['h264'], audio: ['aac'], hls: 'mse' },
    },
  });
  expect(response.status(), await response.text()).toBe(200);
  const body = (await response.json()) as {
    mode: string;
    streamUrl: string;
    playbackSessionId: string;
  };
  expect(body.mode).toBe('hls');
  return body;
}

interface Sent {
  starts: unknown[];
  reports: { seq: number; positionMs: number; state: string }[];
  ends: string[];
}

/** The recording's operations as the server would answer them; returns what the client sent. */
async function mockRecording(
  page: Page,
  shown: Record<string, unknown> & { id: string },
  start: () => { status: number; json: unknown },
): Promise<Sent> {
  const sent: Sent = { starts: [], reports: [], ends: [] };
  await page.route(
    (url) => url.pathname === '/api/v1/live/recordings/storage',
    (route) =>
      route.fulfill({
        json: {
          usedBytes: GIB,
          quotaBytes: 50 * GIB,
          availableBytes: 49 * GIB,
          level: 'ok',
          state: 'ok',
        },
      }),
  );
  await page.route(
    (url) => url.pathname === `/api/v1/live/recordings/${shown.id}`,
    (route) => route.fulfill({ json: shown }),
  );
  await page.route(
    (url) => url.pathname === `/api/v1/live/recordings/${shown.id}/play`,
    async (route) => {
      sent.starts.push(route.request().postDataJSON());
      const answer = start();
      await route.fulfill({ status: answer.status, json: answer.json });
    },
  );
  await page.route(
    (url) => url.pathname.startsWith('/api/v1/live/recordings/sessions/'),
    async (route) => {
      if (route.request().method() === 'DELETE') {
        sent.ends.push(new URL(route.request().url()).pathname);
      } else {
        sent.reports.push(route.request().postDataJSON() as Sent['reports'][number]);
      }
      await route.fulfill({ status: 204 });
    },
  );
  return sent;
}

const time = (page: Page) =>
  page.locator('video').evaluate((video: HTMLVideoElement) => video.currentTime);

test('a recording plays in the player by keyboard: keys, Tab, progress, Escape to its page @keyboard', async ({
  page,
  owner,
  browserName,
}) => {
  await removeSources(owner);
  let library: { playbackSessionId: string } | undefined;
  try {
    await addListFile(owner, SOURCE);
    await page.goto('/');
    const stream = await libraryStream(page, owner);
    library = stream;
    const sent = await mockRecording(page, recording('e2e-done'), () => ({
      status: 200,
      json: {
        form: 'conversion',
        sessionId: SESSION,
        playlistUrl: stream.streamUrl,
        positionMs: 0,
        availableMs: 3_600_000,
        growing: false,
      },
    }));

    // The recording's page: from «Zurück» ↓ reaches «Abspielen» (B7), Enter plays.
    await page.goto('/tv/recordings/e2e-done');
    await expect(page.getByRole('heading', { level: 1, name: 'E2E Krimi' })).toBeVisible();
    // A fresh load sets no focus: Tab from the top reaches the round back arrow.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Zurück' }));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, page.getByRole('link', { name: 'Abspielen' }));
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\/e2e-done\/play$/);
    await expect(player(page)).toHaveAttribute('data-start-ms', /\d+/, { timeout: 15_000 });
    expect(sent.starts).toHaveLength(1);
    expect(sent.starts[0]).toHaveProperty('capabilities.hls');
    await expect(page.getByRole('heading', { name: 'E2E Krimi' })).toBeVisible();

    // The play/pause button has focus; Space pauses (a report «paused» goes to the recording).
    const play = page.getByRole('button', { name: 'Abspielen' });
    await expectFocusOn(page, page.getByRole('button', { name: 'Pause' }));
    await expectVisibleFocus(page);
    await page.keyboard.press('Space');
    await expectFocusOn(page, play);
    await expect.poll(() => sent.reports.some((report) => report.state === 'paused')).toBe(true);

    // ↑ leads to the timeline, → seeks 10 s; ↓ leads back to the same button.
    const seek = page.getByRole('slider', { name: 'Wiedergabeposition' });
    const before = await time(page);
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, seek);
    await page.keyboard.press('ArrowRight');
    await expect.poll(() => time(page)).toBeGreaterThanOrEqual(before + 9);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, play);

    // The row is one Tab stop: Shift+Tab leaves it for the timeline, Tab comes back to the same
    // button. It is the last stop of the page: Tab leaves it for the browser UI, which headless
    // Firefox does not have (keyboard.ts, expectNoFocusTrap).
    const row = page.getByRole('toolbar', { name: 'Wiedergabe' });
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, seek);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, play);
    if (browserName === 'chromium') {
      await page.keyboard.press('Tab');
      await expect(row.locator(':focus')).toHaveCount(0);
    }
    await expectNoFocusTrap(page);

    // Escape leaves the player for the recording's page; the session ends.
    await page.locator('body').focus();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv\/recordings\/e2e-done$/);
    await expect.poll(() => sent.ends).toEqual([`/api/v1/live/recordings/sessions/${SESSION}`]);
  } finally {
    if (library) {
      await page.request.delete(`/api/v1/playback/sessions/${library.playbackSessionId}`, {
        headers: CSRF,
      });
    }
    await removeSources(owner);
  }
});

test('a running recording: «Laufende Aufnahme», «Zum aufgezeichneten Ende» by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  let library: { playbackSessionId: string } | undefined;
  try {
    await addListFile(owner, SOURCE);
    await page.goto('/');
    const stream = await libraryStream(page, owner);
    library = stream;
    await mockRecording(
      page,
      recording('e2e-running', {
        state: 'recording',
        startedAt: minutesFromNow(-30),
        endedAt: undefined,
        end: minutesFromNow(30),
        windowEnd: minutesFromNow(35),
      }),
      () => ({
        status: 200,
        json: {
          form: 'conversion',
          sessionId: SESSION,
          playlistUrl: stream.streamUrl,
          positionMs: 0,
          availableMs: 1_800_000,
          growing: true,
        },
      }),
    );

    await page.goto('/tv/recordings/e2e-running/play?at=0');
    await expect(player(page)).toHaveAttribute('data-start-ms', /\d+/, { timeout: 15_000 });
    await expect(page.getByText('Laufende Aufnahme')).toBeVisible();
    // `at` starts this player only and leaves the address.
    await expect(page).toHaveURL(/\/tv\/recordings\/e2e-running\/play$/);
    // The timeline spans the planned 65 minutes, the rest after the recorded part dashed (W-4).
    const seek = player(page).locator('[data-player-seek] [role="slider"]');
    await expect(seek).toHaveAttribute('aria-valuetext', /aufgezeichnet · 1:05:00 geplant$/);
    await expect(seek.locator('[data-unrecorded]')).toBeAttached();
    await expect(page.getByText(/^Aufnahme endet um \d{1,2}:\d{2}$/)).toBeVisible();
    await page.mouse.move(200, 200);
    const toEnd = page.getByRole('button', { name: 'Zum aufgezeichneten Ende' });
    await expect(toEnd).toBeVisible();
    await toEnd.focus();
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    // The test stream is shorter than 30 recorded minutes: the element ends there; never past it.
    await expect.poll(() => time(page)).toBeGreaterThan(0);
    await expectNoFocusTrap(page);
  } finally {
    if (library) {
      await page.request.delete(`/api/v1/playback/sessions/${library.playbackSessionId}`, {
        headers: CSRF,
      });
    }
    await removeSources(owner);
  }
});

test('a recording the server refuses says so, with the focus on «Zurück» @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockRecording(page, recording('e2e-broken'), () => ({
      status: 409,
      json: {
        type: 'about:blank',
        title: 'recording_not_playable',
        status: 409,
        code: 'recording_not_playable',
      },
    }));
    await page.goto('/tv/recordings/e2e-broken/play');
    await expect(page.getByText('Diese Aufnahme lässt sich nicht abspielen.')).toBeVisible();
    const back = page.getByRole('button', { name: 'Zurück' });
    await expectFocusOn(page, back);
    await expectVisibleFocus(page);
    await expectNoFocusTrap(page);
    await back.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\/e2e-broken$/);
  } finally {
    await removeSources(owner);
  }
});
