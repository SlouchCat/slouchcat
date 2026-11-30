import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, Text } from '@/ui';
import { DisclosureGroup } from '@/ui/aria';
import { LocalNotAllowedRows } from './LocalNotAllowed';
import {
  CHECKS_PER_MINUTE,
  CONFIRM_MINUTES,
  isV6Row,
  MAX_SPAN,
  MAX_TARGETS,
  ownTargetsIn,
  portsText,
  shapeOf,
  waitingRowsByKind,
  widenFor,
  type NetTargetDraft,
  type WaitingRows,
} from './netTargets';
import type { LiveLocalNotAllowed } from './types';
import styles from './Live.module.css';

/**
 * Where the targets are saved: «Speichern» of «Quelle ändern», or, for a new source, «Weiter» and at
 * last «Quelle speichern und Sender übernehmen» (LA-03).
 */
export type TargetsSavedIn = 'form' | 'wizard';

/**
 * What the reader has to do next: enter targets, save the ones of a full form (nothing to revoke
 * then: what waits shows after the save), or make room at the limit of 16 stored targets.
 */
type Phase = 'enter' | 'save' | 'revoke';

interface WaitingTargetsProps {
  rows: readonly LiveLocalNotAllowed[];
  /** What the source has: its stored targets. */
  confirmed: number;
  /** The targets of the form, stored and new. */
  targets: readonly NetTargetDraft[];
  /** The interface of the form; '' for none. */
  listenInterface: string;
  savedIn: TargetsSavedIn;
}

/**
 * What waits for a confirmation, above the adder of «Ziele im Heimnetz»: the networks and ports of
 * the list, how many targets the source has and how many channels still wait, the reader's own
 * targets in those networks with their ports, and the steps of each kind (a device over HTTP, a
 * multicast group, a sender over UDP or RTP). Only networks and ports of the list, never an address
 * and never which smaller networks the channels lie in; the reader's own targets may be named one by
 * one (12 4.5). A UDP entry without a sender has no network.
 */
export function WaitingTargets({
  rows,
  confirmed,
  targets,
  listenInterface,
  savedIn,
}: WaitingTargetsProps) {
  const { t, i18n } = useTranslation();
  const format = new Intl.NumberFormat(intlLocale(i18n.language));
  const entries = rows.reduce((sum, row) => sum + row.entries, 0);
  const unsaved = targets.filter((target) => target.kind === 'new').length;
  const full = targets.length >= MAX_TARGETS;
  const phase: Phase = !full ? 'enter' : unsaved > 0 ? 'save' : 'revoke';
  const kinds = waitingRowsByKind(rows);
  const progress = [
    t('admin.live.netTargets.progress', { confirmed, max: MAX_TARGETS }),
    entries > 0
      ? t('admin.live.notPermitted.waiting', { count: entries, number: format.format(entries) })
      : undefined,
    unsaved > 0 ? t('admin.live.netTargets.unsavedCount', { number: unsaved }) : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));
  const steps = { phase, targets, listenInterface, savedIn };
  return (
    <section className={styles.waiting} aria-labelledby="live-targets-waiting">
      <h3 id="live-targets-waiting" className={styles.sectionTitle}>
        {t('admin.live.netTargets.outsideTitle')}
      </h3>
      <Text>{progress}</Text>
      {phase === 'save' && (
        <Text tone="secondary">
          {t('admin.live.netTargets.limitUnsaved', { max: MAX_TARGETS })}
        </Text>
      )}
      {phase === 'revoke' && entries > 0 && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.netTargets.limitTitle', { max: MAX_TARGETS })}
        >
          {t('admin.live.netTargets.limitBody', { count: entries, number: format.format(entries) })}
        </Notice>
      )}
      {kinds.length === 0 ? (
        <>
          <Text tone="secondary">{t('admin.live.netTargets.noNetwork')}</Text>
          <Steps {...steps} />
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
            <OwnTargets rows={waiting.rows} targets={targets} />
            <Steps waiting={waiting} {...steps} />
            {waiting.kind === 'multicast' && (
              <ManyGroups
                rows={waiting.rows}
                level={kinds.length > 1 ? 5 : 4}
                open={targets.length === 0}
              />
            )}
          </div>
        ))
      )}
    </section>
  );
}

/**
 * The reader's own targets in each network of the rows, counted by their ports: «Deine Ziele in
 * 233.252.0.0/24: 15 mit Port 5510, 1 mit Ports 5510–5520». So the reader sees which port the
 * targets of a network hold when channels wait on another one (12 4.5: own targets may be named).
 */
