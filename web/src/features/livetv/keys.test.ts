import { describe, expect, it } from 'vitest';
import { liveTvKeyAction } from './keys';

const press = (key: string, extra: Partial<KeyboardEvent> = {}) =>
  liveTvKeyAction({ key, altKey: false, ctrlKey: false, metaKey: false, ...extra });

describe('the keys of the full screen (11.5)', () => {
  it.each([
    ['ArrowUp', { kind: 'step', delta: 1 }],
    ['ChannelUp', { kind: 'step', delta: 1 }],
    ['ArrowDown', { kind: 'step', delta: -1 }],
    ['ChannelDown', { kind: 'step', delta: -1 }],
    ['ArrowLeft', { kind: 'list' }],
    ['Enter', { kind: 'confirm' }],
    ['ArrowRight', { kind: 'info' }],
    ['i', { kind: 'info' }],
    ['Info', { kind: 'info' }],
    ['Escape', { kind: 'back' }],
    ['Backspace', { kind: 'back' }],
    ['GoBack', { kind: 'back' }],
    ['0', { kind: 'digit', digit: 0 }],
    ['7', { kind: 'digit', digit: 7 }],
    [' ', { kind: 'pause' }],
    ['MediaPlayPause', { kind: 'pause' }],
    ['l', { kind: 'live' }],
    ['MediaFastForward', { kind: 'live' }],
    ['g', { kind: 'guide' }],
    ['Guide', { kind: 'guide' }],
    ['m', { kind: 'mute' }],
    ['f', { kind: 'fullscreen' }],
    ['r', { kind: 'record' }],
    ['MediaRecord', { kind: 'record' }],
  ])('%s', (key, action) => {
    expect(press(key)).toEqual(action);
  });

  it('leaves other keys and every shortcut to the browser', () => {
    expect(press('x')).toBeNull();
    expect(press('g', { ctrlKey: true })).toBeNull();
    expect(press('l', { ctrlKey: true })).toBeNull();
    expect(press('m', { ctrlKey: true })).toBeNull();
    expect(press('f', { ctrlKey: true })).toBeNull();
    // Ctrl+R reloads the page, Cmd+R as well: never a recording.
    expect(press('r', { ctrlKey: true })).toBeNull();
    expect(press('r', { metaKey: true })).toBeNull();
    expect(press('constructor')).toBeNull();
    expect(press('ArrowUp', { altKey: true })).toBeNull();
    expect(press('5', { ctrlKey: true })).toBeNull();
    expect(press('Escape', { metaKey: true })).toBeNull();
  });
});
