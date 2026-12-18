import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { describe, expect, it } from 'vitest';
import { invalidateAfterChange, queriesAtRest } from './queryRefresh';

// A list in use (an observer) whose reads answer with what the server held when they were asked;
// a read is held until `release` is called.

function list(client: QueryClient, { holdFrom = 1 } = {}) {
  const server = { value: 'before' };
  const reads: string[] = [];
  const held: (() => void)[] = [];
  const observer = new QueryObserver(client, {
    queryKey: ['list', 'view'],
    queryFn: async () => {
      const asked = server.value;
      reads.push(asked);
      if (reads.length >= holdFrom) await new Promise<void>((resolve) => held.push(resolve));
      return asked;
    },
  });
  const stop = observer.subscribe(() => {});
  const data = () => client.getQueryData<string>(['list', 'view']);
  return { server, reads, held, data, stop };
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

describe('invalidateAfterChange', () => {
  it('reads a query on its first read again: the answer from before the change is dropped', async () => {
    const client = new QueryClient();
    const view = list(client);
    await tick();
    expect(view.reads).toEqual(['before']);
    view.server.value = 'after';
    const done = invalidateAfterChange(client, { queryKey: ['list'] });
    await tick();
    // The first read answers late, the new one after it.
    view.held.forEach((release) => release());
    await done;
    expect(view.reads).toEqual(['before', 'after']);
    expect(view.data()).toBe('after');
    view.stop();
    client.clear();
  });

  it('is needed: invalidating alone keeps the first read and its answer', async () => {
    // The behaviour of the library the helper stands on. Should this fail after an update of
    // @tanstack/query-core, `invalidateQueries` restarts first reads itself.
    const client = new QueryClient();
    const view = list(client);
    await tick();
    view.server.value = 'after';
    const done = client.invalidateQueries({ queryKey: ['list'] });
    await tick();
    view.held.forEach((release) => release());
    await done;
    expect(view.reads).toEqual(['before']);
    expect(view.data()).toBe('before');
    view.stop();
    client.clear();
  });

  it('reads a query with data again as the invalidation does', async () => {
    const client = new QueryClient();
    const view = list(client, { holdFrom: 2 });
    await tick();
    expect(view.data()).toBe('before');
    view.server.value = 'after';
    const done = invalidateAfterChange(client, { queryKey: ['list'] });
    await tick();
    view.held.forEach((release) => release());
    await done;
    expect(view.reads).toEqual(['before', 'after']);
    expect(view.data()).toBe('after');
    view.stop();
    client.clear();
  });

  it('leaves the queries outside the filter alone', async () => {
    const client = new QueryClient();
    const view = list(client);
    await tick();
    await invalidateAfterChange(client, { queryKey: ['other'] });
    expect(view.reads).toEqual(['before']);
    expect(client.isFetching({ queryKey: ['list'] })).toBe(1);
    view.held.forEach((release) => release());
    view.stop();
    client.clear();
  });
});

describe('invalidateAfterChange and what it reads again', () => {
  it('cancels no first read with refetchType none', async () => {
    const client = new QueryClient();
    const view = list(client);
    await tick();
    await invalidateAfterChange(client, { queryKey: ['list'], refetchType: 'none' });
    expect(client.isFetching({ queryKey: ['list'] })).toBe(1);
    view.held.forEach((release) => release());
    await tick();
    expect(view.data()).toBe('before');
    view.stop();
    client.clear();
  });

  it('leaves the first read of a query nobody uses (a prefetch) alone', async () => {
    const client = new QueryClient();
    let release = () => {};
    const asked = client.fetchQuery({
      queryKey: ['list', 'ahead'],
      queryFn: () => new Promise<string>((resolve) => (release = () => resolve('there'))),
    });
    await tick();
    await invalidateAfterChange(client, { queryKey: ['list'] });
    release();
    await expect(asked).resolves.toBe('there');
    client.clear();
  });
});

describe('queriesAtRest', () => {
  it('does not take the gap of a view that changes its key for rest', async () => {
    // The observer ends the read of the old key (its signal was used) and starts the read of the
    // new key right after; the cache tells of the first before the second began.
    const client = new QueryClient();
    const held: (() => void)[] = [];
    const queryFn = async ({ signal }: { signal: AbortSignal }) => {
      await new Promise<void>((resolve) => {
        held.push(resolve);
        signal.addEventListener('abort', () => resolve());
      });
      return 'there';
    };
    const observer = new QueryObserver(client, { queryKey: ['list', 'a'], queryFn });
    const stop = observer.subscribe(() => {});
    await tick();
    let rested = false;
    const done = queriesAtRest(client, { queryKey: ['list'] }).then(() => {
      rested = true;
    });
    observer.setOptions({ queryKey: ['list', 'b'], queryFn });
    await tick();
    expect(held).toHaveLength(2);
    expect(rested).toBe(false);
    held[1]?.();
    await done;
    expect(client.getQueryData(['list', 'b'])).toBe('there');
    stop();
    client.clear();
  });

  it('resolves at once when nothing is read', async () => {
    const client = new QueryClient();
    await expect(queriesAtRest(client, { queryKey: ['list'] })).resolves.toBeUndefined();
    client.clear();
  });

  it('waits for the reads on their way', async () => {
    const client = new QueryClient();
    const view = list(client);
    await tick();
    let rested = false;
    const done = queriesAtRest(client, { queryKey: ['list'] }).then(() => {
      rested = true;
    });
    await tick();
    expect(rested).toBe(false);
    view.held.forEach((release) => release());
    await done;
    expect(rested).toBe(true);
    expect(view.data()).toBe('before');
    view.stop();
    client.clear();
  });
});
