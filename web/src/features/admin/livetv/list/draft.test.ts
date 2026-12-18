import { describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import type { LiveListSummary } from '../queries';
import {
  applyLabel,
  draftOf,
  filterActive,
  groupWords,
  LIST_STEPS_MAX,
  targetValue,
  valueTarget,
  withStep,
} from './draft';

// The draft of a channel list as steps (concept 31 package 14, 20.3.5): single marks gather into
// one step, a group's mode replaces the one set just before, and the words are the mockup's.

const t = i18n.getFixedT('de');

const summary = (extra: Partial<LiveListSummary> = {}): LiveListSummary => ({
  added: 0,
  removed: 0,
  newlyChosen: [],
  newlyChosenCount: 0,
  noLongerChosen: [],
  noLongerChosenCount: 0,
  groups: [],
  groupsCount: 0,
  singles: 0,
  numberFrom: 0,
  numbersExceedMax: false,
  ...extra,
});

describe('withStep', () => {
  it('gathers single marks into one mark and one demark step, the last choice winning', () => {
    let steps = withStep([], { kind: 'mark', entryIds: [1] })!;
    steps = withStep(steps, { kind: 'mark', entryIds: [2] })!;
    steps = withStep(steps, { kind: 'demark', entryIds: [1] })!;
    expect(steps).toEqual([
      { kind: 'mark', entryIds: [2] },
      { kind: 'demark', entryIds: [1] },
    ]);
  });

  it('keeps marks before a group mode apart from the marks after it', () => {
    let steps = withStep([], { kind: 'mark', entryIds: [1] })!;
    steps = withStep(steps, { kind: 'groupMode', groupId: 7, mode: 'all' })!;
    steps = withStep(steps, { kind: 'demark', entryIds: [1] })!;
    expect(steps.map((step) => step.kind)).toEqual(['mark', 'groupMode', 'demark']);
  });

  it("replaces a group's mode set just before", () => {
    let steps = withStep([], { kind: 'groupMode', groupId: 7, mode: 'all' })!;
    steps = withStep(steps, { kind: 'groupMode', groupId: 7, mode: 'none' })!;
    steps = withStep(steps, { kind: 'groupMode', groupId: 8, mode: 'all' })!;
    expect(steps).toEqual([
      { kind: 'groupMode', groupId: 7, mode: 'none' },
      { kind: 'groupMode', groupId: 8, mode: 'all' },
    ]);
  });

  it('refuses a step past the limit of the server', () => {
    let steps = withStep([], { kind: 'groupMode', groupId: 0, mode: 'all' })!;
    for (let id = 1; id < LIST_STEPS_MAX; id += 1) {
      steps = withStep(steps, { kind: 'groupMode', groupId: id, mode: 'all' })!;
    }
    expect(steps).toHaveLength(LIST_STEPS_MAX);
    expect(withStep(steps, { kind: 'groupModeMatching', mode: 'none' })).toBeNull();
  });
});

describe('the words of the draft', () => {
  it('says what a group brings, an exception in words', () => {
    const group = { entries: 12, marked: 3, exceptions: 0 };
    expect(groupWords(t, { ...group, mode: 'all' })).toBe('alle, neue kommen dazu');
    expect(groupWords(t, { ...group, mode: 'all', exceptions: 1 })).toBe(
      'alle ausser 1, neue kommen dazu',
    );
    expect(groupWords(t, { ...group, mode: 'marked' })).toBe('3 von 12 markiert, neue nicht');
    expect(groupWords(t, { ...group, mode: 'none' })).toBe('');
  });

  it('fills the bar from the server numbers and stays empty without a change', () => {
    expect(draftOf(t, summary())).toBeNull();
    expect(draftOf(t, undefined)).toBeNull();
    const bar = draftOf(
      t,
      summary({
        added: 14,
        removed: 2,
        newlyChosen: [{ id: 4, title: 'CH: Sport' }],
        newlyChosenCount: 1,
        groups: [
          {
            id: 4,
            title: 'CH: Sport',
            entries: 14,
            marked: 13,
            exceptions: 1,
            added: 13,
            suggestion: { kind: 'new', name: 'Sport' },
          },
        ],
        groupsCount: 1,
      }),
    );
    expect(bar).toEqual({
      headline: '14 kommen dazu, 2 fallen weg',
      // The narrow bar's one line: the counts in the fewest words.
      short: '14 dazu, 2 weg',
      status: 'noch nicht übernommen',
      details: '«CH: Sport» alle ausser 1, neue kommen dazu',
    });
  });

  it('gives the narrow bar a short line for what comes and what goes', () => {
    expect(draftOf(t, summary({ added: 20 }))?.short).toBe('20 dazu');
    expect(draftOf(t, summary({ removed: 1 }))?.short).toBe('1 weg');
    expect(draftOf(t, summary({ newlyChosenCount: 1 }))?.short).toBeUndefined();
  });

  it('names the action of «Übernehmen» with its count', () => {
    expect(applyLabel(t, summary({ added: 3 }))).toBe('3 Sender ins Angebot nehmen');
    expect(applyLabel(t, summary({ removed: 1 }))).toBe('1 Sender aus dem Angebot nehmen');
    expect(applyLabel(t, summary({ added: 3, removed: 1 }))).toBe('Übernehmen: 3 dazu, 1 weg');
    expect(applyLabel(t, summary({ newlyChosenCount: 1 }))).toBe('Übernehmen');
  });
});

describe('the group of «Übernehmen»', () => {
  it('turns a target into the value of the group picker and back', () => {
    for (const target of [
      { kind: 'group', groupId: 12 },
      { kind: 'new', name: 'Sport' },
      { kind: 'none' },
    ] as const) {
      expect(valueTarget(targetValue(target))).toEqual(target);
    }
  });
});

describe('filterActive', () => {
  it('counts a search or a chosen value, not an empty facet', () => {
    expect(filterActive({})).toBe(false);
    expect(filterActive({ marks: [] })).toBe(false);
    expect(filterActive({ q: 'sport' })).toBe(true);
    expect(filterActive({ new: [true] })).toBe(true);
  });
});
