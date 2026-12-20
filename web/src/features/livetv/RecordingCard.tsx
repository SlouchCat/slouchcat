import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatDate, formatRuntime } from '@/lib/format';
import { Chip, Icon, ProgressBar, VisuallyHidden } from '@/ui';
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
  // The line above the title: the episode, else the channel; not the channel a second time where
  // the mark without a logo names it already (design review).
  const overline =
    recording.programme?.subtitle ??
    (channel?.logoVersion === undefined ? undefined : recording.channelName);
  const mark = (
    <span className={styles.standInMark}>
      <Icon name="tv" size="sm" />
      <span className={styles.standInChannel}>{recording.channelName}</span>
    </span>
  );
  return (
    <span className={styles.standIn} aria-hidden="true">
      <span className={styles.standInText}>
        {/* The logo, else the neutral mark with the channel's name (E-M8). */}
        {channel ? (
          <ChannelLogo channel={channel} className={styles.standInLogo} fallback={mark} />
        ) : (
          mark
        )}
        {overline && <span className={styles.standInOverline}>{overline}</span>}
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
  const standIn = !poster || failed === poster;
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
      <span
        className={standIn ? `${styles.cardImage} ${styles.cardImageStandIn}` : styles.cardImage}
      >
        {/* The state words: over the poster, above the stand-in's words in its flow. */}
        <span className={styles.cardLabels}>
          {/* On a narrow card the words give way with an ellipsis, never past its edge. */}
          <Chip tone={tone}>
            <span className={styles.cardLabel}>
              {t(`liveTv.recordings.state.${recording.state}`)}
            </span>
          </Chip>
          {recording.episodes !== undefined && recording.episodes > 1 && (
            <Chip tone="outline">
              <span className={styles.cardLabel}>
                {t('liveTv.recordings.episodes', { count: recording.episodes })}
              </span>
            </Chip>
          )}
        </span>
        {!standIn ? (
          <img
            className={styles.poster}
            src={poster}
            alt=""
            loading="lazy"
            decoding="async"
            onError={() => setFailed(poster ?? null)}
          />
        ) : (
          <StandIn recording={recording} channel={channel} />
        )}
        {progress && progress.percent > 0 && (
          <span className={styles.cardProgress}>
            <ProgressBar value={progress.percent} label={t('liveTv.progress', { title })} />
          </span>
        )}
      </span>
      {/* The stand-in names title and date already: below it only reasons and hints (H-4). */}
      {standIn ? (
        // The stand-in is a picture (aria-hidden): its channel and date are read from here.
        <VisuallyHidden>{sub}</VisuallyHidden>
      ) : (
        <>
          <span className={styles.cardTitle}>{title}</span>
          <span className={styles.cardMeta}>{sub}</span>
        </>
      )}
      {/* The reason in the colour of its state: red when it failed, yellow when incomplete. */}
      {reason && (
        <span className={styles.cardReason} data-tone={tone === 'danger' ? 'danger' : undefined}>
          {reason}
        </span>
      )}
      {hints.map((hint) => (
        <span key={hint} className={styles.cardReason}>
          {hint}
        </span>
      ))}
    </article>
  );
}
