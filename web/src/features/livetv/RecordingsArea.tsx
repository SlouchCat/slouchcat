import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useMemo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { paths, type TvRecordingsView } from '@/app/paths';
import { useBackFocus } from '@/features/catalog/useBackFocus';
import { intlLocale } from '@/i18n';
import {
  Chip,
  Icon,
  Notice,
  ProgressBar,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialTextLink,
  StorageMeter,
} from '@/ui';
import { ChannelLogo } from './NowNext';
import { clockTime } from './programme';
import {
  liveRecordingImageUrl,
  liveRecordingRulesQuery,
  liveRecordingsQuery,
  type LiveChannel,
  type LiveRecording,
  type LiveRecordingRule,
  type LiveRecordingStorage,
} from './queries';
import { RecordingCard } from './RecordingCard';

import {
  dayAndTime,
  dayLabel,
  formatRecordingBytes,
  minutesBetween,
  nextUpcoming,
  recordingReason,
  recordingTitle,
  ruleState,
} from './recordingText';
import { useRecordingsRefresh } from './useRecordingsRefresh';
import styles from './Recordings.module.css';

/** The cards of «Zuletzt aufgenommen»: `rec-recent-<id>`. */
const RECENT_CARD_PREFIX = 'rec-recent';
const recentCardKey = (id: string) => `${RECENT_CARD_PREFIX}-${id}`;

// The recordings area of «Fernsehen» (concept 32, 14.2): beside the channel list on wide screens,
// below it on narrow ones, after it in the document (an <aside>), so Tab through the list never
// passes it. In this order: the storage of the account, «Läuft gerade», the next two planned
// recordings (waiting ones first), at most two series rules, the last three recordings. Each block
// loads, fails and is empty on its own; the channel list never waits for it. What is listed is the
// server's answer (9.2, 9.3, rule 12).

/** The id of the area, the target of the skip link «Zu den Aufnahmen». */
export const RECORDINGS_AREA_ID = 'tv-recordings';
/** The focus key of «Alle» of «Läuft gerade»: where the focus waits after a card went. */
export const RUNNING_ALL_KEY = 'tv-rec-running-all';
/** The focus key of «Alle» of «Geplant»: where the focus waits after a planned row went. */
export const UPCOMING_ALL_KEY = 'tv-rec-upcoming-all';

/** How much of each list the area shows (14.2). */
const SHOWN = { upcoming: 2, rules: 2, recent: 3 } as const;

interface AreaBlockProps {
  id: string;
  title: string;
  /** A count or chip beside the heading. */
  badge?: ReactNode;
  /** The part of «Aufnahmen» that «Alle» opens. */
  view: TvRecordingsView | undefined;
  focusKey: string;
  state: { pending: boolean; failed: boolean; retry: () => void };
  /** The skeleton while it loads: a card or a row. */
  shape: 'card' | 'rows' | 'cards';
  children: ReactNode;
}

function AreaBlock({ id, title, badge, view, focusKey, state, shape, children }: AreaBlockProps) {
  const { t } = useTranslation();
  let body: ReactNode = children;
  if (state.pending) {
    body =
      shape === 'cards' ? (
        <div className={styles.recentGrid}>
          <Skeleton shape="block" />
          <Skeleton shape="block" />
          <Skeleton shape="block" />
        </div>
      ) : (
        <Skeleton shape="block" />
      );
  } else if (state.failed) {
    body = (
      <Notice
        tone="danger"
        title={t('liveTv.recordings.area.failed', { section: title })}
        actions={
          <SpatialButton icon="refresh" onPress={state.retry}>
            {t('common.retry')}
          </SpatialButton>
        }
      />
    );
  }
  return (
    <section className={styles.block} aria-labelledby={id} aria-busy={state.pending || undefined}>
      <div className={styles.blockHead}>
        {/* The count stands beside the heading, not in it: the heading is the block's name. */}
        <div className={styles.blockTitleLine}>
          <h3 id={id} className={styles.blockTitle}>
            {title}
          </h3>
          {badge}
        </div>
        <SpatialButtonLink
          focusKey={focusKey}
          variant="ghost"
          size="sm"
          href={paths.tvRecordings(view)}
          aria-label={t('liveTv.recordings.area.showAllLabel', { section: title })}
        >
          {t('liveTv.recordings.area.showAll')}
        </SpatialButtonLink>
      </div>
      {body}
    </section>
  );
}

