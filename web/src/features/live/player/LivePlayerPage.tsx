import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import {
  useCallback,
  useEffect,
  useEffectEvent,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type KeyboardEvent as ReactKeyboardEvent,
} from 'react';
import { useTranslation } from 'react-i18next';
import { api, apiUrl, request } from '@/api/client';
import { paths } from '@/app/paths';
import { useRadio } from '@/app/radio/useRadio';
import { useActiveSession } from '@/app/session';
import { useControlsVisibility } from '@/features/player/useControlsVisibility';
import { useFullscreen } from '@/features/player/useFullscreen';
import { useVolume } from '@/features/player/useVolume';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  blocksPlay,
  Button,
  ButtonLink,
  ChannelNumberEntry,
  ChannelZapList,
  Chip,
  Icon,
  LiveIndicator,
  LiveShiftIndicator,
  NowNextBanner,
  ProgressBar,
  type MenuOption,
  SelectField,
  type ZapChannel,
} from '@/ui';
import { MenuButton, VolumeControl } from '@/ui/aria';
import {
  channelCaption,
  channelStatus,
  channelLogo,
  channelTitle,
  channelWatchAction,
} from '../labels';
import { LiveNotFound } from '../LiveNotFound';
import { programmeQuery } from '../programmes';
import {
  liveChannelListQuery,
  liveChannelQuery,
  liveFacetsQuery,
  liveKeys,
  type LiveChannel,
} from '../queries';
import {
  elapsedText,
  isPlannedState,
  runningOn,
  runningRecordingsQuery,
  useExtendRecording,
  useInstantDialog,
  useRecordEntries,
} from '../recordActions';
import { groupList, groupOfList, liveQueryParams, searchOfList } from '../search';
import { clockOf, progressOf, rangeOf } from '../time';
import { liveApi } from './api';
import { askBeforeSwitch, stopAskingBeforeSwitch } from './askPref';
import { liveCapabilities } from './capabilities';
import {
  LiveController,
  shownChannel,
  type LiveSnapshot,
  type LiveStartingReason,
} from './controller';
import { createLiveEngine } from './engine';
import { liveKeyAction, LIVE_KEY_HELP, LIVE_RECORD_KEY_HELP, LIVE_SHIFT_KEY_HELP } from './keymap';
import { ProgrammeOverlay } from './ProgrammeOverlay';
import type { LiveTuneDirection } from './measure';
import { shownOffset, spokenOffset } from './shiftText';
import { PRESS_AGAIN_MS, SwitchQuestion } from './SwitchQuestion';
import { TimeShiftBar } from './TimeShiftBar';
import { useProfileRequired } from './useProfileRequired';
import type { LivePosition } from './timeShift';
import { byNumber, entryComplete, neighbour, serverZapList } from './zapping';
import styles from './LivePlayer.module.css';

const route = getRouteApi('/_authed/_active/live/watch/$channelId');

/** The info banner stays this long after a switch and the key I (14 section 4.10). */
const BANNER_MS = 5_000;
/** Without a further digit the entry tunes after this long (14 section 4.8). */
const NUMBER_MS = 2_000;
/** «Kein Sender mit Nummer …» and «Wieder am Anfang» stay this long. */
const NOTE_MS = 2_000;
/** The toast «Auf eine Ersatzquelle umgeschaltet.» stays as long as the banner it comes with. */
const FALLBACK_NOTE_MS = BANNER_MS;
/** From here a start shows the loading picture, from `SLOW_MS` «Dauert länger» (4.11). */
const LOADING_MS = 500;
const SLOW_MS = 3_000;
/** The zapping list holds at most this many channels (ten pages of the contract's 200). */
const ZAP_PAGE = 200;
const ZAP_MAX = 2_000;

/** A question before a switch at this distance to live, or when paused (E-28-38 (B)). */
const ASK_FROM_MS = 60_000;

type Overlay = 'none' | 'list' | 'help' | 'guide';

/** The open question before a switch (LD-10). */
interface Question {
  id: number;
  direction: LiveTuneDirection;
  /** The key it was chosen by, as it is written: the same choice by key again within
      PRESS_AGAIN_MS switches. Undefined for a choice with a button, a list or the guide. */
  key?: string;
  since: number;
  /** How far behind live: the question says it once, it does not count on with a pause. */
  behind: number;
}

/** The phase as the picture shows it, with the times of 14 section 4.11. */
function shownPhase(snapshot: LiveSnapshot, now: number) {
  if (snapshot.phase !== 'switching' && snapshot.phase !== 'starting') return snapshot.phase;
  const elapsed = now - snapshot.since;
  if (elapsed >= SLOW_MS) return 'slow';
  if (elapsed >= LOADING_MS) return 'loading';
  return 'switching';
}

/**
 * LS-07, the live player (concept 28, 14 sections 4.5 to 4.12) in stage 1a: watch, zap (buttons,
 * N/P and Page↑/Page↓, the channel list on C, digits; since stage 1b through a group as well),
 * the info banner, sound, quality and full screen; the subtitles button says why it is off in the
 * browser (stage E). With a session buffer (stage 4) it pauses, seeks and goes back to live, and
 * asks before a switch discards that position (LD-10). With the right «Aufnahmen» (stage 5) the
 * button ● records now (LD-04, R), shows «Geplant» for the programme planned, and «Nimmt auf» with
 * its menu while an own recording of the channel runs (14 section 4.10). One session,
 * one hls.js instance and one video element over every switch. Opening it ends the radio and an audiobook
 * (E-28-65 (a)); leaving it ends the session and leaves no mini player.
 */
