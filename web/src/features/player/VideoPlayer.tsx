import type {
  ItemDetail,
  ItemRef,
  MediaFileInfo,
  PlaybackInfo,
  Progress,
  Quality,
  Track,
  TrackList,
  WatchTime,
} from '@slouchcat/api-client';
import { useQuery } from '@tanstack/react-query';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, apiUrl, imageUrl, request } from '@/api/client';
import { sessionQuery } from '@/app/session';
import { episodeCode } from '@/features/catalog/labels';
import { formatRuntime } from '@/lib/format';
import { itemQuery } from '@/features/catalog/queries';
import { VisuallyHidden } from '@/ui';
import { AriaButton, focusOnMount, PlayerChrome, PlayerPanelAnchor } from '@/ui/aria';
import { nextChapterStart, previousChapterStart } from './audio';
import { playbackCapabilities, type PlaybackEngine } from './capabilities';
import { episodeButton, hasEpisodeButtons } from './episodeButtons';
import { stepPlaybackRate } from './keymap';
import { usePlayerLayout, volumeIsReadOnly } from './layout';
import {
  chapterAt,
  languageName,
  qualityDetail,
  qualityLabel,
  qualityName,
  selectedSubtitle,
  trackLabel,
} from './labels';
import { SettingsPanel } from './panels/SettingsPanel';
import { PANEL_IDS } from './panels/panelIds';
import { usePlayerPanels } from './panels/usePlayerPanels';
import { AudioPanel, SubtitlePanel, type RememberSeries } from './panels/TrackPanels';
import { PAUSE_VIEW_MS, PauseView } from './PauseView';
import { ShortcutHelp } from './ShortcutHelp';
import { StreamInfo } from './StreamInfo';
import {
  GROWTH_EDGE_MS,
  REPORT_RECOVERY_MS,
  seekLimitMs,
  streamProblemCode,
  useGrownEnd,
  type PlayerSource,
} from './playerSource';
import { usePlayerTabs, type PlayerTabId } from './tabs/playerTabs';
import { usePhoneTap } from './usePhoneTap';
import { usePlaybackStopWatch } from './usePlaybackStopWatch';
import { useVideoWake } from './useVideoWake';
import { useBoostedVolume } from './useBoostedVolume';
import { useChapterChoice } from './useChapterChoice';
import { useControlsVisibility } from './useControlsVisibility';
import { useFullscreen } from './useFullscreen';
import { usePlayerKeys } from './usePlayerKeys';
import { usePlayerPrefs } from './usePlayerPrefs';
import { useSubtitleStyle } from './useSubtitleStyle';
import { useTrickplay } from './useTrickplay';
import { SubtitleLayer, useSubtitleCues } from './SubtitleLayer';
import { useProgressReporter } from './useProgressReporter';
import { lowerQuality, useSlowConnection } from './useSlowConnection';
import { useWheelVolume } from './useWheelVolume';
import styles from './Player.module.css';
import { intlLocale } from '@/i18n';

export { CONTROLS_HIDE_MS } from './useControlsVisibility';
/** The track menu asks for new tracks this often while it is open (I-5). */
export const TRACKS_REFRESH_MS = 30_000;
/** Seconds the next-episode countdown runs (W-9). */
export const AUTO_NEXT_SECONDS = 10;
/** The countdown is announced when it starts and once more this many seconds before its end. */
const ANNOUNCE_LAST_SECONDS = 3;
/** Resume only when the position is not within the last seconds of the file. */
const RESUME_TAIL_MS = 5000;
/** The skip button hides this close to the end of the intro. */
const SKIP_TAIL_MS = 500;
/** «Zum aufgezeichneten Ende» shows while the picture is further than this from that end. */
const TO_END_GAP_MS = 30_000;

/**
 * A change of the playback the server has to make: a new session (W-4, W-8). PlayerPage names the
 * other tracks of the running session too (11.3), so only the first start lets the server choose.
 */
export interface PlaybackChange {
  /** Stream index of the audio track. */
  audioTrack?: number;
  /** Track id of the subtitle, or `off` (sent as `subtitleOff`). */
  subtitleTrack?: number | 'off';
  quality?: Quality;
  /** A choice by hand during an episode that the server keeps for the series (11.3). */
  rememberForSeries?: boolean;
  /**
   * No choice at all: the server ended the session because the file changed (409
   * `playback_source_changed`, concept 14, 7.4); the same choice starts again at the position.
   */
  sourceChanged?: boolean;
}

/**
 * Why the server ended a running playback: the watch-time limit (K-5), or `admin` for any other
 * stop by the server (the admin, W-6; a sign-out elsewhere; a revoked guest). The 401 of the
 * stream names no reason yet, so the player says neutrally that the playback ended.
 */
export type EndedReason = 'limit' | 'admin';

interface VideoPlayerProps {
  info: PlaybackInfo;
  /** Range stream or native HLS (the element loads streamUrl itself) or hls.js (MSE). */
  engine: Exclude<PlaybackEngine, 'unsupported'>;
  /** performance.now() when the player route opened. */
  openedAt: number;
  onBack: () => void;
  /** A navigation away from the player is loading: the keys go to the next page (usePlayerKeys). */
  leaving?: () => boolean;
  /** Position to start from instead of the server's resume position (after a switch). */
  startPositionMs?: number;
  /** Versions of the title (B-5); the version menu shows with two or more. */
  versions?: readonly MediaFileInfo[];
  /** A switch to another version, track or quality is on its way. */
  switching?: boolean;
  onSwitchVersion?: (mediaFileId: string, positionMs: number) => void;
  /** Another audio or subtitle track or quality: a new session at the position. */
  onSwitch?: (change: PlaybackChange, positionMs: number) => void;
  /** performance.now() of the menu choice that led to this session (data-switch-ms, W-4). */
  switchStartedAt?: number;
  /**
   * This session restarted the playback after a `playback_source_changed` (concept 14, 7.4): a
   * second one shows the usual error instead of restarting again.
   */
  sourceRestarted?: boolean;
  /** Plays the next episode (auto-next, W-9). */
  onNextEpisode?: (next: ItemRef) => void;
  /** Plays an episode the viewer chose: «Vorherige Folge», a card of «Als Nächstes» (V-11). */
  onPlayEpisode?: (episode: ItemRef) => void;
  /** Opens a person of «Besetzung» (V-11); leaves the player. */
  onOpenPerson?: (personId: number) => void;
  /** This player opened through auto-next (data-autonext="navigated"). */
  autoNext?: boolean;
  /** The "Stream-Info" overlay (key i). */
  infoOpen?: boolean;
  onToggleInfo?: () => void;
  /** The title's details (logo, genres, series), once loaded; the head shows text until then. */
  detail?: ItemDetail;
  /** What the previous session of this title left (review m-2): a switch keeps it. */
  carried?: PlayerCarry;
  /** Reports what the next session should keep. */
  onCarry?: (patch: Partial<PlayerCarry>) => void;
  /** An episode: «Für diese Serie merken» in the sound and subtitle panels (11.3). */
  rememberSeries?: RememberSeries;
  /**
   * Another source than a title of the library (N-9): a TV recording (concept 32, 14.5) with its
   * own progress reports, end of session, head and, while it runs, a growing timeline. `info`
   * then carries only its stream and ids; without a source nothing changes for the library.
   */
  source?: PlayerSource;
}

/**
 * What a switch of track, quality or version keeps (PlayerPage mounts a new player per session):
 * mute, speed, the volume (a boost above 100 % is not stored on the device) and night mode.
 */
export interface PlayerCarry {
  muted: boolean;
  rate: number;
  volume?: number;
  nightMode: boolean;
}

export const NO_CARRY: PlayerCarry = { muted: false, rate: 1, nightMode: false };

function bufferedRanges(video: HTMLVideoElement): [number, number][] {
  const ranges: [number, number][] = [];
  for (let index = 0; index < video.buffered.length; index += 1) {
    ranges.push([video.buffered.start(index) * 1000, video.buffered.end(index) * 1000]);
  }
  return ranges;
}

/** Where playback starts: the resume position unless it lies in the last seconds of the file. */
export function resumeSeconds(resume: number, durationMs: number): number {
  if (resume <= 0 || (durationMs > 0 && resume >= durationMs - RESUME_TAIL_MS)) return 0;
  return resume / 1000;
}

