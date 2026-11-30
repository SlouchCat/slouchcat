import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, Text } from '@/ui';
import { LocalNotAllowedRows } from './LocalNotAllowed';
import {
  CHECKS_PER_MINUTE,
  CONFIRM_MINUTES,
  isV6Row,
  MAX_SPAN,
  MAX_TARGETS,
  waitingRowsByKind,
  type WaitingRows,
} from './netTargets';
import type { LiveLocalNotAllowed } from './types';
import styles from './Live.module.css';

interface WaitingTargetsProps {
  rows: readonly LiveLocalNotAllowed[];
  /** What the source has: its stored targets. */
  confirmed: number;
  /** New targets of the form, not saved yet. */
  unsaved: number;
  /** The form holds as many targets as a source may have (12 4.5). */
  full: boolean;
  /** The interface of the form; '' for none. */
  listenInterface: string;
}

/**
 * What waits for a confirmation, above the adder of «Ziele im Heimnetz»: the networks and ports of
 * the list, how many targets the source has and how many entries still wait, and the steps of each
 * kind (a device over HTTP, a multicast group, a sender over UDP or RTP). Only networks and ports,
 * never an address and never which smaller networks the entries lie in: the administrator enters
 * the target (12 4.5). A UDP entry without a sender has no network.
 */
export function WaitingTargets({
  rows,
  confirmed,
  unsaved,
  full,
  listenInterface,
}: WaitingTargetsProps) {
  const { t, i18n } = useTranslation();
  const format = new Intl.NumberFormat(intlLocale(i18n.language));
  const entries = rows.reduce((sum, row) => sum + row.entries, 0);
  const kinds = waitingRowsByKind(rows);
  const progress = [
    t('admin.live.netTargets.progress', { confirmed, max: MAX_TARGETS }),
    entries > 0
      ? t('admin.live.notPermitted.waitingEntries', {
          count: entries,
          number: format.format(entries),
        })
      : undefined,
    unsaved > 0 ? t('admin.live.netTargets.unsavedCount', { number: unsaved }) : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));
  return (
    <section className={styles.waiting} aria-labelledby="live-targets-waiting">
      <h3 id="live-targets-waiting" className={styles.sectionTitle}>
        {t('admin.live.netTargets.outsideTitle')}
      </h3>
      <Text>{progress}</Text>
      {full && unsaved > 0 ? (
        <Text tone="secondary">
          {t('admin.live.netTargets.limitUnsaved', { max: MAX_TARGETS })}
        </Text>
      ) : (
        full &&
        entries > 0 && (
          <Notice
            tone="warning"
            live={false}
            title={t('admin.live.netTargets.limitTitle', { max: MAX_TARGETS })}
          >
            {t('admin.live.netTargets.limitBody', {
              count: entries,
              number: format.format(entries),
            })}
          </Notice>
        )
      )}
      {kinds.length === 0 ? (
        <>
          <Text tone="secondary">{t('admin.live.netTargets.noNetwork')}</Text>
          <Steps full={full} listenInterface={listenInterface} />
        </>
      ) : (
        kinds.map((waiting) => (
          <div key={waiting.kind} className={styles.stack}>
            {kinds.length > 1 && (
              <h4 className={styles.sectionTitle}>
                {t(`admin.live.netTargets.kinds.${waiting.kind}`)}
              </h4>
            )}
            <LocalNotAllowedRows rows={waiting.rows} />
            <Steps waiting={waiting} full={full} listenInterface={listenInterface} />
            {waiting.kind === 'multicast' && <ManyGroups rows={waiting.rows} />}
          </div>
        ))
      )}
    </section>
  );
}

/** The steps from a waiting row to a saved target, by the kind of the rows. */
function Steps({
  waiting,
  full,
  listenInterface,
}: {
  /** Absent without a network: the text above says where the address and port stand. */
  waiting?: WaitingRows;
  full: boolean;
  listenInterface: string;
}) {
  const { t } = useTranslation();
  const check = t('admin.live.netTargets.check');
  const take = t('admin.live.netTargets.take', { count: 1 });
  const overUdp = waiting !== undefined && waiting.kind !== 'http';
  return (
    <ol className={styles.guide}>
      {full && (
        <li>
          {t('admin.live.netTargets.steps.revokeFirst', { add: t('admin.live.netTargets.add') })}
        </li>
      )}
      {/* A target holds a network and a range of ports at once (12 4.5): a further port that lies
          next to the ones of a target needs no further place. */}
      {full && waiting !== undefined && (
        <li>{t('admin.live.netTargets.steps.widen', { ports: MAX_SPAN })}</li>
      )}
      {overUdp && listenInterface === '' && (
        <li>
          {t('admin.live.netTargets.steps.interface', {
            field: t('admin.live.netTargets.interface'),
          })}
        </li>
      )}
      {waiting?.kind === 'http' && <li>{t('admin.live.netTargets.steps.device')}</li>}
      {waiting?.kind === 'multicast' && (
        <li>
          {t('admin.live.netTargets.steps.group', {
            wide: t('admin.live.netTargets.toWide'),
            ports: MAX_SPAN,
            prefix: [
              ...(waiting.rows.some((row) => !isV6Row(row)) ? ['/28'] : []),
              ...(waiting.rows.some(isV6Row) ? ['/124'] : []),
            ].join(t('format.listSeparator')),
          })}
        </li>
      )}
      {waiting?.kind === 'udp' && <li>{t('admin.live.netTargets.steps.sender')}</li>}
      {overUdp && <li>{t('admin.live.netTargets.steps.port')}</li>}
      <li>
        {waiting?.kind === 'multicast'
          ? t('admin.live.netTargets.steps.checkWide', { check, take })
          : t('admin.live.netTargets.steps.check', { check, take })}
      </li>
      {waiting?.kind === 'multicast' && (
        <li>{t('admin.live.netTargets.steps.several', { check, minutes: CONFIRM_MINUTES })}</li>
      )}
      <li>{t('admin.live.netTargets.steps.save', { save: t('ui.saveBar.save') })}</li>
    </ol>
  );
}

/**
 * How far the targets of a source reach over multicast groups, only from the size of the shown
 * network: 16 targets of 16 addresses are one /24, with one port or with a range of at most 16
 * adjacent ports in each target (12 4.5). An IPv6 row is a /64, which no number of targets covers.
 * Ten checks a minute (08 8): with more networks, a minute's wait after ten.
 */
function ManyGroups({ rows }: { rows: readonly LiveLocalNotAllowed[] }) {
  const { t } = useTranslation();
  const max = MAX_TARGETS;
  return (
    <>
      <p id="live-targets-many" className={styles.rowTitle}>
        {t('admin.live.netTargets.many.title')}
      </p>
      <ul className={styles.guide} aria-labelledby="live-targets-many">
        {rows.some((row) => !isV6Row(row)) && (
          <>
            <li>{t('admin.live.netTargets.many.size')}</li>
            <li>{t('admin.live.netTargets.many.each')}</li>
            <li>{t('admin.live.netTargets.many.limit', { max })}</li>
            <li>{t('admin.live.netTargets.many.ports', { max, ports: MAX_SPAN })}</li>
          </>
        )}
        {rows.some(isV6Row) && <li>{t('admin.live.netTargets.many.v6', { max })}</li>}
        <li>
          {t('admin.live.netTargets.many.rate', {
            check: t('admin.live.netTargets.check'),
            max: CHECKS_PER_MINUTE,
          })}
        </li>
      </ul>
    </>
  );
}
