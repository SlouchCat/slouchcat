import type { Notification } from '@slouchcat/api-client';
import { useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { episodeCode } from '@/features/catalog/labels';
import { liveRecordingQuery, type LiveRecording } from '@/features/livetv/queries';
import { recordingReason, recordingTitle } from '@/features/livetv/recordingText';
import { formatDateTime } from '@/lib/format';
import { useBackKeys } from '@/lib/useBackKeys';
import {
  PAGED_LIST_VIRTUAL_FROM,
  rangeBySize,
  usePagedList,
  type PlaceRange,
} from '@/lib/pagedList';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  Button,
  InboxEntry,
  Notice,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  setSpatialFocus,
  VirtualList,
} from '@/ui';
import { PageRetry } from './ItemGrid';
import { notificationsSource, useMarkAllReadMutation, useMarkReadMutation } from './queries';
import styles from './Discover.module.css';
import { intlLocale } from '@/i18n';

const BACK_KEY = 'notifications-back';
const READ_ALL_KEY = 'notifications-read-all';
const CHANNELS_KEY = 'notifications-channels';
const entryKey = (entry: Notification) => `notification-${entry.id}`;
/** An entry's expected height in px (InboxEntry: three lines in its padding). */
const ENTRY_HEIGHT = 88;

/**
 * "S01E03 · Pilot" for an episode, the title for a podcast episode. An entry about a wish whose
 * title the profile does not see (contract 1.41.0) has no item: the wish's title stands in.
 */
function entryTitle(t: TFunction, entry: Notification): string {
  if (isRecordingKind(entry.kind)) return t(`notifications.${entry.kind}`);
  if (!entry.item) return entry.wish?.title ?? '';
  const code = episodeCode(t, entry.item);
  return code ? t('item.nextEpisodeLabel', { code, title: entry.item.title }) : entry.item.title;
}

/**
 * What the page knows of the recording of a `recording_failed` or `recording_incomplete` entry:
 * the recording, `gone` when the server answers 404 (deleted or no longer visible), or nothing
 * while it loads or failed to load.
 */
type RecordingLookup = LiveRecording | 'gone' | undefined;

/** The entry as one spoken line: state, title, context and time. */
function entryLabel(
  t: TFunction,
  entry: Notification,
  language: string,
  recording: RecordingLookup,
): string {
  const values = {
    title: entryTitle(t, entry),
    source: entryContext(t, entry, recording),
    time: formatDateTime(entry.createdAt, language),
  };
  return entry.readAt
    ? t('notifications.entryLabel', values)
    : t('notifications.entryLabelUnread', values);
}

/** The kinds of an entry about a wish (concept 25, M-09), each with its own context line. */
const WISH_KINDS = [
  'wish_available',
  'wish_season_available',
  'wish_approved',
  'wish_declined',
  'wish_failed',
] as const;
const isWishKind = (kind: Notification['kind']): kind is (typeof WISH_KINDS)[number] =>
  WISH_KINDS.some((known) => known === kind);

/** The kinds of an entry about a TV recording (concept 32, 15): no title, only `recordingId`. */
const isRecordingKind = (
  kind: Notification['kind'],
): kind is 'recording_failed' | 'recording_incomplete' =>
  kind === 'recording_failed' || kind === 'recording_incomplete';

/**
 * The context line: the series or podcast of an episode, the state of a wish, or for a recording
 * its title and channel as the server answers them now (it checks the visibility on reading).
 */
function entryContext(t: TFunction, entry: Notification, recording: RecordingLookup): string {
  if (isRecordingKind(entry.kind)) {
    if (recording === 'gone') return t('liveTv.recordings.detail.notFound');
    if (!recording) return t('notifications.recordingAlone');
    // `line`, not `context`: that is the option of i18next for a key's context.
    const line = t('notifications.recordingContext', {
      title: recordingTitle(recording),
      channel: recording.channelName,
    });
    // Why it failed and, for an incomplete one, what is missing, as on its page (design review
    // W-5 of B8/B9).
    const reason = recordingReason(t, recording);
    const missing = recording.state === 'incomplete' ? Math.ceil(recording.missingSeconds / 60) : 0;
    if (missing > 0) {
      return reason
        ? t('notifications.recordingReasonMissing', { line, reason, count: missing })
        : t('notifications.recordingMissing', { line, count: missing });
    }
    return reason ? t('notifications.recordingReason', { line, reason }) : line;
  }
  if (isWishKind(entry.kind)) return t(`notifications.${entry.kind}`);
  if (!entry.item) return '';
  const parent = entry.parent?.title ?? entry.item.seriesTitle;
  return parent ? t('notifications.newEpisode', { parent }) : t('notifications.newEpisodeAlone');
}

/**
 * Where an entry leads: its title when the profile sees it (an episode, a fulfilled wish), else
 * «Meine Wünsche» for a wish whose title the profile cannot open (concept 25, M-09).
 */