/**
 * The status the stream answers now; undefined when the request fails. The media element reports a
 * failed request without its status, so a one-byte request asks again.
 */
async function streamStatus(streamUrl: string): Promise<number | undefined> {
  try {
    const url = new URL(apiUrl(streamUrl), window.location.href);
    const response = await fetch(
      new Request(url, { headers: { Range: 'bytes=0-0' }, cache: 'no-store' }),
    );
    void response.body?.cancel();
    return response.status;
  } catch {
    return undefined;
  }
}

/**
 * What the stream of a source says about the failed piece of the native player, which does not
 * tell why it failed: the status of the playlist, and the problem code of its first piece when
 * that answers 409 (a source refuses every piece for want of a report, so the first one shows it).
 */
async function pieceRefusal(streamUrl: string): Promise<{ status?: number; code?: string }> {
  try {
    const url = new URL(apiUrl(streamUrl), window.location.href);
    const playlist = await fetch(new Request(url, { cache: 'no-store' }));
    if (!playlist.ok) {
      void playlist.body?.cancel();
      return { status: playlist.status };
    }
    const piece = (await playlist.text())
      .split('\n')
      .map((line) => line.trim())
      .find((line) => line !== '' && !line.startsWith('#'));
    if (!piece) return { status: playlist.status };
    const answer = await fetch(
      new Request(new URL(piece, url), { headers: { Range: 'bytes=0-0' }, cache: 'no-store' }),
    );
    if (answer.status !== 409) {
      void answer.body?.cancel();
      return { status: playlist.status };
    }
    const body = (await answer.json().catch(() => undefined)) as { code?: unknown } | undefined;
    return {
      status: playlist.status,
      code: typeof body?.code === 'string' ? body.code : undefined,
    };
  } catch {
    return {};
  }
}

/**
 * Whether the stream token of this playback was revoked: the server answers 401 for a stopped
 * session (admin, watch-time limit, logout).
 */
export async function streamRevoked(streamUrl: string): Promise<boolean> {
  return (await streamStatus(streamUrl)) === 401;
}

