import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { codeMessage, problemMessage } from '@/api/errors';
import { paths, tvGroupOf, tvGroupSearch, type TvGroup } from '@/app/paths';
import { useRadio } from '@/app/radio/useRadio';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import { useWheelVolume } from '@/features/player/useWheelVolume';
import { usePlayerLayout, volumeIsReadOnly } from '@/features/player/layout';
import { useFullscreen } from '@/features/player/useFullscreen';
import { Button, ButtonLink, Chip, setSpatialFocus, SpatialPage } from '@/ui';
import { VOLUME_STEP } from '@/ui/aria';
import { ChannelList, channelRowKey, groupChipKey } from './ChannelList';
import type { LiveTvError } from './failure';
import { offersRetry } from './failure';
import {
  cellKeyNotice,
  guidePick,
  recordKeyNotice,
  useMarkedRecordings,
  useStopRecording,
  type StopRequest,
} from './guideChoice';
import { EmptyGroup, GroupChoice, groupChoiceValue } from './GroupChoice';
import type { GuideAction } from './GuideSelection';
import { liveTvKeyAction } from './keys';
import { LiveFrame } from './LiveFrame';
import { OutcomeRegions } from './OutcomeRegions';
import { isBehind, lagOf, type LivePlaybackState } from './playback';
import { ProgrammeGuide, type GuideCellChoice, type GuideRecordings } from './ProgrammeGuide';
import { nowNextAt, type LiveProgramme } from './programme';
import {
  channelsOf,
  liveRecordingStorageQuery,
  liveTvChannelsQuery,
  shownGroupOf,
  type LiveChannel,
  type LiveGroup,
} from './queries';
import type { RecordOutcome } from './RecordDialog';
import { markOf, type StopTarget } from './RecordButton';
import { useLiveTv } from './useLiveTv';
import { useLiveVolume } from './useLiveVolume';
import { useNowNextRefresh, useProgrammeClock } from './useProgrammeClock';
import { useOverlay } from './useOverlay';
import styles from './LiveTv.module.css';

const RecordDialog = lazy(() =>
  import('./RecordDialog').then((module) => ({ default: module.RecordDialog })),
);
const GuideSelection = lazy(() =>
  import('./GuideSelection').then((module) => ({ default: module.GuideSelection })),
);
const StopRecordingDialog = lazy(() =>
  import('./StopRecordingDialog').then((module) => ({ default: module.StopRecordingDialog })),
);

const route = getRouteApi('/_authed/_active/tv/$channelId');

/** What «Aufnehmen» records: the channel, from the guide its programme (null: none there). */
interface RecordTarget {
  channel: LiveChannel;
  programme?: LiveProgramme | null;
  /** When it was asked for: the page's clock may lag behind a change of programme (H-1). */
  at: number;
}

/**
 * A stop or a cancellation (also from the choice of the guide «Aufnahme absagen» without a
 * question), with the channel shown when it was given: its answer belongs there (hint 18).
 */
type ChannelStop = StopRequest & { on: LiveChannel['id'] };

/** A message over the picture goes after this long; a new one starts it again. */
const OUTCOME_MS = 8000;

/** Prefix of the focus keys of the list over the picture. */
const LAYER_KEY = 'tv-layer';

/** The message of a state that ended the attempts (11.5, the same names on every client). */
function errorMessage(t: TFunction, error: LiveTvError): string {
  switch (error) {
    case 'disturbed':
      return t('liveTv.disturbed');
    case 'noSignal':
      return t('liveTv.noSignal');
    case 'slotsBusy':
      return t('liveTv.slotsBusy');
    case 'notAllowed':
      return t('liveTv.notAllowed');
    case 'watchLimit':
      return codeMessage(t, 'watch_limit_reached') ?? t('liveTv.disturbed');
    case 'streamLimit':
      return codeMessage(t, 'stream_limit_reached') ?? t('liveTv.disturbed');
    case 'sandbox':
      return codeMessage(t, 'sandbox') ?? t('liveTv.disturbed');
    case 'notPlayable':
      return t('liveTv.notPlayable');
    case 'conversionsBusy':
      return t('liveTv.conversionsBusy');
    case 'signedOut':
      return codeMessage(t, 'unauthenticated') ?? t('liveTv.disturbed');
  }
}

