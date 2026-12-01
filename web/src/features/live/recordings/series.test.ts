import { describe, expect, it } from 'vitest';
import type { LiveRecordingBrief } from './api';
import { stackSeries } from './series';

// LS-08 (14 section 3.8): the recordings of a rule with more than one recording are one stack at
// the place of their first row; a rule with one recording and the other rows stay cards.

const row = (id: string, ruleId?: string) => ({ id, ruleId }) as LiveRecordingBrief;

describe('stackSeries', () => {
  it('puts a stack where the first row of its rule stands and drops its other rows', () => {
    const rows = [
      row('a', 'beta'),
      row('b'),
      row('c', 'beta'),
      row('d', 'delta'),
      row('e', 'beta'),
    ];
    const entries = stackSeries(rows, [
      { ruleId: 'delta', title: 'Testserie Delta', count: 1 },
      { ruleId: 'beta', title: 'Testserie Beta', count: 3 },
    ]);
    expect(
      entries.map((entry) =>
        entry.kind === 'stack' ? `stack:${entry.series.ruleId}` : entry.row.id,
      ),
    ).toEqual(['stack:beta', 'b', 'd']);
    const stack = entries[0];
    expect(stack?.kind === 'stack' && stack.cover.id).toBe('a');
  });

  it('leaves the rows of a rule unknown to the stacks as they are', () => {
    const rows = [row('a', 'gone'), row('b', 'gone')];
    expect(stackSeries(rows, []).map((entry) => entry.kind)).toEqual(['row', 'row']);
    expect(stackSeries(rows, undefined).map((entry) => entry.kind)).toEqual(['row', 'row']);
  });
});
