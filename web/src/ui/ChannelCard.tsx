import { useId } from 'react';
import { AppLink } from './AppLink';
import { Icon } from './Icon';
import { useSpatialItem } from './spatial';
import { StationLogo } from './StationLogo';
import { StatusDot } from './StatusDot';
import styles from './ChannelCard.module.css';

// A channel of live TV as a tile (concept 28, 14 section 6.2, the landscape form of StationTile):
// its logo on a 16:9 surface with the number in the corner, the name and a line under it, the
// heart of «Meine Sender» over the picture. A press opens the player with the channel.

interface ChannelCardProps {
  number?: number;
  name: string;
  logoUrl?: string;
  /** The line under the name («Keine Programmdaten»; the programme from stage 2). */
  caption?: string;
  /**
   * The server reports the channel disturbed: the word «Gestört» with its sign and the text
   * «Gerade nicht erreichbar» (14 section 3.2) take the place of the caption.
   */
  disturbed?: { label: string; text: string };
  /** The accessible name of the tile: what a press does («2 SRF zwei einschalten»). */
  watchLabel: string;
  href: string;
  favorite?: { pressed: boolean; label: string; onPress: () => void };
  focusKey?: string;
}

function FavoriteButton({
  pressed,
  label,
  onPress,
  focusKey,
}: {
  pressed: boolean;
  label: string;
  onPress: () => void;
  focusKey?: string;
}) {
  const { ref, onFocus } = useSpatialItem<HTMLButtonElement>({ focusKey });
  return (
    <button
      ref={ref}
      type="button"
      className={styles.favorite}
      aria-label={label}
      aria-pressed={pressed}
      title={label}
      onFocus={onFocus}
      onClick={onPress}
    >
      <Icon name="heart" size="sm" />
    </button>
  );
}

export function ChannelCard({
  number,
  name,
  logoUrl,
  caption,
  disturbed,
  watchLabel,
  href,
  favorite,
  focusKey,
}: ChannelCardProps) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey });
  // The name says what a press does; the line under it (the state, «Gestört») describes it.
  const lineId = useId();
  const line = disturbed ? (
    <span id={lineId} className={styles.disturbed}>
      <StatusDot state="warning" />
      <span className={styles.badge}>{disturbed.label}</span>
      <span>{disturbed.text}</span>
    </span>
  ) : caption ? (
    <span id={lineId} className={styles.caption}>
      {caption}
    </span>
  ) : null;
  return (
    <div className={styles.card}>
      <AppLink
        ref={ref}
        href={href}
        className={styles.main}
        aria-label={watchLabel}
        aria-describedby={line ? lineId : undefined}
        onFocus={onFocus}
      >
        <span className={styles.picture}>
          <span className={styles.logo}>
            <StationLogo name={name} src={logoUrl} size="fill" />
          </span>
          {number !== undefined && (
            <span className={styles.number} aria-hidden="true">
              {number}
            </span>
          )}
        </span>
        <span className={styles.name}>{name}</span>
        {line}
      </AppLink>
      {favorite && (
        <FavoriteButton {...favorite} focusKey={focusKey ? `${focusKey}-favorite` : undefined} />
      )}
    </div>
  );
}
