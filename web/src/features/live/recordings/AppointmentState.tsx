import { useTranslation } from 'react-i18next';
import { StatusDot, type StatusDotState } from '@/ui';
import { MINUTE } from '../time';
import { isRunningState, type LiveRecordingBrief } from './api';
import { NOTE_KINDS, stateWord, warningKind } from './format';
import styles from './Recordings.module.css';

/** «Startet in 4 Min.» from this many minutes before the pre-roll (14 3.11). */
const SOON_MINUTES = 10;

/**
 * The state of an appointment on LS-11 and LS-14 (14 section 3.11): a dot and the word, never the
 * colour alone. «Nimmt auf», «Startet in 4 Min.», «Warnung: Überschneidung» (the first conflict;
 * notes such as an overlap say «Hinweis»), «Ruht» or «Geplant».
 */
export function AppointmentState({ row, now }: { row: LiveRecordingBrief; now: number }) {
  const { t } = useTranslation();
  let dot: StatusDotState = 'success';
  let text = stateWord(t, row.state);
  const conflicts = (row.warnings ?? []).filter((kind) => !NOTE_KINDS.includes(kind));
  const writeAt = row.start - (row.preMinutes ?? 0) * MINUTE;
  if (isRunningState(row.state)) {
    dot = 'active';
  } else if (row.state === 'suspended') {
    dot = 'warning';
  } else if (conflicts.length > 0) {
    dot = conflicts.includes('channel_gone') ? 'danger' : 'warning';
    text = t('live.recordings.scheduled.warning', { kind: warningKind(t, conflicts[0]!) });
  } else if (row.matchState === 'ambiguous' || row.matchState === 'missing') {
    dot = 'warning';
    text = t('live.recordings.scheduled.warning', {
      kind: warningKind(t, 'programme_gone'),
    });
  } else if (writeAt - now <= SOON_MINUTES * MINUTE) {
    dot = 'pending';
    text = t('live.recordings.scheduled.soon', {
      count: Math.max(1, Math.ceil((writeAt - now) / MINUTE)),
    });
  } else if ((row.warnings?.length ?? 0) > 0) {
    // A note (an overlap) asks for a look, as in the mockup: yellow, not green (review N6).
    dot = 'warning';
    text = t('live.recordings.scheduled.note', { kind: warningKind(t, row.warnings![0]!) });
  }
  return (
    <span className={styles.stateCell}>
      <StatusDot state={dot} />
      {text}
    </span>
  );
}