/** The line of the pause: a hint first, then why the store stopped, then «Pausiert». */
function pauseText(t: TFunction, state: LivePlaybackState): string | null {
  switch (state.notice) {
    case 'toLive':
      return t('liveTv.pauseToLive');
    case 'expired':
      return t('liveTv.pauseExpired');
    case 'failed':
      return t('liveTv.pauseFailed');
    case 'refused.off':
      return t('liveTv.pauseRefused.off');
    case 'refused.full':
      return t('liveTv.pauseRefused.full');
    case 'refused.unusable':
      return t('liveTv.pauseRefused.unusable');
    case 'refused.limit':
      return t('liveTv.pauseRefused.limit');
    case null:
      break;
  }
  if (state.end === 'full') return t('liveTv.pauseBufferFull');
  if (state.end === 'source') return t('liveTv.pauseSourceLost');
  return state.paused ? t('liveTv.paused') : null;
}

/** A lag as «4:12» (or «1:04:12»), whole seconds. */
export function lagText(ms: number): string {
  const total = Math.floor(ms / 1000);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = String(total % 60).padStart(2, '0');
  return hours > 0
    ? `${hours}:${String(minutes).padStart(2, '0')}:${seconds}`
    : `${minutes}:${seconds}`;
}

/** Typing in a field is not a key of the player. */
const isEditable = (target: EventTarget | null) =>
  target instanceof HTMLElement &&
  (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName));

/** A focused button or link activates itself with Enter. */
const isActivatable = (target: EventTarget | null) =>
  target instanceof HTMLElement && target.closest('button, a') !== null;

interface ListLayerProps {
  channels: readonly LiveChannel[];
  /** The clock of the progress bars. */
  now: number;
  groups: readonly LiveGroup[];
  group: TvGroup;
  current: number;
  onGroup: (group: TvGroup) => void;
  onWatch: (channel: LiveChannel) => void;
  onClose: () => void;
}

/**
 * The channel list over the picture (11.5): OK or ← opens it, a line switches the channel, Escape
 * closes it. Its arrow keys belong to the list (spatial navigation runs while it is open).
 */
