import type { TFunction } from 'i18next';
import type { Draft } from '@/ui/aria';
import type {
  LiveGroupTarget,
  LiveListFilter,
  LiveListGroupMode,
  LiveListStep,
  LiveListSummary,
} from '../queries';

// The draft of a source's channel list as steps (concept 31 package 14, 20.3.5): the browser keeps
// the steps and sends them with every read; the server applies them to a copy of the stored list
// and answers with the numbers. Nothing here decides what is in the offer (rule 12); these helpers
// only keep the steps short and put the server's numbers into the words of the mockup.

/** The most steps one request takes (`LiveListQuery.steps.maxItems`). */
export const LIST_STEPS_MAX = 200;
/** The most ids one step takes (`LiveListStep.entryIds.maxItems`). */
export const LIST_IDS_MAX = 5000;

const isEntryStep = (step: LiveListStep) => step.kind === 'mark' || step.kind === 'demark';

/**
 * The draft with one more step, or null when it would pass LIST_STEPS_MAX. Single marks after the
 * last step of another kind are gathered into one `mark` and one `demark` step (a later choice of
 * the same entry replaces the earlier one: their ids never overlap), and a group's mode replaces
 * a mode of the same group set just before. The server's result is the same as for every step on
 * its own; the draft only stays far below the limit when the reader ticks row after row.
 */
export function withStep(
  steps: readonly LiveListStep[],
  step: LiveListStep,
): LiveListStep[] | null {
  let next: LiveListStep[];
  if (isEntryStep(step) && step.entryIds && step.entryIds.length > 0) {
    let start = steps.length;
    while (start > 0 && isEntryStep(steps[start - 1]!)) start -= 1;
    const added = new Set(step.entryIds);
    const run = steps
      .slice(start)
      .map((old) => ({ ...old, entryIds: (old.entryIds ?? []).filter((id) => !added.has(id)) }))
      .filter((old) => old.entryIds.length > 0);
    const same = run.find(
      (old) => old.kind === step.kind && old.entryIds.length + added.size <= LIST_IDS_MAX,
    );
    if (same) same.entryIds = [...same.entryIds, ...step.entryIds];
    else run.push({ kind: step.kind, entryIds: [...step.entryIds] });
    next = [...steps.slice(0, start), ...run];
  } else {
    const last = steps.at(-1);
    const replaces =
      step.kind === 'groupMode' && last?.kind === 'groupMode' && last.groupId === step.groupId;
    next = replaces ? [...steps.slice(0, -1), step] : [...steps, step];
  }
  return next.length > LIST_STEPS_MAX ? null : next;
}

/** The numbers of a group of the source as the draft has it. */
export interface GroupState {
  mode: LiveListGroupMode;
  entries: number;
  marked: number;
  exceptions: number;
}

/**
 * What a group brings into the offer, in words: «alle ausser 2, neue kommen dazu», «3 von 12
 * markiert, neue nicht»; nothing for a group with nothing.
 */
export function groupWords(t: TFunction, group: GroupState): string {
  if (group.mode === 'all') {
    return group.exceptions > 0
      ? t('admin.tv.sourceList.words.allBut', { count: group.exceptions })
      : t('admin.tv.sourceList.words.all');
  }
  if (group.mode === 'marked') {
    return t('admin.tv.sourceList.words.marked', { marked: group.marked, total: group.entries });
  }
  return '';
}

/** Whether the summary of the preview names any change of the offer or of a group's choice. */
export const summaryChanges = (summary: LiveListSummary): boolean =>
  summary.added > 0 ||
  summary.removed > 0 ||
  summary.newlyChosenCount > 0 ||
  summary.noLongerChosenCount > 0;

/** The draft in numbers («14 kommen dazu, 2 fallen weg»), or the words for a change of groups only. */
export function draftHeadline(t: TFunction, summary: LiveListSummary): string {
  const parts = [
    summary.added > 0 ? t('admin.tv.sourceList.bar.added', { count: summary.added }) : null,
    summary.removed > 0 ? t('admin.tv.sourceList.bar.removed', { count: summary.removed }) : null,
  ].filter((part): part is string => part !== null);
  return parts.length > 0
    ? parts.join(t('admin.tv.sourceList.apply.doneSeparator'))
    : t('admin.tv.sourceList.bar.groupsOnly');
}

