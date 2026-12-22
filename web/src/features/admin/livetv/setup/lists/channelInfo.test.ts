import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Call } from '@/test/api';
import { bySource, ChannelInfoStore } from './channelInfo';

// The names of channels only known by reference (concept 34, 5.2).

const tile = (id: number) => ({
  ref: { entryId: id },
  name: `Kanal ${id}`,
  sourceGroupTitle: '',
  quality: 'HD',
  qualities: [],
  groupIds: [],
  missing: false,
  new: false,
  hasLogo: false,
});

afterEach(() => vi.unstubAllGlobals());

describe('the names of channels put in by reference', () => {
  it('reads names again that could not be read once', async () => {
    let fail = true;
    const { calls } = mockApi({
      'POST /admin/live/sources/7/entries/search': (call: Call) => {
        if (fail) return problem(500, 'internal');
        const { refs } = call.body as { refs: { entryId: number }[] };
        // The second is no longer known to the source.
        return json({ entries: refs.slice(0, 1).map((ref) => tile(ref.entryId)) });
      },
    });
    const store = new ChannelInfoStore(7);
    store.ask(['e1', 'e2']);
    await vi.waitFor(() => expect(store.get('e1')).toBe('failed'));
    fail = false;
    store.ask(['e1', 'e2']);
    await vi.waitFor(() => expect(store.get('e1')).toMatchObject({ name: 'Kanal 1' }));
    expect(store.get('e2')).toBe('gone');
    // What is known, or known to be gone, is not read again.
    store.ask(['e1', 'e2']);
    await Promise.resolve();
    expect(calls).toHaveLength(2);
  });

  it('sorts 100 000 references by their source without copying the list for each', () => {
    const keys = Array.from({ length: 100_000 }, (_, n) => `e${n}`);
    const start = performance.now();
    const groups = bySource(keys, (key) => (key === 'e5' ? undefined : 7));
    // Copied for each reference this takes many seconds.
    expect(performance.now() - start).toBeLessThan(1000);
    expect(groups.get(7)).toHaveLength(99_999);
    expect(groups.get(undefined)).toEqual(['e5']);
  });
});
