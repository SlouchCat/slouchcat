import type { ReactNode, Ref } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Button, Icon, VisuallyHidden } from '@/ui';
import type { PlayerChromeLayout } from '@/ui/aria';
import { VolumeControl } from '@/ui/aria';
import { ChannelLogo, useProgrammeTimes } from './NowNext';
import { clockTime, nowNextAt, progressOf, type LiveProgrammeBrief } from './programme';
import type { LiveChannel } from './queries';
import styles from './LiveTv.module.css';

// The frame of the live player (decision of 15 December 2026, variant A «Gleicher Rahmen»): the
// library player's frame (PlayerChrome) with the live content. On the top scrim back, then the
// logo as a square over both lines of the title block (number, name, «LIVE» or the lag; the
// programme now), full screen on the right; on the bottom scrim the pause state with «Zu Live»,
// «Danach» with the times of the programme now, its progress with the live edge (not a slider),
// and the row of buttons. On a phone (usePlayerLayout) the options stand at the top right and
// previous, pause and next large in the middle. The buttons are plain Tab stops, not a toolbar
// with a roving tab index as in the film: the arrows switch the channel.

export interface LiveFrameSound {
  volume: number;
  muted: boolean;
  onVolumeChange: (level: number) => void;
  onToggleMute: () => void;
  muteOnly: boolean;
  sliderRef: Ref<HTMLDivElement>;
}

interface LiveFrameProps {
  layout: PlayerChromeLayout;
  /** Faded out (opacity and a step towards the edge, as the film's frame). */
  hidden: boolean;
  /** Out of reach while the channel list lies over the picture. */
  inert: boolean;
  channel: LiveChannel | undefined;
  /** The clock of the programme data and of the live edge. */
  clock: number;
  /** The lag behind live in ms, null at live. */
  lagMs: number | null;
  /** The lag as the chip says it («4:12»), null at live. */
  lag: string | null;
  playing: boolean;
  paused: boolean;
  /** «Pausiert», a refusal or a hint of the pause; null when there is nothing to say. */
  pauseText: string | null;
  canPause: boolean;
  /** The channels are known: switching, the list and the guide work. */
  ready: boolean;
  fullscreen: boolean;
  sound: LiveFrameSound;
  listButtonRef: Ref<HTMLButtonElement>;
  onBack: () => void;
  onTogglePause: () => void;
  onToLive: () => void;
  onStep: (delta: 1 | -1) => void;
  onOpenList: () => void;
  onOpenGuide: () => void;
  onToggleFullscreen: () => void;
  /** The focus entered the frame: it shows, as the film's controls do on any focus. */
  onFocus: () => void;
  /**
   * With a recording folder (concept 32, 14.5): «● Aufnahme» beside «LIVE» while the programme
   * now records for the account and the profile may see it, and the button «Aufnehmen» (or
   * «Aufnahme beenden», «Aufnahme öffnen») after the guide. Without them the frame is as it was.
   */
  recordingMark?: ReactNode;
  recordControl?: ReactNode;
}

/**
 * The channel's title with «● Aufnahme» beside it, not in it (H-6 of the design review): the
 * heading names the channel only. Without a mark the title stands alone, as before.
 */
function TitleRow({ mark, children }: { mark: ReactNode; children: ReactNode }) {
  if (!mark) return children;
  return (
    <div className={styles.frameTitleRow}>
      {children}
      {mark}
    </div>
  );
}

/**
 * The progress of the programme now, with the seek bar's look but not draggable (a progressbar):
 * the accent up to the picture shown; behind live the stretch to the live edge in the colour of
 * «buffered» and a mark at the edge.
 */
function LiveProgress({
  programme,
  edge,
  lagMs,
}: {
  programme: LiveProgrammeBrief;
  edge: number;
  lagMs: number | null;
}) {
  const { t, i18n } = useTranslation();
  const live = progressOf(programme, edge);
  const shown = lagMs === null ? live : progressOf(programme, edge - lagMs);
  const valueText = new Intl.NumberFormat(intlLocale(i18n.language), {
    style: 'percent',
    maximumFractionDigits: 0,
  }).format(shown / 100);
  return (
    <div
      className={styles.progress}
      role="progressbar"
      aria-label={t('liveTv.progress', { title: programme.title })}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(shown)}
      aria-valuetext={valueText}
    >
      <span className={styles.progressTrack}>
        {lagMs !== null && (
          <>
            <span
              className={styles.progressAhead}
              style={{ insetInlineStart: `${shown}%`, inlineSize: `${live - shown}%` }}
            />
            <span className={styles.progressEdge} style={{ insetInlineStart: `${live}%` }} />
          </>
        )}
        <span className={styles.progressShown} style={{ inlineSize: `${shown}%` }} />
      </span>
    </div>
  );
}

