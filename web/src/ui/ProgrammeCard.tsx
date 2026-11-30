import { AppLink } from './AppLink';
import { ChannelStatus, type ChannelStatusInfo } from './ChannelStatus';
import { useSpatialItem } from './spatial';
import { StationLogo } from './StationLogo';
import { VisuallyHidden } from './VisuallyHidden';
import styles from './ProgrammeCard.module.css';

// A programme as a card (concept 28, 14 section 6.3) in the rows «Jetzt im Fernsehen» and «Gleich
// im Fernsehen» of LS-01: the programme's picture when the data bring one (through the server),
// else the channel's logo large on a quiet surface; under it the channel, the title and the time,
// a running one with its progress, a coming one with «ab 21:45». A press tunes the channel (now)
// or opens the details (coming).

interface ProgrammeCardProps {
  title: string;
  channel: { name: string; number?: number; logoUrl?: string };
  /** «20:10–22:00» (now) or «ab 21:45» (coming). */
  time: string;
  /** The picture of the programme; absent = the channel's logo. */
  imageUrl?: string;
  /** How far a running programme is, 0 … 100. */
  progress?: number;
  /** Why the channel does not play; under the time, which stays. */
  status?: ChannelStatusInfo;
  /** What a press does («Einschalten», «Details»), for screen readers after the title. */
  actionLabel: string;
  href: string;
  focusKey?: string;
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
}: ProgrammeCardProps) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey });
  return (
    <div className={styles.card}>
      <AppLink ref={ref} href={href} className={styles.main} onFocus={onFocus}>
        <span className={styles.picture}>
          {imageUrl ? (
            <img className={styles.image} src={imageUrl} alt="" loading="lazy" decoding="async" />
          ) : (
            <span className={styles.logo}>
              <StationLogo name={channel.name} src={channel.logoUrl} size="fill" />
            </span>
          )}
          {progress !== undefined && (
            <span className={styles.track} aria-hidden="true">
              <span className={styles.fill} style={{ width: `${progress}%` }} />
            </span>
          )}
        </span>
        <span className={styles.channel}>
          {imageUrl && <StationLogo name={channel.name} src={channel.logoUrl} size="sm" />}
          <span className={styles.channelName}>
            {channel.number !== undefined ? `${channel.number} ${channel.name}` : channel.name}
          </span>
        </span>
        <span className={styles.title}>{title}</span>
        <VisuallyHidden>{` ${actionLabel} `}</VisuallyHidden>
        <span className={styles.time}>{time}</span>
        {status && <ChannelStatus status={status} />}
      </AppLink>
    </div>
  );
}
