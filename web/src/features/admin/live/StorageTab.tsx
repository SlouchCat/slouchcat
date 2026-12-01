import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useMemo, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { FactList, Notice, Skeleton, StatusDot, Text, TextLink } from '@/ui';
import { AriaButton, BandPanel, ConfirmDialog, DashCard, StorageMeter } from '@/ui/aria';
import { isApiError } from '@/api/client';
import { clockText, liveProblem } from './format';
import { MoveStorageDialog } from './MoveStorageDialog';
import { RecordingsUsage } from './RecordingsUsage';
import { ReservePanel } from './ReservePanel';
import {
  checkLiveStorage,
  cleanupLiveStorage,
  deleteLiveOrphanRecordings,
  liveAdminKeys,
  liveOverviewQuery,
  liveStorageQuery,
} from './queries';
import {
  activeLocation,
  fsText,
  HEALTH_DOT,
  readable,
  readOnlyLocations,
  timeshiftLocation,
  type RecordingLimitsDraft,
  type ReserveDraft,
} from './storageFormat';
import type {
  LiveConfig,
  LiveStorage,
  LiveStorageLocation,
  LiveStorageOrphans,
  LiveStorageRole,
} from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** The location whose «Ort ändern …» is open. */
export type MovingRole = LiveStorageRole;