/** The storage of the account (8.4): bar, used of quota, free, «Alle Profile»; or the folder's trouble. */
export function StorageBlock({ storage }: { storage: LiveRecordingStorage }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  if (storage.state !== 'ok') {
    // A line with its mark in the box, as «Kontingent erreicht», not a box in the box (H-2).
    return (
      <div className={styles.storage}>
        <p className={styles.storageLabel}>{t('liveTv.recordings.storage.title')}</p>
        <p className={styles.storageDanger}>
          <Icon name="warning" size="sm" />
          {t('liveTv.recordings.storage.unavailable.title')}
        </p>
        <p className={styles.storageBody}>{t('liveTv.recordings.storage.unavailable.body')}</p>
      </div>
    );
  }
  const used = formatRecordingBytes(storage.usedBytes, locale);
  const quota = formatRecordingBytes(storage.quotaBytes, locale);
  const tone = { ok: 'accent', near: 'warning', reached: 'danger' } as const;
  return (
    <div className={styles.storage}>
      <p className={styles.storageHead}>
        <span className={styles.storageLabel}>{t('liveTv.recordings.storage.title')}</span>
        <span className={styles.storageAmount}>
          {t('liveTv.recordings.storage.amount', { used, quota })}
        </span>
      </p>
      <StorageMeter
        label={t('liveTv.recordings.storage.title')}
        valueText={t('liveTv.recordings.storage.valueText', { used, quota })}
        total={storage.quotaBytes}
        legend={false}
        parts={[
          {
            key: 'used',
            value: storage.usedBytes,
            label: t('liveTv.recordings.storage.used', { used }),
            tone: tone[storage.level],
          },
        ]}
        caption={[
          t('liveTv.recordings.storage.free', {
            free: formatRecordingBytes(storage.availableBytes, locale),
          }),
          t('liveTv.recordings.storage.allProfiles'),
        ].join(t('format.separator'))}
      />
      {storage.level === 'near' && (
        <p className={styles.storageWarning}>
          <Icon name="warning" size="sm" />
          {t('liveTv.recordings.storage.near')}
        </p>
      )}
      {storage.level === 'reached' && (
        <p className={styles.storageDanger}>
          <Icon name="warning" size="sm" />
          {t('liveTv.recordings.storage.reached')}
        </p>
      )}
    </div>
  );
}

export interface RunningCardProps {
  recording: LiveRecording;
  now: number;
  onStop: (recording: LiveRecording) => void;
  /** Its stop is on its way: «Beenden» waits (no second call). */
  stopping: boolean;
  /** The focus key of «Beenden» (the page moves the focus to a neighbour after a stop). */
  focusKey?: string;
}

