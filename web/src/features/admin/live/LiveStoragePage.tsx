import { useQuery } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { Notice, TextLink } from '@/ui';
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
import { LIVE_POLL_MS, liveConfigQuery, liveStorageQuery } from './queries';
import { STORAGE_TABS } from './search';
import {
  healthTone,
  reserveDirty,
  timeshiftDirty,
  timeshiftLocation,
  type ReserveDraft,
  type TimeshiftDraft,
} from './storageFormat';
import { StorageTab } from './StorageTab';
import { TimeshiftTab } from './TimeshiftTab';
import styles from './Live.module.css';

/**
 * «Timeshift und Speicher» (concept 28, 15 sections 3.15 and 3.16, stage 4): the settings of
 * Timeshift (LA-15, `?tab=timeshift`) and where the buffers lie with their reserve (LA-16,
 * `?tab=storage`). Sums only: the administration never sees the buffer of a profile or a channel.
 * The drafts of both forms live here, so a look at the other tab keeps what was typed (Tabs mount
 * only the selected panel).
 */
export function LiveStoragePage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.storage.title')}>
      <StorageContent />
    </AdminOnly>
  );
}

function StorageContent() {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const [message, setMessage] = useStatusMessage();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [tab, selectTab] = useSearchSelection('tab', STORAGE_TABS, 'timeshift', {
    normalise: true,
  });
  const [draft, setDraft] = useState<TimeshiftDraft | null>(null);
  const [reserveDraft, setReserveDraft] = useState<ReserveDraft | null>(null);
  const [moving, setMoving] = useState(false);
  const config = useQuery(liveConfigQuery);
  const storage = useQuery({
    ...liveStorageQuery,
    // The poll waits while the dialog «Ort ändern» is open (15 section 2).
    refetchInterval: moving ? false : LIVE_POLL_MS,
  });
  const location = timeshiftLocation(storage.data);
  const unsaved = useUnsavedChanges(
    timeshiftDirty(config.data?.timeshift, draft) || reserveDirty(location?.reserve, reserveDraft),
  );
  const problem = location && location.health !== 'ready' ? location.health : undefined;
  // A share that hangs: the health stays until 75 s, the page says it at once (contract 1.51.0).
  const silent = location?.notResponding === true && problem !== 'missing';
  const failed = config.error ?? storage.error;

  return (
    <AdminPage
      title={t('admin.live.storage.title')}
      titleRef={titleRef}
      help={t('admin.live.storage.intro')}
      liveSeconds={storage.isError || moving ? undefined : LIVE_POLL_MS / 1000}
    >
      <div className={styles.page}>
        <StatusRegion message={message} />
        {failed && (
          <Notice
            tone="danger"
            title={liveProblem(t, failed)}
            actions={
              <AriaButton
                icon="refresh"
                onPress={() => {
                  void config.refetch();
                  void storage.refetch();
                }}
              >
                {t('common.retry')}
              </AriaButton>
            }
          />
        )}
        {problem && (
          <Notice
            tone={healthTone(problem)}
            title={t(`admin.live.storage.problem.${problem}.title`)}
            actions={
              tab === 'storage' ? undefined : (
                <TextLink href={`${paths.adminLiveStorage}?tab=storage`}>
                  {t('admin.live.storage.toStorage')}
                </TextLink>
              )
            }
          >
            {t(`admin.live.storage.problem.${problem}.body`)}
          </Notice>
        )}
        {silent && (
          <Notice
            tone="warning"
            title={t('admin.live.storage.problem.notResponding.title')}
            actions={
              tab === 'storage' ? undefined : (
                <TextLink href={`${paths.adminLiveStorage}?tab=storage`}>
                  {t('admin.live.storage.toStorage')}
                </TextLink>
              )
            }
          >
            {t('admin.live.storage.problem.notResponding.body')}
          </Notice>
        )}
        <Tabs
          label={t('admin.live.storage.tabs.label')}
          selectedKey={tab}
          onSelectionChange={selectTab}
          tabs={[
            {
              id: 'timeshift',
              label: t('admin.live.storage.tabs.timeshift'),
              content: (
                <TimeshiftTab
                  config={config.data}
                  location={location}
                  locale={locale}
                  draft={draft}
                  onDraftChange={setDraft}
                  onMessage={setMessage}
                  titleRef={titleRef}
                />
              ),
            },
            {
              id: 'storage',
              label: t('admin.live.storage.tabs.storage'),
              content: (
                <StorageTab
                  config={config.data}
                  storage={storage.data}
                  moving={moving}
                  onMovingChange={setMoving}
                  onMessage={setMessage}
                  reserveDraft={reserveDraft}
                  onReserveDraftChange={setReserveDraft}
                  titleRef={titleRef}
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
