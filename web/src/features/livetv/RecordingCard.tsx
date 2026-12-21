import { useId, useState } from 'react';
import { paths } from '@/app/paths';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatDate, formatRuntime } from '@/lib/format';
import { AppLink, Chip, Icon, ProgressBar, useSpatialItem } from '@/ui';
import { ChannelLogo } from './NowNext';
import { liveRecordingImageUrl, type LiveChannel, type LiveRecording } from './queries';
import { RECORDING_STATE_TONE } from './recordingState';
import { minutesBetween, recordingHints, recordingReason, recordingTitle } from './recordingText';
import styles from './Recordings.module.css';

// The card of a finished recording (concept 32, 14.4, N-3): the poster of its match with the
// state word, or without a poster the stand-in card (E-M8: channel logo or a neutral mark, a line
// above the title, title, date and length, no picture from the video). Used by «Zuletzt
// aufgenommen» on /tv and by the grid of «Fertig». The whole card is one link (B5): to the page of
// the recording, or of its series when the entry stands for one (`episodes`, K32-T-55).

interface StandInProps {
  recording: LiveRecording;
  /** The channel of the recording as the channel list knows it, for its logo; absent when gone. */
  channel?: Pick<LiveChannel, 'id' | 'logoVersion'>;
}

interface RecordingCardProps extends StandInProps {
  /** The focus key of the card's link (the page returns the focus to it, useBackFocus). */
  focusKey?: string;
}

/** Where a card leads: its series for an entry that stands for one, else the recording. */
export const recordingCardHref = (recording: LiveRecording): string =>
  recording.seriesKey !== undefined && recording.episodes !== undefined
    ? paths.tvRecordingSeries(recording.seriesKey)
    : paths.tvRecording(recording.id);

/**
 * The stand-in without a poster (E-M8): logo or neutral mark, line above, title, date, length. A
 * picture for the eyes only (`aria-hidden`); the card or page names the same in words.
 */
export function StandIn({
  recording,
  channel,
  variant = 'card',
}: StandInProps & {
  /**
   * `head`: the cover of the page of a recording or series (16:9, `#web/ersatzkarte`): only the
   * logo, else the neutral mark with the channel's name, in the middle; the head names title and
   * date beside it (design review B5–B7, W-1).
   */
  variant?: 'card' | 'head';
}) {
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
      <Icon name="tv" size={variant === 'head' ? 'md' : 'sm'} />
      <span className={styles.standInChannel}>{recording.channelName}</span>
    </span>
  );
  if (variant === 'head') {
    return (
      <span className={styles.standInHead} aria-hidden="true">
        {channel ? (
          <ChannelLogo channel={channel} className={styles.standInHeadLogo} fallback={mark} />
        ) : (
          mark
        )}
      </span>
    );
  }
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

export function RecordingCard({ recording, channel, focusKey }: RecordingCardProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey });
  const reasonsId = useId();
  const poster = liveRecordingImageUrl(recording, 'poster', 'w400');
  const [failed, setFailed] = useState<string | null>(null);
  const standIn = !poster || failed === poster;
  const title = recordingTitle(recording);
  const tone = RECORDING_STATE_TONE[recording.state];
  const stateWord = t(`liveTv.recordings.state.${recording.state}`);
  const episodes =
    recording.episodes !== undefined && recording.episodes > 1
      ? t('liveTv.recordings.episodes', { count: recording.episodes })
      : undefined;
  const reason = recordingReason(t, recording);
  const hints = recordingHints(t, recording);
  const progress = recording.progress;
  const sub = [recording.channelName, formatDate(recording.start, locale)].join(
    t('format.separator'),
  );
  // The name says title, state, episodes, channel and date; the reasons are its description.
  const name = [title, stateWord, ...(episodes ? [episodes] : []), sub].join(
    t('format.listSeparator'),
  );
  const notes = reason || hints.length > 0;
  return (
    <AppLink
      ref={ref}
      href={recordingCardHref(recording)}
      className={styles.card}
      aria-label={name}
      aria-describedby={notes ? reasonsId : undefined}
      onFocus={onFocus}
      // A press with the pointer does not take the focus first: the focus would scroll the card
      // into view under the pointer and lose the click (as PosterCard's button).
      onMouseDown={(event) => event.preventDefault()}
    >
      <span
        className={standIn ? `${styles.cardImage} ${styles.cardImageStandIn}` : styles.cardImage}
      >
        {/* The state words: over the poster, above the stand-in's words in its flow. */}
        <span className={styles.cardLabels} aria-hidden="true">
          {/* On a narrow card the words give way with an ellipsis, never past its edge. */}
          <Chip tone={tone}>
            <span className={styles.cardLabel}>{stateWord}</span>
          </Chip>
          {episodes && (
            <Chip tone="outline">
              <span className={styles.cardLabel}>{episodes}</span>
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
            draggable={false}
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
      {!standIn && (
        <>
          <span className={styles.cardTitle}>{title}</span>
          <span className={styles.cardMeta}>{sub}</span>
        </>
      )}
      {notes && (
        <span id={reasonsId} className={styles.cardNotes}>
          {/* The reason in the colour of its state: red when it failed, yellow when incomplete. */}
          {reason && (
            <span
              className={styles.cardReason}
              data-tone={tone === 'danger' ? 'danger' : undefined}
            >
              {reason}
            </span>
          )}
          {hints.map((hint) => (
            <span key={hint} className={styles.cardReason}>
              {hint}
            </span>
          ))}
        </span>
      )}
    </AppLink>
  );
}
