import { useQuery } from '@tanstack/react-query';
import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import {
  AdminPage,
  AriaButton,
  ConfirmDialog,
  StatusRegion,
  Tabs,
  useSearchSelection,
  useStatusMessage,
  useUnsavedChanges,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { liveProblem } from './format';
import {
  liveConfigQuery,
  liveOverviewQuery,
  liveSchedulesQuery,
  liveSourcesQuery,
  liveStrategyCountQuery,
} from './queries';
import { ReceptionExceptionsTab } from './ReceptionExceptionsTab';
import { ReceptionSchedulesTab } from './ReceptionSchedulesTab';
import { ReceptionStrategyTab, receptionDirty, type ReceptionDraft } from './ReceptionStrategyTab';
import { RECEPTION_TABS } from './search';
import styles from './Live.module.css';

/**
 * LA-09 «Empfang» (concept 28, 15 section 3.9, stage 3): the reception strategy of the server with
 * the preload and the switch of every source (`?tab=strategy`), the named schedules
 * (`?tab=schedules`) and the channels with a strategy of their own (`?tab=exceptions`). The draft
 * of the strategy lives here, so a look at another tab keeps what was typed (Tabs mount only the
 * selected panel).
 */
export function LiveReceptionPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.reception.title')}>
      <ReceptionContent />
    </AdminOnly>
  );
}

function ReceptionContent() {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const [message, setMessage] = useStatusMessage();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [tab, selectTab] = useSearchSelection('tab', RECEPTION_TABS, 'strategy', {
    normalise: true,
  });
  const config = useQuery(liveConfigQuery);
  const sources = useQuery(liveSourcesQuery);
  const schedules = useQuery(liveSchedulesQuery);
  const overview = useQuery(liveOverviewQuery);
  const exceptions = useQuery(liveStrategyCountQuery('custom'));
  const [draft, setDraft] = useState<ReceptionDraft | null>(null);
  const [adding, setAdding] = useState(false);
  // Leaving the page with a changed strategy asks first; another tab keeps the draft.
  const unsaved = useUnsavedChanges(receptionDirty(config.data, sources.data, draft));
  const overHalf = overview.data?.deferredPermanent?.overHalf === true;
  const failed = config.error ?? sources.error;

  return (
    <AdminPage
      title={t('admin.live.reception.title')}
      titleRef={titleRef}
      help={t('admin.live.reception.intro')}
      actions={
        tab === 'schedules' ? (
          <AriaButton variant="primary" icon="plus" onPress={() => setAdding(true)}>
            {t('admin.live.reception.schedules.add')}
          </AriaButton>
        ) : undefined
      }
    >
      <div className={styles.page}>
        <StatusRegion message={message} />
        {overHalf && (
          <Notice tone="warning" live={false} title={t('admin.live.reception.overHalfTitle')}>
            {t('admin.live.reception.overHalfBody')}
          </Notice>
        )}
        {failed && (
          <Notice
            tone="danger"
            title={liveProblem(t, failed)}
            actions={
              <AriaButton
                icon="refresh"
                onPress={() => {
                  void config.refetch();
                  void sources.refetch();
                }}
              >
                {t('common.retry')}
              </AriaButton>
            }
          />
        )}
        <Tabs
          label={t('admin.live.reception.tabs.label')}
          selectedKey={tab}
          onSelectionChange={selectTab}
          tabs={[
            {
              id: 'strategy',
              label: t('admin.live.reception.tabs.strategy'),
              content: (
                <ReceptionStrategyTab
                  config={config.data}
                  sources={sources.data}
                  schedules={schedules.data}
                  draft={draft}
                  onDraftChange={setDraft}
                  onMessage={setMessage}
                  titleRef={titleRef}
                />
              ),
            },
            {
              id: 'schedules',
              label: t('admin.live.reception.tabs.schedules'),
              count: schedules.data ? number.format(schedules.data.length) : undefined,
              content: (
                <ReceptionSchedulesTab
                  schedules={schedules}
                  adding={adding}
                  onAddingChange={setAdding}
                  onMessage={setMessage}
                  titleRef={titleRef}
                />
              ),
            },
            {
              id: 'exceptions',
              label: t('admin.live.reception.tabs.exceptions'),
              count: exceptions.data === undefined ? undefined : number.format(exceptions.data),
              tone: (overview.data?.deferredPermanent?.count ?? 0) > 0 ? 'warning' : undefined,
              content: (
                <ReceptionExceptionsTab
                  config={config.data}
                  schedules={schedules.data}
                  deferredCount={overview.data?.deferredPermanent?.count}
                  onMessage={setMessage}
                />
              ),
            },
          ]}
        />
      </div>
      <ConfirmDialog {...unsaved.dialog} />
    </AdminPage>
  );
}
