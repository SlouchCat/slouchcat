import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import type { GuideAction } from './GuideSelection';
import { isEmptyElsewhen, type GuideCellChoice } from './GuideRows';
import type { LiveProgramme, LiveProgrammeBrief } from './programme';
import { liveKey, liveRecordingsQuery, stopLiveRecording, type LiveRecording } from './queries';
import type { RecordOutcome } from './RecordDialog';
import type { StopTarget } from './RecordButton';
import { recordingProblem } from './recordingText';

// The choice at a cell of the guide with a recording folder (concept 32, 14.3, E-M1), shared by the
// guide of «Fernsehen» and the guide over the live picture (14.5; package 6 step B7): what `r` on a
// cell says, what a pick of the choice does and where the head of the choice finds the recording
// of a mark. Each page carries a pick out with its own means (watch: open the channel or switch to
// it; the dialogs and the message stay the page's).

/** `r` on a cell of the guide: also «Keine Programmdaten» at another time than now says so. */
export function cellKeyNotice(
  t: TFunction,
  chosen: GuideCellChoice,
  now: number,
): RecordOutcome | null {
  if (isEmptyElsewhen(chosen, now)) return { tone: 'info', text: t('liveTv.noGuide') };
  return recordKeyNotice(t, chosen, now);
}

/**
 * `r` on a cell, or on the live picture: a programme that records, is planned or has ended says
 * so; null means «Aufnahme programmieren» opens for it.
 */
export function recordKeyNotice(
  t: TFunction,
  { programme }: { programme?: Pick<LiveProgrammeBrief, 'end' | 'recording'> | null },
  now: number,
): RecordOutcome | null {
  if (programme?.recording) {
    return {
      tone: 'info',
      text: t(
        programme.recording.state === 'recording'
          ? 'liveTv.recordings.choice.alreadyRecorded'
          : 'liveTv.recordings.choice.alreadyPlanned',
      ),
    };
  }
  if (programme && Date.parse(programme.end) <= now) {
    return { tone: 'info', text: t('liveTv.recordings.choice.ended') };
  }
  return null;
}

/** What a pick of the choice asks the page to do. */
export type GuidePick =
  /** «Schauen»: the channel of the cell. */
  | { kind: 'watch' }
  /** «Aufnehmen»: «Aufnahme programmieren» for the programme (null: no programme data now). */
  | { kind: 'record'; programme: LiveProgramme | null }
  /** «Aufnahme öffnen», «Serienregel öffnen»: a page. */
  | { kind: 'go'; href: string }
  /** «Aufnahme beenden»: after the question. */
  | { kind: 'stop'; target: StopTarget }
  /**
   * «Aufnahme absagen»: without a further question (14.4). Whether the recording came from the
   * rule the mark does not say; a programme that a rule covers stands for it (code review H-7, a
   * limit of the contract).
   */
  | { kind: 'cancel'; target: StopTarget; rule: boolean };

/** The pick of the choice at `chosen`; null where it has nothing to act on. */
export function guidePick(action: GuideAction, chosen: GuideCellChoice): GuidePick | null {
  const { programme } = chosen;
  const mark = programme?.recording;
  switch (action) {
    case 'watch':
      return { kind: 'watch' };
    case 'record':
      return { kind: 'record', programme: programme ?? null };
    case 'open':
      // A recording that runs plays from its start (B7), another opens its page (B5).
      if (mark?.state === 'recording') {
        return { kind: 'go', href: paths.tvRecordingPlay(mark.id, 0) };
      }
      return mark ? { kind: 'go', href: paths.tvRecording(mark.id) } : null;
    case 'stop':
      return mark && programme
        ? { kind: 'stop', target: { id: mark.id, title: programme.title, running: true } }
        : null;
    case 'cancel':
      return mark && programme
        ? {
            kind: 'cancel',
            target: { id: mark.id, title: programme.title, running: false },
            rule: programme.seriesRule !== undefined,
          }
        : null;
    case 'rule':
      return { kind: 'go', href: paths.tvRecordings('rules') };
  }
}

/**
 * The recordings the marks of the guide point to: the head of the choice names the reason of a
 * waiting one and who planned it (the mark itself has only its state, V-6). The same lists as the
 * area of «Fernsehen», so they come from the cache. Only the pages loaded so far are searched: a
 * recording beyond the first page shows its mark without reason and creator. The contract gives
 * the mark only `id`, `state` and `canEdit` (LiveRecordingMark); more would need the server
 * (code review H-2, a limit of the contract, noted for Marco).
 */
export function useMarkedRecordings(enabled: boolean) {
  const upcomingList = useInfiniteQuery({ ...liveRecordingsQuery('upcoming'), enabled });
  const runningList = useInfiniteQuery({ ...liveRecordingsQuery('running'), enabled });
  return (id: string | undefined): LiveRecording | undefined =>
    id === undefined
      ? undefined
      : [...(upcomingList.data?.pages ?? []), ...(runningList.data?.pages ?? [])]
          .flatMap((entry) => entry.items)
          .find((entry) => entry.id === id);
}

/** What «Aufnahme beenden», «Aufnahme absagen» or «Planung entfernen» acts on. */
export type StopRequest = StopTarget & {
  /** A planned episode of a series rule: the rule does not plan it again (7.1). */
  rule?: boolean;
  /** «Aufnahme absagen» or «Planung entfernen» without a question: «Planung entfernt.» (14.4). */
  removed?: boolean;
};

/** The words after a stop: ended, cancelled (of a rule), or the planning removed. */
export function stopOutcomeText(t: TFunction, target: StopRequest): string {
  return t(
    target.running
      ? 'liveTv.recordings.done.stopped'
      : target.rule
        ? 'liveTv.recordings.done.cancelledRule'
        : target.removed
          ? 'liveTv.recordings.done.removed'
          : 'liveTv.recordings.done.cancelled',
  );
}

/**
 * `stopLiveRecording` from a guide's choice or a recording button (the area of «Fernsehen» and the
 * live player, code review B7 H-7): the page's message says what happened or why not, `onStopped`
 * lets the page move its focus, and the lists are read anew behind the message, not awaited (W-2).
 */
export function useStopRecording<T extends StopRequest>(
  setOutcome: (outcome: RecordOutcome, target: T) => void,
  onStopped?: (target: T) => void,
) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (target: T) => stopLiveRecording(target.id),
    onSuccess: (_result, target) => {
      setOutcome({ tone: 'info', text: stopOutcomeText(t, target) }, target);
      onStopped?.(target);
      void invalidateAfterChange(queryClient, { queryKey: liveKey });
    },
    onError: (error, target) =>
      setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'recording') }, target),
  });
}
