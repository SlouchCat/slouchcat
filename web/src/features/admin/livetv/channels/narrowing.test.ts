import { describe, expect, it } from 'vitest';
import { emptyFilter, type ChannelFilter } from './filter';
import { narrows } from './narrowing';

// Whether a new filter of «Alle Kanäle» only narrows the old one: then «all hits» stays chosen with the
// new filter; otherwise the page lifts the selection (the review of package 14, M3).

const f = (over: Partial<ChannelFilter> = {}): ChannelFilter => ({ ...emptyFilter, ...over });

describe('narrows', () => {
  it('the same filter narrows (nothing changed)', () => {
    expect(
      narrows(
        f({ q: 'sport', facets: { state: ['on'] } }),
        f({ q: 'sport', facets: { state: ['on'] } }),
      ),
    ).toBe(true);
  });

  describe.each([
    ['a facet of fixed values', 'state', ['on', 'off'], 'hidden'],
    ['a facet of ids', 'source', ['1', '2'], '3'],
    ['a facet of yes and no', 'keepWarm', ['true', 'false'], undefined],
    ['the prefix facet with «none»', 'prefix', ['CH', ''], 'DE'],
    ['the quality facet', 'quality', ['HD', '4K'], 'SD'],
  ] as const)('%s', (_name, key, values, other) => {
    const [first, second] = values;
    const old = f({ facets: { [key]: [first, second] } });

    it('narrows when a value is chosen where none was', () => {
      expect(narrows(f(), f({ facets: { [key]: [first] } }))).toBe(true);
    });
    it('narrows when one of several values is removed', () => {
      expect(narrows(old, f({ facets: { [key]: [second] } }))).toBe(true);
    });
    it('widens when the last value is removed (every value again)', () => {
      expect(narrows(f({ facets: { [key]: [first] } }), f({ facets: { [key]: [] } }))).toBe(false);
      expect(narrows(f({ facets: { [key]: [first] } }), f())).toBe(false);
    });
    it('widens when a value is added to the chosen ones', () => {
      expect(narrows(f({ facets: { [key]: [first] } }), old)).toBe(false);
      if (other !== undefined)
        expect(narrows(old, f({ facets: { [key]: [first, other] } }))).toBe(false);
    });
  });

  it('narrows with a second facet; widens when one of two facets goes', () => {
    const one = f({ facets: { state: ['on'] } });
    const two = f({ facets: { state: ['on'], group: ['4'] } });
    expect(narrows(one, two)).toBe(true);
    expect(narrows(two, one)).toBe(false);
  });

  describe('search words', () => {
    it.each([
      ['', 'sport', true],
      ['sport', 'sport hd', true],
      ['sport', 'hd   sport', true],
      ['sport', 'sport -backup', true],
      ['Sport', 'sport HD', true],
      ['sport -backup', 'sport -backup hd', true],
      ['sport', '', false],
      ['sport hd', 'sport', false],
      ['sport -backup', 'sport', false],
      ['sport', 'kino', false],
      ['sport', 'sports', false],
      ['-backup', 'backup', false],
      ['sport', 'sport -', true],
    ])('«%s» to «%s»: %s', (before, after, expected) => {
      expect(narrows(f({ q: before }), f({ q: after }))).toBe(expected);
    });
  });

  describe('addedSince', () => {
    const since = '2026-12-10T08:00:00Z';
    it.each([
      [undefined, since, true],
      [since, since, true],
      [since, '2026-12-11T08:00:00Z', true],
      [since, '2026-12-09T08:00:00Z', false],
      [since, undefined, false],
      [since, 'not a date', false],
    ])('%s to %s: %s', (before, after, expected) => {
      expect(
        narrows(
          f(before === undefined ? {} : { addedSince: before }),
          f(after === undefined ? {} : { addedSince: after }),
        ),
      ).toBe(expected);
    });
  });
});
