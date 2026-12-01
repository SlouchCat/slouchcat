import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { FactList, Notice, Skeleton, StatusDot, Text, TextLink } from '@/ui';
import { AriaButton, BandPanel, DashCard, StorageMeter } from '@/ui/aria';
import { clockText, liveProblem } from './format';
import { MoveStorageDialog } from './MoveStorageDialog';
import { ReservePanel } from './ReservePanel';
import {
  checkLiveStorage,
  cleanupLiveStorage,
  liveAdminKeys,
  liveOverviewQuery,
  liveStorageQuery,
} from './queries';
import {
  fsText,
  HEALTH_DOT,
  readable,
  timeshiftLocation,
  type ReserveDraft,
} from './storageFormat';
import type { LiveConfig, LiveStorage, LiveStorageLocation, LiveStorageOrphans } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

interface StorageTabProps {
  config: LiveConfig | undefined;
  storage: LiveStorage | undefined;
  /** «Ort ändern …» is open: the page stops its poll meanwhile. */
  moving: boolean;
  onMovingChange: (moving: boolean) => void;
  onMessage: (text: string) => void;
  /** The page holds the draft of the reserve; null = nothing changed since the last save. */
  reserveDraft: ReserveDraft | null;
  onReserveDraftChange: (draft: ReserveDraft | null) => void;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * LA-16 «Speicher» (15 section 3.16, stage 4): the start buffer (its size only, always in memory,
 * E-28-10 (b)) and the location «Timeshift» with its health, use, reserve and cap, «Prüfen» and
 * «Ort ändern …»; the limits with «Mindestens frei lassen: Timeshift» (LTV-019.13) and their save
 * bar; below, folded, the rules of the reserve and «Aufräumen». The recordings join with their
 * stage.
 */
export function StorageTab({
  config,
  storage,
  moving,
  onMovingChange,
  onMessage,
  reserveDraft,
  onReserveDraftChange,
  titleRef,
}: StorageTabProps) {
  const { i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  if (!storage) return <Skeleton shape="block" />;
  const location = timeshiftLocation(storage);
  return (
    <div className={styles.page}>
      <div className={styles.panels}>
        <StartBufferCard config={config} locale={locale} />
        <TimeshiftCard
          location={location}
          locale={locale}
          onMove={() => onMovingChange(true)}
          onMessage={onMessage}
        />
      </div>
      {location?.reserve && (
        <ReservePanel
          location={location}
          stored={location.reserve}
          locale={locale}
          draft={reserveDraft}
          onDraftChange={onReserveDraftChange}
          onMessage={onMessage}
          titleRef={titleRef}
        />
      )}
      <div className={styles.stack}>
        <LimitsPanel location={location} locale={locale} />
        <CleanupPanel orphans={storage.orphans} locale={locale} onMessage={onMessage} />
      </div>
      {moving && (
        <MoveStorageDialog
          location={location}
          ownCapBytes={config?.timeshift?.capBytes ?? 0}
          onClose={() => onMovingChange(false)}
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
          <TextLink href={paths.adminLiveStorage}>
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

/** «Aufräumen», folded with its summary; it opens itself when the cleanup failed. */
function CleanupPanel({
  orphans,
  locale,
  onMessage,
}: {
  orphans: LiveStorageOrphans;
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
        orphans.timeshiftBytes === 0 && orphans.timeshiftBuffers === 0
          ? t('admin.live.storage.cleanup.none')
          : t('admin.live.storage.cleanup.orphans', {
              size: formatBytes(orphans.timeshiftBytes, locale),
            }),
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
      </div>
    </BandPanel>
  );
}