/** A running recording (14.2): picture, channel, title, «n von m Min.», size, progress, «Beenden». */
export function RunningCard({ recording, now, onStop, stopping, focusKey }: RunningCardProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const title = recordingTitle(recording);
  const backdrop = liveRecordingImageUrl(recording, 'backdrop', 'w780');
  const begun = recording.startedAt ?? recording.windowStart;
  const total = minutesBetween(recording.windowStart, recording.windowEnd);
  const done = Math.min(total, minutesBetween(begun, now));
  const late = recording.startedAt ? minutesBetween(recording.start, recording.startedAt) : 0;
  const subtitle = recording.programme?.subtitle;
  return (
    <article className={styles.running} aria-label={title}>
      {backdrop && <img className={styles.runningImage} src={backdrop} alt="" loading="lazy" />}
      <div className={styles.runningBody}>
        <div className={styles.runningTop}>
          <Chip tone="danger" icon="record">
            {t('liveTv.recordings.state.recording')}
          </Chip>
          <span className={styles.runningChannel}>{recording.channelName}</span>
        </div>
        {/* The title leads to the page of the recording (B5). */}
        <p className={styles.runningTitle}>
          <SpatialTextLink href={paths.tvRecording(recording.id)}>{title}</SpatialTextLink>
        </p>
        {subtitle && <p className={styles.runningMeta}>{subtitle}</p>}
        <p className={styles.runningLine}>
          <span>
            {t('liveTv.recordings.minutesOf', {
              done,
              total,
              end: clockTime(Date.parse(recording.windowEnd), locale),
            })}
          </span>
          <span>{formatRecordingBytes(recording.sizeBytes, locale)}</span>
        </p>
        <ProgressBar
          value={total > 0 ? (done / total) * 100 : 0}
          label={t('liveTv.progress', { title })}
        />
        {late > 0 && (
          <p className={styles.runningNote}>
            <Icon name="clock" size="sm" />
            {t('liveTv.recordings.lateBy', { count: late })}
          </p>
        )}
        {(recording.canEdit || !recording.fileMissing) && (
          <div className={styles.runningActions}>
            {/* «Von Beginn ansehen» first, for everyone who sees it (11.3, 14.5; B7). */}
            {!recording.fileMissing && (
              <SpatialButtonLink
                href={paths.tvRecordingPlay(recording.id, 0)}
                variant="primary"
                size="sm"
                icon="play"
                aria-label={t('liveTv.recordings.play.fromStartFor', { title })}
              >
                {t('liveTv.recordings.play.fromStart')}
              </SpatialButtonLink>
            )}
            {recording.canEdit && (
              <SpatialButton
                {...(focusKey ? { focusKey } : {})}
                variant="secondary"
                size="sm"
                icon="stop"
                aria-label={t('liveTv.recordings.stop.confirmFor', { title })}
                // Focusable while its stop is on its way: the question returns the focus here (N-1).
                isWaiting={stopping}
                onPress={() => onStop(recording)}
              >
                {t('liveTv.recordings.stop.confirm')}
              </SpatialButton>
            )}
          </div>
        )}
        {recording.createdByProfile && (
          <p className={styles.runningMeta}>
            {t('liveTv.recordings.createdBy', { name: recording.createdByProfile })}
          </p>
        )}
      </div>
    </article>
  );
}

export type Logos = ReadonlyMap<number, Pick<LiveChannel, 'id' | 'logoVersion'>>;

/** The focus key of the menu «…» of a planned row: the focus goes to a neighbour after a change. */
export const upcomingRowKey = (id: string) => `rec-upcoming-${id}`;
/** The focus key of «Beenden» of a running card: the focus goes to a neighbour after a stop. */
export const runningCardKey = (id: string) => `rec-running-${id}`;
/** The focus key of «Serienregel löschen» of a rule row. */
export const ruleRowKey = (id: string) => `rec-rule-${id}`;

/**
 * A planned or waiting recording (14.2, 14.4): day and time, logo, title, channel and kind,
 * «Wartend» with its reason; with `onMenu` the menu «…» that opens «Geplante Aufnahme».
 */
