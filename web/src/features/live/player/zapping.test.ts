import { describe, expect, it } from 'vitest';
import { liveKeyAction } from './keymap';
import { parseServerTiming } from './measure';
import { byNumber, entryComplete, neighbour, serverZapList } from './zapping';

const list = [
  { id: 1, number: 1, name: 'Testkanal Eins' },
  { id: 2, number: 2, name: 'Testkanal Zwei' },
  { id: 12, number: 12, name: 'Testkanal Kultur' },
  { id: 120, number: 120, name: 'Testkanal Regional' },
];

// 14 section 4.8: zapping follows the list round, a number names exactly one channel.
describe('zapping', () => {
  it('goes round the list with a note', () => {
    expect(neighbour(list, 2, 1)).toEqual({ channel: list[2], wrapped: false });
    expect(neighbour(list, 120, 1)).toEqual({ channel: list[0], wrapped: true });
    expect(neighbour(list, 1, -1)).toEqual({ channel: list[3], wrapped: true });
    expect(neighbour(list, 99, 1)).toEqual({ channel: list[0], wrapped: false });
    expect(neighbour([], 1, 1)).toBeNull();
  });

  it('tunes at once when no longer number starts with the digits', () => {
    expect(entryComplete(list, '1')).toBe(false);
    expect(entryComplete(list, '12')).toBe(false);
    expect(entryComplete(list, '120')).toBe(true);
    expect(entryComplete(list, '2')).toBe(true);
    expect(entryComplete(list, '8123')).toBe(true);
    expect(byNumber(list, '12')?.id).toBe(12);
    expect(byNumber(list, '812')).toBeUndefined();
  });
});

// The key map of the live player (14 section 4.8, AK-L-192): one step per key.
describe('liveKeyAction', () => {
  const key = (k: string, extra: Partial<KeyboardEvent> = {}) =>
    liveKeyAction({
      key: k,
      shiftKey: false,
      altKey: false,
      ctrlKey: false,
      metaKey: false,
      ...extra,
    });

  it('changes the channel with Page↑/Page↓ and N/P', () => {
    expect(key('PageUp')).toEqual({ kind: 'zap', step: 1 });
    expect(key('PageDown')).toEqual({ kind: 'zap', step: -1 });
    expect(key('n')).toEqual({ kind: 'zap', step: 1 });
    expect(key('P')).toEqual({ kind: 'zap', step: -1 });
  });

  it('reads digits as channel numbers, not per cent', () => {
    expect(key('7')).toEqual({ kind: 'digit', digit: '7' });
    expect(key('Enter')).toEqual({ kind: 'commit' });
  });

  it('opens the list, the info and the menus', () => {
    expect(key('c')).toEqual({ kind: 'channelList' });
    expect(key('i')).toEqual({ kind: 'info' });
    expect(key('t')).toEqual({ kind: 'audio' });
    expect(key('u')).toEqual({ kind: 'subtitles' });
    expect(key('q')).toEqual({ kind: 'quality' });
    expect(key('m')).toEqual({ kind: 'mute' });
    expect(key('f')).toEqual({ kind: 'fullscreen' });
    expect(key('?')).toEqual({ kind: 'help' });
    // R records (stage 5, LD-04); the page acts only where the server offers it.
    expect(key('r')).toEqual({ kind: 'record' });
    expect(key('R', { shiftKey: true })).toEqual({ kind: 'record' });
    expect(key('Escape')).toEqual({ kind: 'back' });
    expect(key('ArrowUp')).toMatchObject({ kind: 'volume' });
  });

  it('pauses, seeks and goes back to live (stage 4)', () => {
    for (const k of [' ', 'k']) expect(key(k)).toEqual({ kind: 'pause' });
    for (const k of ['l', 'End']) expect(key(k)).toEqual({ kind: 'toLive' });
    expect(key('ArrowLeft')).toEqual({ kind: 'seek', seconds: -10 });
    expect(key('ArrowRight')).toEqual({ kind: 'seek', seconds: 10 });
    expect(key('ArrowLeft', { shiftKey: true })).toEqual({ kind: 'seek', seconds: -60 });
    expect(key('ArrowRight', { shiftKey: true })).toEqual({ kind: 'seek', seconds: 60 });
  });

  it('leaves the browser its shortcuts', () => {
    expect(key('c', { ctrlKey: true })).toBeNull();
    expect(key('ArrowUp', { altKey: true })).toBeNull();
  });
});

// Contract 1.50.0: the list the server preloads in, and the partial times of `Server-Timing`.
describe('reception of stage 3', () => {
  it('names the server list of a zapping list', () => {
    expect(serverZapList({})).toEqual({ kind: 'all' });
    expect(serverZapList({ fav: true })).toEqual({ kind: 'favorites' });
    expect(serverZapList({ group: 4 })).toEqual({ kind: 'group', groupId: 4 });
  });

  it('reads the partial times of Server-Timing', () => {
    expect(
      parseServerTiming('admit;dur=1.2, receive;dur=30,params;desc="x";dur=4, segment;dur="7.5"'),
    ).toEqual({ admit: 1.2, receive: 30, params: 4, segment: 7.5 });
    expect(parseServerTiming('total')).toEqual({});
    expect(parseServerTiming('bad name;dur=1, total;dur=-1, ok;dur=abc')).toEqual({});
    expect(parseServerTiming(null)).toEqual({});
  });
});
