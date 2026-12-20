import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatDate, formatRuntime } from '@/lib/format';
import { Chip, Icon, ProgressBar } from '@/ui';
import { ChannelLogo } from './NowNext';
import { liveRecordingImageUrl, type LiveChannel, type LiveRecording } from './queries';
import { minutesBetween, recordingHints, recordingReason, recordingTitle } from './recordingText';
import styles from './Recordings.module.css';

// The card of a finished recording (concept 32, 14.4, N-3): the poster of its match with the
// state word, or without a poster the stand-in card (E-M8: channel logo or a neutral mark, a line
// above the title, title, date and length, no picture from the video). Used by «Zuletzt
// aufgenommen» on /tv and by the grid of «Fertig».

const STATE_TONE = {
  completed: 'success',
  incomplete: 'warning',
  failed: 'danger',
  cancelled: 'neutral',
} as const;

interface RecordingCardProps {
  recording: LiveRecording;
  /** The channel of the recording as the channel list knows it, for its logo; absent when gone. */
  channel?: Pick<LiveChannel, 'id' | 'logoVersion'>;
}

/** The stand-in without a poster (E-M8): logo or neutral mark, line above, title, date, length. */
function StandIn({ recording, channel }: RecordingCardProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const title = recordingTitle(recording);
  const overline = recording.programme?.subtitle ?? recording.channelName;
  const logo = channel ? <ChannelLogo channel={channel} className={styles.standInLogo} /> : null;
  return (
    <span className={styles.standIn} aria-hidden="true">
      <span className={styles.standInText}>
        {logo ?? (
          <span className={styles.standInMark}>
            <Icon name="tv" size="sm" />
            <span className={styles.standInChannel}>{recording.channelName}</span>
          </span>
        )}
        <span className={styles.standInOverline}>{overline}</span>
        <span className={styles.standInTitle}>{title}</span>
        <span className={styles.standInMeta}>
          {[
            formatDate(recording.start, locale),
            formatRuntime(t, minutesBetween(recording.start, recording.end)),
          ].join(t('format.separator'))}
        </span>
      </span>
    </span>
  );
}

export function RecordingCard({ recording, channel }: RecordingCardProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const poster = liveRecordingImageUrl(recording, 'poster', 'w400');
  const [failed, setFailed] = useState<string | null>(null);
  const title = recordingTitle(recording);
  const tone =
    recording.state in STATE_TONE
      ? STATE_TONE[recording.state as keyof typeof STATE_TONE]
      : 'neutral';
  const reason = recordingReason(t, recording);
  const hints = recordingHints(t, recording);
  const progress = recording.progress;
  const sub = [recording.channelName, formatDate(recording.start, locale)].join(
    t('format.separator'),
  );
  return (
    <article className={styles.card} aria-label={title}>
      <span className={styles.cardImage}>
        {poster && failed !== poster ? (
          <img
            className={styles.poster}
            src={poster}
            alt=""
            loading="lazy"
            decoding="async"
            onError={() => setFailed(poster)}
          />
        ) : (
          <StandIn recording={recording} channel={channel} />
        )}
        <span className={styles.cardLabels}>
          <Chip tone={tone}>{t(`liveTv.recordings.state.${recording.state}`)}</Chip>
          {recording.episodes !== undefined && recording.episodes > 1 && (
            <Chip tone="outline">
              {t('liveTv.recordings.episodes', { count: recording.episodes })}
            </Chip>
          )}
        </span>
        {progress && progress.percent > 0 && (
          <span className={styles.cardProgress}>
            <ProgressBar value={progress.percent} label={t('liveTv.progress', { title })} />
          </span>
        )}
      </span>
      <span className={styles.cardTitle}>{title}</span>
      <span className={styles.cardMeta}>{sub}</span>
      {reason && <span className={styles.cardReason}>{reason}</span>}
      {hints.map((hint) => (
        <span key={hint} className={styles.cardReason}>
          {hint}
        </span>
      ))}
    </article>
  );
}