export function UpcomingRow({
  recording,
  now,
  logos,
  onMenu,
}: {
  recording: LiveRecording;
  now: number;
  logos: Logos;
  onMenu?: (recording: LiveRecording) => void;
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const waiting = recording.state === 'waiting';
  const channel = recording.channelId === undefined ? undefined : logos.get(recording.channelId);
  const at = waiting ? recording.windowStart : recording.start;
  const reason = recordingReason(t, recording);
  const line = [
    recording.channelName,
    t('liveTv.times', {
      start: clockTime(Date.parse(recording.start), locale),
      end: clockTime(Date.parse(recording.end), locale),
    }),
    t(`liveTv.recordings.kind.${recording.kind}`),
    ...(recording.createdByProfile
      ? [t('liveTv.recordings.createdBy', { name: recording.createdByProfile })]
      : []),
  ].join(t('format.separator'));
  return (
    <li className={waiting ? `${styles.row} ${styles.rowWaiting}` : styles.row}>
      <span className={styles.rowWhen}>
        <span className={styles.rowDay}>
          {waiting ? t('liveTv.recordings.since') : dayLabel(t, at, now, locale)}
        </span>
        <span className={styles.rowTime}>{clockTime(Date.parse(at), locale)}</span>
      </span>
      <span className={styles.rowLogo}>
        {channel ? (
          <ChannelLogo channel={channel} fallback={<Icon name="tv" size="sm" />} />
        ) : (
          <Icon name="tv" size="sm" />
        )}
      </span>
      <span className={styles.rowText}>
        {/* The page of the recording opens from «Geplante Aufnahme» (B5): one stop per row. */}
        <span className={styles.rowTitle}>{recordingTitle(recording)}</span>
        <span className={styles.rowLine}>{line}</span>
        {waiting && (
          <span className={styles.rowWait}>
            <Chip tone="warning" icon="clock">
              {t('liveTv.recordings.state.waiting')}
            </Chip>
            {reason && <span className={styles.rowReason}>{reason}</span>}
          </span>
        )}
      </span>
      {onMenu && (
        <span className={styles.rowTool}>
          <SpatialButton
            focusKey={upcomingRowKey(recording.id)}
            variant="secondary"
            size="sm"
            icon="more"
            iconOnly
            aria-label={t('liveTv.recordings.planned.menu', { name: recordingTitle(recording) })}
            onPress={() => onMenu(recording)}
          />
        </span>
      )}
    </li>
  );
}

/**
 * A series rule (14.2, 14.4): logo, title, channel, next episode and count, its state word. On the
 * page (`full`) also «Jede Folge einmal · Nur dieser Sender» and «Erstellt von», and with `onDelete`
 * (shown with `canEdit`, V-6) «Serienregel löschen».
 */
export function RuleRow({
  rule,
  now,
  logos,
  full = false,
  onDelete,
}: {
  rule: LiveRecordingRule;
  now: number;
  logos: Logos;
  full?: boolean;
  onDelete?: (rule: LiveRecordingRule) => void;
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const channel = rule.channelId === undefined ? undefined : logos.get(rule.channelId);
  const state = ruleState(rule);
  const stateChip = (
    <Chip tone={state.tone} icon={state.tone === 'success' ? 'check' : undefined}>
      {t(`liveTv.recordings.rule.state.${state.key}`)}
    </Chip>
  );
  const remove = onDelete && rule.canEdit && (
    // A quiet sign at the end of the row; red only in its question (W-4 of the design review).
    <span className={styles.rowTool}>
      <SpatialButton
        focusKey={ruleRowKey(rule.id)}
        variant="ghost"
        size="sm"
        icon="trash"
        iconOnly
        aria-label={t('liveTv.recordings.ruleDelete.buttonFor', { title: rule.title })}
        title={t('liveTv.recordings.ruleDelete.button')}
        onPress={() => onDelete(rule)}
      />
    </span>
  );
  const line = [
    rule.next
      ? t('liveTv.recordings.rule.next', { when: dayAndTime(t, rule.next.start, now, locale) })
      : t('liveTv.recordings.rule.noNext'),
    t('liveTv.recordings.rule.recorded', { count: rule.recordings }),
  ].join(t('format.separator'));
  return (
    <li className={full ? `${styles.row} ${styles.rowRule}` : styles.row}>
      <span className={styles.rowLogo}>
        {channel ? (
          <ChannelLogo channel={channel} fallback={<Icon name="tv" size="sm" />} />
        ) : (
          <Icon name="tv" size="sm" />
        )}
      </span>
      <span className={styles.rowText}>
        <span className={styles.rowTitle}>
          {/* On the page the title leads to the episodes of the rule's series (V-2). */}
          {full && rule.seriesKey ? (
            <SpatialTextLink href={paths.tvRecordingSeries(rule.seriesKey)}>
              {rule.title}
            </SpatialTextLink>
          ) : (
            rule.title
          )}
        </span>
        <span className={styles.rowLine}>
          {full
            ? [rule.channelName, t('liveTv.recordings.page.everyEpisode')].join(
                t('format.separator'),
              )
            : rule.channelName}
        </span>
        <span className={styles.rowLine}>{line}</span>
        {full && rule.createdByProfile && (
          <span className={styles.rowLine}>
            {t('liveTv.recordings.createdBy', { name: rule.createdByProfile })}
          </span>
        )}
        {full && (
          <span className={styles.rowLine}>{t(`liveTv.recordings.rule.hint.${state.key}`)}</span>
        )}
      </span>
      <span className={styles.rowState}>{stateChip}</span>
      {full && remove}
    </li>
  );
}

interface RecordingsAreaProps {
  storage: LiveRecordingStorage;
  /** The channels of the list, for their logos. */
  channels: readonly LiveChannel[];
  /** The page's clock (useProgrammeClock). */
  now: number;
  /** «Beenden» on a running card: the page asks first. */
  onStop: (recording: LiveRecording) => void;
  /** The recording whose stop is on its way. */
  stopping?: string | null;
  /** The menu «…» of a planned row: the page opens «Geplante Aufnahme». */
  onPlanned?: (recording: LiveRecording) => void;
}

export function RecordingsArea({
  storage,
  channels,
  now,
  onStop,
  stopping = null,
  onPlanned,
}: RecordingsAreaProps) {
  const { t } = useTranslation();
  const running = useInfiniteQuery(liveRecordingsQuery('running'));
  const upcoming = useInfiniteQuery(liveRecordingsQuery('upcoming'));
  const rules = useQuery(liveRecordingRulesQuery);
  const library = useInfiniteQuery(liveRecordingsQuery('library'));
  const logos: Logos = useMemo(
    () => new Map(channels.map((channel) => [channel.id, channel])),
    [channels],
  );
  const stateOf = (query: {
    isPending: boolean;
    isError: boolean;
    refetch: () => Promise<unknown>;
    data: unknown;
  }) => ({
    pending: query.isPending,
    // A failed refetch keeps what was shown; only a block without data shows the error.
    failed: query.isError && query.data === undefined,
    retry: () => void query.refetch(),
  });

  useRecordingsRefresh(
    running.data?.pages[0]?.items,
    upcoming.data?.pages[0]?.items,
    Math.max(running.dataUpdatedAt, upcoming.dataUpdatedAt),
  );

  const runningItems = running.data?.pages[0]?.items ?? [];
  const upcomingItems = nextUpcoming(upcoming.data?.pages[0]?.items ?? [], SHOWN.upcoming);
  const ruleItems = rules.data?.items ?? [];
  const recentItems = (library.data?.pages[0]?.items ?? []).slice(0, SHOWN.recent);
  // Back from the page of a recording or series opened from «Zuletzt aufgenommen»: the focus on
  // its card (hint 1 of the review of B5/B6).
  useBackFocus(
    RECENT_CARD_PREFIX,
    recentItems.map((entry) => recentCardKey(entry.id)),
  );
  const runningTotal = running.data?.pages[0]?.total ?? 0;

  return (
    <aside
      id={RECORDINGS_AREA_ID}
      tabIndex={-1}
      className={styles.area}
      aria-labelledby={`${RECORDINGS_AREA_ID}-title`}
    >
      <div className={styles.areaHead}>
        <h2 id={`${RECORDINGS_AREA_ID}-title`} className={styles.areaTitle}>
          {t('liveTv.recordings.title')}
        </h2>
        <SpatialButtonLink
          focusKey="tv-rec-all"
          variant="ghost"
          size="sm"
          href={paths.tvRecordings()}
        >
          {t('liveTv.recordings.area.all')}
        </SpatialButtonLink>
      </div>
      <StorageBlock storage={storage} />
      <AreaBlock
        id="tv-rec-running"
        title={t('liveTv.recordings.area.running')}
        badge={
          runningTotal > 0 ? (
            <Chip tone="danger" icon="record">
              {t('liveTv.recordings.area.runningCount', { count: runningTotal })}
            </Chip>
          ) : undefined
        }
        view="running"
        focusKey={RUNNING_ALL_KEY}
        state={stateOf(running)}
        shape="card"
      >
        {runningItems.length === 0 ? (
          <p className={styles.empty}>{t('liveTv.recordings.empty.running.title')}</p>
        ) : (
          <div className={styles.runningList}>
            {runningItems.map((recording) => (
              <RunningCard
                key={recording.id}
                recording={recording}
                now={now}
                onStop={onStop}
                stopping={stopping === recording.id}
              />
            ))}
          </div>
        )}
      </AreaBlock>
      <AreaBlock
        id="tv-rec-upcoming"
        title={t('liveTv.recordings.area.upcoming')}
        view="upcoming"
        focusKey={UPCOMING_ALL_KEY}
        state={stateOf(upcoming)}
        shape="rows"
      >
        {upcomingItems.length === 0 ? (
          <p className={styles.empty}>{t('liveTv.recordings.empty.upcoming.title')}</p>
        ) : (
          <ul className={styles.rows}>
            {upcomingItems.map((recording) => (
              <UpcomingRow
                key={recording.id}
                recording={recording}
                now={now}
                logos={logos}
                {...(onPlanned ? { onMenu: onPlanned } : {})}
              />
            ))}
          </ul>
        )}
      </AreaBlock>
      <AreaBlock
        id="tv-rec-rules"
        title={t('liveTv.recordings.area.rules')}
        badge={
          ruleItems.length > 0 ? (
            <span className={styles.count}>{ruleItems.length}</span>
          ) : undefined
        }
        view="rules"
        focusKey="tv-rec-rules-all"
        state={stateOf(rules)}
        shape="rows"
      >
        {ruleItems.length === 0 ? (
          <p className={styles.empty}>{t('liveTv.recordings.empty.rules.title')}</p>
        ) : (
          <ul className={styles.rows}>
            {ruleItems.slice(0, SHOWN.rules).map((rule) => (
              <RuleRow key={rule.id} rule={rule} now={now} logos={logos} />
            ))}
          </ul>
        )}
      </AreaBlock>
      <AreaBlock
        id="tv-rec-recent"
        title={t('liveTv.recordings.area.recent')}
        view={undefined}
        focusKey="tv-rec-recent-all"
        state={stateOf(library)}
        shape="cards"
      >
        {recentItems.length === 0 ? (
          <div className={styles.emptyWithHelp}>
            <p className={styles.empty}>{t('liveTv.recordings.area.recentEmpty')}</p>
            <p className={styles.emptyHelp}>{t('liveTv.recordings.empty.library.body')}</p>
          </div>
        ) : (
          <SpatialGroup
            as="ul"
            className={`${styles.cardList} ${styles.recentGrid}`}
            aria-label={t('liveTv.recordings.area.recent')}
          >
            {recentItems.map((recording) => (
              <li key={recording.id}>
                <RecordingCard
                  recording={recording}
                  focusKey={recentCardKey(recording.id)}
                  channel={
                    recording.channelId === undefined ? undefined : logos.get(recording.channelId)
                  }
                />
              </li>
            ))}
          </SpatialGroup>
        )}
      </AreaBlock>
    </aside>
  );
}

/**
 * The area while it is unknown whether the account has a recording folder (the storage could not
 * be read, W-2): its heading and the error with «Erneut versuchen», nothing else; the lines have
 * no button «Aufnehmen» meanwhile.
 */
export function RecordingsAreaFailed({ onRetry }: { onRetry: () => void }) {
  const { t } = useTranslation();
  const title = t('liveTv.recordings.title');
  return (
    <aside
      id={RECORDINGS_AREA_ID}
      tabIndex={-1}
      className={styles.area}
      aria-labelledby={`${RECORDINGS_AREA_ID}-title`}
    >
      <div className={styles.areaHead}>
        <h2 id={`${RECORDINGS_AREA_ID}-title`} className={styles.areaTitle}>
          {title}
        </h2>
      </div>
      <Notice
        tone="danger"
        title={t('liveTv.recordings.area.failed', { section: title })}
        actions={
          <SpatialButton icon="refresh" onPress={onRetry}>
            {t('common.retry')}
          </SpatialButton>
        }
      />
    </aside>
  );
}