/**
 * The draft in words for the bar and the dialog: the first two newly chosen groups with what they
 * bring, the count of the others, the first group that no longer follows and the count of the
 * others, and the channels marked singly.
 */
export function draftDetails(t: TFunction, summary: LiveListSummary): string[] {
  const parts: string[] = [];
  for (const ref of summary.newlyChosen.slice(0, 2)) {
    const group = summary.groups.find((g) => g.id === ref.id);
    const words = groupWords(t, {
      mode: 'all',
      entries: group?.entries ?? 0,
      marked: group?.marked ?? 0,
      exceptions: group?.exceptions ?? 0,
    });
    parts.push(t('admin.tv.sourceList.bar.group', { name: ref.title, words }));
  }
  if (summary.newlyChosenCount > 2) {
    parts.push(t('admin.tv.sourceList.bar.moreChosen', { count: summary.newlyChosenCount - 2 }));
  }
  const off = summary.noLongerChosen[0];
  if (off) parts.push(t('admin.tv.sourceList.bar.stopsFollowing', { name: off.title }));
  if (summary.noLongerChosenCount > 1) {
    parts.push(
      t('admin.tv.sourceList.bar.moreUnchosen', { count: summary.noLongerChosenCount - 1 }),
    );
  }
  if (summary.singles > 0) {
    parts.push(t('admin.tv.sourceList.bar.singles', { count: summary.singles }));
  }
  return parts;
}

/** The bar of the draft from the summary of the preview; null without a change. */
export function draftOf(t: TFunction, summary: LiveListSummary | undefined): Draft | null {
  if (!summary || !summaryChanges(summary)) return null;
  const headline = draftHeadline(t, summary);
  // The narrow bar (below 700 px) has one line beside «Mehr» and «Übernehmen …»: the counts in
  // the fewest words, «20 dazu, 3 weg»; «Mehr» shows the whole headline.
  const shortParts = [
    summary.added > 0 ? t('admin.tv.sourceList.bar.shortAdded', { count: summary.added }) : null,
    summary.removed > 0
      ? t('admin.tv.sourceList.bar.shortRemoved', { count: summary.removed })
      : null,
  ].filter((part): part is string => part !== null);
  const short =
    shortParts.length > 0
      ? shortParts.join(t('admin.tv.sourceList.apply.doneSeparator'))
      : undefined;
  return {
    headline,
    short,
    status: t('admin.tv.sourceList.bar.notApplied'),
    details: draftDetails(t, summary).join(t('format.separator')) || undefined,
  };
}

/** The label of the confirming button of «Übernehmen»: it names the action with its count. */
export function applyLabel(t: TFunction, summary: LiveListSummary): string {
  if (summary.added > 0 && summary.removed > 0) {
    return t('admin.tv.sourceList.apply.confirmBoth', {
      added: summary.added,
      removed: summary.removed,
    });
  }
  if (summary.removed > 0) {
    return t('admin.tv.sourceList.apply.confirmRemove', { count: summary.removed });
  }
  if (summary.added > 0) return t('admin.tv.sourceList.apply.confirmAdd', { count: summary.added });
  // Only the choice of groups changes: the plain word, which Radio shares (NOTIZEN, «Wörter»).
  return t('admin.radio.offer.bar.apply');
}

/** The value of a group picker for a target: an existing group, a new name, or none. */
export const targetValue = (target: LiveGroupTarget): string => {
  if (target.kind === 'group' && target.groupId !== undefined) return `g:${target.groupId}`;
  if (target.kind === 'new' && target.name) return `new:${target.name}`;
  return 'none';
};

/** The target of a group picker's value (`g:7`, `new:Sport`, `none`). */
export const valueTarget = (value: string | null): LiveGroupTarget => {
  if (value?.startsWith('g:')) return { kind: 'group', groupId: Number(value.slice(2)) };
  if (value?.startsWith('new:')) return { kind: 'new', name: value.slice(4) };
  return { kind: 'none' };
};

/** The filter values that narrow the entries (everything but the group, which is the pane's). */
export type EntryFilter = Omit<LiveListFilter, 'sourceGroupIds'>;

/** Whether a filter of the entries narrows anything besides the group. */
export const filterActive = (filter: EntryFilter): boolean =>
  Boolean(filter.q) ||
  Object.entries(filter).some(
    ([key, value]) => key !== 'q' && Array.isArray(value) && value.length > 0,
  );
