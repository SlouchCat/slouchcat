import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { Chip, setSpatialFocus, SpatialButton, SpatialButtonLink } from '@/ui';
import type { ChannelRowKeys } from './ChannelList';
import { nowNextAt } from './programme';
import type { LiveChannel } from './queries';
import styles from './LiveTv.module.css';

// The recording of a line of the channel list (concept 32, 14.2, E-M4): after the star a button
// «Aufnehmen»; while the account records the channel's programme and the profile may see it, the
// line says so in words and the button offers «Aufnahme beenden» (with `canEdit`) or opens the
// recordings. The button has no Tab stop of its own (W6 `#web/tabfolge`): Tab stops at the line and
// the star as before, → from the star reaches it. The server decides what is shown (rule 12).

/** What a line's button may stop: the recording and the words of the question. */
export interface StopTarget {
  id: string;
  title: string;
  /** Recording now («beenden»); else planned or waiting («absagen»). */
  running: boolean;
}

/** The mark of the programme running now, when it records or waits. */
const markOf = (channel: LiveChannel, now: number) => {
  const programme = nowNextAt(channel, now).now;
  const mark = programme?.recording;
  return mark && (mark.state === 'recording' || mark.state === 'waiting')
    ? { mark, title: programme.title }
    : undefined;
};

/** The words in the line: «Aufnahme läuft» or «Wartend» with the dot. */
export function RecordingNote({ channel, now }: { channel: LiveChannel; now: number }) {
  const { t } = useTranslation();
  const shown = markOf(channel, now);
  if (!shown) return null;
  const recording = shown.mark.state === 'recording';
  return (
    <span className={styles.recordingNote}>
      <Chip tone={recording ? 'danger' : 'warning'} icon={recording ? 'record' : 'clock'}>
        <span className={styles.recordingNoteText}>
          {t(`liveTv.recordings.state.${shown.mark.state}`)}
        </span>
      </Chip>
    </span>
  );
}

interface RecordButtonProps {
  channel: LiveChannel;
  keys: ChannelRowKeys;
  now: number;
  onRecord: (channel: LiveChannel) => void;
  onStop: (target: StopTarget) => void;
  /** The recording whose stop is on its way: its button waits (no second call). */
  stopping?: string | null;
}

export function RecordButton({
  channel,
  keys,
  now,
  onRecord,
  onStop,
  stopping = null,
}: RecordButtonProps) {
  const { t } = useTranslation();
  const shown = markOf(channel, now);
  // ← goes back to the star; → stays (the end of the line).
  const onArrowPress = (direction: string) => {
    if (direction === 'left') setSpatialFocus(keys.star);
    else if (direction !== 'right') return true;
    return false;
  };
  if (shown && !shown.mark.canEdit) {
    const label = t('liveTv.recordings.row.open', { name: channel.name });
    return (
      <SpatialButtonLink
        focusKey={keys.action}
        onArrowPress={onArrowPress}
        variant="ghost"
        size="sm"
        iconOnly
        icon="chevronRight"
        href={paths.tvRecordings(shown.mark.state === 'recording' ? 'running' : 'upcoming')}
        aria-label={label}
        title={label}
        tabIndex={-1}
      />
    );
  }
  if (shown) {
    // A waiting recording is called off, a running one ended: the label says which. While its
    // stop is on its way the button ignores a press but stays focusable (`aria-disabled`, not
    // `disabled`): the question gives the focus back to it, and a disabled button would drop it
    // to the body (N-1).
    const busy = stopping === shown.mark.id;
    const label = t(
      shown.mark.state === 'recording'
        ? 'liveTv.recordings.row.stop'
        : 'liveTv.recordings.row.cancel',
      { name: channel.name },
    );
    return (
      <SpatialButton
        focusKey={keys.action}
        onArrowPress={onArrowPress}
        variant="ghost"
        size="sm"
        iconOnly
        icon="stop"
        aria-label={label}
        title={label}
        excludeFromTabOrder
        aria-disabled={busy || undefined}
        onPress={() =>
          busy ||
          onStop({
            id: shown.mark.id,
            title: shown.title,
            running: shown.mark.state === 'recording',
          })
        }
      />
    );
  }
  const label = t('liveTv.recordings.row.record', { name: channel.name });
  return (
    <SpatialButton
      focusKey={keys.action}
      onArrowPress={onArrowPress}
      variant="ghost"
      size="sm"
      iconOnly
      icon="record"
      aria-label={label}
      title={label}
      excludeFromTabOrder
      onPress={() => onRecord(channel)}
    />
  );
}
