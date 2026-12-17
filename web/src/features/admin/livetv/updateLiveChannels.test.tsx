import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Call } from '@/test/api';
import { BulkGroupDialog } from './BulkGroupDialog';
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

describe('BulkGroupDialog with more than one part', () => {
  function renderDialog(refuse?: number) {
    const api = server(refuse);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
    const onDone = vi.fn();
    render(
      <QueryClientProvider client={queryClient}>
        <BulkGroupDialog
          action="add"
          ids={ids(12000)}
          groups={[{ id: 4, name: 'Schweiz', channelCount: 0, hidden: false, recreatedBy: 0 }]}
          onClose={() => {}}
          onDone={onDone}
        />
      </QueryClientProvider>,
    );
    return { ...api, invalidate, onDone };
  }

  it('reports the whole change once', async () => {
    const { calls, invalidate, onDone } = renderDialog();
    await userEvent.click(screen.getByRole('button', { name: 'Hinzufügen' }));
    await vi.waitFor(() => expect(onDone).toHaveBeenCalledTimes(1));
    expect(onDone.mock.calls[0]?.[0]).toBe(12000);
    expect(calls).toHaveLength(3);
    // The caller refreshes in onDone (ChannelsTab).
    expect(invalidate).not.toHaveBeenCalled();
  });

  it('refreshes the lists once after a refusal in the middle and says what is stored', async () => {
    const { calls, invalidate, onDone } = renderDialog(3);
    await userEvent.click(screen.getByRole('button', { name: 'Hinzufügen' }));
    expect(await screen.findByText(/10000 von 12000 Sendern sind schon übernommen/)).toBeVisible();
    expect(calls).toHaveLength(3);
    expect(onDone).not.toHaveBeenCalled();
    // The administration's lists and the viewer's channel list and guide (W9).
    expect(invalidate.mock.calls).toEqual([
      [{ queryKey: liveTvKeys.all }],
      [{ queryKey: ['live'] }],
    ]);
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
