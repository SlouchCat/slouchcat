import { screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, renderApp } from '@/test/api';
import { at, channel, page, recording, recordingsApi } from '@/test/recordings';

// H-neu-2 of the second review: the area plans its next read after every read, also when the
// answer stays the same. A boundary beyond one step of 6 h is followed; a running recording whose
// window has passed is asked about again a few times, then no more.

const MINUTE = 60_000;
const channels = [channel(1, 'Eins')];
const area = () => screen.findByRole('complementary', { name: 'Aufnahmen' });

describe('the recordings area keeps itself current', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true, toFake: ['setTimeout', 'clearTimeout', 'Date'] });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('follows a boundary beyond 6 h step by step, with the same answer every time', async () => {
    // Fixed once: the planned recording begins in 8 hours and the answer never changes.
    const planned = recording('p1', {
      state: 'planned',
      programme: { title: 'Nachtfilm', start: at(8 * 60 + 5), end: at(10 * 60) },
      start: at(8 * 60 + 5),
      windowStart: at(8 * 60),
      windowEnd: at(10 * 60 + 5),
    });
    let reads = 0;
    recordingsApi({
      channels,
      views: {
        upcoming: () => {
          reads += 1;
          return json(page([planned]));
        },
      },
    });
    renderApp('/tv');
    await within(await area()).findByText('Nachtfilm');
    expect(reads).toBe(1);
    // The first step ends after 6 h: read once, with the same answer.
    await vi.advanceTimersByTimeAsync(6 * 60 * MINUTE + MINUTE);
    await waitFor(() => expect(reads).toBe(2));
    // Not again before the boundary …
    await vi.advanceTimersByTimeAsync(60 * MINUTE);
    expect(reads).toBe(2);
    // … but at it (8 h after the start, plus the grace).
    await vi.advanceTimersByTimeAsync(61 * MINUTE);
    await waitFor(() => expect(reads).toBe(3));
  });

  it('asks about a recording that still runs past its window a few times, then stops', async () => {
    const overdue = recording('r1', {
      state: 'recording',
      programme: { title: 'Spätes Spiel', start: at(-120), end: at(-6) },
      windowStart: at(-125),
      windowEnd: at(-1),
    });
    let reads = 0;
    recordingsApi({
      channels,
      views: {
        running: () => {
          reads += 1;
          return json(page([overdue]));
        },
      },
    });
    renderApp('/tv');
    await within(await area()).findByRole('article', { name: 'Spätes Spiel' });
    expect(reads).toBe(1);
    // After 15 s, then 30 s, 60 s and 120 s: four more reads.
    for (const [wait, expected] of [
      [15_000, 2],
      [30_000, 3],
      [60_000, 4],
      [120_000, 5],
    ] as const) {
      await vi.advanceTimersByTimeAsync(wait + 1_000);
      await waitFor(() => expect(reads).toBe(expected));
    }
    // Then no more: no endless loop.
    await vi.advanceTimersByTimeAsync(60 * MINUTE);
    expect(reads).toBe(5);
  });
});
