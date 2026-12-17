import { QueryClient } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Call } from '@/test/api';
import {
  LIVE_CHANNELS_PER_REQUEST,
  invalidateLiveTv,
  LiveChannelsPartlyStored,
  liveTvKeys,
  updateLiveChannels,
} from './queries';

// A change of several channels (`updateLiveChannels`) takes at most 5000 ids per request
// (LiveChannelsUpdate.ids.maxItems): a longer selection goes in parts, one after the other in the
// given order; the first refusal stops, and after a stored part it says how many went through.

const ids = (count: number) => Array.from({ length: count }, (_, index) => count - index);

/** A server that stores every part, or refuses the part with the number `refuse` (from 1). */
function server(refuse?: number) {
  let part = 0;
  return mockApi({
    'PATCH /admin/live/channels': (call: Call) => {
      part += 1;
      if (part === refuse) return problem(422, 'validation_failed');
      return json({ updated: (call.body as { ids: number[] }).ids.length });
    },
  });
}

const sent = (calls: Call[]) => calls.map((call) => (call.body as { ids: number[] }).ids);

afterEach(() => vi.unstubAllGlobals());

describe('updateLiveChannels', () => {
  it('names the bound of the contract', () => {
    expect(LIVE_CHANNELS_PER_REQUEST).toBe(5000);
  });

  it.each([
    [0, []],
    [1, [1]],
    [5000, [5000]],
    [5001, [5000, 1]],
    [12000, [5000, 5000, 2000]],
  ])('sends %i ids in parts of %j, in their order', async (count, sizes) => {
    const { calls } = server();
    const all = ids(count);
    await expect(updateLiveChannels(all, { addGroupId: 4 })).resolves.toBe(count);
    expect(calls.map((call) => call.method)).toEqual(sizes.map(() => 'PATCH'));
    expect(sent(calls).map((part) => part.length)).toEqual(sizes);
    expect(sent(calls).flat()).toEqual(all);
    for (const call of calls) expect(call.body).toMatchObject({ addGroupId: 4 });
  });

  it('stops at the first refusal and names the parts stored before it', async () => {
    const { calls } = server(2);
    const error = await updateLiveChannels(ids(12000), { enabled: true }).catch((e: unknown) => e);
    expect(calls).toHaveLength(2);
    expect(error).toBeInstanceOf(LiveChannelsPartlyStored);
    expect(error).toMatchObject({ stored: 5000, total: 12000 });
  });

  it('passes a refusal of the first part on as it is', async () => {
    const { calls } = server(1);
    const error = await updateLiveChannels(ids(12000), { enabled: true }).catch((e: unknown) => e);
    expect(calls).toHaveLength(1);
    expect(error).not.toBeInstanceOf(LiveChannelsPartlyStored);
  });
});

describe('invalidateLiveTv', () => {
  it("refreshes the viewer's channel list and guide with the administration's lists", async () => {
    const queryClient = new QueryClient();
    queryClient.setQueryData(['live', 'channels'], { channels: [], groups: [] });
    queryClient.setQueryData(['live', 'guide', 0, 6], { channels: [] });
    queryClient.setQueryData([...liveTvKeys.all, 'sources'], []);
    queryClient.setQueryData(['library'], []);
    await invalidateLiveTv(queryClient);
    expect(queryClient.getQueryState(['live', 'channels'])?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(['live', 'guide', 0, 6])?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState([...liveTvKeys.all, 'sources'])?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(['library'])?.isInvalidated).toBe(false);
  });
});
