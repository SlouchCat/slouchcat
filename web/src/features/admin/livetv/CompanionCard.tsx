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
  const reasonId = useId();
  const { state, help, running } = view;
  const here = refusal?.place.at === 'card' ? refusal : null;
  const down = state === 'off' || state === 'silent';
  if (running) {
    return (
      <>
        <CompanionSwitch isOn={!down} action={null} reasonId={reasonId} />
        <div id={reasonId}>
          <Notice live={false} title={t(`admin.tv.companion.progress.${running.direction}`)}>
            {t('admin.tv.companion.progress.above')}
          </Notice>
        </div>
      </>
    );
  }
  return (
    <>
      <CompanionSwitch isOn={!down} action={view.action} reasonId={reasonId} />
      <div id={reasonId} className={styles.reasons}>
        <StateNotice view={view} />
        {!refusedForGood(here) && <ObstacleNotice view={view} data={data} />}
        {here && <CompanionRefusalNotice refusal={here} />}
      </div>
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
 * stands below it (`reasonId`), and the switch names it as its description.
 */
function CompanionSwitch({
  isOn,
  action,
  reasonId,
}: {
  isOn: boolean;
  action: CompanionDirection | null;
  reasonId: string;
}) {
  const { t } = useTranslation();
  const { pending, ask, switchRef } = useCompanion();
  const helpId = useId();
  return (
    <div className={styles.kindCell}>
      <div className={styles.actions}>
        <Switch
          inputRef={switchRef}
          isSelected={isOn}
          isReadOnly={action === null || pending !== null}
          onChange={() => action && ask(action, PLACE)}
          aria-describedby={action ? helpId : `${helpId} ${reasonId}`}
        >
          {t('admin.tv.companion.title')}
        </Switch>
        <span role="status" className={styles.problem}>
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
function StateNotice({ view: { state, obstacle } }: { view: CompanionView }) {
  const { t } = useTranslation();
  if (state === 'stuck' || state === 'outside') {
    return (
      <Notice tone={state === 'stuck' ? 'warning' : 'info'} live={false}>
        {t(`admin.tv.companion.is.${state}`)}
      </Notice>
    );
  }
  if (state === 'silent' && obstacle === 'refuses') {
    return (
      <Notice tone="warning" live={false}>
        {t('admin.tv.companion.is.unknown')}
      </Notice>
    );
  }
  if (state !== 'silent' && state !== 'byHand') return null;
  // Every other obstacle has its own notice, which names the reason.
  if (obstacle === 'missing') {
    return <Notice live={false}>{t(`admin.tv.companion.is.${state}`)}</Notice>;
  }
  return obstacle === null ? (
    <Notice live={false}>{t('admin.tv.companion.is.unclear')}</Notice>
  ) : null;
}

/** Why the updater cannot switch, and for an outdated one the command that lifts it. */
function ObstacleNotice({ view, data }: { view: CompanionView; data: LiveMulticast }) {
  const { t } = useTranslation();
  const { state, obstacle } = view;
  if (obstacle === 'busy') {
    return (
      <Notice live={false}>
        <CompanionReason code="busy" />
      </Notice>
    );
  }
  if (obstacle === 'outdated') {
    return (
      <Notice tone="warning" live={false} title={t('admin.tv.companion.outdated')}>
        <CompanionUpdaterLift />
      </Notice>
    );
  }
  if (obstacle !== 'refuses') return null;
  const direction = state === 'off' || state === 'silent' ? 'on' : 'off';
  return (
    <Notice tone="warning" live={false} title={t(`admin.tv.companion.cannot.${direction}`)}>
      <CompanionReason code={data.switch.code} message={data.switch.message} />
    </Notice>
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