function OwnTargets({
  rows,
  targets,
}: {
  rows: readonly LiveLocalNotAllowed[];
  targets: readonly NetTargetDraft[];
}) {
  const { t } = useTranslation();
  const networks = [...new Map(rows.map((row) => [row.network, row])).values()];
  const lines = networks.flatMap((row) => {
    const own = ownTargetsIn(row, targets).map(shapeOf);
    if (own.length === 0) return [];
    const byPorts = new Map<string, { count: number; ports: string }>();
    for (const shape of own) {
      const key = `${shape.portFrom}-${shape.portTo}`;
      const was = byPorts.get(key);
      byPorts.set(key, { count: (was?.count ?? 0) + 1, ports: portsText(t, shape) });
    }
    const groups = [...byPorts.values()]
      .map((group) => t('admin.live.netTargets.ownGroup', group))
      .join(t('format.listSeparator'));
    return [
      {
        network: row.network,
        text: t('admin.live.netTargets.own', { network: row.network, groups }),
      },
    ];
  });
  return lines.map((line) => <Text key={line.network}>{line.text}</Text>);
}

/** The steps from a waiting row to a saved target, by the kind of the rows and the phase. */
function Steps({
  waiting,
  phase,
  targets,
  listenInterface,
  savedIn,
}: {
  /** Absent without a network: the text above says where the address and port stand. */
  waiting?: WaitingRows;
  phase: Phase;
  targets: readonly NetTargetDraft[];
  listenInterface: string;
  savedIn: TargetsSavedIn;
}) {
  const { t } = useTranslation();
  const check = t('admin.live.netTargets.check');
  const take = t('admin.live.netTargets.take', { count: 1 });
  const add = t('admin.live.netTargets.add');
  const overUdp = waiting !== undefined && waiting.kind !== 'http';
  const chooseInterface = overUdp && listenInterface === '' && (
    <li>
      {t('admin.live.netTargets.steps.interface', {
        field: t('admin.live.netTargets.interface'),
      })}
    </li>
  );
  const save = (
    <li>
      {savedIn === 'form'
        ? t('admin.live.netTargets.steps.save', { save: t('ui.saveBar.save') })
        : t('admin.live.netTargets.steps.saveWizard', {
            next: t('admin.live.form.next'),
            apply: t('admin.live.form.apply.action'),
            minutes: CONFIRM_MINUTES,
            check,
          })}
    </li>
  );

  // A full form with new targets: saving is the one step; what still waits shows after it.
  if (phase === 'save')
    return (
      <ol className={styles.guide}>
        {chooseInterface}
        {save}
      </ol>
    );

  // The limit is reached: first make room. The adder and its steps come back with a free place.
  if (phase === 'revoke') {
    const ports = new Map((waiting?.rows ?? []).map((row) => [`${row.network} ${row.port}`, row]));
    const widen = [...ports.values()].flatMap((row) => {
      const fit = widenFor(row, targets);
      return fit ? [{ row, fit }] : [];
    });
    return (
      <ol className={styles.guide}>
        {widen.length === 0 ? (
          <li>{t('admin.live.netTargets.steps.revokeFirst', { add })}</li>
        ) : (
          <>
            {widen.map(({ row, fit }) => (
              <li key={`${row.network} ${row.port}`}>
                {fit.kind === 'range'
                  ? t('admin.live.netTargets.steps.widenRange', {
                      count: fit.count,
                      port: row.port,
                      network: row.network,
                      from: fit.from,
                      to: fit.to,
                    })
                  : t('admin.live.netTargets.steps.widenFar', {
                      port: row.port,
                      network: row.network,
                      ports: MAX_SPAN,
                    })}
              </li>
            ))}
            <li>{t('admin.live.netTargets.steps.afterRevoke', { add })}</li>
          </>
        )}
        {chooseInterface}
      </ol>
    );
  }

  return (
    <ol className={styles.guide}>
      {chooseInterface}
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
      {/* In the wizard the last step says until when the targets are to be saved. */}
      {waiting?.kind === 'multicast' && (
        <li>
          {savedIn === 'form'
            ? [
                t('admin.live.netTargets.steps.several'),
                t('admin.live.netTargets.steps.together', { check, minutes: CONFIRM_MINUTES }),
              ].join(' ')
            : t('admin.live.netTargets.steps.several')}
        </li>
      )}
      {save}
    </ol>
  );
}

/**
 * How far the targets of a source reach over multicast groups, only from the size of the shown
 * network: 16 targets of 16 addresses are one /24, with one port or with a range of at most 16
 * adjacent ports in each target (12 4.5). An IPv6 row is a /64, which no number of targets covers.
 * Ten checks a minute (08 8): with more networks, a minute's wait after ten. Folded (Marco's rule
 * «zugeklappt»), open while the source has no target yet.
 */
function ManyGroups({
  rows,
  level,
  open,
}: {
  rows: readonly LiveLocalNotAllowed[];
  /** Below the heading of the section, or of the kind when there are several. */
  level: 4 | 5;
  open: boolean;
}) {
  const { t } = useTranslation();
  const max = MAX_TARGETS;
  return (
    <DisclosureGroup
      title={t('admin.live.netTargets.many.title')}
      level={level}
      defaultExpanded={open}
    >
      <ul className={styles.guide}>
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
    </DisclosureGroup>
  );
}
