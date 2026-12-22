import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { formatDateTime } from '@/lib/format';
import { FactList, Notice, Skeleton, Text } from '@/ui';
import { AriaButton, BandPanel } from '@/ui/aria';
import type { CompanionView } from './companion';
import { useCompanion, type CompanionPlace } from './companionContext';
import {
  CompanionLogs,
  CompanionReason,
  CompanionRefusalNotice,
  CompanionRemove,
  CompanionSteps,
  CompanionStepsGroup,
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
 * cards beside it, its state at the end of the band. Open, it says who needs the companion, how
 * the last order ended when it failed, the state with the updater's reason, and offers the one
 * button that fits or the steps by hand.
 */
export function CompanionCard({ arrive = false, onArrived }: CompanionCardProps) {
  const { t } = useTranslation();
  const { data, view, error } = useCompanion();
  const [expanded, setExpanded] = useState(arrive);
  const [arriving, setArriving] = useState(arrive);
  if (arriving !== arrive) {
    setArriving(arrive);
    if (arrive) setExpanded(true);
  }
  const card = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!arrive) return;
    card.current?.querySelector<HTMLElement>('button[aria-expanded]')?.focus();
    onArrived?.();
  }, [arrive, onArrived]);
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
  const { pending, refusal, ask } = useCompanion();
  const { state, action, obstacle, running } = view;
  if (running) {
    return (
      <Notice live={false} title={t(`admin.tv.companion.progress.${running.direction}`)}>
        {t('admin.tv.companion.progress.above')}
      </Notice>
    );
  }
  const here = refusal?.place.at === 'card' ? refusal : null;
  const down = state === 'off' || state === 'silent';
  const noted = state === 'outside' || state === 'stuck' || state === 'byHand';
  return (
    <>
      {data.order && <OrderResult order={data.order} />}
      {noted && (
        <Notice tone={state === 'stuck' ? 'warning' : 'info'} live={false}>
          {t(`admin.tv.companion.is.${state}`)}
        </Notice>
      )}
      {state === 'silent' && obstacle !== 'busy' && (
        <Notice tone="warning" live={false}>
          {t(
            obstacle === 'missing'
              ? 'admin.tv.companion.is.silent'
              : 'admin.tv.companion.is.unknown',
          )}
        </Notice>
      )}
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
      {obstacle === 'busy' && (
        <Notice live={false}>
          <CompanionReason code="busy" />
        </Notice>
      )}
      {obstacle === 'refuses' && !refusedForGood(here) && (
        <Notice
          tone="warning"
          live={false}
          title={t(`admin.tv.companion.cannot.${down ? 'on' : 'off'}`)}
        >
          <CompanionReason code={data.switch.code} message={data.switch.message} />
        </Notice>
      )}
      {obstacle === 'outdated' && (
        <Notice tone="warning" live={false} title={t('admin.tv.companion.outdated')}>
          <CompanionUpdaterLift />
        </Notice>
      )}
      {here && <CompanionRefusalNotice refusal={here} />}
      {action && (
        <div className={styles.actions}>
          <AriaButton
            variant={action === 'on' ? 'primary' : 'secondary'}
            size="sm"
            isPending={pending !== null}
            onPress={() => ask(action, PLACE)}
          >
            {pending
              ? t('admin.tv.companion.pending.action')
              : t(action === 'on' ? 'admin.tv.companion.enable' : 'admin.tv.companion.disable')}
          </AriaButton>
          <span role="status" className={styles.problem}>
            {pending && t('admin.tv.companion.pending.body')}
          </span>
        </div>
      )}
      {!action && !refusedForGood(here) && <Manual view={view} />}
    </>
  );
}

/** The steps by hand: open where nothing else helps, folded away where the companion runs. */
function Manual({ view: { state, obstacle } }: { view: CompanionView }) {
  if (obstacle === 'busy') return null;
  if (state === 'off' || state === 'silent') {
    // The outdated updater has its own command above.
    return obstacle === 'outdated' ? null : <CompanionSteps direction="on" />;
  }
  return state === 'outside' ? <CompanionRemove /> : <CompanionStepsGroup direction="off" />;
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