function entryHref(entry: Notification): string {
  if (entry.recordingId) return paths.tvRecording(entry.recordingId);
  if (entry.item) return paths.item(entry.item.id);
  return entry.wish ? paths.wishes : paths.notifications;
}

/**
 * The in-app inbox (E-8): new episodes of favourite series and podcasts. Opening an entry marks
 * it read; "Alle als gelesen markieren" clears the badge in the header. "Kanäle einstellen" leads
 * to e-mail, Web Push and Telegram (M8).
 */
export function NotificationsPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('notifications.title'));
  const goBack = useGoBack(paths.home);
  useBackKeys(goBack);
  // Every entry, read page by page as the list asks (concept 18 C-3); a new entry on top changes
  // the total and reads the list again from page 0.
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const paged = usePagedList(notificationsSource, rangeBySize(span));
  const inbox = paged.first;
  const markRead = useMarkReadMutation();
  const markAll = useMarkAllReadMutation();
  const unread = inbox.data?.unread ?? 0;
  const first = paged.slots[0];

  return (
    <SpatialPage defaultFocusKey={first ? entryKey(first) : BACK_KEY}>
      <main className={styles.page} aria-busy={inbox.isPending || undefined}>
        <div className={styles.head}>
          <h1 className={styles.title}>{t('notifications.title')}</h1>
          {inbox.isSuccess && (
            <p className={styles.muted}>{t('notifications.summary', { count: unread })}</p>
          )}
          <SpatialGroup className={styles.actions}>
            <SpatialButton focusKey={BACK_KEY} variant="ghost" icon="back" onPress={goBack}>
              {t('common.back')}
            </SpatialButton>
            {/* E-mail, Web Push and Telegram of the account (M8, A-6); before "Alle als gelesen
                markieren", which goes away once everything is read. */}
            <SpatialButtonLink
              focusKey={CHANNELS_KEY}
              variant="ghost"
              href={paths.notificationSettings}
            >
              {t('settings.notifications.link')}
            </SpatialButtonLink>
            {unread > 0 && (
              <SpatialButton
                focusKey={READ_ALL_KEY}
                variant="secondary"
                icon="check"
                aria-disabled={markAll.isPending || undefined}
                onPress={() => {
                  // The button goes away once the list is read again, before `mutate` would call
                  // back: the focus moves to "Zurück" now, so it never falls to the page body.
                  if (!markAll.isPending) {
                    setSpatialFocus(BACK_KEY);
                    markAll.mutate();
                  }
                }}
              >
                {t('notifications.markAllRead')}
              </SpatialButton>
            )}
          </SpatialGroup>
        </div>

        {inbox.isPending && <Skeleton shape="block" />}
        {inbox.isError && !inbox.data && (
          <Notice
            tone="danger"
            title={problemMessage(t, inbox.error)}
            actions={
              <Button icon="refresh" onPress={() => void inbox.refetch()}>
                {t('common.retry')}
              </Button>
            }
          />
        )}
        {markAll.isError && <Notice tone="danger" title={problemMessage(t, markAll.error)} />}

        {inbox.isSuccess && paged.total === 0 && (
          <Notice title={t('notifications.empty.title')}>{t('notifications.empty.body')}</Notice>
        )}

        {paged.total > 0 && (
          <section className={styles.section}>
            <VirtualList
              slots={paged.slots}
              virtual={paged.total > PAGED_LIST_VIRTUAL_FROM}
              onRange={setSpan}
              className={styles.inbox}
              label={t('notifications.title')}
              estimate={ENTRY_HEIGHT}
              itemKey={(entry) => entry.id}
              renderPlaceholder={() => <Skeleton shape="line" />}
              renderItem={(entry) => (
                <NotificationEntry
                  entry={entry}
                  onOpen={() => {
                    if (!entry.readAt) markRead.mutate(entry.id);
                  }}
                />
              )}
            />
            {paged.failed && <PageRetry onRetry={paged.retry} />}
          </section>
        )}
      </main>
    </SpatialPage>
  );
}

/**
 * One entry of the inbox. An entry about a recording reads the recording for its title and
 * channel (concept 32, 15; mockup «Benachrichtigungen»); a recording that is not there any more
 * says so and still leads to its page, which says «nicht da» too (9.3).
 */
function NotificationEntry({ entry, onOpen }: { entry: Notification; onOpen: () => void }) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const lookup = useQuery({
    ...liveRecordingQuery(entry.recordingId ?? ''),
    enabled: entry.recordingId !== undefined && isRecordingKind(entry.kind),
  });
  const recording: RecordingLookup = isApiError(lookup.error, 404) ? 'gone' : lookup.data;
  return (
    <InboxEntry
      focusKey={entryKey(entry)}
      href={entryHref(entry)}
      title={entryTitle(t, entry)}
      context={entryContext(t, entry, recording)}
      time={formatDateTime(entry.createdAt, language)}
      unread={!entry.readAt}
      label={entryLabel(t, entry, language, recording)}
      onOpen={onOpen}
    />
  );
}
