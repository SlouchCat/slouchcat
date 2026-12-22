import { describe, expect, it } from 'vitest';
import { guideGroups, mappingOf, missingPins, withMappings, withoutPins } from './guideMatches';
import type { GuideTarget, LiveEntryMatch } from './stepQueries';

// Where a channel stands in step 3 (concept 34, 4.4): the server's hits under what was chosen by
// hand, and the hits the ordinary load would not find, which go along with the draft.

const guide = (id: string): GuideTarget => ({ epgSourceId: 3, epgChannelId: id, name: id });
const match = (entryId: number, more: Partial<LiveEntryMatch>): LiveEntryMatch => ({
  ref: { entryId },
  mode: 'none',
  pin: false,
  candidates: [],
  ...more,
});
const eins = match(1, { mode: 'name', hit: guide('eins') });
const zwei = match(2, { mode: 'name', hit: guide('zwei'), pin: true });
const similar = match(3, { candidates: [guide('drei'), guide('drei-hd')] });
const nothing = match(4, {});
const all = [eins, zwei, similar, nothing];
const none = new Map<string, GuideTarget>();
const keys = (rows: readonly { key: string }[]) => rows.map((row) => row.key);

describe('guideGroups', () => {
  it('sorts by what the server worked out', () => {
    const groups = guideGroups(all, [], none);
    expect(keys(groups.auto)).toEqual(['e1', 'e2']);
    expect(keys(groups.check)).toEqual(['e3']);
    expect(keys(groups.none)).toEqual(['e4']);
    expect(groups.hand).toEqual([]);
  });

  it('puts what was chosen by hand over it, also «Ohne Programm lassen»', () => {
    const mappings = [mappingOf({ entryId: 3 }, guide('drei')), mappingOf({ entryId: 1 }, null)];
    const { hand, confirmed, auto, check } = guideGroups(all, mappings, none);
    expect(hand.map((row) => [row.key, row.target?.name])).toEqual([['e1', undefined]]);
    // The yes to the server's first suggestion is no change by hand.
    expect(confirmed.map((row) => [row.key, row.target?.name])).toEqual([['e3', 'drei']]);
    expect(keys(auto)).toEqual(['e2']);
    expect(check).toEqual([]);
  });

  it('keeps another candidate than the first with the hand', () => {
    const { hand, confirmed } = guideGroups(
      all,
      [mappingOf({ entryId: 3 }, guide('drei-hd'))],
      none,
    );
    expect(keys(hand)).toEqual(['e3']);
    expect(confirmed).toEqual([]);
  });

  it('counts a pin of the server’s own hit as automatic', () => {
    const { auto, hand } = guideGroups(all, missingPins([], all), none);
    expect(keys(auto)).toEqual(['e1', 'e2']);
    expect(hand).toEqual([]);
    // Another load finds it by itself, or another one: still chosen by nobody.
    const later = [match(2, { mode: 'name', hit: guide('andere') })];
    expect(keys(guideGroups(later, missingPins([], all), none).auto)).toEqual(['e2']);
  });

  it('counts the server’s own hit as chosen by hand once somebody chose it', () => {
    const mappings = withMappings(missingPins([], all), [mappingOf({ entryId: 2 }, guide('zwei'))]);
    expect(keys(guideGroups(all, mappings, none).hand)).toEqual(['e2']);
  });

  it('knows the name of a channel found by search, and its id after a reload', () => {
    const mappings = [mappingOf({ entryId: 4 }, { ...guide('x9'), name: 'Vier' })];
    const picked = new Map([['3:x9', { ...guide('x9'), name: 'Vier' }]]);
    expect(guideGroups(all, mappings, picked).hand[0]?.target?.name).toBe('Vier');
    // After a reload the draft knows the name; an older draft without one shows the id.
    expect(guideGroups(all, mappings, none).hand[0]?.target?.name).toBe('Vier');
    const old = [{ ref: { entryId: 4 }, epgSourceId: guide('x9').epgSourceId, epgChannelId: 'x9' }];
    expect(guideGroups(all, old, none).hand[0]?.target?.name).toBe('x9');
  });

  it('keeps a mapping by hand from before with the hand', () => {
    const manual = match(5, { mode: 'manual', hit: guide('fuenf') });
    expect(keys(guideGroups([manual], [], none).hand)).toEqual(['e5']);
  });
});

describe('the pins of the draft', () => {
  it('adds only what is missing and never over a choice by hand', () => {
    expect(missingPins([], all)).toEqual([
      { ...mappingOf({ entryId: 2 }, guide('zwei')), pinned: true },
    ]);
    expect(missingPins([mappingOf({ entryId: 2 }, null)], all)).toEqual([]);
  });

  it('drops them for another programme source and keeps every choice by hand', () => {
    const [pin] = missingPins([], all);
    // By hand the very hit of the server, and one no match is known of any more.
    const same = mappingOf({ entryId: 1 }, guide('eins'));
    const unknown = mappingOf({ entryId: 7 }, guide('sieben'));
    const left = { ref: { entryId: 9 } };
    expect(withoutPins([pin!, same, unknown, left])).toEqual([same, unknown, left]);
  });

  it('replaces the mapping of the same channel', () => {
    const next = withMappings(
      [mappingOf({ entryId: 1 }, guide('a')), mappingOf({ channelId: 1 }, guide('b'))],
      [mappingOf({ entryId: 1 }, null)],
    );
    expect(next).toEqual([mappingOf({ channelId: 1 }, guide('b')), { ref: { entryId: 1 } }]);
  });
});
