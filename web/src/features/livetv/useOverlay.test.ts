import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { OVERLAY_MS, useOverlay } from './useOverlay';

describe('useOverlay (11.5)', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('stays without a picture and goes 4 s after the first one', () => {
    const { result, rerender } = renderHook(
      ({ changes, playing }) => useOverlay(changes, playing),
      {
        initialProps: { changes: 1, playing: false },
      },
    );
    act(() => {
      vi.advanceTimersByTime(OVERLAY_MS * 3);
    });
    expect(result.current.visible).toBe(true);
    rerender({ changes: 1, playing: true });
    act(() => {
      vi.advanceTimersByTime(OVERLAY_MS - 1);
    });
    expect(result.current.visible).toBe(true);
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(result.current.visible).toBe(false);
  });

  it('shows at once on every change and when asked for', () => {
    const { result, rerender } = renderHook(
      ({ changes, playing }) => useOverlay(changes, playing),
      {
        initialProps: { changes: 1, playing: true },
      },
    );
    act(() => {
      vi.advanceTimersByTime(OVERLAY_MS);
    });
    expect(result.current.visible).toBe(false);
    rerender({ changes: 2, playing: true });
    expect(result.current.visible).toBe(true);
    act(() => {
      vi.advanceTimersByTime(OVERLAY_MS);
    });
    expect(result.current.visible).toBe(false);
    act(() => result.current.show());
    expect(result.current.visible).toBe(true);
  });

  it('closes on hide and says whether it was open', () => {
    const { result } = renderHook(() => useOverlay(1, false));
    let closed = false;
    act(() => {
      closed = result.current.hide();
    });
    expect(closed).toBe(true);
    expect(result.current.visible).toBe(false);
    act(() => {
      closed = result.current.hide();
    });
    expect(closed).toBe(false);
  });
});
