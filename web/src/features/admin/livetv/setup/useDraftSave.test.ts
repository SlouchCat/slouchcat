import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi } from '@/test/api';
import type { LiveSetup } from './queries';
import { useDraftSave } from './useDraftSave';

// What is left to store when the page is closed (concept 34, 5.1).

const stored: LiveSetup = { revision: 4, step: 2, changes: {}, mappings: [] };
const named = (name: string): LiveSetup => ({
  ...stored,
  changes: { lists: [{ key: 'a', name }] },
});

afterEach(() => vi.unstubAllGlobals());

describe('the last save of a page that is closed', () => {
  it('comes after the one on its way, and is nothing when nothing is left', async () => {
    const waiting: ((answer: Response) => void)[] = [];
    mockApi({
      'PUT /admin/live/sources/7/setup': () =>
        new Promise<Response>((resolve) => waiting.push(resolve)),
    });
    const { result, rerender } = renderHook(({ setup }) => useDraftSave(7, setup, stored), {
      initialProps: { setup: stored },
    });
    expect(result.current.last()).toBeNull();
    rerender({ setup: named('Eins') });
    expect(result.current.last()).toMatchObject({ revision: 4, changes: named('Eins').changes });
    act(() => void result.current.flush());
    await waitFor(() => expect(waiting).toHaveLength(1));
    rerender({ setup: named('Zwei') });
    expect(result.current.last()).toMatchObject({ revision: 5, changes: named('Zwei').changes });
    act(() => void result.current.hold());
    expect(result.current.last()).toBeNull();
    await act(() => {
      waiting.shift()?.(json({ revision: 5 }));
      return Promise.resolve();
    });
  });
});
