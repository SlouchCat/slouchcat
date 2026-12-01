import type { Track } from '@slouchcat/api-client';
import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';
import { apiUrl } from '@/api/client';
import { paths } from '@/app/paths';
import { useRadio } from '@/app/radio/useRadio';
import { useActiveSession } from '@/app/session';
import { stepPlaybackRate } from '@/features/player/keymap';
import { usePlayerLayout } from '@/features/player/layout';
import { AudioPanel } from '@/features/player/panels/TrackPanels';
import { usePlayerPanels } from '@/features/player/panels/usePlayerPanels';
import { ShortcutHelp, type ShortcutRow } from '@/features/player/ShortcutHelp';
import { useControlsVisibility } from '@/features/player/useControlsVisibility';
import { useFullscreen } from '@/features/player/useFullscreen';
import { usePlayerKeys } from '@/features/player/usePlayerKeys';
import { useVolume } from '@/features/player/useVolume';
import playerStyles from '@/features/player/Player.module.css';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import { ButtonLink, Chip } from '@/ui';
import { AriaButton, PlayerChrome, PlayerPanelAnchor, ResumeChoice } from '@/ui/aria';
import { LiveNotFound } from '../LiveNotFound';
import { isRunningState, recordingQuery, type LiveRecording } from '../recordings/api';
import { coreRange, failText } from '../recordings/format';
import { clockOf, dayLabel, localDay, MINUTE } from '../time';
import { useNow } from '../useNow';
import { liveCapabilities } from './capabilities';
import { createLiveEngine } from './engine';
import {
  recordingApi,
  RecordingPlayback,
  type RecordingSnapshot,
  type RecordingStart,
} from './recordingPlayback';
import { useProfileRequired } from './useProfileRequired';
import styles from './RecordingPlayer.module.css';

const route = getRouteApi('/_authed/_active/live/recordings/$recordingId/play');

/** The rows of the shortcut help this player has (no chapters, intro, episodes, quality, info). */
const HELP_ROWS: readonly ShortcutRow[] = [
  'play',
  'seek',
  'volume',
  'mute',
  'jump',
  'speed',
  'tracks',
  'subtitles',
  'fullscreen',
  'help',
  'back',
];

const IDLE: RecordingSnapshot = { phase: 'starting', growing: false, playing: false };
const noSubscribe = () => () => undefined;
const idleSnapshot = () => IDLE;

/** A live track as the sound panel of the video player lists it. */
const asTrack = (track: { index: number; language?: string; codec?: string; label?: string }) =>
  ({
    id: track.index,
    index: track.index,
    kind: 'audio',
    codec: track.codec ?? '',
    ...(track.language !== undefined && { language: track.language }),
    ...(track.label !== undefined && { title: track.label }),
    default: track.index === 0,
    forced: false,
    source: 'embedded',
    text: false,
  }) satisfies Track;

/** «1:02:03» or «2:03» of milliseconds. */
function clock(ms: number): string {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = String(seconds % 60).padStart(2, '0');
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
}

/**
 * LS-10, the recording player (concept 28 stage 5, 14 section 3.10): the controls of the video
 * player (PlayerChrome, its key map, sound panel and shortcut help) over a live session of kind
 * `recording` (RecordingPlayback). The timeline spans the whole recording in wall-clock time, pre-
 * and post-roll lighter, every gap hatched; 0–9 jump in per cent, ←/→ 10 s. A running recording
 * grows and offers «Zum aktuellen Stand» (the pattern of «Zurück zu Live»). It starts at the
 * beginning of the programme (after the pre-roll); with an own position it asks first («Weiter ab
 * 35:12» or «Von vorne», `ResumeChoice`), and `from` in the address answers that question. The
 * primary profile playing a recording of a profile with an age limit gets no question and stores no
 * progress (DR-21: the server never keeps it). No chapters (greyed «Keine Kapitel»), no episodes.
 * Subtitles in the browser come with stage E, as in the live player: the button says so.
 */
