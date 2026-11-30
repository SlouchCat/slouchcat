import { Icon } from './Icon';
import { StatusDot } from './StatusDot';
import styles from './ChannelStatus.module.css';

/**
 * Why a channel does not play, in words. `disturbed` is an outage: the warning dot and colour.
 * `notPermitted` is a missing confirmation, not an outage (contract 1.50.0): a lock without the
 * warning colour.
 */
export interface ChannelStatusInfo {
  kind: 'disturbed' | 'notPermitted';
  /** The word («Gestört», «Nicht freigegeben»). */
  label: string;
  /** What it means («Gerade nicht erreichbar»). */
  text: string;
}

/** The line of a channel's row or tile with its status, in place of the caption (14 section 3.2). */
export function ChannelStatus({ status }: { status: ChannelStatusInfo }) {
  return (
    <span className={styles.status} data-kind={status.kind}>
      {status.kind === 'disturbed' ? <StatusDot state="warning" /> : <Icon name="lock" size="sm" />}
      <span className={styles.label}>{status.label}</span>
      <span>{status.text}</span>
    </span>
  );
}
