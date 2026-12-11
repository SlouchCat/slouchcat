import { describe, expect, it } from 'vitest';
import { LiveZapping, type ZapChannel, type ZapTarget } from './zapping';

const channels: ZapChannel[] = [
  { id: 11, number: 1 },
  { id: 12, number: 2 },
  { id: 13, number: 12 },
  { id: 14, number: 13, unplayable: 'drm' },
  { id: 15, number: 300 },
];

function setUp(ring: ZapChannel[] = channels) {
  const calls: string[] = [];
  const target: ZapTarget = {
    start: (id) => calls.push(`start ${id}`),
    notPlayable: (id) => calls.push(`notPlayable ${id}`),
  };
  const zapping = new LiveZapping(target);
  zapping.channels(channels, ring);
  return { zapping, calls };
}

describe('LiveZapping', () => {
  it('walks the ring both ways and wraps at its ends', () => {
    const { zapping, calls } = setUp();
    zapping.play(11);
    zapping.step(-1);
    zapping.step(1);
    zapping.step(1);
    expect(calls).toEqual(['start 11', 'start 15', 'start 11', 'start 12']);
    expect(zapping.getState()).toMatchObject({ channelId: 12, changes: 4 });
  });

  it('walks the group shown; from outside it the next one by number', () => {
    const group = [channels[1], channels[4]] as ZapChannel[];
    const { zapping, calls } = setUp(group);
    zapping.play(13);
    zapping.step(1);
    zapping.step(1);
    expect(calls).toEqual(['start 13', 'start 15', 'start 12']);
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
});
