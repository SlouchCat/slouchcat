import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths, tvGroupOf, tvGroupSearch } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  Button,
  ButtonLink,
  Notice,
  setSpatialFocus,
  Skeleton,
  SkipLink,
  SpatialButtonLink,
  SpatialPage,
} from '@/ui';
import { ChannelList, channelRowKey, groupChipKey, type ChannelRowAction } from './ChannelList';
import type { GuideAction } from './GuideSelection';
import { ProgrammeGuide, type GuideCellChoice, type GuideRecordings } from './ProgrammeGuide';
import type { LiveProgramme } from './programme';
import {
  channelsOf,
  liveKey,
  liveRecordingStorageQuery,
  liveRecordingsQuery,
  liveTvChannelsQuery,
  shownGroupOf,
  stopLiveRecording,
  type LiveChannel,
  type LiveRecording,
} from './queries';
import type { RecordOutcome } from './RecordDialog';
import { RecordButton, RecordingNote, type StopTarget } from './RecordButton';
import {
  RECORDINGS_AREA_ID,
  RecordingsArea,
  RecordingsAreaFailed,
  RUNNING_ALL_KEY,
  UPCOMING_ALL_KEY,
} from './RecordingsArea';
import { OutcomeRegions } from './OutcomeRegions';
import { recordingProblem, recordingTitle } from './recordingText';
import { useNowNextRefresh, useProgrammeClock } from './useProgrammeClock';
import styles from './LiveTv.module.css';

const RecordDialog = lazy(() =>
  import('./RecordDialog').then((module) => ({ default: module.RecordDialog })),
);
const GuideSelection = lazy(() =>
  import('./GuideSelection').then((module) => ({ default: module.GuideSelection })),
);
const PlannedDialog = lazy(() =>
  import('./PlannedDialog').then((module) => ({ default: module.PlannedDialog })),
);
const StopRecordingDialog = lazy(() =>
  import('./StopRecordingDialog').then((module) => ({ default: module.StopRecordingDialog })),
);

const route = getRouteApi('/_authed/_active/_chrome/tv');

/** Prefix of the list's focus keys on this page. */
const LIST_KEY = 'tv-list';
/** The focus key of «Programmführer» above the list. */
const GUIDE_KEY = `${LIST_KEY}-guide`;

/** What «Aufnehmen» records: the channel, and from the guide its programme (null: none there). */
interface RecordTarget {
  channel: LiveChannel;
  programme?: LiveProgramme | null;
}

/** What a stop or a cancellation acts on, and where it came from. */
type StopRequest = StopTarget & {
  fromArea: boolean;
  /** A planned episode of a series rule: the rule does not plan it again (7.1). */
  rule?: boolean;
  /** «Aufnahme absagen» or «Planung entfernen» without a question: «Planung entfernt.» (14.4). */
  removed?: boolean;
  /** Where the focus goes after it went, when not to the trigger. */
  next?: string;
};

/** Typing in a field is not a key of the page. */
const isEditable = (target: EventTarget | null) =>
  target instanceof HTMLElement &&
  (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName));

/**
 * «Fernsehen» (concept 31, 11.5): the channels the active profile may watch, by number, with the
 * group choice, the programme running now with its progress and the next one. A line opens the
 * channel in full screen; the chosen group goes with it as the ring of up and down. The second
 * view is the programme guide of the group (`?view=guide`, «Programmführer» or `g`); Enter on a
 * cell watches its channel, Escape returns to the list. What is listed is the server's answer
 * (rule 12): 404 means TV is not allowed; an empty list is a plain sentence, no error.
 *
 * With a recording folder (concept 32, 14.2) the list gets the recordings area beside it (below it
 * on narrow screens, after it in the document, with the skip link «Zu den Aufnahmen») and every
 * line a button «Aufnehmen» after its star (E-M4). Without one (`state` `unset`, or no answer) the
 * page stays exactly as it was (18).
 *
 * In the guide with a recording folder (14.3) a cell opens the choice at it (E-M1): «Schauen» first,
 * then the recording's actions; `r` opens «Aufnahme programmieren»; the head gets «Aufnahmen».
 * Without one the guide is as it was (E-M9).
 */
