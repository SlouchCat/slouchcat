import { useState } from 'react';
import type { LiveEntryRef } from '../../queries';
import { tileLogoUrl } from '../queries';
import styles from './Lists.module.css';

interface LogoPlateProps {
  /** The channel; its logo comes from the server only, and only once the plate is near the view. */
  channel?: { ref: LiveEntryRef; hasLogo: boolean };
  name: string;
  size?: 'xs' | 'sm' | 'lg';
}

/**
 * The logo of a TV channel on a light plate (concept 34, 4.2): most channel logos are dark and
 * wide, so the square of the radio stations (StationLogo) would not carry them. Without a logo the
 * plate shows the name. Decorative: the control around it names the channel.
 */
export function LogoPlate({ channel, name, size = 'sm' }: LogoPlateProps) {
  const [failed, setFailed] = useState<string | null>(null);
  const src = channel?.hasLogo ? tileLogoUrl(channel.ref) : null;
  return (
    <span className={`${styles.plate} ${styles[size]}`} aria-hidden="true">
      {src !== null && src !== failed ? (
        <img
          src={src}
          alt=""
          loading="lazy"
          decoding="async"
          draggable={false}
          onError={() => setFailed(src)}
        />
      ) : (
        <span className={styles.plateName}>{name}</span>
      )}
    </span>
  );
}
