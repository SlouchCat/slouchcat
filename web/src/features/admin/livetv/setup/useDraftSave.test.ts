import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, type Call } from '@/test/api';
import { setupChanged } from './lists/texts';
import type { LiveSetup } from './queries';
import { useDraftSave } from './useDraftSave';

// The last save of a page that is closed, and the page that comes back from the browser's cache
// (concept 34, 5.1).

const PATH = '/admin/live/sources/7/setup';
const stored: LiveSetup = { revision: 4, step: 2, changes: {}, mappings: [] };
const named = (name: string): LiveSetup => ({
  ...stored,
  changes: { lists: [{ key: 'a', name }] },
});
const event = (type: 'pagehide' | 'pageshow', persisted = true) =>
  act(() => {
    window.dispatchEvent(new PageTransitionEvent(type, { persisted }));
    return Promise.resolve();
  });
const of = (calls: readonly Call[], method: string) =>
  calls.filter((call) => call.method === method && call.path === PATH);

/** The hook with a server whose PUTs wait for `answer`; without one they are answered at once. */
function open(server: { draft: LiveSetup; waits?: boolean }) {
  const waiting: (() => void)[] = [];
  const { calls } = mockApi({
    [`GET ${PATH}`]: () => json(server.draft),
    [`PUT ${PATH}`]: (call) => {
      const body = call.body as LiveSetup;
      const store = () => {
        server.draft = { ...body, revision: body.revision + 1 };
        return json({ revision: server.draft.revision });
      };
      if (!server.waits) return store();
      return new Promise<Response>((resolve) => waiting.push(() => resolve(store())));
    },
  });
  const hook = renderHook(({ setup }) => useDraftSave(7, setup, stored), {
    initialProps: { setup: stored },
  });
  return { ...hook, calls, waiting };
}

afterEach(() => vi.unstubAllGlobals());

describe('a page that is closed', () => {
  it('sends what is left once, on the revision after the save on its way', async () => {
    const { result, rerender, calls, waiting } = open({ draft: stored, waits: true });
    await event('pagehide');
    expect(of(calls, 'PUT')).toHaveLength(0);
    rerender({ setup: named('Eins') });
    act(() => void result.current.flush());
    await waitFor(() => expect(of(calls, 'PUT')).toHaveLength(1));
    rerender({ setup: named('Zwei') });
    await event('pagehide');
    await waitFor(() => expect(of(calls, 'PUT')).toHaveLength(2));
    expect(of(calls, 'PUT').at(-1)).toMatchObject({
      keepalive: true,
      body: { revision: 5, changes: named('Zwei').changes },
    });
    await event('pagehide');
    await act(() => {
      for (const answer of waiting.reverse()) answer(); // the later one first
      return Promise.resolve();
    });
    await act(() => result.current.flush());
    expect(of(calls, 'PUT')).toHaveLength(2);
  });

  it('sends nothing while the source is being saved', async () => {
    const { result, rerender, calls } = open({ draft: stored });
    rerender({ setup: named('Eins') });
    await act(async () => void (await result.current.hold()));
    await event('pagehide');
    expect(of(calls, 'PUT')).toHaveLength(0);
  });

  it('sends a long draft as an ordinary request, which a browser takes', async () => {
    const { rerender, calls } = open({ draft: stored });
    const add = Array.from({ length: 5000 }, (_, n) => ({ entryId: 1_000_000 + n }));
    rerender({ setup: { ...stored, changes: { lists: [{ key: 'a', name: 'Lang', add }] } } });
    await event('pagehide');
    await waitFor(() => expect(of(calls, 'PUT')).toHaveLength(1));
    expect(of(calls, 'PUT')[0]?.keepalive).toBe(false);
  });
});

describe('a page that comes back from the cache', () => {
  it('goes on with its own last save, whose answer it never got', async () => {
    const server = { draft: stored, waits: true };
    const { rerender, calls, result } = open(server);
    rerender({ setup: named('Eins') });
    await event('pagehide');
    await waitFor(() => expect(of(calls, 'PUT')).toHaveLength(1));
    // Stored, but the answer went with the page.
    server.draft = { ...named('Eins'), revision: 5 };
    server.waits = false;
    await event('pageshow');
    await waitFor(() => expect(of(calls, 'GET')).toHaveLength(1));
    rerender({ setup: named('Zwei') });
    await act(() => result.current.flush());
    expect(of(calls, 'PUT').at(-1)?.body).toMatchObject({ revision: 5 });
    expect(server.draft).toMatchObject({ revision: 6, changes: named('Zwei').changes });
    expect(result.current.error).toBeNull();
  });

  it('sends again what never reached the server', async () => {
    const server = { draft: stored, waits: true };
    const { rerender, calls } = open(server);
    rerender({ setup: named('Eins') });
    await event('pagehide');
    await waitFor(() => expect(of(calls, 'PUT')).toHaveLength(1));
    server.waits = false;
    await event('pageshow');
    await waitFor(() => expect(server.draft).toMatchObject({ revision: 5 }));
    expect(server.draft.changes).toEqual(named('Eins').changes);
  });

  it('says at once that the draft was changed elsewhere, and overwrites nothing', async () => {
    const server = { draft: stored };
    const { rerender, calls, result } = open(server);
    await event('pagehide');
    server.draft = { ...named('Fremd'), revision: 9 };
    await event('pageshow');
    await waitFor(() => expect(setupChanged(result.current.error)).toBe(true));
    rerender({ setup: named('Eins') });
    await act(() => result.current.flush());
    expect(of(calls, 'PUT')).toHaveLength(0);
  });

  it('reads nothing for a page that was loaded anew', async () => {
    const { calls } = open({ draft: stored });
    await event('pageshow', false);
    expect(of(calls, 'GET')).toHaveLength(0);
  });
});