export function LiveFrame({
  layout,
  hidden,
  inert,
  channel,
  clock,
  lagMs,
  lag,
  playing,
  paused,
  pauseText,
  canPause,
  ready,
  fullscreen,
  sound,
  listButtonRef,
  onBack,
  onTogglePause,
  onToLive,
  onStep,
  onOpenList,
  onOpenGuide,
  onToggleFullscreen,
  onFocus,
  recordingMark,
  recordControl,
}: LiveFrameProps) {
  const { t, i18n } = useTranslation();
  const times = useProgrammeTimes();
  const phone = layout === 'phone';
  const size = phone ? 'lg' : undefined;
  const behind = lagMs !== null;
  const shown = channel ? nowNextAt(channel, clock) : {};

  const pauseLabel = t(paused ? 'liveTv.resume' : 'liveTv.pause');
  const transport = (
    <>
      <Button
        variant="ghost"
        size={size}
        icon="previous"
        iconOnly
        aria-label={t('liveTv.previousChannel')}
        title={t('liveTv.previousChannel')}
        isDisabled={!ready}
        onPress={() => onStep(-1)}
      />
      <Button
        variant="ghost"
        size={size}
        icon={paused ? 'play' : 'pause'}
        iconOnly
        aria-label={pauseLabel}
        title={pauseLabel}
        isDisabled={!canPause}
        onPress={onTogglePause}
      />
      <Button
        variant="ghost"
        size={size}
        icon="next"
        iconOnly
        aria-label={t('liveTv.nextChannel')}
        title={t('liveTv.nextChannel')}
        isDisabled={!ready}
        onPress={() => onStep(1)}
      />
    </>
  );
  const volume = (
    <VolumeControl
      volume={sound.volume}
      muted={sound.muted}
      onVolumeChange={sound.onVolumeChange}
      onToggleMute={sound.onToggleMute}
      muteOnly={sound.muteOnly}
      sliderRef={sound.sliderRef}
    />
  );
  // As the film's panel buttons: the word beside the icon, on a phone the icon alone. The words
  // stay whole (the film shortens only a long language name).
  const layers = (
    <>
      <Button
        ref={listButtonRef}
        variant="ghost"
        icon="list"
        iconOnly={phone}
        aria-label={phone ? t('liveTv.channelList') : undefined}
        isDisabled={!ready}
        onPress={onOpenList}
      >
        {!phone && t('liveTv.channelList')}
      </Button>
      <Button
        variant="ghost"
        icon="grid"
        iconOnly={phone}
        aria-label={phone ? t('liveTv.guide') : undefined}
        isDisabled={!ready}
        onPress={onOpenGuide}
      >
        {!phone && t('liveTv.guide')}
      </Button>
      {recordControl}
    </>
  );
  const fullscreenButton = (
    <Button
      variant="ghost"
      icon={fullscreen ? 'fullscreenExit' : 'fullscreen'}
      iconOnly
      aria-label={fullscreen ? t('player.exitFullscreen') : t('player.fullscreen')}
      onPress={onToggleFullscreen}
    />
  );

  const programme = shown.now;
  const next = shown.next;
  const line =
    programme || next ? (
      <div className={styles.frameLine}>
        <span className={styles.frameNext}>
          {next && (
            <>
              <span className={styles.frameNextLabel}>{t('liveTv.next')}</span>{' '}
              {t('liveTv.nextAt', {
                time: clockTime(Date.parse(next.start), intlLocale(i18n.language)),
                title: next.title,
              })}
            </>
          )}
        </span>
        {programme && <span className={styles.frameTimes}>{times(programme)}</span>}
      </div>
    ) : (
      <div className={styles.frameLine}>
        <span className={styles.frameNext}>{t('liveTv.noGuide')}</span>
      </div>
    );

  return (
    <div
      className={styles.frame}
      data-hidden={hidden || undefined}
      data-layout={layout}
      inert={inert}
      onFocus={onFocus}
    >
      <div className={styles.frameTop}>
        <Button
          variant="ghost"
          icon="back"
          iconOnly
          aria-label={t('player.back')}
          onPress={onBack}
        />
        {phone && (
          <div className={styles.frameOptions}>
            {volume}
            {layers}
            {fullscreenButton}
          </div>
        )}
        <div className={styles.frameHeading}>
          {channel && <ChannelLogo channel={channel} className={styles.frameLogo} />}
          <div className={styles.frameText}>
            {channel && (
              <TitleRow mark={recordingMark}>
                <h1 className={styles.frameTitle}>
                  <span className={styles.channelNumber}>{channel.number}</span>
                  <span className={styles.channelName}>{channel.name}</span>
                  {lag !== null ? (
                    // «−4:12» on screen, «4:12 hinter Live» for screen readers.
                    <span className={styles.lag}>
                      <span aria-hidden="true">{t('liveTv.lag', { time: lag })}</span>
                      <VisuallyHidden>{t('liveTv.behindLive', { time: lag })}</VisuallyHidden>
                    </span>
                  ) : (
                    playing && <span className={styles.live}>{t('liveTv.live')}</span>
                  )}
                </h1>
              </TitleRow>
            )}
            {programme && (
              <p className={styles.frameDetail}>
                {t('liveTv.nowTitle', { title: programme.title })}
              </p>
            )}
          </div>
        </div>
        {!phone && fullscreenButton}
      </div>

      {phone && (
        <div className={styles.frameCenter}>
          <div className={styles.frameGroup}>{transport}</div>
        </div>
      )}

      <div className={styles.frameBottom}>
        <div className={styles.frameState} data-empty={(!pauseText && !behind) || undefined}>
          <p className={styles.pauseState} role="status">
            {paused && pauseText && <Icon name="pause" size="md" />}
            {pauseText}
          </p>
          {behind && (
            <Button variant="secondary" onPress={onToLive}>
              {t('liveTv.toLive')}
            </Button>
          )}
        </div>
        {channel && line}
        {channel && programme && <LiveProgress programme={programme} edge={clock} lagMs={lagMs} />}
        {!phone && (
          <div className={styles.frameBar}>
            <div className={styles.frameGroup}>
              {transport}
              {volume}
            </div>
            <div className={styles.frameGroup}>{layers}</div>
          </div>
        )}
      </div>
    </div>
  );
}
