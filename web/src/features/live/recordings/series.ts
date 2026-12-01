import type { LiveRecordingBrief, LiveRecordingSeries } from './api';

// The stacks of LS-08 (concept 28, 14 section 3.8; contract 1.53.0 `LiveRecordingPage.series`):
// the recordings of a rule with more than one recording stand as one stack («Testserie Beta · 6
// Folgen») where the first of them stands in the order of the page; Enter opens the episodes
// (`?series=`). A rule with one recording, a row of an ended rule and the other rows stay cards.

/** A card of the grid: a recording, or the stack of a rule with its first recording as cover. */
export type GridEntry =
  | { kind: 'row'; row: LiveRecordingBrief }
  | { kind: 'stack'; series: LiveRecordingSeries; cover: LiveRecordingBrief };

/** The rows of the grid with the recordings of every rule of `series` (count ≥ 2) as one stack. */
export function stackSeries(
  rows: readonly LiveRecordingBrief[],
  series: readonly LiveRecordingSeries[] | undefined,
): GridEntry[] {
  const stacked = new Map(
    (series ?? []).filter((entry) => entry.count > 1).map((entry) => [entry.ruleId, entry]),
  );
  const placed = new Set<string>();
  const entries: GridEntry[] = [];
  for (const row of rows) {
    const stack = row.ruleId === undefined ? undefined : stacked.get(row.ruleId);
    if (!stack) {
      entries.push({ kind: 'row', row });
    } else if (!placed.has(stack.ruleId)) {
      placed.add(stack.ruleId);
      entries.push({ kind: 'stack', series: stack, cover: row });
    }
  }
  return entries;
}