interface StorageTabProps {
  config: LiveConfig | undefined;
  storage: LiveStorage | undefined;
  /** «Ort ändern …» is open for this location: the page stops its poll meanwhile. */
  moving: MovingRole | null;
  onMovingChange: (moving: MovingRole | null) => void;
  onMessage: (text: string) => void;
  /** The page holds the draft of the reserve; null = nothing changed since the last save. */
  reserveDraft: ReserveDraft | null;
  onReserveDraftChange: (draft: ReserveDraft | null) => void;
  /** The draft of the limits of the recordings (stage 5); null = nothing changed. */
  limitsDraft: RecordingLimitsDraft | null;
  onLimitsDraftChange: (draft: RecordingLimitsDraft | null) => void;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * LA-16 «Speicher» (15 section 3.16, stages 4 and 5): the start buffer (its size only, always in
 * memory, E-28-10 (b)), the location «Timeshift» and, since stage 5, the location «Aufnahmen» —
 * exactly one in use per role, an earlier one «nur lesen» until it is empty, no moving of files
 * (E-28-51 (A), AK-L-159) — each with health, use, reserve and limit, «Prüfen» and «Ort ändern …»;
 * the limits in one form with one save bar; the use of the recordings per account without titles,
 * profiles or channels (DR-17); below, folded, the rules of the reserve and «Aufräumen» with the
 * orphan files of the recordings, deleted only on a confirmed number (E-28-45 (A)).
 */
export function StorageTab({
  config,
  storage,
  moving,
  onMovingChange,
  onMessage,
  reserveDraft,
  onReserveDraftChange,
  limitsDraft,
  onLimitsDraftChange,
  titleRef,
}: StorageTabProps) {
  const { i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  if (!storage) return <Skeleton shape="block" />;
  const location = timeshiftLocation(storage);
  const recordingsConfig = config?.recordings;
  const recordings = activeLocation(storage, 'recordings');
  const earlier = readOnlyLocations(storage);
  return (
    <div className={styles.page}>
      <div className={styles.panels}>
        <StartBufferCard config={config} locale={locale} />
        <TimeshiftCard
          location={location}
          locale={locale}
          onMove={() => onMovingChange('timeshift')}
          onMessage={onMessage}
        />
        {recordingsConfig && (
          <RecordingsCard
            location={recordings}
            earlier={earlier}
            locale={locale}
            onMove={() => onMovingChange('recordings')}
            onMessage={onMessage}
          />
        )}
      </div>
      {(location?.reserve || recordingsConfig) && (
        <ReservePanel
          timeshift={
            location?.reserve && {
              location,
              stored: location.reserve,
              draft: reserveDraft,
              onDraftChange: onReserveDraftChange,
            }
          }
          recordings={
            recordingsConfig && {
              limits: {
                location: recordings,
                defaultQuotaBytes: recordingsConfig.defaultQuotaBytes,
              },
              draft: limitsDraft,
              onDraftChange: onLimitsDraftChange,
            }
          }
          locale={locale}
          onMessage={onMessage}
          titleRef={titleRef}
        />
      )}
      {recordingsConfig && (
        <RecordingsUsage
          accounts={storage.accounts}
          location={recordings}
          defaultQuotaBytes={recordingsConfig.defaultQuotaBytes}
          locale={locale}
          onMessage={onMessage}
        />
      )}
      <div className={styles.stack}>
        <LimitsPanel location={location} locale={locale} />
        <CleanupPanel
          orphans={storage.orphans}
          recordings={recordingsConfig !== undefined}
          locale={locale}
          onMessage={onMessage}
        />
      </div>
      {moving && (
        <MoveStorageDialog
          role={moving}
          location={moving === 'recordings' ? recordings : location}
          ownCapBytes={config?.timeshift?.capBytes ?? 0}
          onClose={() => onMovingChange(null)}
          onMessage={onMessage}
        />
      )}
    </div>
  );
}

/** «Startpuffer»: always in the server's memory; only its size can be set, on LA-09. */
function StartBufferCard({ config, locale }: { config: LiveConfig | undefined; locale: string }) {
  const { t } = useTranslation();
  const used = useQuery(liveOverviewQuery).data?.resources?.ringBytes;
  const budget = config && config.reception.effectiveRingBudgetMb * 1_000_000;
  const usage = t('admin.live.storage.location.usageOf', {
    used: used === undefined ? '–' : formatBytes(used, locale),
    max: budget === undefined ? '–' : formatBytes(budget, locale),
  });
  return (
    <DashCard
      icon="server"
      title={t('admin.live.storage.location.startBuffer')}
      footer={
        <TextLink href={paths.adminLiveReception}>
          {t('admin.live.storage.location.changeSize')}
        </TextLink>
      }
    >
      <StorageMeter
        label={t('admin.live.storage.location.startBufferUsage')}
        valueText={usage}
        total={budget ?? 0}
        parts={[{ key: 'used', value: used ?? 0, label: usage, tone: 'accent' }]}
      />
      <FactList
        facts={[[t('admin.live.storage.location.place'), t('admin.live.storage.location.memory')]]}
      />
      <Text tone="secondary" variant="caption">
        {t('admin.live.storage.location.startBufferHelp')}
      </Text>
    </DashCard>
  );
}

function TimeshiftCard({
  location,
  locale,
  onMove,
  onMessage,
}: {
  location: LiveStorageLocation | undefined;
  locale: string;
  onMove: () => void;
  onMessage: (text: string) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const now = useNow();
  const size = (bytes: number) => formatBytes(bytes, locale);
  const check = useMutation({
    mutationFn: checkLiveStorage,
    onSuccess: async (checked) => {
      queryClient.setQueryData(
        liveStorageQuery.queryKey,
        (was) =>
          was && {
            ...was,
            locations: [...was.locations.filter((entry) => entry.role !== checked.role), checked],
          },
      );
      onMessage(
        t('admin.live.storage.location.checked', {
          state: t(`admin.live.storage.health.${checked.health}`),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });
  const usage =
    location &&
    t('admin.live.storage.location.usageOf', {
      used: size(location.usedBytes),
      max: size(location.capBytes),
    });
  // A missing or silent location has no volume to read: its free space is unknown, not 0.
  const known = readable(location) || location?.health === 'unwritable';
  const silent = location?.notResponding === true;
  const state = location && t(`admin.live.storage.health.${location.health}`);
  return (
    <DashCard
      icon="clock"
      title={t('admin.live.storage.location.timeshift')}
      footer={
        <>
          {location && (
            <AriaButton
              variant="secondary"
              size="sm"
              icon="check"
              isPending={check.isPending}
              onPress={() => check.mutate()}
            >
              {check.isPending
                ? t('admin.live.storage.location.checking')
                : t('admin.live.storage.location.check')}
            </AriaButton>
          )}
          <AriaButton variant="secondary" size="sm" icon="folder" onPress={onMove}>
            {t('admin.live.storage.location.change')}
          </AriaButton>
          <TextLink href={`${paths.adminLiveStorage}?tab=timeshift`}>
            {t('admin.live.storage.location.changeCap')}
          </TextLink>
        </>
      }
    >
      {location ? (
        <>
          <span className={styles.state}>
            <StatusDot state={HEALTH_DOT[location.health]} />
            <Text variant="caption">
              {location.health === 'ready' || location.healthSince === undefined
                ? state
                : t('admin.live.storage.location.since', {
                    state,
                    time: clockText(location.healthSince, now, locale),
                  })}
            </Text>
          </span>
          {silent && (
            <span className={styles.state}>
              <StatusDot state="warning" />
              <Text variant="caption">{t('admin.live.storage.location.notResponding')}</Text>
            </span>
          )}
          <StorageMeter
            label={t('admin.live.storage.location.timeshiftUsage')}
            valueText={usage ?? ''}
            total={location.capBytes}
            parts={[{ key: 'used', value: location.usedBytes, label: usage ?? '', tone: 'accent' }]}
          />
          <FactList
            facts={[
              [
                t('admin.live.storage.location.place'),
                <span key="path" className={styles.path}>
                  {location.path || '–'}
                </span>,
              ],
              [t('admin.live.storage.location.kind'), fsText(t, location.fsType)],
              [
                t('admin.live.storage.location.free'),
                !known
                  ? '–'
                  : location.totalBytes === undefined
                    ? size(location.freeBytes)
                    : t('admin.live.storage.location.freeOf', {
                        free: size(location.freeBytes),
                        total: size(location.totalBytes),
                      }),
              ],
              [t('admin.live.storage.location.reserve'), size(location.reserveBytes)],
              [
                t('admin.live.storage.location.buffers'),
                new Intl.NumberFormat(locale).format(location.buffers),
              ],
              [
                t('admin.live.storage.location.lastCheck'),
                location.lastCheck === undefined ? '–' : clockText(location.lastCheck, now, locale),
              ],
            ]}
          />
        </>
      ) : (
        <Notice tone="danger" live={false}>
          {t('admin.live.storage.location.none')}
        </Notice>
      )}
      {check.error && <Notice tone="danger" title={liveProblem(t, check.error)} />}
    </DashCard>
  );
}

/**
 * The location «Aufnahmen» (stage 5, 15 3.16): its folder, kind, health, use against the limit or
 * the volume, the reserve; the earlier locations that keep their recordings only to read until
 * they are empty; «Prüfen» and «Ort ändern …». Without a location (Z-3) the way to choose one:
 * until then no recording starts.
 */
function RecordingsCard({
  location,
  earlier,
  locale,
  onMove,
  onMessage,
}: {
  location: LiveStorageLocation | undefined;
  earlier: readonly LiveStorageLocation[];
  locale: string;
  onMove: () => void;
  onMessage: (text: string) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const now = useNow();
  const size = (bytes: number) => formatBytes(bytes, locale);
  const check = useMutation({
    mutationFn: () => checkLiveStorage('recordings'),
    onSuccess: async (checked) => {
      queryClient.setQueryData(
        liveStorageQuery.queryKey,
        (was) =>
          was && {
            ...was,
            locations: [
              ...was.locations.filter(
                (entry) => entry.role !== checked.role || entry.status === 'read_only',
              ),
              checked,
            ],
          },
      );
      onMessage(
        t('admin.live.storage.location.recordingsChecked', {
          state: t(`admin.live.storage.health.${checked.health}`),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });
  const known = readable(location) || location?.health === 'unwritable';
  // «insgesamt höchstens» if set, else the room of the volume.
  const total = location
    ? location.capBytes > 0
      ? location.capBytes
      : (location.totalBytes ?? location.usedBytes + location.freeBytes)
    : 0;
  const usage =
    location &&
    t(
      location.capBytes > 0
        ? 'admin.live.storage.location.usageOf'
        : 'admin.live.storage.location.usageOn',
      { used: size(location.usedBytes), max: size(total) },
    );
  const state = location && t(`admin.live.storage.health.${location.health}`);
  return (
    <DashCard
      icon="disk"
      title={t('admin.live.storage.location.recordings')}
      footer={
        <>
          {location && (
            <AriaButton
              variant="secondary"
              size="sm"
              icon="check"
              isPending={check.isPending}
              onPress={() => check.mutate()}
            >
              {check.isPending
                ? t('admin.live.storage.location.checking')
                : t('admin.live.storage.location.check')}
            </AriaButton>
          )}
          <AriaButton
            variant={location ? 'secondary' : 'primary'}
            size="sm"
            icon="folder"
            onPress={onMove}
          >
            {location
              ? t('admin.live.storage.location.change')
              : t('admin.live.storage.location.choose')}
          </AriaButton>
        </>
      }
    >
      {location ? (
        <>
          <span className={styles.state}>
            <StatusDot state={HEALTH_DOT[location.health]} />
            <Text variant="caption">
              {location.health === 'ready' || location.healthSince === undefined
                ? state
                : t('admin.live.storage.location.since', {
                    state,
                    time: clockText(location.healthSince, now, locale),
                  })}
            </Text>
          </span>
          {location.notResponding && (
            <span className={styles.state}>
              <StatusDot state="warning" />
              <Text variant="caption">{t('admin.live.storage.location.notResponding')}</Text>
            </span>
          )}
          <StorageMeter
            label={t('admin.live.storage.location.recordingsUsage')}
            valueText={usage ?? ''}
            total={total}
            parts={[{ key: 'used', value: location.usedBytes, label: usage ?? '', tone: 'accent' }]}
          />
          <FactList
            facts={[
              [
                t('admin.live.storage.location.place'),
                <span key="path" className={styles.path}>
                  {location.path || '–'}
                </span>,
              ],
              [t('admin.live.storage.location.kind'), fsText(t, location.fsType)],
              [
                t('admin.live.storage.location.free'),
                !known
                  ? '–'
                  : location.totalBytes === undefined
                    ? size(location.freeBytes)
                    : t('admin.live.storage.location.freeOf', {
                        free: size(location.freeBytes),
                        total: size(location.totalBytes),
                      }),
              ],
              [
                t('admin.live.storage.location.cap'),
                location.capBytes > 0
                  ? size(location.capBytes)
                  : t('admin.live.storage.location.noCap'),
              ],
              [t('admin.live.storage.location.reserve'), size(location.reserveBytes)],
              [
                t('admin.live.storage.location.lastCheck'),
                location.lastCheck === undefined ? '–' : clockText(location.lastCheck, now, locale),
              ],
            ]}
          />
        </>
      ) : (
        <Notice tone="warning" live={false}>
          {t('admin.live.storage.location.recordingsNone')}
        </Notice>
      )}
      {earlier.length > 0 && (
        <div className={styles.stack}>
          <Text variant="caption" tone="secondary">
            {t('admin.live.storage.location.readOnly')}
          </Text>
          <ul className={styles.rows} aria-label={t('admin.live.storage.location.readOnlyList')}>
            {earlier.map((old) => (
              <li key={old.path} className={styles.row}>
                <span className={styles.path}>{old.path}</span>
                <span className={styles.detail}>
                  {[
                    t('admin.live.storage.location.readOnlyUsed', { size: size(old.usedBytes) }),
                    t(`admin.live.storage.health.${old.health}`),
                  ].join(t('format.separator'))}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {check.error && <Notice tone="danger" title={liveProblem(t, check.error)} />}
    </DashCard>
  );
}

const LIMIT_TEXTS = ['reserve', 'warn', 'fallback'] as const;

/**
 * The rules of the reserve and what happens on a full or missing volume (W-8), folded; it opens
 * itself while the volume is almost full or full (review 19), until the administrator closes it.
 */
function LimitsPanel({
  location,
  locale,
}: {
  location: LiveStorageLocation | undefined;
  locale: string;
}) {
  const { t } = useTranslation();
  const pressure = location?.health === 'low' || location?.health === 'full';
  // The choice of the administrator holds while the pressure stays as it was.
  const [choice, setChoice] = useState<{ pressure: boolean; open: boolean } | null>(null);
  const open = choice?.pressure === pressure ? choice.open : pressure;
  return (
    <BandPanel
      collapsible
      isExpanded={open}
      onExpandedChange={(next) => setChoice({ pressure, open: next })}
      icon={pressure ? 'warning' : 'info'}
      title={t('admin.live.storage.limits.title')}
      meta={
        location &&
        t('admin.live.storage.limits.summary', {
          reserve: formatBytes(location.reserveBytes, locale),
        })
      }
    >
      <div className={styles.stack}>
        {LIMIT_TEXTS.map((key) => (
          <Text variant="caption" key={key} tone="secondary">
            {t(`admin.live.storage.limits.${key}`)}
          </Text>
        ))}
      </div>
    </BandPanel>
  );
}

/**
 * «Aufräumen», folded with its summary; it opens itself when the cleanup failed. Since stage 5 also
 * the orphan files of the recordings: only counted by the server, deleted only after a question
 * that names their number and size (E-28-45 (A)).
 */
function CleanupPanel({
  orphans,
  recordings,
  locale,
  onMessage,
}: {
  orphans: LiveStorageOrphans;
  /** The server knows recordings (stage 5). */
  recordings: boolean;
  locale: string;
  onMessage: (text: string) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const now = useNow();
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const [open, setOpen] = useState(false);
  const cleanup = useMutation({
    mutationFn: cleanupLiveStorage,
    onError: () => setOpen(true),
    onSuccess: async (done) => {
      const result =
        done.buffers === 0
          ? t('admin.live.storage.cleanup.doneNone')
          : t('admin.live.storage.cleanup.done', {
              count: done.buffers,
              number: number.format(done.buffers),
              size: formatBytes(done.bytes, locale),
            });
      // A location that did not answer leaves files behind: the cleanup is not complete.
      onMessage(
        done.notResponding ? `${result} ${t('admin.live.storage.cleanup.notResponding')}` : result,
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.storage });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });
  return (
    <BandPanel
      collapsible
      isExpanded={open}
      onExpandedChange={setOpen}
      icon="trash"
      title={t('admin.live.storage.cleanup.title')}
      meta={[
        // «Keine verwaisten Dateien» only when the recordings have none either.
        ...(orphans.timeshiftBytes === 0 && orphans.timeshiftBuffers === 0
          ? (orphans.recordingFiles ?? 0) > 0
            ? []
            : [t('admin.live.storage.cleanup.none')]
          : [
              t('admin.live.storage.cleanup.orphans', {
                size: formatBytes(orphans.timeshiftBytes, locale),
              }),
            ]),
        ...((orphans.recordingFiles ?? 0) > 0
          ? [
              t('admin.live.storage.cleanup.recordingOrphans', {
                count: orphans.recordingFiles ?? 0,
                number: number.format(orphans.recordingFiles ?? 0),
              }),
            ]
          : []),
        ...(orphans.lastCleanup === undefined
          ? []
          : [
              t('admin.live.storage.cleanup.last', {
                time: clockText(orphans.lastCleanup, now, locale),
              }),
            ]),
      ].join(t('format.separator'))}
    >
      <div className={styles.stack}>
        <Text variant="caption" tone="secondary">
          {t('admin.live.storage.cleanup.body')}
        </Text>
        <span>
          <AriaButton
            variant="secondary"
            size="sm"
            icon="trash"
            isPending={cleanup.isPending}
            onPress={() => cleanup.mutate()}
          >
            {cleanup.isPending
              ? t('admin.live.storage.cleanup.running')
              : t('admin.live.storage.cleanup.run')}
          </AriaButton>
        </span>
        {cleanup.error && <Notice tone="danger" title={liveProblem(t, cleanup.error)} />}
        {recordings && (
          <RecordingOrphans
            orphans={orphans}
            locale={locale}
            onMessage={onMessage}
            onFailed={() => setOpen(true)}
          />
        )}
      </div>
    </BandPanel>
  );
}

/**
 * The orphan files of the locations «Aufnahmen» (stage 5): files without a recording, only counted
 * (daily and on «Prüfen»). «Löschen …» asks with their number and size and sends that number; a
 * number that changed meanwhile is refused (409 `orphans_changed`) and the new one shows. A file of
 * a recording is never deleted.
 */
function RecordingOrphans({
  orphans,
  locale,
  onMessage,
  onFailed,
}: {
  orphans: LiveStorageOrphans;
  locale: string;
  onMessage: (text: string) => void;
  onFailed: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const [asking, setAsking] = useState<{ files: number; bytes: number } | null>(null);
  const files = orphans.recordingFiles ?? 0;
  const bytes = orphans.recordingBytes ?? 0;
  const remove = useMutation({
    mutationFn: (count: number) => deleteLiveOrphanRecordings(count),
    onSuccess: async (done) => {
      onMessage(
        t('admin.live.storage.cleanup.recordingDeleted', {
          count: done.files,
          number: number.format(done.files),
          size: formatBytes(done.bytes, locale),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.storage });
    },
    onError: async () => {
      onFailed();
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.storage });
    },
  });
  const changed =
    isApiError(remove.error, 409) && remove.error.problem?.reason === 'orphans_changed';
  const now =
    remove.error && isApiError(remove.error) ? remove.error.problem?.extensions?.files : undefined;
  return (
    <div className={styles.stack}>
      <h3 className={styles.sectionTitle}>{t('admin.live.storage.cleanup.recordingTitle')}</h3>
      <Text variant="caption" tone="secondary">
        {t('admin.live.storage.cleanup.recordingBody')}
      </Text>
      <Text variant="caption">
        {files === 0
          ? t('admin.live.storage.cleanup.recordingNone')
          : t('admin.live.storage.cleanup.recordingCount', {
              count: files,
              number: number.format(files),
              size: formatBytes(bytes, locale),
            })}
      </Text>
      {files > 0 && (
        <span>
          <AriaButton
            variant="dangerQuiet"
            size="sm"
            icon="trash"
            isPending={remove.isPending}
            onPress={() => setAsking({ files, bytes })}
          >
            {t('admin.live.storage.cleanup.recordingDelete')}
          </AriaButton>
        </span>
      )}
      {remove.error && (
        <Notice
          tone="danger"
          title={
            changed
              ? t('admin.live.storage.cleanup.recordingChanged', {
                  count: now ?? files,
                  number: number.format(now ?? files),
                })
              : storageOrSandbox(t, remove.error)
          }
        />
      )}
      <ConfirmDialog
        isOpen={asking !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setAsking(null);
        }}
        tone="danger"
        defaultFocus="cancel"
        title={t('admin.live.storage.cleanup.recordingAskTitle', {
          count: asking?.files ?? 0,
          number: number.format(asking?.files ?? 0),
        })}
        body={t('admin.live.storage.cleanup.recordingAsk', {
          size: formatBytes(asking?.bytes ?? 0, locale),
        })}
        confirmLabel={t('admin.live.storage.cleanup.recordingConfirm')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (asking) remove.mutate(asking.files);
        }}
      />
    </div>
  );
}

/** 409 `sandbox` in words (Z-2); every other problem as the live pages say it. */
const storageOrSandbox = (t: TFunction, error: unknown): string =>
  isApiError(error) && error.code === 'sandbox'
    ? t('admin.live.storage.cleanup.recordingSandbox')
    : liveProblem(t, error);
