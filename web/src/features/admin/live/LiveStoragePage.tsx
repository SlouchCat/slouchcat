import { useQuery } from '@tanstack/react-query';
import { useRef, useState, type ReactNode } from 'react';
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
import { DvrTab } from './DvrTab';
import { liveProblem } from './format';
import { LIVE_POLL_MS, liveConfigQuery, liveStorageQuery } from './queries';
import { STORAGE_TABS } from './search';
import {
  activeLocation,
  dvrDirty,
  healthTone,
  recordingLimitsDirty,
  reserveDirty,
  timeshiftDirty,
  timeshiftLocation,
  type DvrDraft,
  type RecordingLimitsDraft,
  type ReserveDraft,
  type TimeshiftDraft,
} from './storageFormat';
import { StorageTab, type MovingRole } from './StorageTab';
import { TimeshiftTab } from './TimeshiftTab';
import type { LiveStorageLocation } from './types';
import styles from './Live.module.css';

/**
 * «Aufnahmen und Speicher» (concept 28, 15 sections 3.14 to 3.16): the defaults of recordings
 * (LA-14, `?tab=dvr`, stage 5), the settings of Timeshift (LA-15, `?tab=timeshift`, stage 4) and
 * where buffers and recordings lie with their limits and the use per account (LA-16,
 * `?tab=storage`). Sums only: the administration never sees a recording, the buffer of a profile
 * or a channel. On a server without recordings (older than stage 5) the tab «Aufnahmen» is not
 * there. The drafts of every form live here, so a look at another tab keeps what was typed (Tabs
 * mount only the selected panel).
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
  const config = useQuery(liveConfigQuery);
  // The tab «Aufnahmen» is there unless the server answered without recordings (stage 5).
  const withRecordings = config.data === undefined || config.data.recordings !== undefined;
  const [selected, selectTab] = useSearchSelection(
    'tab',
    STORAGE_TABS,
    withRecordings ? 'dvr' : 'timeshift',
    { normalise: true },
  );
  const tab = selected === 'dvr' && !withRecordings ? 'timeshift' : selected;
  const [draft, setDraft] = useState<TimeshiftDraft | null>(null);
  const [dvrDraft, setDvrDraft] = useState<DvrDraft | null>(null);
  const [reserveDraft, setReserveDraft] = useState<ReserveDraft | null>(null);
  const [limitsDraft, setLimitsDraft] = useState<RecordingLimitsDraft | null>(null);
  const [moving, setMoving] = useState<MovingRole | null>(null);
  const storage = useQuery({
    ...liveStorageQuery,
    // The poll waits while the dialog «Ort ändern» is open (15 section 2).
    refetchInterval: moving ? false : LIVE_POLL_MS,
  });
  const location = timeshiftLocation(storage.data);
  const recordings = activeLocation(storage.data, 'recordings');
  const unsaved = useUnsavedChanges(
    timeshiftDirty(config.data?.timeshift, draft) ||
      reserveDirty(location?.reserve, reserveDraft) ||
      dvrDirty(config.data?.recordings, dvrDraft) ||
      recordingLimitsDirty(
        config.data?.recordings && {
          location: recordings,
          defaultQuotaBytes: config.data.recordings.defaultQuotaBytes,
        },
        limitsDraft,
      ),
  );
  const failed = config.error ?? storage.error;
  const toStorage =
    tab === 'storage' ? undefined : (
      <TextLink href={`${paths.adminLiveStorage}?tab=storage`}>
        {t('admin.live.storage.toStorage')}
      </TextLink>
    );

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
        {(tab !== 'dvr' || !withRecordings) && (
          <LocationNotice location={location} of="timeshift" action={toStorage} />
        )}
        {withRecordings && config.data && storage.data && tab !== 'timeshift' && (
          <LocationNotice location={recordings} of="recordings" action={toStorage} />
        )}
        <Tabs
          label={t('admin.live.storage.tabs.label')}
          selectedKey={tab}
          onSelectionChange={selectTab}
          tabs={[
            ...(withRecordings
              ? [
                  {
                    id: 'dvr',
                    label: t('admin.live.storage.tabs.dvr'),
                    content: (
                      <DvrTab
                        config={config.data}
                        draft={dvrDraft}
                        onDraftChange={setDvrDraft}
                        onMessage={setMessage}
                        locale={locale}
                        titleRef={titleRef}
                      />
                    ),
                  },
                ]
              : []),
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
                  limitsDraft={limitsDraft}
                  onLimitsDraftChange={setLimitsDraft}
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

/**
 * The problem of a location above the tabs: almost full, full, missing, not writable or silent;
 * for «Aufnahmen» also that none is chosen yet (Z-3). The tab «Speicher» shows it without the link.
 */
function LocationNotice({
  location,
  of: role,
  action,
}: {
  location: LiveStorageLocation | undefined;
  /** The role of the location. */
  of: 'timeshift' | 'recordings';
  action: ReactNode;
}) {
  const { t } = useTranslation();
  const texts =
    role === 'timeshift' ? 'admin.live.storage.problem' : 'admin.live.storage.recordingProblem';
  if (!location) {
    if (role === 'timeshift') return null;
    return (
      <Notice
        tone="warning"
        title={t('admin.live.storage.recordingProblem.none.title')}
        actions={action}
      >
        {t('admin.live.storage.recordingProblem.none.body')}
      </Notice>
    );
  }
  const problem = location.health !== 'ready' ? location.health : undefined;
  // A share that hangs: the health stays until 75 s, the page says it at once (contract 1.51.0).
  const silent = location.notResponding === true && problem !== 'missing';
  return (
    <>
      {problem && (
        <Notice tone={healthTone(problem)} title={t(`${texts}.${problem}.title`)} actions={action}>
          {t(`${texts}.${problem}.body`)}
        </Notice>
      )}
      {silent && (
        <Notice tone="warning" title={t(`${texts}.notResponding.title`)} actions={action}>
          {t(`${texts}.notResponding.body`)}
        </Notice>
      )}
    </>
  );
}
