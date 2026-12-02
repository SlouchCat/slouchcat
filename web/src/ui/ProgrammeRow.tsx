import type { ReactNode } from 'react';
import { AppLink } from './AppLink';
import {
  ChannelStatus,
  ChannelStatusMark,
  dimsPicture,
  type ChannelStatusInfo,
} from './ChannelStatus';
import { Icon } from './Icon';
import { ProgressBar } from './ProgressBar';
import { useSpatialItem } from './spatial';
import { StationLogo } from './StationLogo';
import styles from './ProgrammeRow.module.css';

// A programme in a list (concept 28, 14 section 6.1, the variant `ProgramRow` of ChannelRow): the
// time, the channel where the list holds several, title and episode title, what the data say
// (genre, «Neu») and its marks, a running one with its progress. The row opens the details
// (LS-06); its buttons (remind, watch) come from the page. Without a link it is a line of the
// programme without data («20:00–24:00 · Keine Programmdaten», LS-15).

interface ProgrammeRowProps {
  /** «20:15–21:45». */
  time: string;
  title: string;
  /** The episode title. */
  subtitle?: string;
  /** The channel, in lists of several channels (search, further airings, reminders). */
  channel?: { name: string; number?: number; logoUrl?: string };
  /** What the data say, joined («Krimi · Neu»). */
  meta?: string;
  state?: 'past' | 'live' | 'upcoming';
  /** «Läuft · noch 64 Min.» or «Vorbei»; visible beside the time. */
  stateText?: string;
  /** The progress of a running programme, 0 … 100, with its spoken text. */
  progress?: { value: number; label: string };
  /** Why the channel does not play, also beside a coming programme. */
  status?: ChannelStatusInfo;
  /**
   * The same in short for the many rows of one channel (LS-15): the sign and the word, what it
   * means is spoken.
   */
  statusMark?: ChannelStatusInfo;
  /** A reminder is set: its sign and its text («Erinnert 5 Min. vorher»). */
  reminder?: string;
  /** The details; absent for a line without programme data. */
  href?: string;
  /** Buttons at the end of the row. */
  actions?: ReactNode;
  focusKey?: string;
}

export function ProgrammeRow({
  time,
  title,
  subtitle,
  channel,
  meta,
  state = 'upcoming',
  stateText,
  progress,
  status,
  statusMark,
  reminder,
  href,
  actions,
  focusKey,
}: ProgrammeRowProps) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey });
  const body = (
    <>
      <span className={styles.when}>
        <span className={styles.time}>{time}</span>
        {stateText && <span className={styles.state}>{stateText}</span>}
      </span>
      {channel && (
        <span className={styles.channel}>
          <StationLogo
            name={channel.name}
            src={channel.logoUrl}
            size="sm"
            dimmed={dimsPicture(status ?? statusMark)}
          />
          <span className={styles.channelName}>
            {channel.number !== undefined ? `${channel.number} ${channel.name}` : channel.name}
          </span>
        </span>
      )}
      <span className={styles.text}>
        <span className={styles.title}>{title}</span>
        {subtitle && <span className={styles.subtitle}>{subtitle}</span>}
        {(meta || reminder) && (
          <span className={styles.meta}>
            {meta && <span>{meta}</span>}
            {reminder && (
              <span className={styles.reminder}>
                <Icon name="reminder" size="sm" />
                {reminder}
              </span>
            )}
          </span>
        )}
        {statusMark && <ChannelStatusMark status={statusMark} />}
        {progress && <ProgressBar value={progress.value} label={progress.label} />}
      </span>
      {status && (
        <span className={styles.status}>
          <ChannelStatus status={status} />
        </span>
      )}
    </>
  );
  return (
    <div
      className={styles.row}
      data-state={href === undefined ? 'gap' : state}
      data-channel={channel ? '' : undefined}
    >
      {href !== undefined ? (
        <AppLink ref={ref} href={href} className={styles.main} onFocus={onFocus}>
          {body}
        </AppLink>
      ) : (
        <div className={styles.main}>{body}</div>
      )}
      {actions && <div className={styles.actions}>{actions}</div>}
    </div>
  );
}
