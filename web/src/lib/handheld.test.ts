import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubScreen } from '@/test/screen';
import { isHandheld } from './handheld';

describe('isHandheld', () => {
  afterEach(() => vi.unstubAllGlobals());

  it.each([
    ['a phone', 390, 844, 'coarse', true],
    ['a phone on its side', 844, 390, 'coarse', true],
    ['the widest that still counts', 767, 1024, 'coarse', true],
    ['the lowest that still counts', 1024, 500, 'coarse', true],
    ['a touch tablet', 768, 1024, 'coarse', false],
    ['a touch tablet on its side', 1024, 768, 'coarse', false],
    ['a narrow window on a computer', 390, 844, 'fine', false],
    ['a computer', 1440, 900, 'fine', false],
  ] as const)('%s', (_name, width, height, pointer, expected) => {
    stubScreen({ width, height, pointer });
    expect(isHandheld()).toBe(expected);
  });

  it('is false without media queries', () => {
    vi.stubGlobal('matchMedia', undefined);
    expect(isHandheld()).toBe(false);
  });
});