export function VideoPlayer({
  info,
  engine,
  openedAt,
  onBack,
  leaving,
  startPositionMs,
  versions = [],
  switching = false,
  onSwitchVersion,
  onSwitch,
  switchStartedAt,
  sourceRestarted = false,
  onNextEpisode,
  onPlayEpisode,
  onOpenPerson,
  autoNext = false,
  infoOpen = false,
  onToggleInfo,
  detail,
  carried = NO_CARRY,
  onCarry,
  rememberSeries,
  source,
}: VideoPlayerProps) {
  const { t, i18n } = useTranslation();
  // Fixed for the life of this player (one playback session).
  const [resumeMs] = useState(() => startPositionMs ?? info.resumePositionMs);
  const [start] = useState(() => carried);
  const [switchFrom] = useState(() => switchStartedAt);
  // The page sets it for the next session while this one is still on screen.
  const [restartedSession] = useState(() => sourceRestarted);
  const video = useRef<HTMLVideoElement>(null);
  const playButton = useRef<HTMLButtonElement>(null);
  const nextPanel = useRef<HTMLElement>(null);
  const slowPanel = useRef<HTMLElement>(null);

  const [playing, setPlaying] = useState(false);
  const [currentMs, setCurrentMs] = useState(resumeMs);
  const [durationMs, setDurationMs] = useState(info.mediaFile.durationMs ?? 0);
  const [buffered, setBuffered] = useState<[number, number][]>([]);
  const [startMs, setStartMs] = useState<number | null>(null);
  // From the menu choice of the previous session until this one plays (W-4).
  const [switchMs, setSwitchMs] = useState<number | null>(null);
  // Last seek: from the element starting to seek until it plays again (e2e measurement, W-3).
  const [seek, setSeek] = useState<{ ms: number; count: number } | null>(null);
  const [failed, setFailed] = useState(false);
  // The server ended this playback (K-5 limit, W-6 admin): the player stops for good.
  const [ended, setEnded] = useState<{ reason: EndedReason; watchTime?: WatchTime } | null>(null);
  // The panel beside the video (sound, subtitles, the shortcut help); it keeps the controls on
  // screen.
  const {
    panel,
    openPanel,
    togglePanel,
    closePanel,
    settingsView,
    setSettingsView,
    openSettings,
    panelButton,
    anchors,
    anchor,
  } = usePlayerPanels();
  const helpOpen = panel === 'help';
  // Auto-next (W-9): the end of the countdown, or null; cancelled stays for this session.
  const [countdownEnd, setCountdownEnd] = useState<number | null>(null);
  const [countdownCancelled, setCountdownCancelled] = useState(false);
  const [now, setNow] = useState(() => Date.now());
  // The tab under the bar (11.2); C counts up `focusChapter`, so the chapter playing takes the focus,
  // also when the tab is open already.
  const [tab, setTab] = useState<{ id: PlayerTabId; focusChapter?: number } | null>(null);
  const openTab = useCallback((id: string | null) => {
    setTab(id === null ? null : { id: id as PlayerTabId });
  }, []);
  // Desktop and tablet, or a phone (11.2): the layout changes the focus order as well.
  const layout = usePlayerLayout();
  const phone = layout === 'phone';
  // A phone has no tabs: one open when the window narrows closes, or the bar would never fade
  // (state adjusted while rendering, not in an effect).
  if (phone && tab !== null) setTab(null);
  // During a switch the old session is ended already: playing or seeking it would fail.
  const locked = useRef(switching);
  // The viewer switched away from this session (track, quality, version): the old session ends on
  // the server, and its 401 or a failed request is the switch, not a stop by the server (W-1).
  const switchedAway = useRef(false);
  useEffect(() => {
    locked.current = switching || ended !== null;
    if (switching) switchedAway.current = true;
  }, [switching, ended]);
  const watchTime = useRef<WatchTime | undefined>(info.watchTime);
  const stopHls = useRef<() => void>(() => undefined);
  // A new session with the same choice at the position (set below, once switchPlayback exists).
  const restartForSource = useRef<() => void>(() => undefined);
  // The stream answered 409 `playback_source_changed` (concept 14, 7.4): the server ended this
  // session for the new file, and a stop without a cause is that end, not one to show.
  const sourceChanged = useRef(false);
  // The native player's question to the stream after an error, while it is open: the stop watch
  // waits for it, so a source change restarts instead of ending the playback.
  const streamProbe = useRef<Promise<void> | null>(null);

  /** The server ended the playback: pause, stop loading, show why. */
  const endedOnce = useRef(false);
  const endPlayback = useCallback((reason: EndedReason) => {
    if (endedOnce.current) return;
    endedOnce.current = true;
    const element = video.current;
    locked.current = true;
    stopHls.current();
    if (element && !element.paused) element.pause();
    setCountdownEnd(null);
    setEnded((current) => current ?? { reason, watchTime: watchTime.current });
  }, []);

  /**
   * A 401 of the stream, or the stop watch with the server's reason: without one, the watch-time
   * limit when the day's minutes were (nearly) used up.
   */
  const onRevoked = useCallback(
    (reason?: EndedReason) => {
      if (switchedAway.current || (reason === undefined && sourceChanged.current)) return;
      const remaining = watchTime.current?.remainingMinutes;
      endPlayback(reason ?? (remaining !== undefined && remaining <= 1 ? 'limit' : 'admin'));
    },
    [endPlayback],
  );

  /**
   * The server ended the session because its file changed: once a new session with the same
   * choice at the position; in that new session the usual error (never an end by the server).
   */
  const onSourceChanged = useCallback(() => {
    if (switchedAway.current || sourceChanged.current) return;
    sourceChanged.current = true;
    if (restartedSession) {
      stopHls.current();
      setFailed(true);
    } else {
      restartForSource.current();
    }
  }, [restartedSession]);

  /** The stop watch's answer; one without a cause waits for an open question to the stream. */
  const onServerStop = useCallback(
    (reason?: EndedReason) => {
      const probe = reason === undefined ? streamProbe.current : null;
      if (probe) void probe.then(() => onRevoked(reason));
      else onRevoked(reason);
    },
    [onRevoked],
  );

  const onProgress = useCallback(
    (progress: Progress) => {
      if (!progress.watchTime) return;
      watchTime.current = progress.watchTime;
      if (progress.watchTime.remainingMinutes === 0) endPlayback('limit');
    },
    [endPlayback],
  );

  // The duty to report of a source's stream (primitives, so a new source object restarts nothing).
  const reportEveryMs = source?.reporting.everyMs;
  const requiredCode = source?.reporting.requiredCode;
  const reportNow = useProgressReporter({
    itemId: info.item.id,
    mediaFileId: info.mediaFile.id,
    playbackSessionId: info.playbackSessionId,
    fallbackDurationMs: info.mediaFile.durationMs ?? 0,
    video,
    enabled: true,
    onProgress,
    // A source with its own reports (N-9): its sink, and the end it reports (a 403 or 404).
    send: source?.report,
    onStopped: source ? onRevoked : undefined,
    reportEveryMs,
    // The duty to report of a source ends with its playback (review of the correction round N-1).
    finished: source !== undefined && (ended !== null || failed),
  });

  // A source's stream refused a piece for want of a report (409 `requiredCode`): report, then
  // `resume` loads on. Refusals while that report is under way wait for it; one sooner than
  // REPORT_RECOVERY_MS after the last recovery is a failure (the reports do not get through).
  const recovering = useRef<Promise<void> | null>(null);
  const recoveredAt = useRef<number | null>(null);
  const recoverByReport = useCallback(
    (resume: () => void) => {
      const proceed = () => {
        if (!switchedAway.current) resume();
      };
      if (recovering.current) {
        void recovering.current.then(proceed);
        return;
      }
      if (recoveredAt.current !== null && Date.now() - recoveredAt.current < REPORT_RECOVERY_MS) {
        stopHls.current();
        setFailed(true);
        return;
      }
      const report = reportNow().then(() => {
        recovering.current = null;
        recoveredAt.current = Date.now();
      });
      recovering.current = report;
      void report.then(proceed);
    },
    [reportNow],
  );
  /** Where the element of native HLS stood when it was reloaded after a refusal (ms), once. */
  const reloadAtMs = useRef<number | null>(null);

  // A recording that still runs (concept 32, 11.3): the recorded end grows with the clock; a seek
  // stays behind it (seekTo reads the growth through a ref, being stable).
  const growth = source?.growth;
  const grownMs = useGrownEnd(growth);
  const growthNow = useRef(growth);
  useEffect(() => {
    growthNow.current = growth;
  });
  // The status of a recording's stream that means its session is gone (besides 401).
  const goneStatus = source?.goneStatus;
  // The timeline of a running recording spans its planned length; the recorded end grows in it
  // and the rest is drawn dashed (11.3, design review B5–B7 W-4).
  const timelineMs =
    growth === undefined || grownMs === undefined
      ? durationMs
      : Math.max(durationMs, grownMs, growth.capMs);
  const recordedLimitMs =
    growth && grownMs !== undefined
      ? Math.max(growth.availableMs, grownMs - GROWTH_EDGE_MS)
      : Infinity;

  // Firefox may leave the picture standing after a background tab comes back.
  useVideoWake(video);

  // A fully buffered title makes no stream request that could answer 401 (concept 13, 11.13).
  usePlaybackStopWatch({
    playbackSessionId: info.playbackSessionId,
    // The library's sessions only: a source reports its end through its progress and stream.
    active: source === undefined && playing && !switching && ended === null,
    onStopped: onServerStop,
  });

  // I-5: the sound and subtitle panels ask the server again when they open and every 30 s while
  // one is open, so a subtitle placed next to the file shows up without restarting the playback.
  const tracksOpen = panel === 'audio' || panel === 'subtitle';
  const trackList = useQuery({
    queryKey: ['tracks', info.item.id, info.mediaFile.id],
    queryFn: ({ signal }): Promise<TrackList> =>
      request(
        api.GET('/items/{id}/tracks', {
          params: { path: { id: info.item.id }, query: { mediaFileId: info.mediaFile.id } },
          signal,
        }),
      ),
    enabled: tracksOpen,
    staleTime: 0,
    refetchInterval: tracksOpen ? TRACKS_REFRESH_MS : false,
    refetchOnWindowFocus: false,
  });
  const tracks = trackList.data ?? info.tracks;

  // The head (11.2): the title's logo, for an episode the series' (a second request, usually in
  // the cache of the detail page). Until they arrive the title shows as text.
  const seriesId = detail?.series?.id;
  const series = useQuery({ ...itemQuery(seriesId ?? ''), enabled: seriesId !== undefined });
  const [prefs, setPrefs] = usePlayerPrefs();
  const [subtitleStyle, setSubtitleStyle] = useSubtitleStyle();
  const subtitleTrackElement = useRef<HTMLTrackElement>(null);
  // The profile's language sorts the panels (stage 1: `profiles.language`, 11.10); the UI language
  // follows it, so it stands in until the session is there.
  const session = useQuery(sessionQuery);
  const profileLanguage = session.data?.profile?.language ?? i18n.language;
  // The audio codecs this browser plays, for the mark «Stream wird neu aufgebaut».
  const [decodableAudio] = useState(() => playbackCapabilities().audio);
  const timeDisplay = prefs.timeDisplay ?? 'elapsed';

  // The first focus goes to play/pause (focusOnMount, not react-aria's autoFocus: 11.13); every
  // session is a new player, so a switch focuses it again.
  const playRef = useCallback((element: HTMLButtonElement | null) => {
    playButton.current = element;
    focusOnMount(element);
  }, []);

  // Controls: visible on any input and while paused, hidden after 3 s without input while playing.
  const { idle, wake, hide, osd, showOsd } = useControlsVisibility(playing);
  // The pause view (V-10): five seconds paused without input, nothing open; any input hides it
  // and starts the five seconds again. `pauseAllowed` is set below from the player's state.
  const [pauseView, setPauseView] = useState(false);
  // Not before the first `playing` (the start) nor at the end of the title (review step 5).
  const [hasPlayed, setHasPlayed] = useState(false);
  const [atEnd, setAtEnd] = useState(false);
  const pauseTimer = useRef<number | undefined>(undefined);
  const pauseAllowed = useRef(false);
  const armPauseView = useCallback(() => {
    window.clearTimeout(pauseTimer.current);
    if (!pauseAllowed.current) return;
    pauseTimer.current = window.setTimeout(() => {
      if (pauseAllowed.current) setPauseView(true);
    }, PAUSE_VIEW_MS);
  }, []);
  const poke = useCallback(() => {
    wake();
    setPauseView(false);
    armPauseView();
  }, [armPauseView, wake]);

  useEffect(() => () => window.clearTimeout(pauseTimer.current), []);

  // What the viewer wants, not what the element reports: re-attaching the element (hls.js after a
  // media error) runs the load algorithm, which clears `paused` without a `pause` event. The
  // element would then read as paused while the player still shows "Pause", and the reloaded
  // source would play on even after a pause.
  const wantPlaying = useRef(true);

  const togglePlay = useCallback(() => {
    const element = video.current;
    if (!element || locked.current) return;
    wantPlaying.current = !wantPlaying.current;
    if (wantPlaying.current) element.play().catch(() => setPlaying(false));
    else {
      setPlaying(false);
      element.pause();
    }
  }, []);

  const seekTo = useCallback((ms: number) => {
    const element = video.current;
    if (!element || locked.current) return;
    const end = Number.isFinite(element.duration) ? element.duration : Infinity;
    // Behind the recorded part of a running recording there is nothing (Infinity otherwise).
    const limit = seekLimitMs(growthNow.current, Date.now()) / 1000;
    element.currentTime = Math.min(end, limit, Math.max(0, ms / 1000));
    setCurrentMs(element.currentTime * 1000);
  }, []);

  const seekBy = useCallback(
    (seconds: number) => {
      const element = video.current;
      if (!element) return;
      seekTo((element.currentTime + seconds) * 1000);
    },
    [seekTo],
  );
  // ←/→: the timeline shows the preview of each new position for a moment (concept 18, 9).
  const [keySeeks, setKeySeeks] = useState(0);
  const seekByKey = useCallback(
    (seconds: number) => {
      seekBy(seconds);
      setKeySeeks((count) => count + 1);
    },
    [seekBy],
  );
  // The preview tiles: the start's answer, asked again while the server makes them.
  const trickplay = useTrickplay({
    itemId: info.item.id,
    mediaFileId: info.mediaFile.id,
    playbackSessionId: info.playbackSessionId,
    initial: info.trickplay,
  });

  // Up to 150 % and night mode through Web Audio, except in Safari (11.15).
  const { volume, webAudio, nightMode, setNightMode, changeVolume, toggleMute } = useBoostedVolume(
    video,
    {
      showOsd,
      initialMuted: start.muted,
      initialVolume: start.volume,
      initialNightMode: start.nightMode,
    },
  );
  const { muted: mutedNow, volume: levelNow } = volume;
  useEffect(() => {
    onCarry?.({ muted: mutedNow, volume: levelNow, nightMode });
  }, [levelNow, mutedNow, nightMode, onCarry]);

  // Mouse wheel over the picture (V-3): one notch is one volume step.
  const onWheel = useWheelVolume(video, changeVolume);

  // Speed (V-7): [ and ] in steps of 0.25 from 0.5× to 2×; a switch keeps it.
  const [rate, setRate] = useState(start.rate);
  useEffect(() => {
    onCarry?.({ rate });
    const element = video.current;
    if (!element) return;
    // A new source falls back to the default rate; both keep the speed.
    element.defaultPlaybackRate = rate;
    element.playbackRate = rate;
  }, [onCarry, rate]);
  const changeRate = useCallback(
    (delta: number) => {
      const next = stepPlaybackRate(video.current?.playbackRate ?? 1, delta);
      setRate(next);
      const shown = new Intl.NumberFormat(intlLocale(i18n.language), {
        maximumFractionDigits: 2,
      }).format(next);
      showOsd(t('player.chrome.rate', { rate: shown }));
    },
    [i18n.language, showOsd, t],
  );

  // Safari on the iPhone keeps the volume read-only: only the mute button (11.2).
  const [muteOnly] = useState(() => volumeIsReadOnly());

  // Full screen belongs to the document, so it survives a new session or episode (W-2).
  const { fullscreen, toggleFullscreen } = useFullscreen();

  // Picture in picture (V-9): Chromium and Safari; Firefox has a button of its own on the video.
  const [pictureInPicture, setPictureInPicture] = useState(false);
  useEffect(() => {
    const element = video.current;
    if (!element) return;
    const onEnter = () => setPictureInPicture(true);
    const onLeave = () => setPictureInPicture(false);
    element.addEventListener('enterpictureinpicture', onEnter);
    element.addEventListener('leavepictureinpicture', onLeave);
    return () => {
      element.removeEventListener('enterpictureinpicture', onEnter);
      element.removeEventListener('leavepictureinpicture', onLeave);
    };
  }, []);
  const togglePictureInPicture = useCallback(() => {
    const element = video.current;
    if (!element) return;
    if (document.pictureInPictureElement) void document.exitPictureInPicture().catch(() => {});
    else void element.requestPictureInPicture().catch(() => {});
  }, []);

  // Chapter back and forward (V-2, ⇧←/⇧→): back restarts the chapter after its first seconds.
  // The chapter images (stage 3) are relative to the API base, like every image URL the server
  // lists; resolved once for the tab «Kapitel» and the field over the timeline.
  const chapters = useMemo(
    () =>
      info.chapters.map((chapter) =>
        chapter.imageUrl ? { ...chapter, imageUrl: apiUrl(chapter.imageUrl) } : chapter,
      ),
    [info.chapters],
  );
  const previousChapter = useCallback(() => {
    if (chapters.length === 0) return;
    seekTo(previousChapterStart(chapters, (video.current?.currentTime ?? 0) * 1000));
  }, [chapters, seekTo]);
  const nextChapter = useCallback(() => {
    const target = nextChapterStart(chapters, (video.current?.currentTime ?? 0) * 1000);
    if (target !== null) seekTo(target);
  }, [chapters, seekTo]);

  // Segments (W-9): skip the intro while inside it; the outro starts the next-episode countdown.
  const { intro, outro } = info.segments;
  const next = info.nextEpisode;
  const inIntro =
    intro !== undefined && currentMs >= intro.startMs && currentMs < intro.endMs - SKIP_TAIL_MS;
  const inOutro = outro !== undefined && currentMs >= outro.startMs && currentMs < outro.endMs;
  const skipIntro = useCallback(() => {
    if (intro) seekTo(intro.endMs);
  }, [intro, seekTo]);

  const countdownActive = countdownEnd !== null && ended === null;
  const countdownLeft = countdownActive
    ? Math.max(0, Math.ceil((countdownEnd - now) / 1000))
    : AUTO_NEXT_SECONDS;
  const playNext = useCallback(() => {
    if (!next || !onNextEpisode) return;
    setCountdownEnd(null);
    onNextEpisode(next);
  }, [next, onNextEpisode]);
  const cancelCountdown = useCallback(() => {
    setCountdownEnd(null);
    setCountdownCancelled(true);
  }, []);

  // The media events start the countdown: from the outro on, or at the end of the file.
  const maybeCountdown = useRef<(ms: number, atEnd: boolean) => void>(() => undefined);
  const playNextLater = useRef(playNext);
  useEffect(() => {
    playNextLater.current = playNext;
    maybeCountdown.current = (ms, atEnd) => {
      if (!next || !onNextEpisode || countdownCancelled || countdownEnd !== null || ended) return;
      if (atEnd || (outro !== undefined && ms >= outro.startMs)) {
        const start = Date.now();
        setNow(start);
        setCountdownEnd(start + AUTO_NEXT_SECONDS * 1000);
        // An open tab closes: the card needs the room over the controls (concept 23, P-4).
        setTab(null);
      }
    };
  });

  useEffect(() => {
    if (countdownEnd === null) return;
    const timer = window.setInterval(() => {
      const current = Date.now();
      setNow(current);
      if (current >= countdownEnd) {
        window.clearInterval(timer);
        playNextLater.current();
      }
    }, 250);
    return () => window.clearInterval(timer);
  }, [countdownEnd]);

  const hasTracks = tracks.audio.length > 0 || tracks.subtitles.length > 0;
  // Sound and subtitles change through the server: a new session (rule 12).
  const canSwitchTracks = hasTracks && onSwitch !== undefined;
  const hasQualities = info.qualities.length > 0 && onSwitch !== undefined;
  const hasChapters = info.chapters.length > 0;
  const hasVersions = versions.length > 1 && onSwitchVersion !== undefined;

  // Faded out: no input while playing, nothing open that needs the controls.
  const hidden = idle && playing && panel === null && tab === null && !countdownActive && !infoOpen;
  // «Zum aufgezeichneten Ende» fades out with the controls (design review H-4).
  const toEnd =
    growth !== undefined &&
    ended === null &&
    !hidden &&
    currentMs < recordedLimitMs - TO_END_GAP_MS;
  // The pointer on the picture: a mouse plays, pauses and goes full screen; a finger in the phone
  // layout shows or hides the controls, and a double tap seeks 10 s (V-13).
  const available = ended === null;
  const pictureTaps = usePhoneTap({
    phone,
    hidden,
    togglePlay,
    toggleFullscreen,
    seekBy,
    showOsd,
    wantsPlaying: () => wantPlaying.current,
    hide,
    // Locked like seekBy and togglePlay: two taps would show «±10 s» and seek nothing.
    disabled: switching || !available,
  });
  const canPauseView =
    !playing &&
    hasPlayed &&
    !atEnd &&
    ended === null &&
    !failed &&
    !switching &&
    panel === null &&
    tab === null &&
    !countdownActive &&
    !infoOpen;
  useEffect(() => {
    pauseAllowed.current = canPauseView;
    armPauseView();
  }, [armPauseView, canPauseView]);
  const showPauseView = pauseView && canPauseView;
  // The text subtitles of this session, drawn by the player (11.10).
  const cueTexts = useSubtitleCues({
    video,
    track: subtitleTrackElement,
    src: info.subtitleUrl,
    offsetMs: subtitleStyle.offsetMs,
    pictureInPicture,
  });
  usePlayerKeys({
    hidden,
    countdown: countdownActive
      ? { panel: nextPanel, cancel: cancelCountdown, playNext }
      : undefined,
    durationMs: timelineMs,
    onKey: poke,
    leaving,
    actions: {
      togglePlay,
      seekBy: seekByKey,
      seekTo,
      changeVolume,
      changeRate,
      toggleMute,
      toggleFullscreen,
      previousChapter: hasChapters ? previousChapter : undefined,
      nextChapter: hasChapters ? nextChapter : undefined,
      toggleInfo: onToggleInfo,
      openTracks:
        canSwitchTracks && !switching && available ? (kind) => openPanel(kind) : undefined,
      openQuality:
        hasQualities && !switching && available ? () => openSettings('quality', true) : undefined,
      // C: the chapter tab with the focus on the chapter playing; on a phone the gear's page.
      openChapters:
        hasChapters && available
          ? phone
            ? () => openSettings('chapters', true)
            : () =>
                setTab((current) => ({
                  id: 'chapters',
                  focusChapter: (current?.focusChapter ?? 0) + 1,
                }))
          : undefined,
      skipIntro: inIntro ? skipIntro : undefined,
      playNext: next && onNextEpisode && available ? playNext : undefined,
      playPrevious:
        info.previousEpisode && onPlayEpisode && available
          ? () => {
              if (info.previousEpisode) playEpisode(info.previousEpisode);
            }
          : undefined,
      toggleHelp: () => togglePanel('help'),
      closeOpen: () => {
        if (panel !== null) closePanel();
        else if (infoOpen) onToggleInfo?.();
        else if (tab !== null) setTab(null);
        else return false;
        return true;
      },
      back: onBack,
    },
  });

  // hls.js (Chromium, Firefox): loaded as its own chunk only for HLS playback (ADR 0004). It starts
  // loading at the resume position, so a transcode does not first encode the beginning.
  useEffect(() => {
    const element = video.current;
    if (engine !== 'hlsjs' || !element) return;
    let cancelled = false;
    let destroy = () => {};
    import('hls.js/light')
      .then(({ default: Hls }) => {
        if (cancelled) return;
        const hls = new Hls({
          startPosition: resumeSeconds(resumeMs, info.mediaFile.durationMs ?? 0),
          // A seek far ahead restarts the encoder; the first byte of that segment may take a while.
          fragLoadPolicy: {
            default: {
              maxTimeToFirstByteMs: 20_000,
              maxLoadTimeMs: 60_000,
              timeoutRetry: { maxNumRetry: 2, retryDelayMs: 0, maxRetryDelayMs: 0 },
              errorRetry: { maxNumRetry: 3, retryDelayMs: 500, maxRetryDelayMs: 4000 },
            },
          },
        });
        // A 409 is `playback_source_changed` (concept 14, 7.4): the file of this remux changed
        // and the server ended the session. hls.js hands over the status of the master and
        // media playlist, init and segment requests but not the problem body, and these
        // endpoints answer 409 for nothing else, so the status decides. The player starts one
        // new session with the same choice at the position; a 409 in that one is a failure.
        // A 401 never heals: the server revoked the stream token (W-6 admin, K-5 limit). Any
        // other fatal error gets one recovery attempt per kind before the player gives up: a
        // media error (decode, buffer append) re-creates the media source, a network error
        // restarts loading at the current position.
        let mediaRecovered = false;
        let networkRecovered = false;
        hls.on(Hls.Events.ERROR, (_event, data) => {
          if (switchedAway.current) return;
          if (data.response?.code === 409 && requiredCode !== undefined) {
            // A source with a duty to report (a recording) never changes its file: its 409 is the
            // refusal for want of a report, or a file it cannot play (`recording_not_playable`).
            // The problem's code comes from the XHR hls.js hands over; without a readable body
            // the 409 counts as the refusal, whose repetition REPORT_RECOVERY_MS turns into a failure.
            const code = streamProblemCode(data.networkDetails);
            if (code === undefined || code === requiredCode) {
              // The report may answer after this instance was destroyed (H-c).
              recoverByReport(() => {
                if (!cancelled) hls.startLoad();
              });
            } else {
              hls.stopLoad();
              setFailed(true);
            }
            return;
          }
          if (data.response?.code === 409) {
            onSourceChanged();
            return;
          }
          const status = data.response?.code;
          if (status === 401 || (goneStatus !== undefined && status === goneStatus)) {
            onRevoked();
            return;
          }
          if (!data.fatal) return;
          if (data.type === Hls.ErrorTypes.MEDIA_ERROR && !mediaRecovered) {
            mediaRecovered = true;
            hls.recoverMediaError();
          } else if (data.type === Hls.ErrorTypes.NETWORK_ERROR && !networkRecovered) {
            networkRecovered = true;
            hls.startLoad();
          } else {
            setFailed(true);
          }
        });
        hls.loadSource(apiUrl(info.streamUrl));
        hls.attachMedia(element);
        destroy = () => hls.destroy();
        stopHls.current = () => hls.stopLoad();
      })
      .catch(() => setFailed(true));
    return () => {
      cancelled = true;
      stopHls.current = () => undefined;
      destroy();
    };
  }, [
    engine,
    goneStatus,
    info,
    onRevoked,
    onSourceChanged,
    recoverByReport,
    requiredCode,
    resumeMs,
  ]);

  // Media element events.
  useEffect(() => {
    const element = video.current;
    if (!element) return;
    // A probe or report that answers after the cleanup touches nothing (H-c).
    let disposed = false;
    let seekStarted: number | null = null;
    let seeked = false;
    const finishSeek = () => {
      if (seekStarted === null) return;
      const ms = Math.round(performance.now() - seekStarted);
      seekStarted = null;
      setSeek((value) => ({ ms, count: (value?.count ?? 0) + 1 }));
    };
    const onLoadedMetadata = () => {
      if (Number.isFinite(element.duration)) setDurationMs(element.duration * 1000);
      // After a reload of a source's native HLS: back where the picture stood.
      const reloadAt = reloadAtMs.current;
      reloadAtMs.current = null;
      const resume =
        reloadAt === null ? resumeSeconds(resumeMs, element.duration * 1000) : reloadAt / 1000;
      // hls.js already started at the resume position.
      if (resume > 0 && Math.abs(element.currentTime - resume) > 1) element.currentTime = resume;
      if (wantPlaying.current) element.play().catch(() => setPlaying(false));
    };
    const onPlaying = () => {
      wantPlaying.current = true;
      setPlaying(true);
      setPauseView(false);
      setHasPlayed(true);
      setAtEnd(false);
      // The start of the route's first session (data-start-ms); a later session of a switch
      // measures from the menu choice instead (data-switch-ms).
      if (switchFrom === undefined) {
        setStartMs((value) => value ?? Math.round(performance.now() - openedAt));
      } else {
        setSwitchMs((value) => value ?? Math.round(performance.now() - switchFrom));
      }
      finishSeek();
    };
    const onSeeking = () => {
      seekStarted ??= performance.now();
      seeked = false;
      setAtEnd(false);
    };
    const onSeeked = () => {
      seeked = true;
    };
    // A pause the element reports (the viewer, the end of the title, a stop by the server) is a
    // wish; the silent one of the load algorithm is not and fires no event.
    const onPause = () => {
      wantPlaying.current = false;
      setPlaying(false);
    };
    const onEnded = () => {
      wantPlaying.current = false;
      setPlaying(false);
      setAtEnd(true);
      maybeCountdown.current(element.currentTime * 1000, true);
    };
    const onTime = () => {
      setCurrentMs(element.currentTime * 1000);
      maybeCountdown.current(element.currentTime * 1000, false);
      // Seeking within the buffer fires no new `playing`: the first tick after `seeked` counts.
      if (seeked && !element.paused) finishSeek();
    };
    const onProgressEvent = () => setBuffered(bufferedRanges(element));
    const onDuration = () => {
      if (Number.isFinite(element.duration)) setDurationMs(element.duration * 1000);
    };
    // With hls.js the element's errors reach hls.js as well, which reports them (and recovers).
    // A direct stream that the server closed answers 401 to the element's next range request;
    // the native HLS player's master playlist answers 409 after a source change, as with hls.js.
    const onError = () => {
      if (engine === 'hlsjs' || switchedAway.current) return;
      if (requiredCode !== undefined) {
        // A source with a duty to report: the element does not say why a piece failed. Ask the
        // stream first: gone (401, the source's status) ends the playback; only a piece that
        // answers the refusal for want of a report (409 `requiredCode`) is reported and reloaded
        // at the position, limited as on the way of hls.js (REPORT_RECOVERY_MS); anything else
        // (a decoding error, 409 `recording_not_playable`) is a failure (H-d).
        const atMs = element.currentTime * 1000;
        void pieceRefusal(info.streamUrl).then(({ status, code }) => {
          if (disposed) return;
          if (status === 401 || status === goneStatus) onRevoked();
          else if (code === requiredCode) {
            recoverByReport(() => {
              if (disposed) return;
              reloadAtMs.current = atMs;
              element.load();
            });
          } else setFailed(true);
        });
        return;
      }
      const probe = streamStatus(info.streamUrl).then((status) => {
        if (status === 409) onSourceChanged();
        else if (status === 401 || (goneStatus !== undefined && status === goneStatus)) onRevoked();
        else setFailed(true);
      });
      streamProbe.current = probe;
      void probe.finally(() => {
        if (streamProbe.current === probe) streamProbe.current = null;
      });
    };

    element.addEventListener('loadedmetadata', onLoadedMetadata);
    element.addEventListener('playing', onPlaying);
    element.addEventListener('seeking', onSeeking);
    element.addEventListener('seeked', onSeeked);
    element.addEventListener('pause', onPause);
    element.addEventListener('ended', onEnded);
    element.addEventListener('timeupdate', onTime);
    element.addEventListener('progress', onProgressEvent);
    element.addEventListener('durationchange', onDuration);
    element.addEventListener('error', onError);
    return () => {
      disposed = true;
      element.removeEventListener('loadedmetadata', onLoadedMetadata);
      element.removeEventListener('playing', onPlaying);
      element.removeEventListener('seeking', onSeeking);
      element.removeEventListener('seeked', onSeeked);
      element.removeEventListener('pause', onPause);
      element.removeEventListener('ended', onEnded);
      element.removeEventListener('timeupdate', onTime);
      element.removeEventListener('progress', onProgressEvent);
      element.removeEventListener('durationchange', onDuration);
      element.removeEventListener('error', onError);
    };
  }, [
    engine,
    goneStatus,
    info,
    onRevoked,
    onSourceChanged,
    openedAt,
    recoverByReport,
    requiredCode,
    resumeMs,
    switchFrom,
  ]);

  // Another version, track or quality: pause and stop loading here (the session is about to end)
  // and hand the position over to the next session.
  const positionNow = () => Math.round((video.current?.currentTime ?? 0) * 1000);
  const leaveSession = () => {
    switchedAway.current = true;
    const position = positionNow();
    video.current?.pause();
    stopHls.current();
    return position;
  };
  const switchVersion = (mediaFileId: string) => {
    if (!onSwitchVersion || switching) return;
    onSwitchVersion(mediaFileId, leaveSession());
  };
  const switchPlayback = (change: PlaybackChange) => {
    if (!onSwitch || switching) return;
    onSwitch(change, leaveSession());
  };
  useEffect(() => {
    restartForSource.current = () => {
      if (!onSwitch) setFailed(true);
      else switchPlayback({ sourceChanged: true });
    };
  });

  const language = intlLocale(i18n.language);
  const subtitle = selectedSubtitle(info);
  const audioIndex =
    info.selection.audioTrack ?? tracks.audio.find((track) => track.default)?.index;
  // Sound and subtitles (V-5): the server's pick, the panels sort only what they show.
  const audioTrack = tracks.audio.find((track) => track.index === audioIndex);
  const audioWord = audioTrack
    ? (languageName(audioTrack.language, language) ??
      trackLabel(t, audioTrack, tracks.audio.indexOf(audioTrack), language))
    : t('player.tracks.unknown', { n: 1 });
  const subtitleTrack = tracks.subtitles.find((track) => track.id === info.selection.subtitleTrack);
  const subtitleWord = subtitleTrack
    ? (languageName(subtitleTrack.language, language) ??
      trackLabel(t, subtitleTrack, tracks.subtitles.indexOf(subtitleTrack), language))
    : t('player.tracks.off');
  // A mark only, and an estimate (11.3 «Kosten»): a codec the browser cannot play is converted, and
  // while the file plays directly another track than the file's default makes the server remux
  // it. Either way the stream is built anew; the server decides how (rule 12).
  const converts = (track: Track) =>
    track.index !== audioIndex &&
    (!decodableAudio.includes(track.codec) || (info.mode === 'direct' && !track.default));
  // After the server ended the playback a pick would start a new session behind the notice.
  const tracksDisabled = switching || ended !== null;
  // The gear (11.2, 11.5): the server's rungs and file (rule 12); a choice starts a new session.
  // 2160p shows only where the server offers it; original shows why it is not available.
  const remembered = prefs.quality && prefs.quality !== 'auto' ? prefs.quality : undefined;
  // A remembered rung below this title's source: titles above it are converted (V-17 caps them).
  const rememberedHeight = /^(\d+)p$/.exec(remembered ?? '')?.[1];
  const sourceHeight = info.qualities.find((option) => option.quality === 'original')?.height;
  const rememberedBelowSource =
    rememberedHeight !== undefined &&
    sourceHeight !== undefined &&
    Number(rememberedHeight) < sourceHeight;
  const qualityChoice = {
    options: info.qualities
      .filter((option) => option.quality !== '2160p' || option.available)
      .map((option) => ({
        id: option.quality,
        label: qualityLabel(t, option, info),
        detail: qualityDetail(t, option, info, language),
        disabled: !option.available,
      })),
    // The rung the server says it delivers, not the viewer's wish.
    selectedId: info.qualities.find((option) => option.current)?.quality ?? 'auto',
    // The panel closes with the choice: during the switch it would have no rungs to show, and
    // the next session is a new player.
    onSelect: (id: string) => {
      closePanel();
      // V-17: remembered on this device; the next start sends it (rememberedQuality).
      setPrefs({ quality: id as Quality });
      switchPlayback({ quality: id as Quality });
    },
    // V-17: «Gemerkt: 720p» with a reset that forgets it (the running session stays).
    remembered: remembered && {
      label: t('player.quality.remembered', { quality: qualityName(t, remembered) }),
      note: rememberedBelowSource
        ? t('player.quality.rememberedNote', { quality: qualityName(t, remembered) })
        : undefined,
      resetLabel: t('player.quality.reset'),
      onReset: () => setPrefs({ quality: undefined }),
    },
  };
  const versionChoice = {
    options: versions.map((version, index) => ({
      id: version.id,
      label: version.versionLabel ?? String(index + 1),
    })),
    selectedId: info.mediaFile.id,
    onSelect: (id: string) => {
      closePanel();
      switchVersion(id);
    },
  };
  // The gear names the rung the server delivers (11.2), where there is a choice of rungs.
  const currentQuality = info.qualities.find((option) => option.current);
  const gearQuality =
    hasQualities && currentQuality ? qualityLabel(t, currentQuality, info) : undefined;
  const chapterIndex = chapterAt(info.chapters, currentMs);
  // On a phone the chapters are a page of the gear (11.2).
  const chapterChoice = useChapterChoice({
    chapters,
    chapterIndex,
    durationMs,
    seekTo,
    closePanel,
  });

  // The episodes of the season for «Als Nächstes»: the season's details, which the detail page
  // loads as well (11.10); no new endpoint. Every switch and episode is a new player: for 30 s it
  // takes them from the cache (PlayerPage invalidates them when it closes).
  const seasonId = info.item.kind === 'episode' ? detail?.season?.id : undefined;
  const season = useQuery({
    ...itemQuery(seasonId ?? ''),
    enabled: seasonId !== undefined,
    staleTime: 30_000,
  });
  const seasonEpisodes = season.data?.episodes;
  const playEpisode = (target: ItemRef) => {
    if (!onPlayEpisode || ended !== null) return;
    setCountdownEnd(null);
    onPlayEpisode(target);
  };

  // Chapter back and forward (concept 23, 3.1): only chapters, never another title. Without
  // chapters both are greyed in place, at the last chapter forward is.
  const noChapters = hasChapters ? undefined : t('player.chrome.noChapters');
  const previousChapterStep = {
    label: t('player.chrome.previousChapter'),
    onPress: previousChapter,
    unavailable: noChapters,
  };
  const nextChapterStep = {
    label: t('player.chrome.nextChapter'),
    onPress: nextChapter,
    unavailable:
      noChapters ??
      (nextChapterStart(chapters, currentMs) === null ? t('player.chrome.lastChapter') : undefined),
  };

  // The previous and the next episode as the server names them (concept 23, 3.2 and 3.2a; rule
  // 12): across the season boundary, for a podcast episode the older and the newer one (F-5).
  const previous = info.previousEpisode;
  const episodeSteps = hasEpisodeButtons(info.item) && onPlayEpisode && onNextEpisode;
  const previousEpisodeStep = episodeSteps
    ? episodeButton(t, {
        direction: 'previous',
        target: previous,
        current: info.item,
        language,
        onPress: () => {
          if (previous) playEpisode(previous);
        },
      })
    : undefined;
  const nextEpisodeStep = episodeSteps
    ? episodeButton(t, {
        direction: 'next',
        target: next,
        current: info.item,
        language,
        onPress: playNext,
      })
    : undefined;

  // Head and the line above the timeline (V-1): an episode shows its series with the episode
  // under it, a film its year and genres.
  const item = info.item;
  const code = episodeCode(t, item);
  const episode = item.kind === 'episode';
  const seriesTitle = detail?.series?.title ?? item.seriesTitle;
  const year = detail?.year ?? item.year;
  const genres =
    detail && detail.genres.length > 0
      ? new Intl.ListFormat(language, { type: 'unit', style: 'short' }).format(detail.genres)
      : undefined;
  const heading = source
    ? { title: source.heading.title, logoUrl: undefined, subtitle: source.heading.subtitle }
    : episode
      ? {
          title: seriesTitle ?? item.title,
          logoUrl: imageUrl(series.data?.images.logo),
          subtitle: code ? t('player.chrome.episodeLine', { code, title: item.title }) : item.title,
        }
      : {
          title: item.title,
          logoUrl: imageUrl(detail?.images.logo),
          subtitle:
            year !== undefined && genres
              ? t('player.chrome.filmLine', { year, genres })
              : (genres ?? (year !== undefined ? String(year) : undefined)),
        };
  // The facts of the pause view and of the tab «Info» (V-10): the year (an episode: its line), the
  // runtime and the genres of a film.
  const runtime = detail?.runtimeMinutes ?? item.runtimeMinutes;
  const facts =
    [
      source || episode ? heading.subtitle : year !== undefined ? String(year) : undefined,
      runtime ? formatRuntime(t, runtime) : undefined,
      episode ? undefined : genres,
    ]
      .filter((part): part is string => Boolean(part))
      .join(t('format.separator')) || undefined;
  const chapter = chapters[chapterIndex];
  const chapterName = chapter
    ? (chapter.title ?? t('player.chapters.untitled', { n: chapterIndex + 1 }))
    : undefined;
  const lineBase = source ? heading.title : episode ? (seriesTitle ?? item.title) : item.title;
  const lineLabel = chapterName
    ? t('player.chrome.lineChapter', { title: lineBase, chapter: chapterName })
    : lineBase;

  // The tabs under the bar (11.2; not on a phone): the cast of the title, for an episode the
  // series' when the episode has none.
  const castList = detail?.cast && detail.cast.length > 0 ? detail.cast : series.data?.cast;
  const allTabs = usePlayerTabs({
    t,
    chapters,
    positionMs: currentMs,
    durationMs,
    onChapter: seekTo,
    focusChapter: tab?.id === 'chapters' ? tab.focusChapter : undefined,
    episodes: onPlayEpisode ? seasonEpisodes : undefined,
    currentId: info.item.id,
    onEpisode: playEpisode,
    onClose: () => setTab(null),
    cast: onOpenPerson ? castList : undefined,
    onPerson: (personId) => onOpenPerson?.(personId),
    info: detail ? { overview: detail.overview, facts } : undefined,
  });
  const tabs = phone ? [] : allTabs;

  // V-18: a slow connection suggests the rung below, without switching by itself.
  const lower = lowerQuality(info);
  const slow = useSlowConnection(
    video,
    hasQualities && lower !== undefined && !switching && ended === null,
  );

  const limit = ended?.watchTime?.limitMinutes;
  const nextCode = next ? episodeCode(t, next) : undefined;
  const nextName = next
    ? nextCode
      ? t('item.nextEpisodeLabel', { code: nextCode, title: next.title })
      : next.title
    : '';
  // Screen readers hear the countdown when it starts and shortly before its end, not every second.
  const announcement =
    countdownActive && next
      ? t('player.next.announce', {
          name: nextName,
          count: countdownLeft > ANNOUNCE_LAST_SECONDS ? AUTO_NEXT_SECONDS : ANNOUNCE_LAST_SECONDS,
        })
      : '';

  // The skip buttons and the countdown disappear with their state; a focus inside them would fall
  // back to the page, so it moves to the play button (C-4).
  const overlays = [
    inIntro && ended === null,
    inOutro && !next && ended === null,
    countdownActive,
    slow.slow,
    toEnd,
  ].join();
  useLayoutEffect(() => {
    const active = document.activeElement;
    if (active === null || active === document.body) playButton.current?.focus();
  }, [overlays]);

  return (
    <main
      className={styles.player}
      aria-label={t('player.region')}
      data-start-ms={startMs ?? undefined}
      data-switch-ms={switchMs ?? undefined}
      data-seek-ms={seek?.ms}
      data-seek-count={seek?.count}
      data-engine={engine}
      data-media-file-id={info.mediaFile.id}
      data-playback-session-id={info.playbackSessionId}
      data-ended-reason={ended?.reason}
      data-autonext={countdownActive ? 'countdown' : autoNext ? 'navigated' : undefined}
      data-controls={hidden ? 'hidden' : 'visible'}
      onPointerMove={poke}
      onPointerDown={poke}
      onFocus={poke}
      onWheel={(event) => {
        poke();
        onWheel(event);
      }}
    >
      {/* Without a text subtitle track there is nothing to caption (W-4: bitmap tracks are burned in).
          A text track stays hidden: the subtitle layer draws its cues (11.10). */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <video
        ref={video}
        className={styles.video}
        src={engine === 'hlsjs' ? undefined : apiUrl(info.streamUrl)}
        preload="auto"
        playsInline
        data-subtitle-color={subtitleStyle.color}
        data-subtitle-background={subtitleStyle.background}
        {...pictureTaps}
      >
        {info.subtitleUrl && (
          <track
            ref={subtitleTrackElement}
            kind="subtitles"
            src={apiUrl(info.subtitleUrl)}
            srcLang={subtitle?.language}
            label={
              subtitle
                ? (subtitle.title ?? languageName(subtitle.language, language) ?? '')
                : undefined
            }
          />
        )}
      </video>

      <SubtitleLayer texts={cueTexts} style={subtitleStyle} raised={!hidden} />

      {showPauseView && (
        <PauseView
          title={heading.title}
          logoUrl={heading.logoUrl}
          detail={facts}
          overview={detail?.overview}
          chapter={chapterName}
        />
      )}

      {failed && ended === null && (
        <div className={styles.center} role="alert">
          <p className={styles.failTitle}>{t('player.error.title')}</p>
          <p>{t('player.error.body')}</p>
        </div>
      )}

      {ended && (
        <div className={styles.center} role="alert">
          <p className={styles.failTitle}>
            {ended.reason === 'limit' ? t('player.watchLimit.title') : t('player.ended.title')}
          </p>
          <p>
            {ended.reason === 'admin'
              ? t('player.ended.body')
              : limit !== undefined
                ? t('player.watchLimit.body', { count: limit })
                : t('player.watchLimit.bodyUnknown')}
          </p>
          <div>
            <AriaButton ref={focusOnMount} variant="secondary" icon="back" onPress={onBack}>
              {t('common.back')}
            </AriaButton>
          </div>
        </div>
      )}

      {infoOpen && <StreamInfo info={info} />}

      {(switching || osd) && (
        <div className={styles.osd} role="status">
          {switching ? t('player.switching') : osd}
        </div>
      )}

      <PlayerChrome
        layout={layout}
        title={heading.title}
        logoUrl={heading.logoUrl}
        headingDetail={heading.subtitle}
        lineLabel={lineLabel}
        onBack={onBack}
        hidden={hidden}
        currentMs={currentMs}
        durationMs={timelineMs}
        recordedMs={growth ? grownMs : undefined}
        buffered={buffered}
        rate={rate}
        timeDisplay={timeDisplay}
        onTimeDisplayChange={(display) => setPrefs({ timeDisplay: display })}
        chapters={chapters}
        segments={info.segments}
        onSeek={seekTo}
        trickplay={trickplay}
        keySeeks={keySeeks}
        onPreviousChapter={hasChapters ? previousChapter : undefined}
        onNextChapter={hasChapters ? nextChapter : undefined}
        onTimelineUp={() => {
          const target = slowPanel.current?.querySelector('button');
          target?.focus();
          return target !== undefined && target !== null;
        }}
        playing={playing}
        onTogglePlay={togglePlay}
        onSkip={seekBy}
        playButtonRef={playRef}
        previousChapter={previousChapterStep}
        nextChapter={nextChapterStep}
        previousEpisode={previousEpisodeStep}
        nextEpisode={nextEpisodeStep}
        transportDisabled={switching || ended !== null}
        volume={volume.volume}
        muted={volume.muted}
        onVolumeChange={volume.setVolume}
        onToggleMute={volume.toggleMute}
        volumeBoost={webAudio}
        muteOnly={muteOnly}
        fullscreen={fullscreen}
        onToggleFullscreen={toggleFullscreen}
        pictureInPicture={
          document.pictureInPictureEnabled
            ? { active: pictureInPicture, onToggle: togglePictureInPicture }
            : undefined
        }
        subtitles={
          canSwitchTracks
            ? panelButton(
                'subtitle',
                t('player.panel.subtitleButton', { language: subtitleWord }),
                subtitleWord,
                tracksDisabled,
              )
            : undefined
        }
        audio={
          canSwitchTracks
            ? panelButton(
                'audio',
                t('player.panel.audioButton', { language: audioWord }),
                audioWord,
                tracksDisabled,
              )
            : undefined
        }

        settings={{
          label: gearQuality
            ? t('player.settings.buttonWithQuality', { quality: gearQuality })
            : t('player.settings.title'),
          text: gearQuality,
          expanded: panel === 'settings',
          controls: PANEL_IDS.settings,
          ref: anchors.settings,
          onPress: () => (panel === 'settings' ? closePanel() : openSettings('main', false)),
          isDisabled: ended !== null,
        }}
        tabs={tabs}
        openTab={tab?.id ?? null}
        onOpenTab={openTab}
        helpOpen={helpOpen}
        onToggleHelp={() => togglePanel('help')}
        helpRef={anchors.help}
        helpControls={PANEL_IDS.help}
      />
      <PlayerPanelAnchor value={anchor}>
        {helpOpen && <ShortcutHelp onClose={closePanel} />}
        {panel === 'settings' && (
          <SettingsPanel
            page={settingsView.page}
            direct={settingsView.direct}
            onPage={(page) => setSettingsView({ page, direct: false })}
            onClose={closePanel}
            quality={hasQualities && !switching ? qualityChoice : undefined}
            version={hasVersions && !switching ? versionChoice : undefined}
            chapters={phone && hasChapters ? chapterChoice : undefined}
            rate={rate}
            onRate={setRate}
            streamInfo={onToggleInfo ? { open: infoOpen, onToggle: onToggleInfo } : undefined}
            subtitleStyle={{ value: subtitleStyle, onChange: setSubtitleStyle }}
            nightMode={webAudio ? { on: nightMode, onChange: setNightMode } : undefined}
          />
        )}
        {panel === 'audio' && (
          <AudioPanel
            tracks={tracks.audio}
            profileLanguage={profileLanguage}
            selectedIndex={audioIndex}
            converts={converts}
            onSelect={(index) =>
              switchPlayback({ audioTrack: index, rememberForSeries: rememberSeries?.on })
            }
            onClose={closePanel}
            remember={rememberSeries}
            profileDefault
          />
        )}
        {panel === 'subtitle' && (
          <SubtitlePanel
            tracks={tracks.subtitles}
            profileLanguage={profileLanguage}
            selectedId={info.selection.subtitleTrack}
            onSelect={(id) =>
              switchPlayback({ subtitleTrack: id ?? 'off', rememberForSeries: rememberSeries?.on })
            }
            onClose={closePanel}
            subtitleStyle={{ value: subtitleStyle, onChange: setSubtitleStyle }}
            remember={rememberSeries}
            forcedBitmap={info.selection.subtitleReason === 'forced_bitmap_available'}
          />
        )}
      </PlayerPanelAnchor>

      {growth && ended === null && (
        <div className={styles.growing} data-layout={layout}>
          {growth.note}
        </div>
      )}
      {toEnd && growth && (
        <div className={styles.skip}>
          <AriaButton variant="secondary" icon="next" onPress={() => seekTo(Infinity)}>
            {growth.toEndLabel}
          </AriaButton>
        </div>
      )}
      {inIntro && ended === null && (
        <div className={styles.skip}>
          <AriaButton variant="secondary" onPress={skipIntro}>
            {t('player.skipIntro')}
          </AriaButton>
        </div>
      )}
      {inOutro && !next && ended === null && (
        <div className={styles.skip}>
          <AriaButton variant="secondary" onPress={() => seekTo(outro.endMs)}>
            {t('player.skipOutro')}
          </AriaButton>
        </div>
      )}
      <div aria-live="polite" aria-atomic="true">
        <VisuallyHidden>{announcement}</VisuallyHidden>
      </div>
      {slow.slow && lower && (
        // Above the bar in the arrow model (review step 5): ↑ from the timeline leads here, ←/→ go
        // between the two buttons, ↓ goes back to the timeline. It never takes the focus itself.
        // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
        <section
          ref={slowPanel}
          className={styles.slow}
          aria-label={t('player.slow.label')}
          onKeyDown={(event) => {
            if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
            const buttons = [...event.currentTarget.querySelectorAll('button')];
            const index = buttons.indexOf(event.target as HTMLButtonElement);
            const target =
              event.key === 'ArrowDown'
                ? event.currentTarget
                    .closest('main')
                    ?.querySelector<HTMLElement>('[data-player-seek] [role="slider"]')
                : event.key === 'ArrowLeft'
                  ? buttons[Math.max(0, index - 1)]
                  : event.key === 'ArrowRight'
                    ? buttons[Math.min(buttons.length - 1, index + 1)]
                    : event.key === 'ArrowUp'
                      ? buttons[index]
                      : undefined;
            if (!target) return;
            event.preventDefault();
            event.stopPropagation();
            target.focus();
          }}
        >
          <p role="status">{t('player.slow.text', { quality: lower.quality })}</p>
          <AriaButton
            variant="primary"
            onPress={() => {
              slow.dismiss();
              // Not remembered on the device (V-17 keeps only a choice in the panel).
              switchPlayback({ quality: lower.quality });
            }}
          >
            {t('player.slow.switch', { quality: lower.quality })}
          </AriaButton>
          <AriaButton variant="ghost" onPress={slow.dismiss}>
            {t('player.slow.dismiss')}
          </AriaButton>
        </section>
      )}
      {countdownActive && next && (
        <section ref={nextPanel} className={styles.next} aria-labelledby="next-episode-title">
          {(next.images.backdropSmall ?? next.images.backdrop) && (
            <img
              className={styles.nextStill}
              src={imageUrl(next.images.backdropSmall ?? next.images.backdrop)}
              alt=""
              width={480}
              height={270}
              decoding="async"
              draggable={false}
            />
          )}
          <h2 id="next-episode-title" className={styles.nextTitle}>
            {t('player.next.title')}
          </h2>
          <p className={styles.nextName}>{nextName}</p>
          <p className={styles.nextCountdown}>
            {t('player.next.countdown', { count: countdownLeft })}
          </p>
          <div className={styles.nextActions}>
            <AriaButton variant="primary" icon="play" onPress={playNext}>
              {t('player.next.play')}
            </AriaButton>
            <AriaButton variant="ghost" onPress={cancelCountdown}>
              {t('player.next.cancel')}
            </AriaButton>
          </div>
        </section>
      )}
    </main>
  );
}
