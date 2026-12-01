import { afterEach, describe, expect, it, vi } from 'vitest';
import { afterRender, focusTitleIfLost } from './focusAfter';
import { guardAutoRestore, loadSpatialNavigation, nextInOrder } from './spatial';

// A row that wraps: play, back and download on the first line, manage under play. By geometry ↓
// from play would land on manage; in order → walks the row and ↑/↓ leave it.
const row = () => {
  const container = document.createElement('div');
  const siblings = ['play', 'back', 'download', 'manage'].map((focusKey) => {
    const node = document.createElement('button');
    container.append(node);
    return { focusKey, node };
  });
  // Registered out of DOM order (a lazily loaded button registers last).
  return [3, 0, 2, 1].flatMap((index) => siblings[index] ?? []);
};

describe('nextInOrder', () => {
  it('walks the siblings in DOM order with ← and →', () => {
    const siblings = row();
    expect(nextInOrder('right', 'play', siblings)?.focusKey).toBe('back');
    expect(nextInOrder('right', 'download', siblings)?.focusKey).toBe('manage');
    expect(nextInOrder('left', 'manage', siblings)?.focusKey).toBe('download');
    expect(nextInOrder('left', 'back', siblings)?.focusKey).toBe('play');
  });

  it('leaves the row at its ends and on ↑ and ↓', () => {
    const siblings = row();
    expect(nextInOrder('left', 'play', siblings)).toBeNull();
    expect(nextInOrder('right', 'manage', siblings)).toBeNull();
    expect(nextInOrder('down', 'play', siblings)).toBeNull();
    expect(nextInOrder('up', 'manage', siblings)).toBeNull();
  });

  it('leaves the row when the current child is not registered in it', () => {
    expect(nextInOrder('right', 'elsewhere', row())).toBeNull();
  });
});

// norigin's restore of a group's focus, 300 ms after its focused child went away, acts only when
// the focus is really lost (spatial.tsx guardAutoRestore).
describe('guardAutoRestore', () => {
  afterEach(() => {
    vi.useRealTimers();
    document.body.replaceChildren();
  });

  type Restore = ((focusKey: string) => void) & { cancel(): void };

  const service = () => {
    const setFocus = vi.fn((focusKey: string) => Promise.resolve(void focusKey));
    const navigation = {
      setFocus,
      setFocusDebounced: Object.assign(vi.fn(), { cancel: vi.fn() }) as unknown,
    };
    expect(guardAutoRestore(navigation)).toBe(true);
    return { setFocus, restore: navigation.setFocusDebounced as Restore };
  };

  it('is in place on the norigin service the app loads', async () => {
    await loadSpatialNavigation();
    const { SpatialNavigation } = await import('./spatialRuntime');
    const scheduler = (
      SpatialNavigation as unknown as { setFocusDebounced?: { guarded?: boolean } }
    ).setFocusDebounced;
    expect(scheduler?.guarded).toBe(true);
  });

  it('restores after 300 ms, a task and a frame when the focus is lost', async () => {
    vi.useFakeTimers();
    const { setFocus, restore } = service();
    restore('content');
    await vi.advanceTimersByTimeAsync(300);
    expect(setFocus).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(20);
    expect(setFocus).toHaveBeenCalledWith('content');
  });

  // LA-14 in Firefox (run 46758416183): «Verwerfen» went away 10 ms before the 300 ms ended, and
  // the page moves the focus to its h1 after a task and a frame; the restore gives way to it.
  it('gives way to the page that moves the focus itself after a task and a frame', async () => {
    vi.useFakeTimers();
    const { setFocus, restore } = service();
    restore('content');
    await vi.advanceTimersByTimeAsync(290);
    const title = document.body.appendChild(document.createElement('h1'));
    title.tabIndex = -1;
    void afterRender().then(() => focusTitleIfLost({ current: title }));
    await vi.advanceTimersByTimeAsync(10);
    expect(setFocus).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(200);
    expect(title).toHaveFocus();
    expect(setFocus).not.toHaveBeenCalled();
  });

  it('leaves the focus where the reader put it in the meantime', () => {
    vi.useFakeTimers();
    const { setFocus, restore } = service();
    restore('content');
    const save = document.body.appendChild(document.createElement('button'));
    save.focus();
    vi.advanceTimersByTime(300);
    expect(save).toHaveFocus();
    expect(setFocus).not.toHaveBeenCalled();
  });

  it('is cancelled by cancel, which norigin calls on every setFocus', async () => {
    vi.useFakeTimers();
    const { setFocus, restore } = service();
    restore('content');
    restore.cancel();
    await vi.advanceTimersByTimeAsync(400);
    expect(setFocus).not.toHaveBeenCalled();
    // after the 300 ms, while it waits for the frame, as well
    restore('content');
    await vi.advanceTimersByTimeAsync(300);
    restore.cancel();
    await vi.advanceTimersByTimeAsync(200);
    expect(setFocus).not.toHaveBeenCalled();
  });

  it('leaves a service without the scheduler alone', () => {
    expect(guardAutoRestore({ setFocus: vi.fn() })).toBe(false);
  });
});