export function LivePlayerPage() {
  const session = useActiveSession();
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const { channelId: param } = route.useParams();
  const { list } = route.useSearch();
  const navigate = route.useNavigate();
  const channelId = Number(param);
  const goBack = useGoBack(paths.live);
  const radio = useRadio();

  // The controller lives as long as the page; React's development double mount must not end
  // the session it is about to use, so the end waits one task.
  const [controller] = useState(
    () =>
      new LiveController(channelId, {
        api: liveApi,
        capabilities: () => liveCapabilities(),
        engine: createLiveEngine,
        url: apiUrl,
      }),
  );
  // The list the server preloads the neighbours in (contract 1.50.0), named with each tune. The
  // first session is created in the effect below this one, so it carries the list as well.
  useEffect(() => controller.setZapList(serverZapList(searchOfList(list))), [controller, list]);
  const pendingEnd = useRef<number | undefined>(undefined);
  const { stop: stopRadio } = radio;
  useEffect(() => {
    window.clearTimeout(pendingEnd.current);
    // Live TV is a third sound: it ends the radio before it tunes (E-28-65 (a), LS-25).
    stopRadio();
    controller.start();
    const onPageHide = (event: PageTransitionEvent) => {
      if (!event.persisted) controller.endSession();
    };
    window.addEventListener('pagehide', onPageHide);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      pendingEnd.current = window.setTimeout(() => controller.destroy(), 0);
    };
  }, [controller, stopRadio]);
  useEffect(() => {
    if (Number.isInteger(channelId) && channelId > 0) controller.watch(channelId);
  }, [controller, channelId]);
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot);

  const video = useRef<HTMLVideoElement>(null);
  const attach = useCallback(
    (element: HTMLVideoElement | null) => {
      video.current = element;
      controller.attach(element);
    },
    [controller],
  );
  const volume = useVolume(video);
  const { fullscreen, toggleFullscreen } = useFullscreen();
  const live = snapshot.phase === 'live';
  const { paused } = snapshot;
  const { idle, wake, osd, showOsd } = useControlsVisibility(live && !paused);

  // The zapping list: the list the viewer came from, else every channel by number (4.8).
  const zapParams = useMemo(() => liveQueryParams(searchOfList(list)), [list]);
  const zap = useInfiniteQuery({
    queryKey: [...liveKeys.channels, 'zap', zapParams] as const,
    queryFn: ({ pageParam, signal }) =>
      request(
        api.GET('/live/channels', {
          params: { query: { ...zapParams, offset: pageParam, limit: ZAP_PAGE, now: true } },
          signal,
        }),
      ).then((page) => {
        controller.onRead(page.items);
        return page;
      }),
    initialPageParam: 0,
    getNextPageParam: (last) => {
      const next = last.offset + last.items.length;
      return last.items.length > 0 && next < Math.min(last.total, ZAP_MAX) ? next : undefined;
    },
  });
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = zap;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [fetchNextPage, hasNextPage, isFetchingNextPage]);
  const zapList = useMemo(() => zap.data?.pages.flatMap((page) => page.items) ?? [], [zap.data]);
  // The lists to choose (14 LS-07 «Alle · Meine Sender · Gruppe …»): the visible groups with a
  // channel; a server without groups (before contract 1.48.0) has none.
  const groupFacets = useQuery(liveFacetsQuery({}));
  const zapGroup = groupOfList(list);
  const listValue =
    list === 'fav' ? 'fav' : zapGroup !== undefined ? String(zapGroup) : list ? 'own' : 'all';
  const listOptions = useMemo(() => {
    const groups = (groupFacets.data?.group ?? []).filter((group) => group.count > 0);
    const options = [
      { value: 'all', label: t('live.channels.allChannels') },
      { value: 'fav', label: t('live.channels.myChannels') },
      ...groups.map((group) => ({ value: String(group.id), label: group.name })),
    ];
    // The group it came from stays, «Gruppe» while its name is unknown.
    if (zapGroup !== undefined && !groups.some((group) => group.id === zapGroup)) {
      options.push({ value: String(zapGroup), label: t('live.channels.group') });
    }
    // A filtered list says the entry of «Gruppe» it holds, as the apps do: «Meine Sender» or the
    // group (by its name, «Gruppe» while unknown); only without one «Gefilterte Liste».
    if (listValue === 'own') {
      const { fav, group } = searchOfList(list);
      const label = fav
        ? t('live.channels.myChannels')
        : group !== undefined
          ? (groupFacets.data?.group?.find((entry) => entry.id === group)?.name ??
            t('live.channels.group'))
          : t('live.player.listFiltered');
      options.push({ value: 'own', label });
    }
    return options;
  }, [groupFacets.data, list, listValue, t, zapGroup]);
  // Every channel for the number entry: the zapping list may be the favourites.
  const all = useQuery(liveChannelListQuery({}, ZAP_PAGE));
  const known = useMemo(() => {
    const byId = new Map<number, LiveChannel>();
    for (const channel of [...(all.data?.items ?? []), ...zapList]) byId.set(channel.id, channel);
    return byId;
  }, [all.data, zapList]);
  const fallback = useQuery({
    ...liveChannelQuery(snapshot.channelId),
    enabled: !known.has(snapshot.channelId),
  });
  const channel: LiveChannel | undefined =
    known.get(snapshot.channelId) ??
    (snapshot.session?.channel?.id === snapshot.channelId ? snapshot.session.channel : undefined) ??
    fallback.data;
  useDocumentTitle(channel ? channelTitle(channel) : t('live.player.label'));
  // What runs now and next on the tuned channel (stage 2, 14 section 4.10), read again every
  // minute: the zapping list's copy grows old while one watches.
  const onAir = useQuery({
    queryKey: [...liveKeys.channels, 'banner', snapshot.channelId] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/live/channels', {
          params: { query: { ids: [snapshot.channelId], now: true } },
          signal,
        }),
      ).then((page) => {
        controller.onRead(page.items);
        return page;
      }),
    refetchInterval: 60_000,
    staleTime: 30_000,
  });
  const airing = onAir.data?.items.find((entry) => entry.id === snapshot.channelId) ?? channel;

  // A clock: the times of 4.11 and the wall clock beside «LIVE».
  const [now, setNow] = useState(() => performance.now());
  // Where playback is in the session buffer; null without one (stage 4).
  const { shift } = controller;
  const [position, setPosition] = useState<LivePosition | null>(null);
  const [wall, setWall] = useState(() => Date.now());
  const tick = useCallback(() => {
    setNow(performance.now());
    setWall(Date.now());
    // While its list is loaded again the bar stays where it was.
    setPosition((before) => shift.position() ?? (shift.enabled ? before : null));
  }, [shift]);
  useEffect(() => {
    const timer = window.setInterval(tick, 250);
    return () => window.clearInterval(timer);
  }, [tick]);
  const phase = shownPhase(snapshot, now);

  // The banner after every switch and on I.
  const [banner, setBanner] = useState({
    channel: snapshot.channelId,
    until: now + BANNER_MS,
    asked: false,
  });
  if (banner.channel !== snapshot.channelId) {
    setBanner({ channel: snapshot.channelId, until: now + BANNER_MS, asked: false });
    // The position of the old channel means nothing on the new one.
    setPosition(null);
  }
  const showBanner = useCallback(
    () =>
      setBanner((before) => ({
        ...before,
        until: performance.now() + BANNER_MS,
        // Asked for with I: it comes before the field of the time shift bar (review round 3).
        asked: true,
      })),
    [],
  );
  // The picture plays without its sound (the sound needs a transcode and containment is off): the
  // hint shows with the banner once it is known (a heartbeat may bring it after the switch).
  const omitted = snapshot.session?.decision.audioOmitted !== undefined;
  const [omittedFor, setOmittedFor] = useState<number | null>(null);
  if (omitted && omittedFor !== snapshot.channelId) {
    setOmittedFor(snapshot.channelId);
    setBanner({ channel: snapshot.channelId, until: now + BANNER_MS, asked: false });
  }
  const bannerShown = now < banner.until || phase !== 'live';
  const bannerAsked = banner.asked && now < banner.until;

  const [overlay, setOverlay] = useState<Overlay>('none');
  // While the channel list is open the server preloads again (contract 1.50.0 `zapUiOpen`).
  useEffect(() => controller.setZapUiOpen(overlay === 'list'), [controller, overlay]);
  const listButton = useRef<HTMLButtonElement>(null);
  const helpButton = useRef<HTMLButtonElement>(null);
  const guideButton = useRef<HTMLButtonElement>(null);
  const closeOverlay = () => {
    const from = overlay;
    setOverlay('none');
    requestAnimationFrame(() =>
      (from === 'help'
        ? helpButton.current
        : from === 'guide'
          ? guideButton.current
          : listButton.current
      )?.focus(),
    );
  };
  const [note, setNote] = useState<{ text: string; until: number } | null>(null);
  const shownNote = note && now < note.until ? note.text : undefined;
  const loading = phase === 'loading' || phase === 'slow' || phase === 'reconnecting';
  const say = useCallback(
    (text: string, ms = NOTE_MS) => setNote({ text, until: performance.now() + ms }),
    [],
  );
  // A fallback source (heartbeat notice `source_switched`, LS-07): the toast once per session,
  // with the banner and its sign «Ersatzquelle» (14 section 4.12).
  const [fallbackToasts, setFallbackToasts] = useState(snapshot.fallbackToasts);
  if (fallbackToasts !== snapshot.fallbackToasts) {
    setFallbackToasts(snapshot.fallbackToasts);
    setNote({ text: t('live.player.fallback'), until: now + FALLBACK_NOTE_MS });
    setBanner({ channel: snapshot.channelId, until: now + BANNER_MS, asked: false });
  }

  // What the time shift says once (14 section 4.7).
  const { toast } = snapshot;
  const [toastSeen, setToastSeen] = useState(toast?.id);
  if (toast && toastSeen !== toast.id) {
    setToastSeen(toast.id);
    const time = clockOf(toast.at ?? position?.start ?? wall, language);
    setNote({
      text: {
        shortened: t('live.player.shortened', { time }),
        oldestGone: t('live.player.oldestGone', { time }),
        unavailable: t('live.errors.timeshiftUnavailable'),
        pausedTooLong: t('live.player.pausedTooLong'),
      }[toast.kind],
      until: now + BANNER_MS,
    });
  }

  // The recording of the channel (stage 5, 14 section 4.10): an own one that runs, the programme
  // planned, or «Aufnehmen» where the server offers it (`actions.record`, rule 12). Recordings of
  // other profiles never show here.
  const recordRight = session.live?.recordings === true;
  const runningRows = useQuery({ ...runningRecordingsQuery, enabled: recordRight });
  const recording = recordRight ? runningOn(runningRows.data, snapshot.channelId) : undefined;
  const nowRef = airing?.now?.ref;
  const nowDetails = useQuery({
    ...programmeQuery(nowRef ?? ''),
    enabled: recordRight && nowRef !== undefined,
  });
  const plannedId =
    nowDetails.data?.ref === nowRef && isPlannedState(nowDetails.data?.mine?.recordingState)
      ? nowDetails.data?.mine?.recordingId
      : undefined;
  const canRecord = snapshot.session?.actions?.record === true;
  const recordEntries = useRecordEntries();
  const instant = useInstantDialog((text) => say(text, BANNER_MS));
  const extend = useExtendRecording((text) => say(text, BANNER_MS));
  const [recordMenu, setRecordMenu] = useState(false);
  useProfileRequired(snapshot.error?.kind === 'profileRequired');
  const showRecord =
    snapshot.phase !== 'error' && (recording !== undefined || plannedId !== undefined || canRecord);
  const pressRecord = () => {
    if (recording) setRecordMenu(true);
    else if (plannedId) void recordEntries.change(plannedId);
    else if (canRecord && channel) {
      instant.start({
        channelId: snapshot.channelId,
        channelName: channel.name,
        now: airing?.now && { title: airing.now.title, stop: airing.now.stop },
        // Behind live it records from the live edge (E-28-37 (a)), and says so.
        shifted: position !== null && (paused || position.behind > 0),
      });
    }
  };
  const recordMenuItems: MenuOption[] = recording
    ? [
        ...(recording.actions.extend ? [{ id: 'extend', label: t('live.rec.extend') }] : []),
        { id: 'recordings', label: t('live.rec.toMine') },
        ...(recording.actions.stop ? [{ id: 'stop', label: t('live.rec.stop') }] : []),
      ]
    : [];
  const onRecordMenu = (id: string) => {
    if (!recording) return;
    if (id === 'extend') extend(recording);
    else if (id === 'stop') recordEntries.stop(recording);
    else if (id === 'recordings') void navigate({ to: paths.liveRecordings() });
  };

  const tune = useCallback(
    (id: number, direction: LiveTuneDirection = 'direct') => {
      // The command's time is the switch's t0 (05 section 8.5): the controller hears it now,
      // the address follows.
      controller.watch(id, direction);
      void navigate({
        params: { channelId: String(id) },
        search: list ? { list } : {},
        replace: true,
      });
    },
    [controller, list, navigate],
  );
  // A switch discards a shifted or paused position, so it asks first (LD-10). It answers whether
  // it switched at once.
  const [question, setQuestion] = useState<Question | null>(null);
  const beforeQuestion = useRef<HTMLElement | null>(null);
  // The press that opened or answered the question, held: its repeats (a press always begins with
  // a new one) answer nothing, whatever has the focus now, and do not switch on from the channel
  // the viewer said yes to. First of all listeners, so no button clicks for them either.
  const spentPress = useRef(false);
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      if (!event.repeat) spentPress.current = false;
      else if (spentPress.current) {
        event.preventDefault();
        event.stopPropagation();
      }
    };
    window.addEventListener('keydown', listener, true);
    return () => window.removeEventListener('keydown', listener, true);
  }, []);
  const answerQuestion = (switchTo: Question | null) => {
    spentPress.current = true;
    setQuestion(null);
    if (switchTo) tune(switchTo.id, switchTo.direction);
    requestAnimationFrame(() => {
      // The focus goes back unless the viewer took it elsewhere meanwhile.
      if (document.activeElement === document.body) beforeQuestion.current?.focus();
    });
  };
  const switchTo = useCallback(
    (id: number, direction: LiveTuneDirection = 'direct', key?: string): boolean => {
      const at = shift.position();
      const ask =
        id !== snapshot.channelId &&
        at !== null &&
        (paused || at.behind >= ASK_FROM_MS) &&
        askBeforeSwitch();
      const since = performance.now();
      const again =
        key !== undefined &&
        question?.key !== undefined &&
        question.id === id &&
        since - question.since <= PRESS_AGAIN_MS;
      if (ask) spentPress.current = true;
      if (ask && !again) {
        if (!question) beforeQuestion.current = document.activeElement as HTMLElement | null;
        setQuestion({ id, direction, key, since, behind: at.behind });
        return false;
      }
      setQuestion(null);
      tune(id, direction);
      return true;
    },
    [paused, question, shift, snapshot.channelId, tune],
  );
  const zapStep = useCallback(
    (step: -1 | 1, key?: string) => {
      const next = neighbour(zapList, snapshot.channelId, step);
      if (!next) return;
      const switched = switchTo(next.channel.id, step > 0 ? 'next' : 'previous', key);
      if (switched && next.wrapped) {
        say(t('live.player.wrapped', { channel: channelTitle(next.channel) }));
      }
    },
    [say, snapshot.channelId, switchTo, t, zapList],
  );

  // The number entry (4.8): up to four digits, tuned after 2 s, at once when no longer number
  // starts with them, or with Enter.
  const [digits, setDigits] = useState('');
  const numberList = useMemo(() => [...known.values()], [known]);
  const commitNumber = useCallback(
    async (typed: string) => {
      setDigits('');
      if (!typed) return;
      let match = byNumber(numberList, typed);
      if (!match && (all.data?.total ?? 0) > numberList.length) {
        const page = await request(
          api.GET('/live/channels', { params: { query: { q: typed, limit: 20 } } }),
        ).catch(() => undefined);
        match = page ? byNumber(page.items, typed) : undefined;
      }
      if (match) switchTo(match.id, 'direct', typed);
      else say(t('live.player.noChannelNumber', { number: typed }));
    },
    [all.data, numberList, say, switchTo, t],
  );
  useEffect(() => {
    if (!digits) return;
    const timer = window.setTimeout(() => void commitNumber(digits), NUMBER_MS);
    return () => window.clearTimeout(timer);
  }, [commitNumber, digits]);
  const typeDigit = (digit: string) => {
    const typed = digits.length >= 4 ? digits : digits + digit;
    if (entryComplete(numberList, typed)) void commitNumber(typed);
    else setDigits(typed);
  };
  const numberPreview = digits ? byNumber(numberList, digits) : undefined;

  // Sound tracks, quality, subtitles: what the server reports for the session.
  const tracks = snapshot.session?.tracks;
  const decision = snapshot.session?.decision;
  const [audioOpen, setAudioOpen] = useState(false);
  const [qualityOpen, setQualityOpen] = useState(false);
  const [audioIndex, setAudioIndex] = useState(0);
  const [quality, setQuality] = useState<string>('auto');
  const qualityName = (value: string) => t(`live.player.qualityOption.${value}`, value);
  const audioName = (index: number) => {
    const track = tracks?.audio.find((entry) => entry.index === index);
    if (!track) return t('live.player.audioTrack', { number: index + 1 });
    if (track.label) return track.label;
    if (track.language) {
      try {
        return (
          new Intl.DisplayNames([language], { type: 'language' }).of(track.language) ??
          track.language
        );
      } catch {
        return track.language;
      }
    }
    return t('live.player.audioTrack', { number: index + 1 });
  };
  const subtitleHint = t('live.player.subtitlesBrowser');
  const startingText = (reason: LiveStartingReason): string => t(`live.player.starting.${reason}`);

  // Pause, seeking and back to live (4.6 to 4.8); without a buffer the keys say why (4.7).
  const timeshift = snapshot.session?.timeshift;
  const shiftable = shift.enabled;
  const noBuffer =
    timeshift && !timeshift.enabled && timeshift.reason !== undefined
      ? timeshift.reason !== 'no_right'
      : timeshift?.enabled === true && !shiftable;
  const shiftKey = (action: () => void) => {
    if (shiftable) action();
    else showOsd(t(noBuffer ? 'live.errors.timeshiftUnavailable' : 'live.errors.noTimeshift'));
    tick();
  };
  const togglePause = () => shiftKey(() => shift.toggle());
  // Until the first picture there is no window to seek in: the keys say so (4.7).
  const seekKey = (action: () => void) =>
    shiftKey(() => {
      if (shift.position()) action();
      // Not over «wird geladen» in the middle.
      else say(t('live.errors.timeshiftUnavailable'));
    });
  const seekBy = (seconds: number) =>
    seekKey(() => {
      const end = shift.seekBy(seconds);
      const start = shift.position()?.start;
      if (end === 'live') showOsd(t('live.player.live'));
      else if (end === 'start' && start !== undefined) {
        showOsd(t('live.player.notBeforeJoin', { time: clockOf(start, language) }));
      }
    });
  const playButton = useRef<HTMLButtonElement>(null);
  const toLive = () =>
    seekKey(() => {
      // The pill is a button only behind live: its focus goes to pause.
      const onPill = document.activeElement?.closest('[data-live-pill]');
      shift.toLive();
      if (onPill) playButton.current?.focus();
    });

  /** A key that switches, as the question names it. */
  const keyName = ({ key }: KeyboardEvent) =>
    key === 'PageUp'
      ? t('live.player.keys.pageUp')
      : key === 'PageDown'
        ? t('live.player.keys.pageDown')
        : key.toUpperCase();

  // Keys of the whole player (4.8); the channel list, menus and the number field keep their own.
  const onKeyDown = useEffectEvent((event: KeyboardEvent) => {
    if (event.defaultPrevented) return;
    const target = event.target as HTMLElement | null;
    if (
      target?.closest('input, select, textarea, [role="menu"], [role="dialog"], [role="listbox"]')
    ) {
      return;
    }
    const action = liveKeyAction(event);
    if (!action) return;
    wake();
    switch (action.kind) {
      case 'zap':
        // Only a new press answers the question; a held one may walk on where nothing is asked.
        if (event.repeat && question) break;
        zapStep(action.step, keyName(event));
        break;
      case 'digit':
        // A held digit types once.
        if (!event.repeat) typeDigit(action.digit);
        break;
      case 'commit':
        if (event.repeat) return;
        if (digits) void commitNumber(digits);
        else if (target?.closest('button, a') || !shiftable) return;
        else togglePause();
        break;
      case 'volume':
        showOsd(`${Math.round(volume.step(action.delta) * 100)} %`);
        break;
      case 'mute':
        volume.toggleMute();
        break;
      case 'channelList':
        setOverlay((open) => (open === 'list' ? 'none' : 'list'));
        break;
      case 'guide':
        if (overlay === 'guide') closeOverlay();
        else setOverlay('guide');
        break;
      case 'record':
        // Without the right or an offer of the server the key is the browser's.
        if (!showRecord || event.repeat) return;
        pressRecord();
        break;
      case 'info':
        showBanner();
        break;
      case 'audio':
        if ((tracks?.audio.length ?? 0) > 1) setAudioOpen(true);
        break;
      case 'quality':
        if ((tracks?.qualities.length ?? 0) > 1) setQualityOpen(true);
        break;
      case 'subtitles':
        showOsd(subtitleHint);
        break;
      case 'fullscreen':
        toggleFullscreen();
        break;
      case 'help':
        setOverlay((open) => (open === 'help' ? 'none' : 'help'));
        break;
      case 'pause':
        // Space is the button's own key.
        if (event.key === ' ' && target?.closest('button, a')) return;
        togglePause();
        break;
      case 'seek':
        if (overlay !== 'none') return;
        seekBy(action.seconds);
        break;
      case 'toLive':
        if (overlay !== 'none') return;
        toLive();
        break;
      case 'back':
        if (digits) setDigits('');
        else if (question) answerQuestion(null);
        else if (overlay !== 'none') closeOverlay();
        else goBack();
        break;
    }
    event.preventDefault();
  });
  useEffect(() => {
    const listener = (event: KeyboardEvent) => onKeyDown(event);
    window.addEventListener('keydown', listener);
    return () => window.removeEventListener('keydown', listener);
  }, []);

  if (snapshot.error?.kind === 'notFound') return <LiveNotFound />;

  const previous = neighbour(zapList, snapshot.channelId, -1)?.channel;
  const next = neighbour(zapList, snapshot.channelId, 1)?.channel;
  const name = channel?.name ?? '';
  const title = channel ? channelTitle(channel) : '';
  // The wall-clock time of the position (4.6).
  const clock = clockOf(position?.position ?? wall, language);
  // What the pill shows behind live or paused (4.6).
  const pillText = position
    ? t(paused ? 'live.player.pausedPill' : 'live.player.shiftedPill', {
        offset: shownOffset(position.behind),
      })
    : '';
  const asked = question ? known.get(question.id) : undefined;
  // The chosen channel as the session knows it: the list may be older than it.
  const zapChannels: ZapChannel[] = zapList.map((entry) => ({
    id: entry.id,
    number: entry.number,
    name: entry.name,
    logoUrl: channelLogo(entry),
    caption: channelCaption(t, entry),
    status: channelStatus(t, shownChannel(snapshot, entry)),
    actionLabel: channelWatchAction(t),
  }));
  const notes = [
    ...(channel?.noAudio ? [t('live.player.noAudio')] : []),
    ...(omitted ? [t('live.player.audioOmitted')] : []),
    ...(noBuffer ? [t('live.errors.timeshiftUnavailable')] : []),
    ...(decision?.cappedTo ? [t('live.player.qualityCapped', { quality: decision.cappedTo })] : []),
  ];
  // While the player tunes, the banner says what is known of the channel; as soon as the session
  // plays or reconnects, the player itself says how it is.
  const tuning = snapshot.phase === 'switching' || snapshot.phase === 'starting';
  const bannerStatus =
    tuning && airing ? channelStatus(t, shownChannel(snapshot, airing)) : undefined;
  // «Jetzt 20:10–22:00 Beispielshow», «Danach 22:00 Nachrichten»; without programme data the
  // channel plays all the same (14 section 4.10), unless nobody can watch it.
  const bannerLines =
    airing?.now || airing?.next
      ? [
          ...(airing.now
            ? [
                {
                  label: t('live.epg.now'),
                  text: `${rangeOf(t, airing.now.start, airing.now.stop, language)} ${airing.now.title}`,
                },
              ]
            : [{ label: t('live.epg.now'), text: t('live.epg.none') }]),
          ...(airing.next
            ? [
                {
                  label: t('live.epg.next'),
                  text: `${clockOf(airing.next.start, language)} ${airing.next.title}`,
                },
              ]
            : []),
        ]
      : [
          {
            text: t(blocksPlay(bannerStatus) ? 'live.epg.none' : 'live.epg.noneButPlays'),
          },
        ];
  const errorText = (() => {
    const error = snapshot.error;
    if (!error) return '';
    switch (error.kind) {
      case 'unreachable':
        return t('live.errors.unreachable', { channel: name });
      case 'watchLimit':
        return error.limit !== undefined
          ? t('player.watchLimit.body', { count: error.limit })
          : t('player.watchLimit.bodyUnknown');
      case 'streamLimit':
        return error.limit !== undefined
          ? t('player.streamLimit.body', { count: error.limit })
          : t('player.streamLimit.bodyUnknown');
      case 'unsupported':
        return t('live.errors.notPlayable');
      case 'notFound':
        return t('live.notFound.body');
      default:
        return t(`live.errors.${error.kind}`);
    }
  })();
  const errorKind = snapshot.error?.kind;
  // Every source of the channel is off (contract 1.54.0, review of the seventh addendum M1): the
  // start ends as the server ends it (Z-7c), and the page says why from the channel's state, as
  // for «Noch nicht freigegeben», instead of «nicht erreichbar»; nothing to try again. Only words
  // of the state the server sent, no rule of the client (rule 12).
  const tunedStatus = channel ? channelStatus(t, shownChannel(snapshot, channel)) : undefined;
  const sourceOff =
    tunedStatus?.kind === 'sourceOff' && (errorKind === 'unreachable' || errorKind === 'failed')
      ? tunedStatus
      : undefined;
  const canAdminister = session.account.role === 'admin' && session.profile.isPrimary;
  const otherChannel =
    errorKind &&
    [
      'unreachable',
      'notPermitted',
      'sourceRefused',
      'gone',
      'transcodeOff',
      'notPlayable',
      'unsupported',
    ].includes(errorKind);
  const canRetry =
    !sourceOff &&
    errorKind &&
    ['unreachable', 'sourceRefused', 'busy', 'failed'].includes(errorKind);

  const onToolbarKey = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    const buttons = [
      ...event.currentTarget.querySelectorAll<HTMLElement>('button:not([disabled])'),
    ];
    const at = buttons.indexOf(document.activeElement as HTMLElement);
    if (at < 0) return;
    event.preventDefault();
    event.stopPropagation();
    const to =
      event.key === 'ArrowRight' ? Math.min(buttons.length - 1, at + 1) : Math.max(0, at - 1);
    buttons[to]?.focus();
  };

  // The overlay shows the group of the zapping list; a filter of the channel list shows all.
  const guideGroup =
    zapGroup !== undefined ? { group: [zapGroup] } : list === 'fav' ? { favorites: true } : {};
  const controlsShown =
    !idle ||
    paused ||
    question !== null ||
    overlay !== 'none' ||
    phase !== 'live' ||
    audioOpen ||
    qualityOpen;
  // Without a buffer only how far the programme is (4.7); on a channel nobody can watch (not
  // allowed, or every source off) nothing runs, so no progress either (14 section 16, Z-7b).
  const progress =
    airing?.now && !shiftable && !blocksPlay(tunedStatus)
      ? progressOf(airing.now.start, airing.now.stop, wall)
      : undefined;

  return (
    // Any pointer input shows the controls, as in the video player; the keys do the same above.
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions, jsx-a11y/click-events-have-key-events
    <main
      className={styles.player}
      aria-label={t('live.player.label')}
      data-controls={controlsShown ? 'shown' : 'hidden'}
      data-info={bannerAsked ? '' : undefined}
      data-overlay={overlay}
      data-phase={snapshot.phase}
      data-testid="live-player"
      onPointerMove={wake}
      onClick={wake}
    >
      {/* No subtitles in the browser until stage E (E-28-56 (a)); the button says so. */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <video
        ref={attach}
        className={styles.video}
        data-hidden={live ? undefined : ''}
        playsInline
        autoPlay
        onLoadedData={() => controller.onFrame()}
        onPlay={() => controller.onPlay()}
        onPlaying={() => controller.onPlaying()}
        onPause={() => controller.onPause()}
        aria-label={t('live.player.label')}
      />

      <header
        className={styles.top}
        data-live-top=""
        data-shown={controlsShown && overlay !== 'list' && overlay !== 'guide' ? '' : undefined}
      >
        <Button variant="ghost" icon="back" onPress={goBack}>
          {t('live.player.back')}
        </Button>
        <div className={styles.heading}>
          <h1 className={styles.title}>{title}</h1>
          {omitted && (
            <p className={styles.muted} data-testid="live-audio-omitted">
              {t('live.player.audioOmitted')}
            </p>
          )}
        </div>
      </header>

      {loading && (
        // The card, and a note below it instead of on it (review round 3).
        <div className={styles.loading}>
          <div className={styles.center} role="status">
            <span className={styles.spinner} aria-hidden="true" />
            <p>
              {phase === 'reconnecting'
                ? t('live.player.reconnecting')
                : snapshot.seeking !== undefined
                  ? t('live.player.seeking', { time: clockOf(snapshot.seeking, language) })
                  : t('live.player.loading', { channel: name })}
            </p>
            {phase === 'slow' && <p className={styles.muted}>{t('live.player.slow')}</p>}
            {phase === 'slow' && snapshot.startingReason && (
              <p className={styles.muted}>{startingText(snapshot.startingReason)}</p>
            )}
            {phase === 'reconnecting' && snapshot.retryIn !== undefined && (
              <p className={styles.muted}>
                {t('live.player.retryIn', { seconds: snapshot.retryIn })}
              </p>
            )}
          </div>
          {shownNote !== undefined && (
            <div className={styles.note} role="status">
              {shownNote}
            </div>
          )}
        </div>
      )}

      {phase === 'error' && (
        <div className={`${styles.center} ${styles.error}`} role="alert" data-testid="live-error">
          {channel && (
            <NowNextBanner
              number={channel.number}
              name={channel.name}
              logoUrl={channelLogo(channel, 'w256')}
              lines={[]}
              // Its logo greyed as everywhere; the sentence below says the state (review M1).
              dimmed={sourceOff !== undefined}
            />
          )}
          <p>
            {sourceOff ? [sourceOff.label, sourceOff.text].join(t('format.separator')) : errorText}
          </p>
          <div className={styles.actions}>
            {canRetry && (
              <Button variant="primary" icon="refresh" onPress={() => controller.retry()}>
                {t('live.errors.retry')}
              </Button>
            )}
            {otherChannel && (
              <Button
                variant={canRetry ? 'secondary' : 'primary'}
                icon="list"
                onPress={() => setOverlay('list')}
              >
                {t('live.errors.otherChannel')}
              </Button>
            )}
            {(errorKind === 'notPermitted' || sourceOff) && canAdminister && (
              // Who may open the administration gets the way there; the server decides (12).
              <ButtonLink href={paths.adminLiveSources} variant="secondary" icon="settings">
                {t('live.errors.manageSources')}
              </ButtonLink>
            )}
            {errorKind === 'rightRevoked' && (
              <Button variant="primary" onPress={() => void navigate({ to: '/' })}>
                {t('live.errors.toStart')}
              </Button>
            )}
            {(errorKind === 'watchLimit' || errorKind === 'streamLimit') && (
              <Button variant="primary" icon="back" onPress={goBack}>
                {t('live.errors.back')}
              </Button>
            )}
          </div>
        </div>
      )}

      {osd && (
        <div className={styles.osd} role="status">
          {osd}
        </div>
      )}
      {shownNote !== undefined && !loading && (
        <div className={styles.note} role="status">
          {shownNote}
        </div>
      )}

      {digits && (
        <div className={styles.number}>
          <ChannelNumberEntry
            digits={digits}
            label={t('live.player.numberEntry')}
            preview={numberPreview ? channelTitle(numberPreview) : undefined}
          />
        </div>
      )}

      {overlay === 'list' && (
        <div className={styles.zap}>
          <ChannelZapList
            label={t('live.player.channelList')}
            title={t('live.player.channelList')}
            closeLabel={t('common.close')}
            listChoice={
              <SelectField<string>
                label={t('live.player.listChoice')}
                value={listValue}
                options={listOptions}
                onChange={(value) => {
                  if (value === 'own' || value === listValue) return;
                  const next =
                    value === 'fav'
                      ? 'fav'
                      : value === 'all'
                        ? undefined
                        : groupList(Number(value));
                  void navigate({
                    params: { channelId: String(snapshot.channelId) },
                    search: next ? { list: next } : {},
                    replace: true,
                  });
                }}
              />
            }
            channels={zapChannels}
            currentId={snapshot.channelId}
            // Beside an error nothing runs: the channel is only the chosen one (4.8).
            currentLabel={phase === 'error' ? undefined : t('live.player.current')}
            emptyText={t('live.player.listEmpty')}
            onChoose={(id) => {
              setOverlay('none');
              const switched = switchTo(id);
              beforeQuestion.current = listButton.current;
              if (switched) requestAnimationFrame(() => listButton.current?.focus());
            }}
            onClose={closeOverlay}
          />
        </div>
      )}

      {overlay === 'help' && (
        <section className={styles.help} aria-label={t('live.player.keys.title')}>
          <h2 className={styles.helpTitle}>{t('live.player.keys.title')}</h2>
          <dl className={styles.keys}>
            {[
              ...(shiftable ? LIVE_SHIFT_KEY_HELP : []),
              ...(showRecord ? LIVE_RECORD_KEY_HELP : []),
              ...LIVE_KEY_HELP,
            ].map((row) => (
              <div key={row.text} className={styles.keyRow}>
                <dt>
                  {row.keys.map((key) => (
                    <kbd key={key}>{key}</kbd>
                  ))}
                </dt>
                <dd>{t(`live.player.keys.${row.text}`)}</dd>
              </div>
            ))}
          </dl>
          <p className={styles.muted}>{subtitleHint}</p>
        </section>
      )}

      {overlay === 'guide' && (
        <ProgrammeOverlay
          group={guideGroup}
          channelId={snapshot.channelId}
          shown={(entry) => shownChannel(snapshot, entry)}
          onRead={controller.onRead}
          onTune={(id) => {
            setOverlay('none');
            const switched = switchTo(id);
            beforeQuestion.current = guideButton.current;
            if (switched) requestAnimationFrame(() => guideButton.current?.focus());
          }}
          onClose={closeOverlay}
        />
      )}

      <div className={styles.bottom}>
        {question && phase !== 'error' && (
          <SwitchQuestion
            key={question.id}
            channel={asked ? channelTitle(asked) : ''}
            behind={question.behind}
            paused={paused}
            askedAt={question.since}
            pressAgain={now - question.since <= PRESS_AGAIN_MS ? question.key : undefined}
            takesFocus={question.key === undefined}
            onSwitch={(askAgain) => {
              if (!askAgain) stopAskingBeforeSwitch();
              answerQuestion(question);
            }}
            onStay={() => answerQuestion(null)}
          />
        )}
        {bannerShown && channel && phase !== 'error' && overlay === 'none' && (
          <div className={styles.banner} data-testid="live-banner">
            <NowNextBanner
              number={channel.number}
              name={channel.name}
              logoUrl={channelLogo(channel, 'w256')}
              lines={bannerLines}
              status={bannerStatus}
              notes={notes}
              badges={
                snapshot.onFallback ? (
                  <Chip tone="info">{t('live.player.fallbackBadge')}</Chip>
                ) : undefined
              }
            />
          </div>
        )}
        <div className={styles.bar} data-shown={controlsShown ? '' : undefined} data-live-bar="">
          {shiftable && (
            <TimeShiftBar
              channelId={snapshot.channelId}
              position={position}
              waitingText={t('live.player.loading', { channel: name })}
              paused={paused}
              maxMinutes={timeshift?.maxMinutes}
              now={airing?.now}
              next={airing?.next}
              language={language}
              onSeek={(date) => seekKey(() => shift.seekTo(date))}
              onStep={seekBy}
              onLive={toLive}
            />
          )}
          {airing?.now && progress !== undefined && (
            <div className={styles.progress}>
              <span className={styles.muted}>
                {`${airing.now.title} · ${rangeOf(t, airing.now.start, airing.now.stop, language)}`}
              </span>
              <ProgressBar value={progress} label={t('live.player.programmeProgress')} />
            </div>
          )}
          <div
            className={styles.toolbar}
            role="toolbar"
            aria-label={t('live.player.toolbar')}
            data-shift={shiftable ? '' : undefined}
            onKeyDown={onToolbarKey}
          >
            <Button
              variant="ghost"
              icon="chevronLeft"
              aria-label={
                previous
                  ? t('live.player.previousChannelNamed', { channel: channelTitle(previous) })
                  : t('live.player.previousChannel')
              }
              title={previous ? channelTitle(previous) : undefined}
              isDisabled={zapList.length < 2}
              onPress={() => zapStep(-1)}
            >
              <span className={styles.wideLabel}>{t('live.player.channelButton')}</span>
            </Button>
            {shiftable && (
              <>
                <Button
                  variant="ghost"
                  icon="replay"
                  iconOnly
                  aria-label={t('player.chrome.back10')}
                  onPress={() => seekBy(-10)}
                />
                <Button
                  ref={playButton}
                  variant="ghost"
                  icon={paused ? 'play' : 'pause'}
                  iconOnly
                  aria-label={t(paused ? 'player.play' : 'player.pause')}
                  onPress={togglePause}
                />
                <Button
                  variant="ghost"
                  icon="forward"
                  iconOnly
                  aria-label={t('player.chrome.forward10')}
                  onPress={() => seekBy(10)}
                />
              </>
            )}
            <Button
              variant="ghost"
              aria-label={
                next
                  ? t('live.player.nextChannelNamed', { channel: channelTitle(next) })
                  : t('live.player.nextChannel')
              }
              title={next ? channelTitle(next) : undefined}
              isDisabled={zapList.length < 2}
              onPress={() => zapStep(1)}
            >
              <span className={styles.wideLabel}>{t('live.player.channelButton')}</span>
              <Icon name="chevronRight" size="sm" />
            </Button>
            {/* Nothing is live beside an error, the lock or «Ausgeschaltet» of the channel it switches to. */}
            {phase !== 'error' && !blocksPlay(bannerStatus) && (
              <>
                <span className={styles.separator} aria-hidden="true" />
                {position && (paused || position.behind > 0) ? (
                  <span data-live-pill="">
                    <LiveShiftIndicator
                      text={pillText}
                      // The name begins with what the pill shows (WCAG 2.5.3, review M3).
                      label={t(paused ? 'live.player.pausedLabel' : 'live.player.shiftedLabel', {
                        pill: pillText,
                        offset: spokenOffset(t, position.behind),
                      })}
                      time={clock}
                      onPress={toLive}
                    />
                  </span>
                ) : (
                  <LiveIndicator
                    text={t('live.player.live')}
                    label={t('live.player.liveLabel')}
                    time={clock}
                  />
                )}
              </>
            )}
            {showRecord && recording && (
              // «Nimmt auf · 0:29» in the colour of a recording, with its menu (14 section 4.10).
              <span className={styles.record} data-record="running">
                <MenuButton
                  label={t('live.rec.runningFor', { elapsed: elapsedText(recording, wall) })}
                  buttonLabel={t('live.rec.runningLabel', {
                    elapsed: elapsedText(recording, wall),
                  })}
                  icon="record"
                  variant="ghost"
                  options={recordMenuItems}
                  isOpen={recordMenu}
                  onOpenChange={setRecordMenu}
                  onSelect={onRecordMenu}
                />
              </span>
            )}
            {showRecord && !recording && (
              <span className={styles.record} data-record={plannedId ? 'planned' : 'off'}>
                <Button
                  variant="ghost"
                  icon="record"
                  aria-label={plannedId ? t('live.rec.plannedLabel') : t('live.rec.record')}
                  onPress={pressRecord}
                >
                  {plannedId ? t('live.rec.planned') : t('live.rec.record')}
                </Button>
              </span>
            )}
            <span className={styles.spacer} />
            <VolumeControl
              volume={volume.volume}
              muted={volume.muted}
              onVolumeChange={volume.setVolume}
              onToggleMute={volume.toggleMute}
            />
            <Button
              ref={listButton}
              variant="ghost"
              icon="list"
              iconOnly
              aria-label={t('live.player.channelList')}
              aria-expanded={overlay === 'list'}
              onPress={() => setOverlay((open) => (open === 'list' ? 'none' : 'list'))}
            />
            <Button
              ref={guideButton}
              variant="ghost"
              icon="grid"
              aria-expanded={overlay === 'guide'}
              onPress={() => (overlay === 'guide' ? closeOverlay() : setOverlay('guide'))}
            >
              <span className={styles.wideLabel}>{t('live.player.guide')}</span>
            </Button>
            {(tracks?.audio.length ?? 0) > 1 && (
              <MenuButton
                label={<span className={styles.wideLabel}>{audioName(audioIndex)}</span>}
                buttonLabel={t('live.player.audioButton', { track: audioName(audioIndex) })}
                icon="audioTrack"
                variant="ghost"
                options={(tracks?.audio ?? []).map((track) => ({
                  id: String(track.index),
                  label: audioName(track.index),
                }))}
                selectedKey={String(audioIndex)}
                isOpen={audioOpen}
                onOpenChange={setAudioOpen}
                onSelect={(id) => {
                  setAudioIndex(Number(id));
                  showOsd(t('live.player.switchingAudio'));
                  void controller.output({ audioTrack: Number(id) });
                }}
              />
            )}
            <button
              type="button"
              className={styles.disabledButton}
              aria-disabled="true"
              aria-label={t('live.player.subtitles')}
              aria-describedby="live-subtitles-hint"
              onClick={() => showOsd(subtitleHint)}
            >
              <Icon name="subtitles" />
              <span id="live-subtitles-hint" role="tooltip" className={styles.tooltip}>
                {subtitleHint}
              </span>
            </button>
            {(tracks?.qualities.length ?? 0) > 1 && (
              <MenuButton
                label={
                  <span className={styles.wideLabel}>
                    {decision && decision.path !== 'original'
                      ? t('live.player.qualityTranscoded', { quality: qualityName(quality) })
                      : qualityName(quality)}
                  </span>
                }
                buttonLabel={t('live.player.qualityButton', { quality: qualityName(quality) })}
                icon="settings"
                variant="ghost"
                options={(tracks?.qualities ?? []).map((value) => ({
                  id: value,
                  label: qualityName(value),
                }))}
                selectedKey={quality}
                isOpen={qualityOpen}
                onOpenChange={setQualityOpen}
                onSelect={(id) => {
                  setQuality(id);
                  const chosen = tracks?.qualities.find((value) => value === id);
                  if (chosen) void controller.output({ quality: chosen });
                }}
              />
            )}
            <Button
              ref={helpButton}
              variant="ghost"
              icon="help"
              iconOnly
              aria-label={t('live.player.help')}
              aria-expanded={overlay === 'help'}
              onPress={() => setOverlay((open) => (open === 'help' ? 'none' : 'help'))}
            />
            <Button
              variant="ghost"
              icon={fullscreen ? 'fullscreenExit' : 'fullscreen'}
              iconOnly
              aria-label={
                fullscreen ? t('live.player.exitFullscreen') : t('live.player.fullscreen')
              }
              onPress={toggleFullscreen}
            />
          </div>
        </div>
      </div>
      {instant.dialog}
      {recordEntries.dialogs}
    </main>
  );
}
