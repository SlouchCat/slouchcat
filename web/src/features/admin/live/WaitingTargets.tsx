import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, Text } from '@/ui';
import { DisclosureGroup } from '@/ui/aria';
import { LocalNotAllowedRows } from './LocalNotAllowed';
import {
  CHECKS_PER_MINUTE,
  draftsOfTargets,
  CONFIRM_MINUTES,
  isV6Row,
  MAX_SPAN,
  MAX_TARGETS,
  ownTargetsIn,
  portsText,
  shapeOf,
  waitingRowsByKind,
  waitingSuggestion,
  portAdvice,
  type NetTargetDraft,
  type WaitingRows,
} from './netTargets';
import type { LiveLocalNotAllowed, LiveNetTarget } from './types';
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
  /**
   * The targets the source has saved, which the server counted the waiting channels against;
   * absent for a new source, whose preview counted against the targets of the form.
   */
  stored?: readonly LiveNetTarget[] | undefined;
  /**
   * «Diese Ziele freigeben» of a stored source whose targets the form did not change: the dialog
   * «Vorschlag» of the server (ninth addendum to question 37). Absent in the wizard.
   */
  proposal?: ReactNode;
  /**
   * The source is stored and its targets in the form unchanged: «Diese Ziele freigeben» (here or in
   * the notice above) shows the proposal of the server, and «Viele Gruppen» says so.
   */
  proposalOffered?: boolean;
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
  stored,
  proposal,
  proposalOffered = proposal !== undefined,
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
  // The range the adder holds for the one waiting row, when own targets of its network lack the port.
  const range = waitingSuggestion(rows, targets)?.range;
  const storedDrafts = stored ? draftsOfTargets(stored) : undefined;
  const steps = { phase, targets, listenInterface, savedIn, range, stored: storedDrafts };
  return (
    <section className={styles.waiting} aria-labelledby="live-targets-waiting">
      <h3 id="live-targets-waiting" className={styles.sectionTitle}>
        {t('admin.live.netTargets.outsideTitle')}
      </h3>
      <Text>{progress}</Text>
      {proposal && kinds.length > 0 && <span className={styles.actions}>{proposal}</span>}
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
                level={kinds.length > 1 ? 5 : 4}
                open={targets.length === 0}
                proposed={proposalOffered}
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
 * 233.252.0.16/28: 1 mit Port 5510». So the reader sees which port the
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
  range,
  stored,
}: {
  /** Absent without a network: the text above says where the address and port stand. */
  waiting?: WaitingRows;
  phase: Phase;
  targets: readonly NetTargetDraft[];
  listenInterface: string;
  savedIn: TargetsSavedIn;
  /** The range in the port field of the adder (`waitingSuggestion`). */
  range?: { from: number; to: number } | undefined;
  /** The saved targets the waiting channels were counted against (`portAdvice`). */
  stored?: readonly NetTargetDraft[] | undefined;
}) {
  const { t } = useTranslation();
  const check = t('admin.live.netTargets.check');
  const take = t('admin.live.netTargets.takeSingle');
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

  const advice = portAdviceItems(t, waiting?.rows ?? [], targets, stored, phase === 'revoke');

  // The limit is reached: first make room. The adder and its steps come back with a free place.
  if (phase === 'revoke')
    return (
      <ol className={styles.guide}>
        {advice.items}
        {/* A row with no range to widen to needs a free place; else the range is the way. */}
        {advice.needsRoom ? (
          <li>{t('admin.live.netTargets.steps.revokeFirst', { add })}</li>
        ) : (
          <li>{t('admin.live.netTargets.steps.afterRevoke', { add })}</li>
        )}
        {chooseInterface}
      </ol>
    );

  return (
    <ol className={styles.guide}>
      {chooseInterface}
      {advice.items}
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
      {overUdp && (
        <li>
          {range && waiting.rows.length === 1
            ? t('admin.live.netTargets.steps.portRange', {
                from: range.from,
                to: range.to,
                port: waiting.rows[0]?.port,
              })
            : t('admin.live.netTargets.steps.port')}
        </li>
      )}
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
 * When own targets of a waiting network lack the waiting port (12 4.5): per group of them with the
 * same ports, the range that would hold both, or that none of 16 ports does; whether the channels
 * may lie outside the own targets (only when those do not take the whole network, then «im Zweifel
 * alle» would be wrong); once, that a range allows the ports in between and that revoking ends
 * running receptions (15 LA-03). `needsRoom`: some waiting row has no range to widen to (it waits
 * on a port the own targets have, or on one too far away), so at the limit only a target the
 * reader does not need makes room.
 */
function portAdviceItems(
  t: TFunction,
  rows: readonly LiveLocalNotAllowed[],
  targets: readonly NetTargetDraft[],
  stored: readonly NetTargetDraft[] | undefined,
  atLimit: boolean,
): { items: ReactNode[]; needsRoom: boolean } {
  const distinct = [...new Map(rows.map((row) => [`${row.network} ${row.port}`, row])).values()];
  const advised = distinct.map((row) => ({ row, advice: portAdvice(row, targets, stored) }));
  const ranged = (advice: ReturnType<typeof portAdvice>) =>
    advice?.groups.some((group) => group.range) ?? false;
  const needsRoom = advised.some(({ advice }) => !ranged(advice));
  const items = advised.flatMap(({ row, advice }) => {
    if (!advice) return [];
    const key = `${row.network} ${row.port}`;
    const values = { port: row.port, network: row.network };
    return [
      ...advice.groups.map((group) => ({
        key: `${key} ${group.portFrom}-${group.portTo}`,
        text: group.range
          ? t('admin.live.netTargets.steps.widenGroup', {
              ...values,
              count: group.count,
              ports: portsText(t, group),
              from: group.range.from,
              to: group.range.to,
            })
          : t('admin.live.netTargets.steps.widenFar', {
              ...values,
              count: group.count,
              ports: portsText(t, group),
              span: MAX_SPAN,
            }),
      })),
      // «All of them» only with a range to enter them again with; without, making room is the way.
      advice.covered
        ? ranged(advice) && advice.lacking > 1
          ? {
              key: `${key} which`,
              text: t('admin.live.netTargets.steps.whichUnknown', {
                ...values,
                count: advice.lacking,
              }),
            }
          : undefined
        : {
            key: `${key} outside`,
            text: [
              t('admin.live.netTargets.steps.outside', values),
              // With «Entziehe … ein Ziel, das du nicht brauchst» below, said there once.
              ...(atLimit && !needsRoom
                ? [
                    t('admin.live.netTargets.steps.roomAtLimit', {
                      prefix: isV6Row(row) ? '/124' : '/28',
                    }),
                  ]
                : []),
            ].join(' '),
          },
    ].filter((item) => item !== undefined);
  });
  if (advised.some(({ advice }) => ranged(advice)))
    items.push({ key: 'note', text: t('admin.live.netTargets.steps.rangeNote') });
  return { items: items.map((item) => <li key={item.key}>{item.text}</li>), needsRoom };
}

/**
 * How far the targets of a source reach over multicast groups: since the ninth addendum to
 * question 37 each row is a network /28 (IPv6 /124), the most one target holds, so a row fits one
 * target with its second confirmation, with one port or a range of at most 16 adjacent ports
 * (12 4.5), and 16 targets hold 16 rows. A stored source has the proposal of the server for all of
 * them at once. Ten checks a minute (08 8): with more networks, a minute's wait after ten. Folded
 * (Marco's rule «zugeklappt»), open while the source has no target yet.
 */
function ManyGroups({
  level,
  open,
  proposed,
}: {
  /** Below the heading of the section, or of the kind when there are several. */
  level: 4 | 5;
  open: boolean;
  /** The source is stored: «Diese Ziele freigeben» shows the proposal of the server. */
  proposed: boolean;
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
        {proposed && (
          <li>
            {t('admin.live.netTargets.many.proposal', {
              free: t('admin.live.netTargets.free'),
            })}
          </li>
        )}
        <li>{t('admin.live.netTargets.many.each')}</li>
        <li>{t('admin.live.netTargets.many.limit', { max })}</li>
        <li>{t('admin.live.netTargets.many.ports', { ports: MAX_SPAN })}</li>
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
