import type { ReactNode } from 'react';
import { AppLink } from './AppLink';
import { Icon } from './Icon';
import { ProgressBar } from './ProgressBar';
import { useSpatialItem } from './spatial';
import { StationLogo } from './StationLogo';
import { StatusDot } from './StatusDot';
import { VisuallyHidden } from './VisuallyHidden';
import styles from './ChannelRow.module.css';

// A channel of live TV in a list (concept 28, 14 section 6.1): number, logo, name and a line about
// the channel, its state and the heart of «Meine Sender». A press tunes the channel: a link to the
// player in the channel lists, a button in the player's own channel list. The programme columns
// (now and next) come with the programme guide (stage 2); until then `caption` says «Keine
// Programmdaten». The row's button is named by its visible text (number, name, line) with the
// action as hidden text after the name (WCAG 2.5.3, label in name).

interface ChannelRowProps {
  /** The channel number; absent for a channel without one. */
  number?: number;
  name: string;
  /** URL of the logo; without one the initials show. */
  logoUrl?: string;
  /** The line under the name («Keine Programmdaten» until the programme guide, stage 2). */
  caption?: string;
  /**
   * The server reports the channel disturbed: it stays visible and can be tuned (LS-02); the word
   * «Gestört» with its sign and «Gerade nicht erreichbar» take the place of the caption.
   */
  disturbed?: { label: string; text: string };
  /** The progress of the programme running now (stage 2), 0 … 100, with its spoken text. */
  progress?: { value: number; label: string };
  /** The channel plays in the player (the player's channel list). */
  current?: { label: string };
  /** What a press does («Einschalten»), for screen readers only, after the name. */
  actionLabel: string;
  /** A link to the player (the channel lists) … */
  href?: string;
  /** … or a button (the player's channel list). */
  onWatch?: () => void;
  favorite?: { pressed: boolean; label: string; onPress: () => void };
  /** `full` in the channel lists, `compact` in the player's channel list and on narrow screens. */
  variant?: 'full' | 'compact';
  focusKey?: string;
}

interface WatchProps {
  focusKey?: string;
  children: ReactNode;
}

function WatchLink({ href, focusKey, children }: WatchProps & { href: string }) {
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({ focusKey });
  return (
    <AppLink ref={ref} href={href} className={styles.main} onFocus={onFocus}>
      {children}
    </AppLink>
  );
}

function WatchButton({
  current,
  onPress,
  focusKey,
  children,
}: WatchProps & { current: boolean; onPress?: () => void }) {
  const { ref, onFocus } = useSpatialItem<HTMLButtonElement>({ focusKey });
  return (
    <button
      ref={ref}
      type="button"
      className={styles.main}
      aria-current={current ? 'true' : undefined}
      onFocus={onFocus}
      onClick={onPress}
    >
      {children}
    </button>
  );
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

export function ChannelRow({
  number,
  name,
  logoUrl,
  caption,
  disturbed,
  progress,
  current,
  actionLabel,
  href,
  onWatch,
  favorite,
  variant = 'full',
  focusKey,
}: ChannelRowProps) {
  const body = (
    <>
      <span className={styles.number}>{number ?? ''}</span>
      <StationLogo name={name} src={logoUrl} size="sm" />
      <span className={styles.text}>
        <span className={styles.name}>{name}</span>
        <VisuallyHidden>{` ${actionLabel} `}</VisuallyHidden>
        {disturbed ? (
          <span className={styles.disturbed}>
            <StatusDot state="warning" />
            <span className={styles.badge}>{disturbed.label}</span>
            <span>{disturbed.text}</span>
          </span>
        ) : (
          caption && <span className={styles.caption}>{caption}</span>
        )}
        {progress && !disturbed && <ProgressBar value={progress.value} label={progress.label} />}
      </span>
      {current && (
        <span className={styles.current}>
          <Icon name="volume" size="sm" />
          {current.label}
        </span>
      )}
    </>
  );
  return (
    <div
      className={styles.row}
      data-variant={variant}
      data-current={current ? '' : undefined}
      data-disturbed={disturbed ? '' : undefined}
    >
      {href !== undefined ? (
        <WatchLink href={href} focusKey={focusKey}>
          {body}
        </WatchLink>
      ) : (
        <WatchButton current={current !== undefined} onPress={onWatch} focusKey={focusKey}>
          {body}
        </WatchButton>
      )}
      {favorite && (
        <FavoriteButton {...favorite} focusKey={focusKey ? `${focusKey}-favorite` : undefined} />
      )}
    </div>
  );
}
