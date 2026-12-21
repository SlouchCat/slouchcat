import { useInfiniteQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { paths } from '@/app/paths';
import type { GuideAction } from './GuideSelection';
import type { GuideCellChoice } from './ProgrammeGuide';
import type { LiveProgramme, LiveProgrammeBrief } from './programme';
import { liveRecordingsQuery, type LiveRecording } from './queries';
import type { RecordOutcome } from './RecordDialog';
import type { StopTarget } from './RecordButton';

// The choice at a cell of the guide with a recording folder (concept 32, 14.3, E-M1), shared by the
// guide of «Fernsehen» and the guide over the live picture (14.5; package 6 step B7): what `r` on a
// cell says, what a pick of the choice does and where the head of the choice finds the recording
// of a mark. Each page carries a pick out with its own means (watch: open the channel or switch to
// it; the dialogs and the message stay the page's).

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
  /** «Aufnehmen»: «Aufnahme programmieren» for the programme (null: no programme data there). */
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
