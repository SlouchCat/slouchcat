import { AppLink } from './AppLink';
import { ChannelStatus, dimsPicture, type ChannelStatusInfo } from './ChannelStatus';
import { Chip } from './Chip';
import { Icon } from './Icon';
import { useSpatialItem } from './spatial';
import { StationLogo } from './StationLogo';
import { VisuallyHidden } from './VisuallyHidden';
import styles from './ProgrammeCard.module.css';

// A programme as a card (concept 28, 14 section 6.3) in the rows «Jetzt im Fernsehen» and «Gleich
// im Fernsehen» of LS-01: the programme's picture when the data bring one (through the server),
// else the channel's logo large on a quiet surface; under it the channel, the title and the time,
// a running one with its progress, a coming one with «ab 21:45». A press tunes the channel (now)
// or opens the details (coming).
//
// Since stage 5 also a recording (variant `recording`, LS-08, LS-14): the progress is how far the
// profile watched it, `writing` marks one that is being recorded (a dot in the colour of a
// recording on the picture, the word beside it, its progress in that colour), `badges` say its
// state («Unvollständig», «Neu») and `note` its retention. With `selection` (LS-08 «Auswählen»)
// the card is a check box instead of a link.

/** A small label of a recording card («Unvollständig», «Neu»). */
export interface ProgrammeCardBadge {
  text: string;
  tone: 'neutral' | 'info' | 'warning' | 'danger';
}

interface ProgrammeCardProps {
  title: string;
  channel: { name: string; number?: number; logoUrl?: string };
  /** «20:10–22:00» (now) or «ab 21:45» (coming); for a recording «So., 22.11. · 1 Std. 42 Min.». */
  time: string;
  /** The picture of the programme; absent = the channel's logo. */
  imageUrl?: string;
  /** How far a running programme is (or how far a recording was watched), 0 … 100. */
  progress?: number;
  /** Why the channel does not play; under the time, which stays. */
  status?: ChannelStatusInfo;
  /** What a press does («Einschalten», «Details»), for screen readers after the title. */
  actionLabel: string;
  href: string;
  focusKey?: string;
  /** Since stage 5: the recording is being written now; the word on the picture («Nimmt auf»). */
  writing?: string;
  /** Since stage 5: the state of a recording, under the time. */
  badges?: readonly ProgrammeCardBadge[];
  /**
   * Since stage 5: quiet lines at the end («4 GB», «Wird am 27.12. gelöscht»), each on a line of its
   * own, so a narrow card cuts none of them in the middle.
   */
  note?: string | readonly string[];
  /**
   * Since stage 5: the card is a check box of a selection (LS-08 «Auswählen»): a press marks it,
   * the link is gone while choosing.
   */
  selection?: { selected: boolean; onToggle: () => void };
}

export function ProgrammeCard({
  title,
  channel,
  time,
  imageUrl,
  progress,
  status,
  actionLabel,
  href,
  focusKey,
  writing,
  badges,
  note,
  selection,
}: ProgrammeCardProps) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement & HTMLButtonElement>({ focusKey });
  const dimmed = dimsPicture(status);
  const content = (
    <>
      <span className={styles.picture} data-dimmed={dimmed && imageUrl ? '' : undefined}>
        {imageUrl ? (
          <img className={styles.image} src={imageUrl} alt="" loading="lazy" decoding="async" />
        ) : (
          <span className={styles.logo}>
            <StationLogo name={channel.name} src={channel.logoUrl} size="fill" dimmed={dimmed} />
          </span>
        )}
        {writing && (
          <span className={styles.writing}>
            <span className={styles.dot} aria-hidden="true" />
            {writing}
          </span>
        )}
        {selection && (
          <span
            className={`${styles.check} ${selection.selected ? styles.checked : ''}`}
            aria-hidden="true"
          >
            {selection.selected && <Icon name="check" size="sm" />}
          </span>
        )}
        {progress !== undefined && (
          <span className={styles.track} aria-hidden="true">
            <span
              className={`${styles.fill} ${writing ? styles.fillRecord : ''}`}
              style={{ width: `${progress}%` }}
            />
          </span>
        )}
      </span>
      <span className={styles.channel}>
        {imageUrl && (
          <StationLogo name={channel.name} src={channel.logoUrl} size="sm" dimmed={dimmed} />
        )}
        <span className={styles.channelName}>
          {channel.number !== undefined ? `${channel.number} ${channel.name}` : channel.name}
        </span>
      </span>
      <span className={styles.title}>{title}</span>
      <VisuallyHidden>{` ${actionLabel} `}</VisuallyHidden>
      <span className={styles.time}>{time}</span>
      {badges && badges.length > 0 && (
        <span className={styles.badges}>
          {badges.map((badge) => (
            <Chip key={badge.text} tone={badge.tone}>
              {badge.text}
            </Chip>
          ))}
        </span>
      )}
      {(typeof note === 'string' ? [note] : (note ?? [])).map((line) => (
        <span key={line} className={styles.note}>
          {line}
        </span>
      ))}
      {status && <ChannelStatus status={status} />}
    </>
  );
  return (
    <div className={`${styles.card} ${selection?.selected ? styles.selected : ''}`}>
      {selection ? (
        <button
          ref={ref}
          type="button"
          role="checkbox"
          aria-checked={selection.selected}
          className={styles.main}
          onFocus={onFocus}
          onClick={selection.onToggle}
        >
          {content}
        </button>
      ) : (
        <AppLink ref={ref} href={href} className={styles.main} onFocus={onFocus}>
          {content}
        </AppLink>
      )}
    </div>
  );
}