export function RecordingPlayerPage() {
  const { recordingId } = route.useParams();
  const recording = useQuery(recordingQuery(recordingId));
  if (recording.isError) return <LiveNotFound />;
  if (!recording.data) {
    return <main className={playerStyles.player} aria-busy="true" />;
  }
  return <RecordingPlayer key={recordingId} recording={recording.data} />;
}

function RecordingPlayer({ recording }: { recording: LiveRecording }) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const session = useActiveSession();
  const { from } = route.useSearch();
  const goBack = useGoBack(paths.liveRecording(recording.id));
  const { stop: stopRadio } = useRadio();
  useDocumentTitle(t('live.rec.player.documentTitle', { title: recording.title }));

  // Where it starts: `from` in the address, else the own position after a question, else the
  // beginning of the programme (14 section 3.10).
  const progress = recording.actions.resume ? recording.progress : undefined;
  const asks =
    from === undefined && progress !== undefined && progress.positionMs > 0 && !progress.watched;
  const [choice, setChoice] = useState<'resume' | 'start' | 'pre' | null>(
    from ?? (asks ? null : 'start'),
  );
  const start: RecordingStart | null =
    choice === null
      ? null
      : choice === 'resume'
        ? { kind: 'server' }
        : choice === 'pre'
          ? // The beginning of the recording, with its pre-roll (14 section 3.10).
            { kind: 'at', date: recording.start - (recording.preMinutes ?? 0) * MINUTE }
          : { kind: 'at', date: recording.start };
  const startKey = choice;
  const playback = useMemo(
    () =>
      startKey === null || !recording.actions.play
        ? null
        : new RecordingPlayback(
            recording.id,
            {
              api: recordingApi,
              capabilities: () => liveCapabilities(),
              engine: createLiveEngine,
              url: apiUrl,
            },
            start!,
          ),
    // A new playback only for another recording or another answer to the question.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [recording.id, recording.actions.play, startKey],
  );
  // React's development double mount must not end the session it is about to use (as LS-07).
  const pending = useRef<{ playback: RecordingPlayback; timer: number } | null>(null);
  const video = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    if (!playback) return;
    if (pending.current?.playback === playback) window.clearTimeout(pending.current.timer);
    // A video is a sound of its own: it ends the radio (E-28-65 (a)).
    stopRadio();
    playback.attach(video.current);
    playback.begin();
    const onPageHide = (event: PageTransitionEvent) => {
      if (!event.persisted) playback.destroy();
    };
    window.addEventListener('pagehide', onPageHide);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      pending.current = { playback, timer: window.setTimeout(() => playback.destroy(), 0) };
    };
  }, [playback, stopRadio]);
  const snapshot = useSyncExternalStore(
    playback?.subscribe ?? noSubscribe,
    playback?.getSnapshot ?? idleSnapshot,
  );
  useProfileRequired(snapshot.error?.kind === 'profileRequired');

  // Where playback is, read four times a second.
  const [line, setLine] = useState(() => playback?.timeline() ?? null);
  useEffect(() => {
    const timer = window.setInterval(() => setLine(playback?.timeline() ?? null), 250);
    return () => window.clearInterval(timer);
  }, [playback]);
  const [ended, setEnded] = useState(false);
  const now = useNow();

  const layout = usePlayerLayout();
  const phone = layout === 'phone';
  const volume = useVolume(video);
  const { fullscreen, toggleFullscreen } = useFullscreen({ exitOnUnmount: true });
  const playing = snapshot.playing && snapshot.phase === 'playing';
  const { idle, wake, osd, showOsd } = useControlsVisibility(playing);
  const { panel, togglePanel, closePanel, panelButton, anchors, anchor } = usePlayerPanels();
  const [timeDisplay, setTimeDisplay] = useState<'elapsed' | 'remaining'>('elapsed');
  const [rate, setRate] = useState(1);
  const [audioIndex, setAudioIndex] = useState(0);
  const playButton = useRef<HTMLButtonElement>(null);
  // The question closes before its answer arrives: only a close without an answer goes back.
  const answered = useRef(false);

  // The timeline in wall-clock time: the list's ends, the programme's core inside them.
  const listStart = line?.start ?? recording.start - (recording.preMinutes ?? 0) * MINUTE;
  const listEnd = Math.max(line?.end ?? listStart, listStart + 1);
  const position = line?.position ?? listStart;
  const currentMs = Math.max(0, position - listStart);
  const durationMs = listEnd - listStart;
  const coreEnd = recording.end;
  const segments = {
    ...(recording.start > listStart && {
      intro: { startMs: 0, endMs: recording.start - listStart },
    }),
    ...(coreEnd !== undefined &&
      coreEnd < listEnd && { outro: { startMs: coreEnd - listStart, endMs: durationMs } }),
  };
  const gaps = recording.gaps
    .map((gap) => ({
      startMs: Math.max(0, gap.from - listStart),
      endMs: Math.min(durationMs, (gap.to ?? listEnd) - listStart),
    }))
    .filter((gap) => gap.endMs > gap.startMs);
  const growing = snapshot.growing || isRunningState(recording.state);

  const seekTo = useCallback(
    (ms: number) => {
      setEnded(false);
      playback?.seekTo(listStart + ms);
    },
    [listStart, playback],
  );
  const seekBy = (seconds: number) => seekTo(currentMs + seconds * 1000);
  const togglePlay = () => {
    const element = video.current;
    if (!element || snapshot.phase !== 'playing') return;
    if (ended) {
      seekTo(Math.max(0, recording.start - listStart));
      void element.play().catch(() => undefined);
    } else if (element.paused) void element.play().catch(() => undefined);
    else element.pause();
  };
  const subtitleHint = t('live.player.subtitlesBrowser');
  const audioTracks = snapshot.session?.tracks.audio ?? [];
  const audioName = (index: number) => {
    const track = audioTracks.find((entry) => entry.index === index);
    if (track?.label) return track.label;
    if (track?.language) {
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

  usePlayerKeys({
    hidden: idle && playing,
    durationMs,
    onKey: wake,
    actions: {
      togglePlay,
      seekBy,
      seekTo,
      changeVolume: (delta) => showOsd(`${Math.round(volume.step(delta) * 100)} %`),
      changeRate: (delta) => {
        const next = stepPlaybackRate(rate, delta);
        setRate(next);
        if (video.current) video.current.playbackRate = next;
        showOsd(
          t('player.chrome.rate', {
            rate: new Intl.NumberFormat(language, { maximumFractionDigits: 2 }).format(next),
          }),
        );
      },
      toggleMute: volume.toggleMute,
      toggleFullscreen,
      openTracks: (kind) => {
        if (kind === 'subtitle') showOsd(subtitleHint);
        else if (audioTracks.length > 1) togglePanel('audio');
      },
      toggleHelp: () => togglePanel('help'),
      closeOpen: () => {
        if (panel === null) return false;
        closePanel();
        return true;
      },
      back: goBack,
    },
  });

  if (!recording.actions.play) {
    return (
      <main className={playerStyles.player} aria-label={t('live.rec.player.label')}>
        <div className={playerStyles.center} role="alert">
          <p className={playerStyles.failTitle}>{recording.title}</p>
          <p>
            {recording.filesMissing
              ? t('live.rec.player.filesMissing')
              : recording.state === 'failed'
                ? failText(t, recording.failReason)
                : t('live.rec.player.notPlayable')}
          </p>
          <div>
            <AriaButton variant="secondary" icon="back" onPress={goBack} autoFocus>
              {t('common.back')}
            </AriaButton>
          </div>
        </div>
      </main>
    );
  }

  const owner = recording.ownedByOtherProfile;
  const day = dayLabel(t, localDay(recording.start), localDay(now), language);
  const headingDetail = [
    recording.channelName,
    `${day}, ${coreRange(t, recording, language)}`,
    owner
      ? t('live.rec.player.ofProfile', { name: owner.profileName })
      : t('live.rec.player.recording'),
  ].join(' · ');
  // The line above the timeline; on a phone only what the bar shows that matters most: the gaps,
  // else the pre- and post-roll (a line that is cut would lose the gaps, review N1).
  const lineParts = [
    ...(gaps.length > 0 ? [t('live.rec.player.gaps', { count: gaps.length })] : []),
    ...(segments.intro || segments.outro ? [t('live.rec.player.padding')] : []),
  ];
  // A running recording says so in the chip «Aufnahme läuft» above: the line names only the parts
  // (at 768 px the long words of a growing recording did not fit, review N1).
  const lineLabel = phone
    ? (lineParts[0] ?? (growing ? t('live.rec.player.running') : t('live.rec.player.whole')))
    : growing
      ? lineParts.reverse().join(' · ') || t('live.rec.player.running')
      : [t('live.rec.player.whole'), ...lineParts.reverse()].join(' · ');
  const error = snapshot.error;
  const errorText = (() => {
    switch (error?.kind) {
      case undefined:
        return '';
      case 'gone':
        return t('live.rec.player.gone');
      case 'watchLimit':
        return error.limit !== undefined
          ? t('player.watchLimit.body', { count: error.limit })
          : t('player.watchLimit.bodyUnknown');
      case 'streamLimit':
        return error.limit !== undefined
          ? t('player.streamLimit.body', { count: error.limit })
          : t('player.streamLimit.bodyUnknown');
      case 'transcodeOff':
        return t('live.rec.player.transcodeOff');
      case 'notPlayable':
      case 'unsupported':
        return t('live.rec.player.notPlayable');
      case 'busy':
        return t('live.errors.busy');
      case 'profileRequired':
        return t('live.errors.profileRequired');
      default:
        return t('live.errors.failed');
    }
  })();
  const hidden = idle && playing && panel === null;
  const behindEdge = growing && line !== null && listEnd - position > 15_000;

  return (
    // Any pointer input shows the controls, as in the video player.
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions, jsx-a11y/click-events-have-key-events
    <main
      className={playerStyles.player}
      aria-label={t('live.rec.player.label')}
      data-controls={hidden ? 'hidden' : 'visible'}
      data-phase={snapshot.phase}
      data-testid="recording-player"
      onPointerMove={wake}
      onClick={wake}
    >
      {/* No subtitles in the browser until stage E (E-28-56 (a)); the button says so. */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <video
        ref={video}
        className={playerStyles.video}
        playsInline
        autoPlay
        onPlay={() => {
          setEnded(false);
          playback?.onPlay();
        }}
        onPause={() => playback?.onPause()}
        onEnded={() => {
          if (!growing) setEnded(true);
        }}
        aria-label={t('live.rec.player.label')}
      />

      {snapshot.phase === 'starting' && choice !== null && (
        <div className={playerStyles.center} role="status">
          <p>{t('live.rec.player.loading', { title: recording.title })}</p>
        </div>
      )}
      {snapshot.seeking !== undefined && (
        <div className={playerStyles.osd} role="status">
          {t('live.player.seeking', { time: clockOf(snapshot.seeking, language) })}
        </div>
      )}
      {error && (
        <div className={playerStyles.center} role="alert" data-testid="recording-error">
          <p className={playerStyles.failTitle}>{t('live.errors.title')}</p>
          <p>{errorText}</p>
          <div className={styles.actions}>
            <AriaButton variant="primary" icon="back" onPress={goBack}>
              {t('common.back')}
            </AriaButton>
            <ButtonLink variant="secondary" href={paths.liveRecordings()}>
              {t('live.rec.toMine')}
            </ButtonLink>
          </div>
        </div>
      )}
      {ended && !error && (
        <div className={playerStyles.center} role="status">
          <p className={playerStyles.failTitle}>{t('live.rec.player.ended')}</p>
          <div className={styles.actions}>
            <AriaButton variant="primary" icon="refresh" onPress={togglePlay} autoFocus>
              {t('live.rec.player.again')}
            </AriaButton>
            <ButtonLink variant="secondary" href={paths.liveRecordings()}>
              {t('live.rec.toMine')}
            </ButtonLink>
          </div>
        </div>
      )}
      {osd && (
        <div className={playerStyles.osd} role="status">
          {osd}
        </div>
      )}

      {growing && (
        <div className={styles.edge} data-shown={hidden ? undefined : ''}>
          <Chip tone="danger">{t('live.rec.player.running')}</Chip>
          {behindEdge && (
            <AriaButton variant="secondary" size="sm" onPress={() => playback?.toEdge()}>
              {t('live.rec.player.toEdge')}
            </AriaButton>
          )}
        </div>
      )}

      <PlayerChrome
        layout={layout}
        title={recording.title}
        headingDetail={
          owner ? `${headingDetail} · ${t('live.rec.player.noProgress')}` : headingDetail
        }
        lineLabel={lineLabel}
        onBack={goBack}
        hidden={hidden}
        currentMs={currentMs}
        durationMs={durationMs}
        buffered={[]}
        rate={rate}
        timeDisplay={timeDisplay}
        onTimeDisplayChange={setTimeDisplay}
        segments={segments}
        gaps={gaps}
        onSeek={seekTo}
        playing={playing && !ended}
        onTogglePlay={togglePlay}
        onSkip={seekBy}
        playButtonRef={playButton}
        previousChapter={{
          label: t('player.chrome.previousChapter'),
          onPress: () => undefined,
          unavailable: t('player.chrome.noChapters'),
        }}
        nextChapter={{
          label: t('player.chrome.nextChapter'),
          onPress: () => undefined,
          unavailable: t('player.chrome.noChapters'),
        }}
        transportDisabled={snapshot.phase !== 'playing'}
        volume={volume.volume}
        muted={volume.muted}
        onVolumeChange={volume.setVolume}
        onToggleMute={volume.toggleMute}
        fullscreen={fullscreen}
        onToggleFullscreen={toggleFullscreen}
        subtitles={{
          label: t('live.player.subtitles'),
          expanded: false,
          onPress: () => showOsd(subtitleHint),
        }}
        audio={
          audioTracks.length > 1
            ? panelButton(
                'audio',
                t('live.player.audioButton', { track: audioName(audioIndex) }),
                audioName(audioIndex),
                snapshot.phase !== 'playing',
              )
            : undefined
        }
        helpOpen={panel === 'help'}
        onToggleHelp={phone ? undefined : () => togglePanel('help')}
        helpRef={anchors.help}
      />
      <PlayerPanelAnchor value={anchor}>
        {panel === 'help' && <ShortcutHelp onClose={closePanel} rows={HELP_ROWS} />}
        {panel === 'audio' && (
          <AudioPanel
            tracks={audioTracks.map(asTrack)}
            profileLanguage={session.profile.audioLanguages?.[0]}
            selectedIndex={audioIndex}
            converts={() => false}
            onSelect={(index) => {
              setAudioIndex(index);
              closePanel();
              showOsd(t('live.player.switchingAudio'));
              void playback?.output({ audioTrack: index });
            }}
            onClose={closePanel}
          />
        )}
      </PlayerPanelAnchor>

      <ResumeChoice
        isOpen={choice === null}
        onOpenChange={(open) => {
          if (open) return;
          requestAnimationFrame(() => {
            if (!answered.current) goBack();
          });
        }}
        title={recording.title}
        body={t('live.rec.player.resumeBody')}
        resumeLabel={t('live.rec.player.resume', { time: clock(progress?.positionMs ?? 0) })}
        restartLabel={t('live.rec.player.restart')}
        cancelLabel={t('common.cancel')}
        onResume={() => {
          answered.current = true;
          setChoice('resume');
        }}
        onRestart={() => {
          answered.current = true;
          setChoice('start');
        }}
        alternative={
          (recording.preMinutes ?? 0) > 0
            ? {
                label: t('live.rec.player.fromPreRoll'),
                onPress: () => {
                  answered.current = true;
                  setChoice('pre');
                },
              }
            : undefined
        }
      />
    </main>
  );
}
