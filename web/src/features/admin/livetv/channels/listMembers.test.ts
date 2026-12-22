import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi } from '@/test/api';
import type { LiveAdminChannel, LiveAdminChannelSearch } from '../queries';
import { selectionChanged } from './bulk';
import { chosenInList } from './listMembers';

// Which chosen channels are in a list («Aus Kanalliste …», concept 34): saving the lists takes
// channels, never a filter.

const channel = (id: number, groupIds: number[]) => ({ id, groupIds }) as LiveAdminChannel;
const offer = Array.from({ length: 250 }, (_, n) => channel(n + 1, n % 2 === 0 ? [4] : [4, 5]));

/** The search over `offer`, which knows only the filter by lists. */
const server = () =>
  mockApi({
    'POST /admin/live/channels/search': (call) => {
      const { filter, offset = 0, limit = 100 } = call.body as LiveAdminChannelSearch;
      const hits = offer.filter(
        (one) => !filter?.groupIds || filter.groupIds.some((id) => one.groupIds.includes(id)),
      );
      return json({
        total: offer.length,
        matching: hits.length,
        channels: hits.slice(offset, offset + limit),
      });
    },
  });
const byFilter = (groupIds: number[] | undefined, exceptIds: number[], expected: number) => ({
  body: { selection: { filter: groupIds ? { groupIds } : {}, exceptIds, expected } },
  count: expected,
});

afterEach(() => vi.unstubAllGlobals());

describe('chosenInList', () => {
  it('takes those chosen one by one from what is known, without a request', async () => {
    const { calls } = server();
    const known = [channel(1, [4]), channel(2, [5])];
    const found = await chosenInList({ body: { ids: [1, 2] }, count: 2 }, 5, known);
    expect(found.map(({ id }) => id)).toEqual([2]);
    expect(calls).toHaveLength(0);
  });

  it('reads every page of a selection by filter, without the ones taken out', async () => {
    server();
    const found = await chosenInList(byFilter(undefined, [1, 3], 248), 4, []);
    expect(found).toHaveLength(248);
    expect(found.some(({ id }) => id === 1 || id === 3)).toBe(false);
  });

  it('keeps to a filter by another list', async () => {
    server();
    const found = await chosenInList(byFilter([5], [], 125), 4, []);
    expect(found).toHaveLength(125);
    expect(found.every(({ groupIds }) => groupIds.includes(5))).toBe(true);
  });

  it('refuses when the hits are no longer as many as the page showed', async () => {
    server();
    const failure = await chosenInList(byFilter(undefined, [], 240), 4, []).catch(
      (error: unknown) => error,
    );
    expect(selectionChanged(failure)).toBe(true);
  });
});
