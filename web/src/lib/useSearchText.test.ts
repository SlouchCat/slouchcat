import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useSearchText } from './useSearchText';

// The text of a search field in the address (N-2 of concept 32, package 6): the address follows
// the field after a quiet time, the field follows the address when it changes from elsewhere.

interface Props {
  value: string | undefined;
  trim?: boolean;
}

const setup = (value: string | undefined, trim?: boolean) => {
  const commit = vi.fn<(value: string | undefined) => void>();
  const hook = renderHook(
    (props: Props) =>
      useSearchText(props.value, commit, {
        delay: 200,
        ...(props.trim === undefined ? {} : { trim: props.trim }),
      }),
    { initialProps: { value, ...(trim === undefined ? {} : { trim }) } },
  );
  return { commit, hook };
};

/** Lets `ms` of fake time pass inside act. */
const wait = (ms: number) =>
  act(() => {
    vi.advanceTimersByTime(ms);
  });

describe('useSearchText', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('starts with the text of the address', () => {
    const { hook } = setup('jazz');
    expect(hook.result.current[0]).toBe('jazz');
  });

  it('writes the trimmed text after the quiet time, not before', () => {
    const { commit, hook } = setup(undefined);
    act(() => hook.result.current[1]('  bl'));
    act(() => hook.result.current[1]('  blues '));
    wait(199);
    expect(commit).not.toHaveBeenCalled();
    wait(1);
    expect(commit).toHaveBeenCalledTimes(1);
    expect(commit).toHaveBeenCalledWith('blues');
    // The field keeps what was typed, spaces and all.
    expect(hook.result.current[0]).toBe('  blues ');
  });

  it('writes no search for an emptied field', () => {
    const { commit, hook } = setup('jazz');
    act(() => hook.result.current[1](''));
    wait(200);
    expect(commit).toHaveBeenCalledWith(undefined);
  });

  it('writes nothing while the field says what the address says', () => {
    const { commit, hook } = setup('jazz');
    act(() => hook.result.current[1]('jazz '));
    wait(500);
    expect(commit).not.toHaveBeenCalled();
  });

  it('follows the address when it changes from elsewhere', () => {
    const { commit, hook } = setup('jazz');
    hook.rerender({ value: 'rock' });
    expect(hook.result.current[0]).toBe('rock');
    hook.rerender({ value: undefined });
    expect(hook.result.current[0]).toBe('');
    wait(500);
    expect(commit).not.toHaveBeenCalled();
  });

  it('keeps a key typed while the address catches up with its own value', () => {
    const { commit, hook } = setup(undefined);
    act(() => hook.result.current[1]('ab'));
    wait(200);
    expect(commit).toHaveBeenLastCalledWith('ab');
    act(() => hook.result.current[1]('abc'));
    // The address arrives with the value written before the last key: the field keeps «abc».
    hook.rerender({ value: 'ab' });
    expect(hook.result.current[0]).toBe('abc');
    wait(200);
    expect(commit).toHaveBeenLastCalledWith('abc');
  });

  it('takes the address back after a reset to a value written earlier (Back)', () => {
    const { hook } = setup(undefined);
    act(() => hook.result.current[1]('jazz'));
    wait(200);
    hook.rerender({ value: 'jazz' });
    hook.rerender({ value: undefined });
    expect(hook.result.current[0]).toBe('');
    hook.rerender({ value: 'jazz' });
    expect(hook.result.current[0]).toBe('jazz');
  });

  it('writes the text as typed without trimming, but no search of spaces only', () => {
    const { commit, hook } = setup(undefined, false);
    act(() => hook.result.current[1]('tmdb: 12 '));
    wait(200);
    expect(commit).toHaveBeenLastCalledWith('tmdb: 12 ');
    act(() => hook.result.current[1]('   '));
    wait(200);
    expect(commit).toHaveBeenLastCalledWith(undefined);
  });

  it('calls the latest commit', () => {
    const first = vi.fn<(value: string | undefined) => void>();
    const second = vi.fn<(value: string | undefined) => void>();
    const hook = renderHook(
      ({ commit }: { commit: (value: string | undefined) => void }) =>
        useSearchText(undefined, commit, { delay: 200 }),
      { initialProps: { commit: first } },
    );
    act(() => hook.result.current[1]('news'));
    hook.rerender({ commit: second });
    wait(200);
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledWith('news');
  });
});
