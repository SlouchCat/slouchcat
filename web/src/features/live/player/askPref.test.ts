import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ASK_BEFORE_SWITCH_KEY,
  askBeforeSwitch,
  setAskBeforeSwitch,
  stopAskingBeforeSwitch,
} from './askPref';

// The question before a switch away from a shifted position (LD-10): asked by default, off with
// «Nicht mehr fragen» or the switch of the settings, on again with that switch (seventh addendum to
// question 37, point 5); without storage for this visit.

describe('askBeforeSwitch', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setAskBeforeSwitch(true);
    localStorage.clear();
  });

  it('asks by default and follows the switch both ways', () => {
    expect(askBeforeSwitch()).toBe(true);
    stopAskingBeforeSwitch();
    expect(localStorage.getItem(ASK_BEFORE_SWITCH_KEY)).toBe('0');
    expect(askBeforeSwitch()).toBe(false);
    setAskBeforeSwitch(true);
    expect(localStorage.getItem(ASK_BEFORE_SWITCH_KEY)).toBeNull();
    expect(askBeforeSwitch()).toBe(true);
    setAskBeforeSwitch(false);
    expect(askBeforeSwitch()).toBe(false);
  });

  it('keeps the choice for this visit when the browser stores nothing', () => {
    const blocked = () => {
      throw new DOMException('blocked', 'SecurityError');
    };
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(blocked);
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(blocked);
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(blocked);
    expect(askBeforeSwitch()).toBe(true);
    stopAskingBeforeSwitch();
    expect(askBeforeSwitch()).toBe(false);
    setAskBeforeSwitch(true);
    expect(askBeforeSwitch()).toBe(true);
  });
});
