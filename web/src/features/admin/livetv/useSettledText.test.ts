import { renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SEARCH_SETTLE_MS, useSettledText } from './useSettledText';

// The search fields of live TV ask the server once typing rests: one call for the last text,
// with the newest callback.

describe('useSettledText', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('calls once with the last text after the quiet time, with the newest callback', () => {
    const first = vi.fn();
    const second = vi.fn();
    const { rerender } = renderHook(({ text, on }) => useSettledText(text, on), {
      initialProps: { text: '', on: first },
    });
    rerender({ text: 'ka', on: first });
    vi.advanceTimersByTime(SEARCH_SETTLE_MS - 1);
    rerender({ text: 'kanal', on: second });
    vi.advanceTimersByTime(SEARCH_SETTLE_MS - 1);
    expect(first).not.toHaveBeenCalled();
    expect(second).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledExactlyOnceWith('kanal');
  });
});