function ListLayer({
  channels,
  now,
  groups,
  group,
  current,
  onGroup,
  onWatch,
  onClose,
}: ListLayerProps) {
  const { t } = useTranslation();
  const inRing = channelsOf(channels, group, groups).some((channel) => channel.id === current);
  const start = inRing ? channelRowKey(LAYER_KEY, current) : groupChipKey(LAYER_KEY, group);
  useEffect(() => {
    const frame = requestAnimationFrame(() => setSpatialFocus(start));
    return () => cancelAnimationFrame(frame);
    // Only on opening: later the reader moves the focus.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <SpatialPage defaultFocusKey={start}>
      {/* Escape from any line or chip of the list bubbles here and closes the layer. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <section
        className={styles.layer}
        aria-label={t('liveTv.channelList')}
        onKeyDown={(event) => {
          if (event.key !== 'Escape' && event.key !== 'Backspace') return;
          event.preventDefault();
          event.stopPropagation();
          onClose();
        }}
      >
        <div className={styles.layerHead}>
          <h2 className={styles.layerTitle}>{t('liveTv.channelList')}</h2>
          <Button variant="ghost" icon="close" onPress={onClose}>
            {t('common.close')}
          </Button>
        </div>
        <ChannelList
          channels={channels}
          groups={groups}
          group={group}
          onGroup={onGroup}
          hrefOf={(channel) => paths.tvChannel(channel.id, group)}
          current={current}
          onWatch={(channel, event: MouseEvent<HTMLAnchorElement>) => {
            if (event.metaKey || event.ctrlKey || event.shiftKey || event.button !== 0) return;
            event.preventDefault();
            onWatch(channel);
          }}
          focusKey={LAYER_KEY}
          now={now}
        />
      </section>
    </SpatialPage>
  );
}

interface GuideLayerProps {
  /** Every channel (the choice of the group), and the ring: those of the group shown. */
  all: readonly LiveChannel[];
  channels: readonly LiveChannel[];
  groups: readonly LiveGroup[];
  group: TvGroup;
  onGroup: (group: TvGroup) => void;
  current: number;
  onWatch: (channel: LiveChannel) => void;
  onClose: () => void;
  /** With a recording folder: the choice at a cell as in the guide of «Fernsehen» (E-M1). */
  recordings?: GuideRecordings;
}

/**
 * The programme guide over the picture (11.5): `g` opens it, Enter on any cell switches to that
 * channel, Escape or `g` closes it. Its keys belong to the guide; the picture keeps playing. The
 * group choice changes the group of the ring, as in the list over the picture (E-M23).
 */
function GuideLayer({
  all,
  channels,
  groups,
  group,
  onGroup,
  current,
  onWatch,
  onClose,
  recordings,
}: GuideLayerProps) {
  const { t } = useTranslation();
  return (
    // Not a stop of Tab where it scrolls (Firefox makes it one).
    <section className={styles.guideLayerFrame} aria-label={t('liveTv.guide')} tabIndex={-1}>
      <div className={styles.layerHead}>
        <h2 className={styles.layerTitle}>{t('liveTv.guide')}</h2>
        <Button variant="ghost" icon="close" aria-label={t('liveTv.guideClose')} onPress={onClose}>
          {t('common.close')}
        </Button>
      </div>
      <GroupChoice channels={all} groups={groups} group={group} onGroup={onGroup} row />
      <ProgrammeGuide
        channels={channels}
        group={groupChoiceValue(group)}
        current={current}
        onWatch={onWatch}
        onClose={onClose}
        className={styles.guideLayer}
        empty={<EmptyGroup group={group} />}
        {...(recordings ? { recordings } : {})}
      />
    </section>
  );
}

/**
 * A TV channel in full screen (concept 31, 11.3 to 11.5): hls.js in the live setting, the overlay
 * with number and name at every change (4 s from the first picture on), the states of 11.5 and the
 * keys of the TV (↑/↓ switch, digits pick a number, Enter or ← open the list over the picture, →
 * the overlay, Escape closes the overlay, else leaves) with the switching rules of 6.4: the overlay
 * at once, a held key loads on release, a scarce source after 0.4 s without a key, digits after
 * 1.5 s. Starting TV stops the radio (11.1). Space pauses and resumes, `l` jumps to live: the
 * server stores the pause (package 11) and the browser loads nothing meanwhile; the overlay shows
 * the lag the server names («−4:12») instead of «LIVE», a refusal says its reason while the picture
 * stays live, and at the end of a stopped store's stored part the picture goes live with a hint. The overlay shows the programme now with its progress and the next one; `g` (or
 * «Programmführer») opens the guide of the group over the picture (package 6). The volume is the
 * library player's control and level (useLiveVolume): `m` mutes, the wheel over the picture and
 * the focused slider (←/→, and ↑/↓ there instead of a channel step) change the level. The overlay
 * is the library player's frame (LiveFrame, variant A of 15 December 2026), with its full screen
 * (the button and `f`); it steps back while the channel list lies over the picture.
 */
export function LiveTvChannelPage() {
  const { t } = useTranslation();
  const { channelId: param } = route.useParams();
  const group = tvGroupOf(route.useSearch());
  const navigate = route.useNavigate();
  const channelId = Number(param);
  const list = useQuery(liveTvChannelsQuery);
  const goBack = useGoBack(paths.tv(group));
  const video = useRef<HTMLVideoElement>(null);
  const listButton = useRef<HTMLButtonElement>(null);
  const [listOpen, setListOpen] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  // The element focused when the guide opened gets the focus back when it closes.
  const guideReturn = useRef<HTMLElement | null>(null);
  const clock = useProgrammeClock();
  const [ringGroup, setRingGroup] = useState(group);
  const slider = useRef<HTMLDivElement>(null);
  const sound = useLiveVolume(video);
  // Safari on the iPhone does not let a page set the volume: only the mute (11.2).
  const [muteOnly] = useState(() => volumeIsReadOnly());
  // The library player's layouts and full screen (variant A of 15 December 2026).
  const layout = usePlayerLayout();
  const { fullscreen, toggleFullscreen } = useFullscreen();

  const all = list.data?.channels;
  const groups = useMemo(() => list.data?.groups ?? [], [list.data?.groups]);
  const shownGroup = shownGroupOf(ringGroup, groups);
  const channels = useMemo(
    () => (all ? { all, ring: channelsOf(all, shownGroup, groups) } : null),
    [all, shownGroup, groups],
  );
  const onChoose = useCallback(
    (id: number) => {
      if (id === Number(param) && shownGroup === group) return;
      void navigate({
        params: { channelId: String(id) },
        search: tvGroupSearch(shownGroup),
        replace: true,
      });
    },
    [group, navigate, param, shownGroup],
  );
  const { state, zap, playback, zapping } = useLiveTv(video, { channelId, channels, onChoose });
  // A pause keeps the overlay: it stays while the picture stands.
  const overlay = useOverlay(zap.changes, state.playing && !state.paused);
  const behind = isBehind(state);
  // The lag grows in a pause: the overlay counts it each second.
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!state.paused) return undefined;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [state.paused]);
  const lagMs = lagOf(state, Math.max(now, state.pausedAt ?? 0));
  const lag = behind ? lagText(lagMs) : null;
  const showOverlay = overlay.show;
  useEffect(() => {
    if (state.notice) showOverlay();
  }, [state.notice, showOverlay]);

  // TV starts: the radio stops (11.1), as when a film starts.
  const stopRadio = useRadio().stop;
  useEffect(() => {
    stopRadio();
  }, [stopRadio]);

  const shownId = zap.channelId ?? state.channelId ?? channelId;
  const channel = all?.find((entry) => entry.id === shownId);
  useNowNextRefresh(channel ? [channel] : undefined, clock);
  const known = all?.some((entry) => entry.id === channelId) ?? false;
  useDocumentTitle(channel?.name ?? t('liveTv.title'));

  // The first focus: the button of the list, so Enter opens it as OK does on the TV.
  useEffect(() => {
    listButton.current?.focus({ preventScroll: true });
  }, [known]);

  // Every change of the sound shows the overlay, where the control says the level.
  const { setVolume, step: stepVolume, toggleMute } = sound;
  const changeVolume = useCallback(
    (delta: number) => {
      stepVolume(delta);
      showOverlay();
    },
    [showOverlay, stepVolume],
  );
  const onWheel = useWheelVolume(video, changeVolume);
  const onVolumeChange = useCallback(
    (level: number) => {
      setVolume(level);
      showOverlay();
    },
    [setVolume, showOverlay],
  );
  const onToggleMute = useCallback(() => {
    toggleMute();
    showOverlay();
  }, [showOverlay, toggleMute]);

  const closeList = useCallback(() => {
    setListOpen(false);
    requestAnimationFrame(() => listButton.current?.focus({ preventScroll: true }));
  }, []);

  const openGuide = useCallback(() => {
    const active = document.activeElement;
    guideReturn.current = active instanceof HTMLElement && active !== document.body ? active : null;
    setGuideOpen(true);
  }, []);
  const [outcome, setOutcome] = useState<RecordOutcome | null>(null);
  // Over the guide a message with a way lasts until the next action there: another cell, day or
  // group, or the guide closes (W-6). On a phone it lies over the days meanwhile.
  const dropWay = useCallback(
    () => setOutcome((before) => (before?.toRecordings ? null : before)),
    [setOutcome],
  );
  const closeGuide = useCallback(() => {
    dropWay();
    setGuideOpen(false);
    requestAnimationFrame(() => {
      const back = guideReturn.current?.isConnected ? guideReturn.current : listButton.current;
      back?.focus({ preventScroll: true });
    });
  }, [dropWay]);
  const layerOpen = listOpen || guideOpen;
  // The message over the picture is unseen under the list and with the hidden controls. Over the
  // guide it is seen: an order given there may be refused (N-3).
  const outcomeCovered = listOpen || (!guideOpen && !overlay.visible);

  // Recordings (concept 32, 14.5; package 6 step B7): only with a recording folder. Without the TV
  // right the server answers 404, so the storage is not asked then; a folder `unset`, no answer or
  // a failure keep the player as it was (18, E-M9). The server decides the marks (rule 12).
  const session = useActiveSession();
  const storage = useQuery({ ...liveRecordingStorageQuery, enabled: session.liveTv === true });
  const recordings = storage.data !== undefined && storage.data.state !== 'unset';
  const [recordFor, setRecordFor] = useState<RecordTarget | null>(null);
  const [stopFor, setStopFor] = useState<StopTarget | null>(null);
  const [choice, setChoice] = useState<GuideCellChoice | null>(null);
  // A message belongs to the channel it was given on: a change of channel drops it (N-3).
  const [outcomeChannel, setOutcomeChannel] = useState(shownId);
  if (outcomeChannel !== shownId) {
    setOutcomeChannel(shownId);
    setOutcome(null);
  }
  const dialogOpen = recordFor !== null || stopFor !== null || choice !== null;
  // A message over the picture goes after a while (and with the page); one with the way to
  // «Aufnahmen» stays until the next action, so the way can be taken (W-6; `dropWay`).
  useEffect(() => {
    if (!outcome || outcome.toRecordings) return undefined;
    const timer = setTimeout(() => setOutcome(null), OUTCOME_MS);
    return () => clearTimeout(timer);
  }, [outcome]);
  // The marks of the channels and the guide are read anew behind the message (W-2). The answer
  // of a stop is said only on the channel it was given on (hint 18 of the final review).
  const shownIdNow = useRef(shownId);
  useEffect(() => {
    shownIdNow.current = shownId;
  });
  const stop = useStopRecording<ChannelStop>((next, target) => {
    if (target.on === shownIdNow.current) setOutcome(next);
  });
  // The mark of the programme now on the channel shown: «● Aufnahme» and the button's state.
  const shownMark = recordings && channel ? markOf(channel, clock) : undefined;
  // `r` and «Aufnehmen»: «Aufnahme programmieren» for the programme now, or why not. The channel
  // shown is read when the key comes, so the keys' listener is not set up anew at each change.
  const shownChannel = useRef(channel);
  useEffect(() => {
    shownChannel.current = channel;
  });
  const recordNow = useCallback(() => {
    const current = shownChannel.current;
    if (!current) return;
    const at = Date.now();
    const notice = recordKeyNotice(t, { programme: nowNextAt(current, at).now }, at);
    setOutcome(notice);
    if (!notice) setRecordFor({ channel: current, at });
  }, [t]);

  // After the choice or a dialog of the guide closed, the focus is on the cell again (react-aria
  // and CellMenu give it back). A cell that went meanwhile cannot take it: the marked cell does.
  const settleGuideFocus = useCallback(() => {
    if (!guideOpen) return;
    requestAnimationFrame(() => {
      const active = document.activeElement;
      if (active instanceof HTMLElement && active !== document.body && active.isConnected) return;
      document
        .querySelector<HTMLElement>('[role="grid"] [role="gridcell"][tabindex="0"]')
        ?.focus({ preventScroll: true });
    });
  }, [guideOpen]);
  const recordingOf = useMarkedRecordings(guideOpen && recordings);
  const guideRecordings: GuideRecordings | undefined = recordings
    ? {
        onChoose: (chosen) => {
          setOutcome(null);
          setChoice(chosen);
        },
        opened: choice,
        onRecordKey: (chosen) => {
          const at = Date.now();
          const notice = cellKeyNotice(t, chosen, at);
          setOutcome(notice);
          if (!notice)
            setRecordFor({ channel: chosen.channel, programme: chosen.programme ?? null, at });
        },
        onMove: dropWay,
      }
    : undefined;

  // The keys that close a layer close it wherever the focus is: a key the layer does not see
  // (before the list's first line has the focus, a frame after opening; on the page after the
  // frame went inert) reaches the page, which closes the open layer as well. Escape and Backspace
  // close either; `g` closes the guide as it opened it.
  useEffect(() => {
    // Not while the choice at a cell or a dialog stands over it: Escape belongs to that (B7).
    if (!layerOpen || dialogOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      if (event.altKey || event.ctrlKey || event.metaKey) return;
      const guideKey = guideOpen && (event.key === 'g' || event.key === 'Guide');
      if (event.key !== 'Escape' && event.key !== 'Backspace' && !guideKey) return;
      event.preventDefault();
      if (guideOpen) closeGuide();
      else closeList();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [closeGuide, closeList, dialogOpen, guideOpen, layerOpen]);

  // Space and `l` belong to the player even on a focused button (Space would press it), so they
  // are taken before the controls see them; Enter still presses a button.
  useEffect(() => {
    if (layerOpen || dialogOpen) return;
    const onPlayerKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      const action = liveTvKeyAction(event);
      if (action?.kind !== 'pause' && action?.kind !== 'live') return;
      event.preventDefault();
      event.stopPropagation();
      if (event.repeat) return;
      if (action.kind === 'pause') playback.togglePause();
      else playback.toLive();
      overlay.show();
    };
    window.addEventListener('keydown', onPlayerKey, true);
    return () => window.removeEventListener('keydown', onPlayerKey, true);
  }, [dialogOpen, layerOpen, overlay, playback]);

  useEffect(() => {
    if (layerOpen || dialogOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      if (event.key === 'Tab') {
        overlay.show();
        return;
      }
      const action = liveTvKeyAction(event);
      if (!action) return;
      switch (action.kind) {
        case 'step':
          event.preventDefault();
          // On the focused slider ↑/↓ change the volume, as in the library player.
          if (event.target === slider.current) {
            changeVolume(action.delta * VOLUME_STEP);
            return;
          }
          // A held key's repeats show the channels it passes; it loads when the key goes up.
          zapping.step(action.delta, event.repeat);
          return;
        case 'digit':
          event.preventDefault();
          zapping.digit(action.digit);
          return;
        case 'confirm':
          // A direct entry ends first; a focused button takes Enter itself.
          if (zapping.confirm()) {
            event.preventDefault();
            return;
          }
          if (isActivatable(event.target)) return;
          event.preventDefault();
          setListOpen(true);
          return;
        case 'list':
          event.preventDefault();
          setListOpen(true);
          return;
        case 'info':
          event.preventDefault();
          overlay.show();
          return;
        case 'guide':
          event.preventDefault();
          if (channels) openGuide();
          return;
        case 'back':
          event.preventDefault();
          if (zap.digits !== null) zapping.cancel();
          else if (!overlay.hide()) goBack();
          return;
        case 'mute':
          event.preventDefault();
          if (!event.repeat) onToggleMute();
          return;
        case 'fullscreen':
          event.preventDefault();
          if (!event.repeat) toggleFullscreen();
          return;
        case 'record':
          // Only with a recording folder; without one `r` stays the browser's.
          if (!recordings) return;
          event.preventDefault();
          if (!event.repeat) recordNow();
          overlay.show();
          return;
        case 'pause':
        case 'live':
          // Taken by onPlayerKey before.
          return;
      }
    };
    const onKeyUp = (event: KeyboardEvent) => {
      if (event.target === slider.current) return;
      if (liveTvKeyAction(event)?.kind === 'step') zapping.release();
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
    };
  }, [
    changeVolume,
    channels,
    dialogOpen,
    goBack,
    layerOpen,
    onToggleMute,
    openGuide,
    overlay,
    recordNow,
    recordings,
    toggleFullscreen,
    zap.digits,
    zapping,
  ]);

  const message = state.error
    ? errorMessage(t, state.error)
    : state.running.length > 0
      ? t('liveTv.slotsBusyWatch')
      : null;
  // The list answers whether TV is allowed (rule 12): 404 reads «nicht erlaubt», as an unknown
  // channel does; any other failure (the net, a 5xx) says what happened and offers «Nochmals».
  const unknown = (list.isSuccess && !known) || (list.isError && isApiError(list.error, 404));
  const listFailed = list.isError && !unknown;

  // The pick of the choice at a cell of the guide over the picture (as on «Fernsehen», E-M1).
  const onGuideAction = (action: GuideAction, chosen: GuideCellChoice) => {
    const pick = guidePick(action, chosen);
    switch (pick?.kind) {
      case 'watch':
        // «Schauen» switches to the channel, as Enter on a cell did before.
        setChoice(null);
        zapping.play(chosen.channel.id);
        closeGuide();
        break;
      case 'record':
        setRecordFor({ channel: chosen.channel, programme: pick.programme, at: Date.now() });
        break;
      case 'go':
        void navigate({ href: pick.href });
        break;
      case 'stop':
        setStopFor(pick.target);
        break;
      case 'cancel':
        // Without a further question (14.4); the message follows.
        if (!(stop.isPending && stop.variables?.id === pick.target.id)) {
          stop.mutate({ ...pick.target, rule: pick.rule, removed: true, on: shownId });
        }
        break;
      case undefined:
        break;
    }
  };

  // «Aufnehmen» in the frame (14.5, `#web/player-live-aufnahme`): as the film's panel buttons the
  // word beside the icon, on a phone the icon alone. While the programme now records or waits the
  // button ends or calls it off with the right of the server, else it opens the recording.
  const phone = layout === 'phone';
  let recordControl: ReactNode = null;
  if (recordings && channel) {
    if (shownMark && !shownMark.mark.canEdit) {
      const label = t('liveTv.recordings.choice.open');
      recordControl = (
        <ButtonLink
          variant="ghost"
          icon="chevronRight"
          href={paths.tvRecording(shownMark.mark.id)}
          {...(phone ? { iconOnly: true, 'aria-label': label } : {})}
        >
          {!phone && label}
        </ButtonLink>
      );
    } else if (shownMark) {
      const running = shownMark.mark.state === 'recording';
      const label = t(
        running ? 'liveTv.recordings.choice.stop' : 'liveTv.recordings.choice.cancel',
      );
      recordControl = (
        <Button
          variant="ghost"
          icon="stop"
          iconOnly={phone}
          aria-label={phone ? label : undefined}
          // Focusable while its stop is on its way: the question returns the focus here (N-1).
          isWaiting={stop.isPending && stop.variables.id === shownMark.mark.id}
          onPress={() => {
            setOutcome(null);
            setStopFor({ id: shownMark.mark.id, title: shownMark.title, running });
          }}
        >
          {!phone && label}
        </Button>
      );
    } else {
      const label = t('liveTv.recordings.choice.record');
      recordControl = (
        <Button
          variant="ghost"
          icon="record"
          iconOnly={phone}
          aria-label={phone ? label : undefined}
          onPress={recordNow}
        >
          {!phone && label}
        </Button>
      );
    }
  }
  // Not over an open layer: the list or the guide covers the frame (H-5 of the design review).
  const recordingMark =
    shownMark?.mark.state === 'recording' && !layerOpen ? (
      <span className={styles.recordingMark}>
        <Chip tone="danger" icon="record">
          {t('liveTv.recordings.player.liveMark')}
        </Chip>
      </span>
    ) : undefined;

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
            now={Math.max(clock, recordFor.at)}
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
      {stopFor && (
        <Suspense fallback={null}>
          <StopRecordingDialog
            title={stopFor.title}
            running={stopFor.running}
            onConfirm={() => stop.mutate({ ...stopFor, on: shownId })}
            onClose={() => {
              setStopFor(null);
              settleGuideFocus();
            }}
          />
        </Suspense>
      )}
    </>
  );

  return (
    // A tap or a pointer move shows the overlay; the keyboard has → and Tab for it.
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div
      className={styles.player}
      data-overlay={overlay.visible ? 'shown' : 'hidden'}
      data-layout={layout}
      onPointerMove={overlay.show}
      onWheel={onWheel}
      onClick={(event) => {
        // A tap on the picture shows the overlay (the phone, 11.5).
        if (event.target === event.currentTarget || event.target === video.current) overlay.show();
      }}
    >
      {/* Live TV has no caption track (subtitles are not part of packages 2 to 8, 21.6). */}
      {/* Hidden from the reader and no stop of Tab: Firefox makes a video without controls one. */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <video ref={video} className={styles.video} playsInline aria-hidden="true" tabIndex={-1} />

      {state.loading && !state.error && state.running.length === 0 && (
        <p className={styles.center} role="status" data-covered={guideOpen || undefined}>
          {t('liveTv.loading')}
        </p>
      )}

      {(message || unknown || listFailed) && (
        <div className={styles.center} role="status" data-covered={guideOpen || undefined}>
          {/* «Hier nicht abspielbar» is the name of the state (11.5), the sentence says why. */}
          {state.error === 'notPlayable' && !unknown && !listFailed && (
            <p className={styles.messageTitle}>{t('liveTv.notPlayableHere')}</p>
          )}
          <p className={state.error === 'notPlayable' ? styles.messageDetail : styles.messageTitle}>
            {unknown
              ? t('liveTv.notAllowed')
              : listFailed
                ? problemMessage(t, list.error)
                : message}
          </p>
          {listFailed && (
            <Button icon="refresh" onPress={() => void list.refetch()}>
              {t('liveTv.retry')}
            </Button>
          )}
          {state.running.length > 0 && (state.error === null || state.error === 'slotsBusy') && (
            <ul className={styles.running}>
              {state.running.map((ref) => (
                <li key={ref.id}>
                  <ButtonLink
                    variant="secondary"
                    href={paths.tvChannel(ref.id, shownGroup)}
                    onClick={(event) => {
                      event.preventDefault();
                      zapping.play(ref.id);
                    }}
                  >
                    {ref.name}
                  </ButtonLink>
                </li>
              ))}
            </ul>
          )}
          {state.error && offersRetry[state.error] && (
            <Button icon="refresh" onPress={() => playback.retry()}>
              {t('liveTv.retry')}
            </Button>
          )}
        </div>
      )}

      {zap.digits !== null && (
        <p className={styles.digits} role="status">
          {t('liveTv.directEntry', { digits: zap.digits })}
        </p>
      )}

      <LiveFrame
        layout={layout}
        hidden={!overlay.visible || layerOpen}
        inert={layerOpen}
        channel={channel}
        clock={Math.max(clock, now)}
        lagMs={behind ? lagMs : null}
        lag={lag}
        playing={state.playing}
        paused={state.paused}
        pauseText={pauseText(t, state)}
        canPause={state.playing || state.paused}
        ready={channels !== null}
        fullscreen={fullscreen}
        sound={{
          volume: sound.volume,
          muted: sound.muted,
          onVolumeChange,
          onToggleMute,
          muteOnly,
          sliderRef: slider,
        }}
        listButtonRef={listButton}
        onBack={goBack}
        onTogglePause={() => playback.togglePause()}
        onToLive={() => playback.toLive()}
        onStep={(delta) => zapping.step(delta)}
        onOpenList={() => setListOpen(true)}
        onOpenGuide={openGuide}
        onToggleFullscreen={toggleFullscreen}
        onFocus={overlay.show}
        recordingMark={recordingMark}
        recordControl={recordControl}
      />

      {/* Always there with a folder, so the first message is announced; empty they take no room. */}
      {recordings && (
        // Under the open list it stays in place but unseen (H-5): its regions still speak, and
        // the message is there again when the list closes. The guide has it under its head.
        // It goes with the hidden controls as well and is there again with them (N-3).
        <div
          className={styles.playerOutcome}
          data-covered={outcomeCovered || undefined}
          data-guide={guideOpen || undefined}
        >
          <OutcomeRegions outcome={outcome} covered={outcomeCovered} />
        </div>
      )}

      {listOpen && all && (
        <ListLayer
          channels={all}
          now={clock}
          groups={groups}
          group={shownGroup}
          current={shownId}
          onGroup={setRingGroup}
          onWatch={(chosen) => {
            zapping.play(chosen.id);
            closeList();
          }}
          onClose={closeList}
        />
      )}

      {guideOpen && channels && (
        <GuideLayer
          all={channels.all}
          channels={channels.ring}
          groups={groups}
          group={shownGroup}
          onGroup={(next) => {
            dropWay();
            setRingGroup(next);
          }}
          current={shownId}
          onWatch={(chosen) => {
            zapping.play(chosen.id);
            closeGuide();
          }}
          onClose={closeGuide}
          {...(guideRecordings ? { recordings: guideRecordings } : {})}
        />
      )}

      {dialogs}
    </div>
  );
}
