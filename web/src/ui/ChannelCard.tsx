import { AppLink } from './AppLink';
import { Icon } from './Icon';
import { ProgressBar } from './ProgressBar';
import { useSpatialItem } from './spatial';
import { StationLogo } from './StationLogo';
import { StatusDot } from './StatusDot';
import { VisuallyHidden } from './VisuallyHidden';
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
  /** The progress of the programme running now (stage 2), 0 … 100, with its spoken text. */
  progress?: { value: number; label: string };
  /**
   * What a press does («Einschalten»), for screen readers only. The tile's name is its visible
   * text (number, name, line) with this word after the name, so the name holds what shows (WCAG
   * 2.5.3, label in name).
   */
  actionLabel: string;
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
  progress,
  actionLabel,
  href,
  favorite,
  focusKey,
}: ChannelCardProps) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey });
  const line = disturbed ? (
    <span className={styles.disturbed}>
      <StatusDot state="warning" />
      <span className={styles.badge}>{disturbed.label}</span>
      <span>{disturbed.text}</span>
    </span>
  ) : caption ? (
    <span className={styles.caption}>{caption}</span>
  ) : null;
  return (
    <div className={styles.card}>
      <AppLink ref={ref} href={href} className={styles.main} onFocus={onFocus}>
        <span className={styles.picture}>
          <span className={styles.logo}>
            <StationLogo name={name} src={logoUrl} size="fill" />
          </span>
          {number !== undefined && <span className={styles.number}>{number}</span>}
        </span>
        <span className={styles.name}>{name}</span>
        <VisuallyHidden>{` ${actionLabel} `}</VisuallyHidden>
        {line}
        {progress && !disturbed && <ProgressBar value={progress.value} label={progress.label} />}
      </AppLink>
      {favorite && (
        <FavoriteButton {...favorite} focusKey={focusKey ? `${focusKey}-favorite` : undefined} />
      )}
    </div>
  );
}
