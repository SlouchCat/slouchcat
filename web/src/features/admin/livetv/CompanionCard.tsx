import { useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { formatDateTime } from '@/lib/format';
import { FactList, Notice, Skeleton, Text } from '@/ui';
import { BandPanel, Switch } from '@/ui/aria';
import type { CompanionDirection, CompanionView } from './companion';
import { useCompanion, type CompanionPlace } from './companionContext';
import {
  CompanionHelpBlock,
  CompanionLogs,
  CompanionReason,
  CompanionRefusalNotice,
  CompanionUpdaterLift,
  refusedForGood,
} from './companionParts';
import styles from './LiveTv.module.css';
import type { LiveMulticast, LiveMulticastOrder } from './queries';

const PLACE: CompanionPlace = { at: 'card' };

interface CompanionCardProps {
  /** The page leads here (after an order, «Begleiter ansehen»): the card opens and gets the focus. */
  arrive?: boolean;
  onArrived?: () => void;
}

/**
 * «Multicast-Begleiter» in «Einstellungen» (concept 33, 7.1, 7.2 and 7.5): folded away like the
 * cards beside it, its state at the end of the band. Open, it says who needs the companion and has
 * the switch for it, below it the reason when it is locked, how the last order ended when it
 * failed, and the way by hand where only that helps.
 */
export function CompanionCard({ arrive = false, onArrived }: CompanionCardProps) {
  const { t } = useTranslation();
  const { data, view, error, switchRef } = useCompanion();
  const [expanded, setExpanded] = useState(arrive);
  const [arriving, setArriving] = useState(arrive);
  if (arriving !== arrive) {
    setArriving(arrive);
    if (arrive) setExpanded(true);
  }
  const card = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!arrive) return;
    // Before the first answer there is no switch yet: then the heading of the card.
    const heading = card.current?.querySelector<HTMLElement>('button[aria-expanded]');
    (switchRef.current ?? heading)?.focus();
    onArrived?.();
  }, [arrive, onArrived, switchRef]);
  const running = view?.running;
  return (
    <div ref={card}>
      <BandPanel
        title={t('admin.tv.companion.title')}
        icon="tv"
        collapsible
        isExpanded={expanded}
        onExpandedChange={setExpanded}
        meta={
          running
            ? t(`admin.tv.companion.switching.${running.direction}`)
            : view && t(`admin.tv.companion.states.${view.state}`)
        }
      >
        <Text tone="secondary" variant="caption">
          {t('admin.tv.companion.help')}
        </Text>
        {view && data ? (
          <CardBody view={view} data={data} />
        ) : error ? (
          <Notice tone="danger" live={false}>
            {problemMessage(t, error)}
          </Notice>
        ) : (
          <Skeleton shape="block" />
        )}
      </BandPanel>
    </div>
  );
}

function CardBody({ view, data }: { view: CompanionView; data: LiveMulticast }) {
  const { t } = useTranslation();
  const { refusal } = useCompanion();
  const stateId = useId();
  const obstacleId = useId();
  const refusalId = useId();
  const { state, obstacle, help, running } = view;
  const here = refusal?.place.at === 'card' ? refusal : null;
  const down = state === 'off' || state === 'silent';
  if (running) {
    return (
      <>
        <CompanionSwitch isOn={!down} action={null} reasonIds={[stateId]} />
        <div id={stateId}>
          <Notice live={false} title={t(`admin.tv.companion.progress.${running.direction}`)}>
            {t('admin.tv.companion.progress.above')}
          </Notice>
        </div>
      </>
    );
  }
  const note = stateNote(view);
  // A missing updater is named by the note, one that just refused by its refusal.
  const isObstacle = obstacle !== null && obstacle !== 'missing' && !refusedForGood(here);
  return (
    <>
      <CompanionSwitch
        isOn={!down}
        action={view.action}
        reasonIds={[note && stateId, isObstacle && obstacleId, here && refusalId]}
      />
      {(note || isObstacle || here) && (
        <div className={styles.reasons}>
          {note && (
            <div id={stateId}>
              <Notice tone={note.tone} live={false}>
                {t(`admin.tv.companion.is.${note.key}`)}
              </Notice>
            </div>
          )}
          {isObstacle && <ObstacleNotice view={view} data={data} reasonId={obstacleId} />}
          {here && <CompanionRefusalNotice refusal={here} reasonId={refusalId} />}
        </div>
      )}
      {data.order && <OrderResult order={data.order} />}
      {!down && data.interfaces.length > 0 && (
        <FactList
          facts={[
            [
              t('admin.tv.companion.interfaces'),
              data.interfaces
                .map(({ name, isDefault }) =>
                  isDefault ? t('admin.tv.grants.interfaceDefault', { name }) : name,
                )
                .join(', '),
            ],
          ]}
        />
      )}
      {state === 'stuck' && <CompanionLogs />}
      {!refusedForGood(here) && <CompanionHelpBlock help={help} direction={down ? 'on' : 'off'} />}
    </>
  );
}

