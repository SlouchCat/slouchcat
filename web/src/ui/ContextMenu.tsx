import { useEffect, useRef, type Key, type RefObject } from 'react';
import { Menu as AriaMenu, MenuItem, Popover } from 'react-aria-components';
import type { ActionMenuItem } from './ActionMenu';
import { useDensityPortalProps } from './adminDensity';
import { Icon } from './Icon';
import styles from './ActionMenu.module.css';

interface ContextMenuProps {
  /** The element the menu belongs to (a cell of the guide); the focus returns to it. */
  anchor: RefObject<HTMLElement | null>;
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
  /** Spoken name of the menu («Aktionen für Beispielshow»). */
  label: string;
  items: readonly ActionMenuItem[];
  /** The picked item's id, after the menu closed and the focus is back on the anchor. */
  onAction: (id: string) => void;
}

/**
 * The context menu of an element without a button of its own (concept 28, 14 section 4.1: a cell
 * of the guide, opened by a right click, Shift+F10 or the Menu key): the look and keys of
 * ActionMenu (react-aria Menu; the arrow keys move, Enter picks, Escape closes), placed at the
 * element. Closing gives the focus back to the element.
 */
export function ContextMenu({
  anchor,
  isOpen,
  onOpenChange,
  label,
  items,
  onAction,
}: ContextMenuProps) {
  const density = useDensityPortalProps();
  const frame = useRef<number | null>(null);
  useEffect(
    () => () => {
      if (frame.current !== null) cancelAnimationFrame(frame.current);
    },
    [],
  );
  const close = (picked?: Key) => {
    onOpenChange(false);
    // After react-aria let go of the focus: back to the element, then the page acts.
    frame.current = requestAnimationFrame(() => {
      frame.current = null;
      anchor.current?.focus();
      if (picked !== undefined) onAction(String(picked));
    });
  };
  return (
    <Popover
      className={styles.popover}
      triggerRef={anchor}
      isOpen={isOpen}
      onOpenChange={(open) => {
        if (!open) close();
      }}
      placement="bottom start"
      offset={4}
      {...density}
    >
      <AriaMenu
        className={styles.menu}
        aria-label={label}
        autoFocus="first"
        onAction={(key) => close(key)}
      >
        {items.map((entry) => (
          <MenuItem
            key={entry.id}
            id={entry.id}
            textValue={entry.label}
            isDisabled={entry.disabled}
            className={styles.item}
          >
            {entry.icon && <Icon name={entry.icon} size="sm" />}
            {entry.label}
          </MenuItem>
        ))}
      </AriaMenu>
    </Popover>
  );
}
