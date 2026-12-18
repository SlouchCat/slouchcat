import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { channelsOf, type LiveChannel } from './queries';
import {
  DIGIT_WAIT_MS,
  LiveZapping,
  SCARCE_QUIET_MS,
  type ZapChannel,
  type ZapTarget,
} from './zapping';

const channels: ZapChannel[] = [
  { id: 11, number: 1 },
  { id: 12, number: 2 },
  { id: 13, number: 12 },
  { id: 14, number: 13, unplayable: 'drm' },
  { id: 15, number: 300 },
  { id: 16, number: 301, scarce: true },
  { id: 17, number: 302, scarce: true },
];

function setUp(ring: ZapChannel[] = channels) {
  const calls: string[] = [];
  const target: ZapTarget = {
    start: (id) => calls.push(`start ${id}`),
    hold: (id) => calls.push(`hold ${id}`),
    notPlayable: (id) => calls.push(`notPlayable ${id}`),
  };
  const zapping = new LiveZapping(target);
  zapping.channels(channels, ring);
  return { zapping, calls };
}

describe('LiveZapping', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('walks the ring both ways and wraps at its ends', () => {
    const { zapping, calls } = setUp();
    zapping.play(12);
    zapping.step(-1);
    zapping.step(-1);
    zapping.step(1);
    expect(calls).toEqual(['start 12', 'start 11', 'hold 17', 'start 11']);
    expect(zapping.getState()).toMatchObject({ channelId: 11, changes: 4 });
  });

  it('walks the group shown; from outside it the next one by number', () => {
    const group = [channels[1], channels[4]] as ZapChannel[];
    const { zapping, calls } = setUp(group);
    zapping.play(13);
    zapping.step(1);
    zapping.step(1);
    expect(calls).toEqual(['start 13', 'start 15', 'start 12']);
  });

  it('walks a group in the order of the server; a channel in two groups is in each ring', () => {
    const listed = (id: number, number: number, groupIds: number[]): LiveChannel => ({
      id,
      name: `Sender ${number}`,
      number,
      groupIds,
      scarce: false,
      favorite: false,
    });
    const all = [listed(21, 1, [7]), listed(22, 2, [7, 9]), listed(23, 3, [9]), listed(24, 4, [7])];
    const calls: string[] = [];
    const zapping = new LiveZapping({
      start: (id) => calls.push(`start ${id}`),
      hold: (id) => calls.push(`hold ${id}`),
      notPlayable: (id) => calls.push(`notPlayable ${id}`),
    });
    // «Sport» (9) in the administrator's order 23, 22; «Nachrichten» (7) 24, 21, 22.
    const groups = [
      { id: 9, name: 'Sport', channelIds: [23, 22] },
      { id: 7, name: 'Nachrichten', channelIds: [24, 21, 22] },
    ];
    zapping.channels(all, channelsOf(all, 9, groups));
    zapping.play(22);
    zapping.step(1);
    zapping.step(1);
    zapping.channels(all, channelsOf(all, 7, groups));
    zapping.step(1);
    zapping.step(1);
    zapping.step(1);
    expect(calls).toEqual(['start 22', 'start 23', 'start 22', 'start 24', 'start 21', 'start 22']);
  });

  it('never asks for a channel the server marks unplayable', () => {
    const { zapping, calls } = setUp();
    zapping.play(13);
    zapping.step(1);
    expect(calls).toEqual(['start 13', 'notPlayable 14']);
  });

  it('loads a direct entry at Enter', () => {
    const { zapping, calls } = setUp();
    zapping.digit(1);
    expect(zapping.getState().digits).toBe('1');
    expect(calls).toEqual([]);
    expect(zapping.confirm()).toBe(true);
    expect(calls).toEqual(['start 11']);
    expect(zapping.getState().digits).toBeNull();
    expect(zapping.confirm()).toBe(false);
  });

  it('loads at once when no other number starts with the digits', () => {
    const { zapping, calls } = setUp();
    zapping.digit(3);
    zapping.digit(0);
    expect(calls).toEqual([]);
    zapping.digit(0);
    expect(calls).toEqual(['start 15']);
    zapping.digit(2);
    expect(calls).toEqual(['start 15', 'start 12']);
  });

  it('ignores a number nobody has', () => {
    const { zapping, calls } = setUp();
    zapping.digit(9);
    expect(zapping.confirm()).toBe(true);
    expect(calls).toEqual([]);
  });

  it('loads a direct entry after 1.5 s without a further digit', () => {
    const { zapping, calls } = setUp();
    zapping.digit(3);
    vi.advanceTimersByTime(DIGIT_WAIT_MS - 1);
    zapping.digit(0);
    vi.advanceTimersByTime(DIGIT_WAIT_MS - 1);
    expect(calls).toEqual([]);
    expect(zapping.getState().digits).toBe('30');
    vi.advanceTimersByTime(1);
    // «30» names no channel: nothing loads, the entry ends.
    expect(calls).toEqual([]);
    zapping.digit(1);
    vi.advanceTimersByTime(DIGIT_WAIT_MS);
    expect(calls).toEqual(['start 11']);
    expect(zapping.getState().digits).toBeNull();
  });

  it('shows every channel a held key passes and loads only the last one on release', () => {
    const { zapping, calls } = setUp();
    zapping.play(11);
    zapping.step(1);
    zapping.step(1, true);
    zapping.step(1, true);
    expect(zapping.getState()).toMatchObject({ channelId: 14 });
    zapping.step(1, true);
    expect(calls).toEqual(['start 11', 'start 12', 'hold 13', 'notPlayable 14', 'hold 15']);
    expect(zapping.getState()).toMatchObject({ channelId: 15, changes: 5 });
    zapping.release();
    expect(calls.at(-1)).toBe('start 15');
    zapping.release();
    expect(calls.filter((call) => call === 'start 15')).toHaveLength(1);
  });

  it('waits 0.4 s without a key before it asks a scarce source', () => {
    const { zapping, calls } = setUp();
    zapping.play(15);
    zapping.step(1);
    expect(calls).toEqual(['start 15', 'hold 16']);
    vi.advanceTimersByTime(SCARCE_QUIET_MS - 1);
    zapping.step(1);
    vi.advanceTimersByTime(SCARCE_QUIET_MS - 1);
    expect(calls).toEqual(['start 15', 'hold 16', 'hold 17']);
    vi.advanceTimersByTime(1);
    expect(calls.at(-1)).toBe('start 17');
  });

  it('counts a digit as a key for the quiet time of a scarce source', () => {
    const { zapping, calls } = setUp();
    zapping.play(15);
    zapping.step(1);
    vi.advanceTimersByTime(SCARCE_QUIET_MS - 1);
    zapping.digit(9);
    vi.advanceTimersByTime(SCARCE_QUIET_MS - 1);
    expect(calls).toEqual(['start 15', 'hold 16', 'hold 16']);
    vi.advanceTimersByTime(1);
    expect(calls.at(-1)).toBe('start 16');
  });

  it('loads a scarce channel chosen on purpose at once, and nothing waits after cancel', () => {
    const { zapping, calls } = setUp();
    zapping.play(16);
    expect(calls).toEqual(['start 16']);
    zapping.step(1);
    zapping.cancel();
    vi.advanceTimersByTime(SCARCE_QUIET_MS * 2);
    expect(calls).toEqual(['start 16', 'hold 17']);
  });
});
