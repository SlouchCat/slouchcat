import { useLayoutEffect, useRef, type KeyboardEvent, type ReactNode } from 'react';
import { Button } from './Button';
import { ChannelRow } from './ChannelRow';
import type { ChannelStatusInfo } from './ChannelStatus';
import styles from './ChannelZapList.module.css';

// The channel list over the picture of the live player (concept 28, 14 sections 4.8 and 6.4):
// a column on the left over a scrim, the picture plays on behind it (one playback, no second
// player). It opens on the channel that plays; ↑/↓ move, Home/End jump, a typed letter jumps to
// the first channel with that name, Enter tunes and closes, Esc closes (the player puts the focus
// back on its button). Above the channels the choice of the list the player zaps through. Below
// 768 px it covers the whole picture and has a close button, for a touch screen without Esc.

export interface ZapChannel {
  id: number;
  number?: number;
  name: string;
  logoUrl?: string;
  caption?: string;
  /** Why the channel does not play («Gestört», «Noch nicht freigegeben»). */
  status?: ChannelStatusInfo;
  /** What a press does («Einschalten»), for screen readers only. */
  actionLabel: string;
}

interface ChannelZapListProps {
  /** Spoken name of the column («Senderliste»). */
  label: string;
  /** The heading over the rows («Senderliste»). */
  title: string;
  /** Name of the close button, shown below 768 px («Schliessen»). */
  closeLabel: string;
  /** The choice of the list (a select), above the rows. */
  listChoice?: ReactNode;
  channels: readonly ZapChannel[];
  currentId?: number;
  /** «Läuft gerade» on the current row; absent when the chosen channel does not play (an error). */
  currentLabel?: string;
  /** Shown when the list has no channels. */
  emptyText: string;
  onChoose: (id: number) => void;
  onClose: () => void;
}

const ROW = '[data-zap]';

export function ChannelZapList({
  label,
  title,
  closeLabel,
  listChoice,
  channels,
  currentId,
  currentLabel,
  emptyText,
  onChoose,
  onClose,
}: ChannelZapListProps) {
  const listRef = useRef<HTMLUListElement>(null);

  // Opens on the channel that plays (or the first one).
  useLayoutEffect(() => {
    const list = listRef.current;
    if (!list) return;
    const current = list.querySelector<HTMLElement>(`${ROW}[data-current] button`);
    const first = list.querySelector<HTMLElement>(`${ROW} button`);
    (current ?? first)?.focus({ preventScroll: false });
    // Only when the column opens; later the viewer moves the focus.
  }, []);

  const rows = () => [...(listRef.current?.querySelectorAll<HTMLElement>(`${ROW} button`) ?? [])];

  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      onClose();
      return;
    }
    const target = event.target as HTMLElement;
    if (!target.closest(ROW)) return;
    const all = rows();
    const at = all.indexOf(target);
    let next: HTMLElement | undefined;
    if (event.key === 'ArrowDown') next = all[Math.min(all.length - 1, at + 1)];
    else if (event.key === 'ArrowUp') next = all[Math.max(0, at - 1)];
    else if (event.key === 'Home') next = all[0];
    else if (event.key === 'End') next = all[all.length - 1];
    else if (
      event.key.length === 1 &&
      /\p{L}/u.test(event.key) &&
      !event.ctrlKey &&
      !event.metaKey
    ) {
      const letter = event.key.toLocaleLowerCase();
      const index = channels.findIndex((channel) =>
        channel.name.toLocaleLowerCase().startsWith(letter),
      );
      next = index >= 0 ? all[index] : undefined;
    } else {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    next?.focus();
  };

  return (
    // The keys belong to the rows' buttons inside; the column only routes them.
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
    <section className={styles.column} aria-label={label} onKeyDown={onKeyDown}>
      <div className={styles.head}>
        <div className={styles.titleLine}>
          <h2 className={styles.title}>{title}</h2>
          <span className={styles.close}>
            <Button
              variant="ghost"
              icon="close"
              iconOnly
              aria-label={closeLabel}
              onPress={onClose}
            />
          </span>
        </div>
        {listChoice}
      </div>
      {channels.length === 0 ? (
        <p className={styles.empty}>{emptyText}</p>
      ) : (
        <ul ref={listRef} className={styles.list}>
          {channels.map((channel) => (
            <li
              key={channel.id}
              data-zap=""
              data-current={channel.id === currentId ? '' : undefined}
            >
              <ChannelRow
                number={channel.number}
                name={channel.name}
                logoUrl={channel.logoUrl}
                caption={channel.caption}
                status={channel.status}
                actionLabel={channel.actionLabel}
                current={channel.id === currentId ? { label: currentLabel } : undefined}
                onWatch={() => onChoose(channel.id)}
                variant="compact"
              />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
