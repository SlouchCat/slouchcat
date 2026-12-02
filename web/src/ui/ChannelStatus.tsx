import { useTranslation } from 'react-i18next';
import { Icon } from './Icon';
import { StatusDot } from './StatusDot';
import { VisuallyHidden } from './VisuallyHidden';
import styles from './ChannelStatus.module.css';

/**
 * Why a channel does not play, in words. `disturbed` is an outage: the warning dot and colour.
 * `notPermitted` is a missing confirmation, not an outage (contract 1.50.0): a lock without the
 * warning colour. `sourceOff` (contract 1.54.0): every source of the channel is switched off; as
 * `notPermitted`, with the sign of a switch instead of the lock, and its pictures dimmed.
 */
export interface ChannelStatusInfo {
  kind: 'disturbed' | 'notPermitted' | 'sourceOff';
  /** The word («Gestört», «Noch nicht freigegeben», «Ausgeschaltet»). */
  label: string;
  /** What it means («Gerade nicht erreichbar»). */
  text: string;
}

/**
 * Nobody can watch the channel (not allowed or switched off): nothing «läuft» on it, no progress,
 * no «LIVE» (14 sections 16 and 18).
 */
export const blocksPlay = (status: ChannelStatusInfo | undefined) =>
  status?.kind === 'notPermitted' || status?.kind === 'sourceOff';

/** Its pictures (logo, programme picture) are dimmed: every source of the channel is off. */
export const dimsPicture = (status: ChannelStatusInfo | undefined) => status?.kind === 'sourceOff';

const SIGNS = {
  disturbed: <StatusDot state="warning" />,
  notPermitted: <Icon name="lock" size="sm" />,
  sourceOff: <Icon name="power" size="sm" />,
} satisfies Record<ChannelStatusInfo['kind'], unknown>;

function Sign({ kind }: Pick<ChannelStatusInfo, 'kind'>) {
  return <span className={styles.sign}>{SIGNS[kind]}</span>;
}

/** Only the sign and the word, at most two lines; what it means is spoken (the guide's column). */
export function ChannelStatusMark({ status }: { status: ChannelStatusInfo }) {
  return (
    <span className={`${styles.status} ${styles.mark}`} data-kind={status.kind}>
      <Sign kind={status.kind} />
      <span className={styles.label}>{status.label}</span>
      <VisuallyHidden>{`. ${status.text}`}</VisuallyHidden>
    </span>
  );
}

/** The line of a channel's row or tile with its status, in place of the caption (14 section 3.2). */
export function ChannelStatus({ status }: { status: ChannelStatusInfo }) {
  const { t } = useTranslation();
  return (
    <span className={styles.status} data-kind={status.kind}>
      <Sign kind={status.kind} />
      <span className={styles.label}>{status.label}</span>
      {/* The dot stays with the word before it: no line starts with it. */}
      {t('format.separator').replace(/^ /, '\u00a0')}
      <span>{status.text}</span>
    </span>
  );
}
