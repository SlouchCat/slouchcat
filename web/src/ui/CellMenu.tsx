import { useId, useMemo, type KeyboardEvent, type ReactNode } from 'react';
import { Dialog, Menu as AriaMenu, MenuItem, Popover, Text } from 'react-aria-components';
import { useDensityPortalProps } from './adminDensity';
import { Icon, type IconName } from './Icon';
import styles from './CellMenu.module.css';

export interface CellMenuItem {
  id: string;
  label: string;
  /** One sentence below the label (what the action does, the state it acts on). */
  description?: string;
  icon?: IconName;
  /** Destructive: in the danger colour. */
  danger?: boolean;
}

interface CellMenuProps {
  /** The element the menu stands at (a cell of a grid); the focus returns to it on closing. */
  anchor: Element;
  /** The name of the menu: «Auswahl: <title>». */
  label: string;
  /** What the menu acts on, above the items (title, time, marks); not focusable. */
  head?: ReactNode;
  /** The first item is the default: it has the focus when the menu opens. */
  items: readonly CellMenuItem[];
  /**
   * Gets the picked item's id after the menu closed and the focus is back on the anchor, so a
   * dialog opened here returns the focus to the anchor as well.
   */
  onAction: (id: string) => void;
  /** Escape, Tab, a press outside or a pick: the menu closes. */
  onClose: () => void;
}

/**
 * A choice at an element that has no button of its own (N-4 of concept 32; the cell of the
 * programme guide, E-M1): a menu (react-aria) that opens at `anchor`, the first item focused.
 * The arrow keys move, Enter picks, Escape and Tab close it; the focus returns to the anchor. The
 * keys pressed in it stay in it: they reach neither the page nor the grid behind it (the guide
 * closes on Escape, Backspace and `g`). Unlike ActionMenu it brings no trigger; the page opens it
 * on Enter or a click of the anchor and renders it only while it is open.
 */
export function CellMenu({ anchor, label, head, items, onAction, onClose }: CellMenuProps) {
  const density = useDensityPortalProps();
  const triggerRef = useMemo(() => ({ current: anchor }), [anchor]);
  const headId = useId();

  /**
   * Closes the menu; once it is gone the focus is on the anchor (the popover gives it back on its
   * own, this makes sure of it) and then `after` runs: the page's reaction to a pick (a dialog
   * that remembers the focused element) comes after the focus is back.
   */
  const close = (after?: () => void) => {
    onClose();
    // Runs after the menu is gone (the page unmounts it on onClose), so it is not cancelled then.
    requestAnimationFrame(() => {
      if (anchor instanceof HTMLElement && anchor.isConnected)
        anchor.focus({ preventScroll: true });
      after?.();
    });
  };
  const pick = (id: string) => close(() => onAction(id));
  // Keys stay in the menu: Escape goes on to the popover, which closes it and stops it there;
  // Tab closes it (no trap; the next Tab leaves from the anchor); every other key ends here.
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Escape') return;
    event.stopPropagation();
    if (event.key === 'Tab') {
      event.preventDefault();
      close();
    }
  };

  return (
    <Popover
      isOpen
      onOpenChange={(open) => {
        if (!open) close();
      }}
      triggerRef={triggerRef}
      placement="bottom start"
      offset={4}
      className={styles.popover}
      {...density}
    >
      <Dialog aria-label={label} className={styles.dialog}>
        {/* eslint-disable-next-line jsx-a11y/no-static-element-interactions -- it only keeps the keys of the menu inside it */}
        <div onKeyDown={onKeyDown}>
          {head && (
            <div id={headId} className={styles.head}>
              {head}
            </div>
          )}
          <AriaMenu
            aria-label={label}
            aria-describedby={head ? headId : undefined}
            className={styles.menu}
            autoFocus="first"
            onAction={(key) => pick(String(key))}
          >
            {items.map((item) => (
              <MenuItem
                key={item.id}
                id={item.id}
                textValue={item.label}
                className={`${styles.item} ${item.danger ? styles.danger : ''}`}
              >
                {item.icon && (
                  <span className={styles.icon}>
                    <Icon name={item.icon} size="sm" />
                  </span>
                )}
                <span className={styles.text}>
                  <Text slot="label" className={styles.label}>
                    {item.label}
                  </Text>
                  {item.description && (
                    <Text slot="description" className={styles.description}>
                      {item.description}
                    </Text>
                  )}
                </span>
              </MenuItem>
            ))}
          </AriaMenu>
        </div>
      </Dialog>
    </Popover>
  );
}
