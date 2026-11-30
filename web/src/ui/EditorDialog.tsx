import { useState, type ReactNode } from 'react';
import { Dialog, Heading, Modal, ModalOverlay } from 'react-aria-components';
import { useDensityPortalProps } from './adminDensity';
import { AriaButton } from './AriaButton';
import styles from './EditorDialog.module.css';

interface EditorDialogProps {
  /** Escape and «Schliessen» call it; the holder unmounts the dialog. */
  onClose: () => void;
  /** The heading of the dialog (the title being edited). */
  title: string;
  /** The line under the heading: kind, library. */
  subtitle?: ReactNode;
  /** The small picture before the heading (a poster or a still), decorative. */
  imageUrl?: string;
  /**
   * Shape of that picture; `square` for the cover of an audiobook; `none` for an editor of
   * something without a picture (a channel group): the head has no picture place at all.
   */
  imageShape?: 'portrait' | 'landscape' | 'square' | 'none';
  /**
   * What the picture place shows without a picture or when it does not load (a channel's
   * initials), never the browser's sign of a broken image.
   */
  imageFallback?: ReactNode;
  /** A link next to the heading («In der Verwaltung öffnen»). */
  link?: ReactNode;
  closeLabel: string;
  /** The body; it scrolls inside the dialog (tabs and their panels). */
  children: ReactNode;
}

/**
 * A large modal editor over a page (react-aria; the metadata editor of concept 15 7.4): up to
 * 1100 px wide, as high as its content up to 90 % of the window with its own scroll beyond that,
 * the whole screen on phones. The head carries a picture, the heading, a line and a link, and
 * «Schliessen». Focus moves into the dialog and stays there; Escape or «Schliessen» calls onClose
 * (the holder may ask first) and, once the dialog goes, the focus returns to the button that
 * opened it. A click outside does not close it, so a half-done edit is not lost by accident.
 */
export function EditorDialog({
  onClose,
  title,
  subtitle,
  imageUrl,
  imageShape = 'portrait',
  imageFallback,
  link,
  closeLabel,
  children,
}: EditorDialogProps) {
  const density = useDensityPortalProps();
  const [failed, setFailed] = useState<string | undefined>(undefined);
  const shown = imageUrl !== undefined && imageUrl !== failed ? imageUrl : undefined;
  return (
    <ModalOverlay
      className={styles.overlay}
      {...density}
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <Modal className={styles.modal}>
        <Dialog className={styles.dialog}>
          <div className={styles.head}>
            {imageShape !== 'none' && (
              <span className={styles.thumb} data-shape={imageShape} aria-hidden="true">
                {shown ? (
                  <img
                    src={shown}
                    alt=""
                    referrerPolicy="no-referrer"
                    onError={() => setFailed(shown)}
                  />
                ) : (
                  imageFallback
                )}
              </span>
            )}
            <div className={styles.heading}>
              <Heading slot="title" className={styles.title}>
                {title}
              </Heading>
              {subtitle && <p className={styles.subtitle}>{subtitle}</p>}
              {link}
            </div>
            <AriaButton
              variant="ghost"
              icon="close"
              iconOnly
              aria-label={closeLabel}
              onPress={onClose}
            />
          </div>
          <div className={styles.body}>{children}</div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}