export function LiveTvPage() {
  const { t } = useTranslation();
  const search = route.useSearch();
  const group = tvGroupOf(search);
  const view = search.view;
  const navigate = route.useNavigate();
  const list = useQuery(liveTvChannelsQuery);
  const clock = useProgrammeClock();
  const goBack = useGoBack(paths.tv(group));
  const guide = view === 'guide';
  useDocumentTitle(guide ? t('liveTv.guide') : t('liveTv.title'));
  const queryClient = useQueryClient();
  const session = useActiveSession();
  // Without the TV right the server answers 404: not asked at all then.
  const storage = useQuery({ ...liveRecordingStorageQuery, enabled: session.liveTv === true });
  const recordings = storage.data !== undefined && storage.data.state !== 'unset';
  // Unknown whether there is a folder (the storage failed): the area says so in its place, the
  // lines get no button (W-2). A folder `unset` keeps the page as it was, and so does 404 (no TV
  // right, or a server without recordings): there is no folder to speak of.
  const storageFailed =
    storage.isError && storage.data === undefined && !isApiError(storage.error, 404);
  const side = recordings || storageFailed;
  const [recordFor, setRecordFor] = useState<RecordTarget | null>(null);
  const [stopFor, setStopFor] = useState<StopRequest | null>(null);
  const [choice, setChoice] = useState<GuideCellChoice | null>(null);
  const [plannedFor, setPlannedFor] = useState<LiveRecording | null>(null);
  const [outcome, setOutcome] = useState<RecordOutcome | null>(null);
  const dialogOpen =
    recordFor !== null || stopFor !== null || choice !== null || plannedFor !== null;
  const stop = useMutation({
    mutationFn: (target: StopRequest) => stopLiveRecording(target.id),
    onSuccess: (_result, target) => {
      setOutcome({
        tone: 'info',
        text: t(
          target.running
            ? 'liveTv.recordings.done.stopped'
            : target.rule
              ? 'liveTv.recordings.done.cancelledRule'
              : target.removed
                ? 'liveTv.recordings.done.removed'
                : 'liveTv.recordings.done.cancelled',
        ),
      });
      // The card or row goes with the recording: the focus waits on «Alle» of its block.
      if (target.next) setSpatialFocus(target.next);
      else if (target.fromArea) setSpatialFocus(RUNNING_ALL_KEY);
      // The lists are read anew behind the message, not awaited (W-2).
      void invalidateAfterChange(queryClient, { queryKey: liveKey });
    },
    onError: (error) =>
      setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'recording') }),
  });

  const channels = list.data?.channels ?? [];
  const groups = list.data?.groups ?? [];
  // A group that is gone (renamed in the administration) shows «Alle».
  const shownGroup = shownGroupOf(group, groups);
  const shown = channelsOf(channels, shownGroup, groups);
  const first = shown[0];
  useNowNextRefresh(list.data?.channels, clock);

  // Back from the guide, the focus is on «Programmführer» again, where the guide was opened.
  const wasGuide = useRef(guide);
  useEffect(() => {
    const back = wasGuide.current && !guide;
    wasGuide.current = guide;
    if (!back) return undefined;
    const frame = requestAnimationFrame(() => setSpatialFocus(GUIDE_KEY));
    return () => cancelAnimationFrame(frame);
  }, [guide]);

  // `g` opens the guide from the list, as the Guide key of a remote does (11.5).
  useEffect(() => {
    if (guide || channels.length === 0 || dialogOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      if (event.altKey || event.ctrlKey || event.metaKey) return;
      if (event.key !== 'g' && event.key !== 'Guide') return;
      event.preventDefault();
      void navigate({ href: paths.tvGuide(shownGroup) });
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [channels.length, dialogOpen, guide, navigate, shownGroup]);

  // The guide's keys close the view wherever the focus is: while the list or the guide loads
  // there is no guide to hear them, and on «Senderliste» the focus is outside the guide. Not while
  // the choice at a cell or a dialog stands over it: Escape and Backspace belong to that.
  useEffect(() => {
    if (!guide || dialogOpen) return undefined;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      if (event.altKey || event.ctrlKey || event.metaKey) return;
      if (!['Escape', 'Backspace', 'g', 'Guide'].includes(event.key)) return;
      event.preventDefault();
      goBack();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [dialogOpen, goBack, guide]);

  // The recordings the marks of the guide point to: the head of the choice names the reason of a
  // waiting one and who planned it (the mark itself has only its state, V-6). The same lists as the
  // area of the page, so they come from the cache. Only the pages loaded so far are searched: a
  // recording beyond the first page shows its mark without reason and creator. The contract gives
  // the mark only `id`, `state` and `canEdit` (LiveRecordingMark); more would need the server
  // (code review H-2, a limit of the contract, noted for Marco).
  const lookup = guide && recordings;
  const upcomingList = useInfiniteQuery({ ...liveRecordingsQuery('upcoming'), enabled: lookup });
  const runningList = useInfiniteQuery({ ...liveRecordingsQuery('running'), enabled: lookup });
  const recordingOf = (id: string | undefined) =>
    id === undefined
      ? undefined
      : [...(upcomingList.data?.pages ?? []), ...(runningList.data?.pages ?? [])]
          .flatMap((entry) => entry.items)
          .find((entry) => entry.id === id);

  // After the choice or a dialog of the guide closed, the focus is on the cell again (react-aria
  // and CellMenu give it back). A cell that went meanwhile (the programme was read anew after
  // 409 `programme_changed`) cannot take it: the marked cell of the grid does.
  const settleGuideFocus = () => {
    if (!guide) return;
    requestAnimationFrame(() => {
      const active = document.activeElement;
      if (active instanceof HTMLElement && active !== document.body && active.isConnected) return;
      document
        .querySelector<HTMLElement>('[role="grid"] [role="gridcell"][tabindex="0"]')
        ?.focus({ preventScroll: true });
    });
  };

  const guideRecordings: GuideRecordings | undefined = recordings
    ? {
        onChoose: (chosen) => {
          setOutcome(null);
          setChoice(chosen);
        },
        opened: choice,
        // `r`: «Aufnahme programmieren» at once; a programme that records, is planned or has ended
        // says so.
        onRecordKey: ({ channel, programme }) => {
          if (programme?.recording) {
            setOutcome({
              tone: 'info',
              text: t(
                programme.recording.state === 'recording'
                  ? 'liveTv.recordings.choice.alreadyRecorded'
                  : 'liveTv.recordings.choice.alreadyPlanned',
              ),
            });
          } else if (programme && Date.parse(programme.end) <= Date.now()) {
            setOutcome({ tone: 'info', text: t('liveTv.recordings.choice.ended') });
          } else {
            setOutcome(null);
            setRecordFor({ channel, programme: programme ?? null });
          }
        },
      }
    : undefined;

  const onGuideAction = (action: GuideAction, chosen: GuideCellChoice) => {
    const { channel, programme } = chosen;
    const mark = programme?.recording;
    switch (action) {
      case 'watch':
        void navigate({ href: paths.tvChannel(channel.id, shownGroup) });
        break;
      case 'record':
        setRecordFor({ channel, programme: programme ?? null });
        break;
      case 'open':
        // A recording that runs plays from its start (B7), another opens its page (B5).
        if (mark?.state === 'recording') void navigate({ href: paths.tvRecordingPlay(mark.id, 0) });
        else if (mark) void navigate({ href: paths.tvRecording(mark.id) });
        break;
      case 'stop':
        if (mark && programme) {
          setStopFor({ id: mark.id, title: programme.title, running: true, fromArea: false });
        }
        break;
      case 'cancel':
        // Without a further question (14.4, «Planung entfernen»); the message follows.
        if (mark && programme && !(stop.isPending && stop.variables?.id === mark.id)) {
          stop.mutate({
            id: mark.id,
            title: programme.title,
            running: false,
            fromArea: false,
            // The mark does not say whether the recording came from the rule; a programme that a
            // rule covers stands for it (code review H-7, a limit of the contract).
            rule: programme.seriesRule !== undefined,
            removed: true,
          });
        }
        break;
      case 'rule':
        void navigate({ href: paths.tvRecordings('rules') });
        break;
    }
  };

  const states: ReactNode = (
    <>
      {list.isPending && <Skeleton shape="block" />}
      {list.isError &&
        (isApiError(list.error, 404) ? (
          <Notice title={t('liveTv.notAllowed')} />
        ) : (
          <Notice
            tone="danger"
            title={problemMessage(t, list.error)}
            actions={
              <Button icon="refresh" onPress={() => void list.refetch()}>
                {t('common.retry')}
              </Button>
            }
          />
        ))}
      {/* No channel although TV is allowed: none set up yet, or away from home only channels
          «Nur im Heimnetz» (8.6); the list cannot tell which, so one plain sentence says both. */}
      {list.isSuccess && channels.length === 0 && (
        <p className={styles.empty}>{t('liveTv.noChannelHere')}</p>
      )}
    </>
  );

  // The choice at a cell and the dialogs: outside the guide, so their keys never reach it.
  const dialogs: ReactNode = (
    <>
      {choice && (
        <Suspense fallback={null}>
          <GuideSelection
            choice={choice}
            now={clock}
            recording={recordingOf(choice.programme?.recording?.id)}
            onAction={(action) => onGuideAction(action, choice)}
            onClose={() => {
              setChoice(null);
              settleGuideFocus();
            }}
          />
        </Suspense>
      )}
      {recordFor && (
        <Suspense fallback={null}>
          <RecordDialog
            channel={recordFor.channel}
            {...(recordFor.programme === undefined ? {} : { programme: recordFor.programme })}
            now={clock}
            onClose={() => {
              setRecordFor(null);
              settleGuideFocus();
            }}
            onDone={(result) => {
              setRecordFor(null);
              setOutcome(result);
              settleGuideFocus();
            }}
          />
        </Suspense>
      )}
      {plannedFor && (
        <Suspense fallback={null}>
          <PlannedDialog
            recording={plannedFor}
            {...(plannedFor.channelId === undefined
              ? {}
              : { channel: channels.find((entry) => entry.id === plannedFor.channelId) })}
            now={clock}
            onRemove={() => {
              if (stop.isPending && stop.variables.id === plannedFor.id) return;
              stop.mutate({
                id: plannedFor.id,
                title: recordingTitle(plannedFor),
                running: false,
                fromArea: true,
                rule: plannedFor.kind === 'series',
                removed: true,
                next: UPCOMING_ALL_KEY,
              });
            }}
            onClose={() => setPlannedFor(null)}
          />
        </Suspense>
      )}
      {stopFor && (
        <Suspense fallback={null}>
          <StopRecordingDialog
            title={stopFor.title}
            running={stopFor.running}
            onConfirm={() => stop.mutate(stopFor)}
            onClose={() => {
              setStopFor(null);
              settleGuideFocus();
            }}
          />
        </Suspense>
      )}
    </>
  );

  if (guide) {
    // The guide moves its own focus (arrows by programme and channel); no spatial navigation.
    return (
      <main className={styles.page} aria-busy={list.isPending || undefined}>
        <div className={styles.head}>
          <h1 className={styles.title}>{t('liveTv.guide')}</h1>
          <div className={styles.headActions}>
            {recordings && (
              <ButtonLink variant="ghost" icon="record" href={paths.tvRecordings('upcoming')}>
                {t('liveTv.recordings.title')}
              </ButtonLink>
            )}
            <ButtonLink variant="secondary" icon="list" href={paths.tv(shownGroup)}>
              {t('liveTv.channelList')}
            </ButtonLink>
          </div>
        </div>
        {states}
        {recordings && <OutcomeRegions outcome={outcome} />}
        {shown.length > 0 && (
          <ProgrammeGuide
            channels={shown}
            onWatch={(channel) => void navigate({ href: paths.tvChannel(channel.id, shownGroup) })}
            onClose={goBack}
            className={styles.guidePage}
            {...(guideRecordings ? { recordings: guideRecordings } : {})}
          />
        )}
        {dialogs}
      </main>
    );
  }

  // The recording whose stop is on its way: its buttons wait, no second call (H-7).
  const stopping = stop.isPending ? (stop.variables?.id ?? null) : null;

  const rowAction: ChannelRowAction | undefined = recordings
    ? (channel, keys) => (
        <RecordButton
          channel={channel}
          keys={keys}
          now={clock}
          stopping={stopping}
          onRecord={(chosen) => {
            setOutcome(null);
            setRecordFor({ channel: chosen });
          }}
          onStop={(target) => {
            setOutcome(null);
            setStopFor({ ...target, fromArea: false });
          }}
        />
      )
    : undefined;

  const channelList = channels.length > 0 && (
    <ChannelList
      channels={channels}
      groups={groups}
      group={shownGroup}
      onGroup={(next) => void navigate({ search: tvGroupSearch(next), replace: true })}
      hrefOf={(channel) => paths.tvChannel(channel.id, shownGroup)}
      focusKey={LIST_KEY}
      now={clock}
      rowNote={
        recordings ? (channel) => <RecordingNote channel={channel} now={clock} /> : undefined
      }
      rowAction={rowAction}
    />
  );

  return (
    <SpatialPage
      defaultFocusKey={
        first ? channelRowKey(LIST_KEY, first.id) : groupChipKey(LIST_KEY, undefined)
      }
    >
      <main className={styles.page} aria-busy={list.isPending || undefined}>
        <div className={styles.head}>
          <h1 className={styles.title}>{t('liveTv.title')}</h1>
          {channels.length > 0 && (
            <SpatialButtonLink
              focusKey={GUIDE_KEY}
              variant="secondary"
              icon="grid"
              href={paths.tvGuide(shownGroup)}
            >
              {t('liveTv.guide')}
            </SpatialButtonLink>
          )}
        </div>
        {/* One shape of the tree with and without a recording folder (W-1): the list stays the
            same element when the storage answers after the channels or the folder comes or goes,
            and keeps the focus. Without a folder both wrappers are `display: contents`: the page
            lays out exactly as it did. */}
        {recordings && (
          <SkipLink href={`#${RECORDINGS_AREA_ID}`}>{t('liveTv.recordings.area.skip')}</SkipLink>
        )}
        <div className={side ? styles.columnsFrame : styles.contents}>
          <div className={side ? styles.columns : styles.contents}>
            <div className={side ? styles.listColumn : styles.contents}>
              {states}
              {channelList}
            </div>
            {/* The result of an order or a stop: live regions that are always there (announced
              also the first time; failures at once), beside the list above the area on wide
              screens. */}
            {recordings && (
              <div className={styles.outcome}>
                <OutcomeRegions outcome={outcome} />
              </div>
            )}
            {storageFailed && (
              <div className={styles.areaSlot}>
                <RecordingsAreaFailed onRetry={() => void storage.refetch()} />
              </div>
            )}
            {recordings && storage.data && (
              <div className={styles.areaSlot}>
                <RecordingsArea
                  storage={storage.data}
                  channels={channels}
                  now={clock}
                  stopping={stopping}
                  onStop={(recording) => {
                    setOutcome(null);
                    setStopFor({
                      id: recording.id,
                      title: recordingTitle(recording),
                      running: recording.state === 'recording',
                      fromArea: true,
                    });
                  }}
                  onPlanned={(recording) => {
                    setOutcome(null);
                    setPlannedFor(recording);
                  }}
                />
              </div>
            )}
          </div>
        </div>
      </main>
      {dialogs}
    </SpatialPage>
  );
}
