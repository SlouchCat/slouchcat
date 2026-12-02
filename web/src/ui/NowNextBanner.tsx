import type { ReactNode } from 'react';
import { ChannelStatus, dimsPicture, type ChannelStatusInfo } from './ChannelStatus';
import { StationLogo } from './StationLogo';
import styles from './NowNextBanner.module.css';

// The info banner of the live player (concept 28, 14 sections 4.10 and 6.6): number, logo and
// name of the channel, then what runs now and next. It shows for 5 s after every switch and on
// the key I, also before the picture is there (4.11). Without programme data (stage 1a: always)
// it says so, and the channel plays anyway. Small signs about the reception («Ersatzquelle»,
// stage 3) follow the name.

interface NowNextBannerProps {
  number?: number;
  name: string;
  logoUrl?: string;
  /** The programme lines, or one line «Keine Programmdaten» without programme data. */
  lines: readonly { label?: string; text: string }[];
  /** Why the channel does not play, as far as a list says it; after the programme. */
  status?: ChannelStatusInfo;
  /** Notes about the channel («Dieser Sender hat keinen Ton.»). */
  notes?: readonly string[];
  /** Signs after the name, `Chip`s («Ersatzquelle» while a fallback source plays, LS-07). */
  badges?: ReactNode;
  /**
   * The logo greyed without the status line: the error view of the player says the state of a
   * channel whose sources are off in its own sentence. Without it, `status` decides.
   */
  dimmed?: boolean;
}

export function NowNextBanner({
  number,
  name,
  logoUrl,
  lines,
  status,
  notes = [],
  badges,
  dimmed = dimsPicture(status),
}: NowNextBannerProps) {
  return (
    <div className={styles.banner}>
      <div className={styles.head}>
        <StationLogo name={name} src={logoUrl} size="sm" dimmed={dimmed} />
        {number !== undefined && <span className={styles.number}>{number}</span>}
        <span className={styles.name}>{name}</span>
        {badges && <span className={styles.badges}>{badges}</span>}
      </div>
      {lines.map((line) => (
        <p key={`${line.label ?? ''}${line.text}`} className={styles.line}>
          {line.label && <span className={styles.label}>{line.label}</span>}
          <span>{line.text}</span>
        </p>
      ))}
      {status && <ChannelStatus status={status} />}
      {notes.map((note) => (
        <p key={note} className={styles.note}>
          {note}
        </p>
      ))}
    </div>
  );
}
