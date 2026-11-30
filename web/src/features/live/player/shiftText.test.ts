import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { growingOffset } from './shiftText';

describe('growingOffset', () => {
  // «2 minutes», the way the texts count.
  const t = ((key: string, { count }: { count: number }) =>
    `${count} ${key.split('.').at(-1)}`) as unknown as TFunction;

  it('changes every ten seconds, from a minute on every minute', () => {
    const spoken = (seconds: number) => growingOffset(t, seconds * 1000);
    expect(spoken(10)).toBe('10 seconds');
    expect(spoken(19)).toBe('10 seconds');
    expect(spoken(20)).toBe('20 seconds');
    expect(spoken(59)).toBe('50 seconds');
    expect(spoken(60)).toBe('1 minutes');
    expect(spoken(119)).toBe('1 minutes');
    expect(spoken(190)).toBe('3 minutes');
  });

  it('never says no distance at all', () => {
    expect(growingOffset(t, 4_000)).toBe('1 seconds');
  });
});