/**
 * The switch shows how it is, never what is wished: moving it asks first, and it moves once the
 * companion did. It is locked while Slouchcat cannot switch or the updater checks; the reason
 * stands below or beside it, and the switch names it as its description.
 */
function CompanionSwitch({
  isOn,
  action,
  reasonIds,
}: {
  isOn: boolean;
  action: CompanionDirection | null;
  /** What says below it why it is locked. */
  reasonIds: (string | false | null)[];
}) {
  const { t } = useTranslation();
  const { pending, ask, switchRef } = useCompanion();
  const helpId = useId();
  const statusId = useId();
  const describedBy = [helpId, pending && statusId, ...(action ? [] : reasonIds)];
  return (
    <div className={styles.kindCell}>
      <div className={styles.actions}>
        <Switch
          inputRef={switchRef}
          isSelected={isOn}
          isReadOnly={action === null || pending !== null}
          onChange={() => action && ask(action, PLACE)}
          aria-describedby={describedBy.filter(Boolean).join(' ')}
        >
          {t('admin.tv.companion.title')}
        </Switch>
        <span id={statusId} role="status" className={styles.problem}>
          {pending && t('admin.tv.companion.pending.status')}
        </span>
      </div>
      <span id={helpId} className={styles.problem}>
        {t('admin.tv.companion.switchHelp')}
      </span>
    </div>
  );
}

/** What the state means where the switch alone does not say it, with the reason it is locked for. */
function stateNote({ state, obstacle }: CompanionView) {
  if (state === 'stuck') return { tone: 'warning', key: state } as const;
  if (state === 'outside') return { tone: 'info', key: state } as const;
  if (state !== 'silent' && state !== 'byHand') return null;
  if (state === 'silent' && obstacle === 'refuses') {
    return { tone: 'warning', key: 'unknown' } as const;
  }
  // Every other obstacle has its own notice, which names the reason.
  if (obstacle === 'missing') return { tone: 'info', key: state } as const;
  return obstacle === null ? ({ tone: 'info', key: 'unclear' } as const) : null;
}

/** Why the updater cannot switch, and for an outdated one the command that lifts it. */
function ObstacleNotice({
  view: { state, obstacle },
  data,
  reasonId,
}: {
  view: CompanionView;
  data: LiveMulticast;
  /** What the switch names as its reason: never the command. */
  reasonId: string;
}) {
  const { t } = useTranslation();
  if (obstacle === 'outdated') {
    return (
      <Notice
        tone="warning"
        live={false}
        title={t('admin.tv.companion.outdated')}
        titleId={reasonId}
      >
        <CompanionUpdaterLift />
      </Notice>
    );
  }
  if (obstacle === 'busy') {
    return (
      <div id={reasonId}>
        <Notice live={false}>
          <CompanionReason code="busy" />
        </Notice>
      </div>
    );
  }
  const direction = state === 'off' || state === 'silent' ? 'on' : 'off';
  return (
    <div id={reasonId}>
      <Notice tone="warning" live={false} title={t(`admin.tv.companion.cannot.${direction}`)}>
        <CompanionReason code={data.switch.code} message={data.switch.message} />
      </Notice>
    </div>
  );
}

/** How the last order ended, until a new one starts: a failure in full, else the updater's note. */
function OrderResult({ order }: { order: LiveMulticastOrder }) {
  const { t, i18n } = useTranslation();
  const { direction, phase, code, message, finishedAt } = order;
  if (phase === 'done') {
    if (!message) return null;
    return (
      <Notice live={false} title={t('admin.tv.companion.done.note')}>
        <span className={styles.origin}>{message}</span>
      </Notice>
    );
  }
  return (
    <Notice
      tone={phase === 'rolled_back' ? 'warning' : 'danger'}
      live={false}
      title={t(`admin.tv.companion.failed.${direction}`)}
    >
      <span className={styles.kindCell}>
        <CompanionReason code={code} message={message} />
        {phase === 'rolled_back' && <span>{t('admin.tv.companion.failed.rolledBack')}</span>}
        {finishedAt && (
          <Text as="span" tone="secondary" variant="caption">
            {t('admin.home.install.finished', {
              date: formatDateTime(finishedAt, i18n.language),
            })}
          </Text>
        )}
      </span>
    </Notice>
  );
}
