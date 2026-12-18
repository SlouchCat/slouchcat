import { useEffect, useState, useSyncExternalStore, type RefObject } from 'react';
import {
  createLiveEngine,
  LiveUnsupported,
  newPlayerId,
  type LiveEngine,
  type LiveEngineFactory,
} from './engine';
import { LivePlayback } from './playback';
import { liveHlsUrl, livePauseControl } from './queries';
import { LiveZapping, type ZapChannel } from './zapping';

interface LiveTvOptions {
  /** The channel of the address: played when it differs from the one on screen. */
  channelId: number;
  /** Every channel by number and the ring (the group shown); null while the list loads. */
  channels: { all: readonly ZapChannel[]; ring: readonly ZapChannel[] } | null;
  /** Zapping chose another channel: the page puts it into the address. */
  onChoose: (channelId: number) => void;
  /** Tests pass a fake engine. */
  engine?: LiveEngineFactory;
}

/**
 * One player instance of the full screen (11.1): its own `X-Slouchcat-Player` value, the engine
 * on the video element, the sequence of attempts (LivePlayback) with the pause over the server and
 * zapping (LiveZapping). Leaving the page ends the request and the pause.
 */
export function useLiveTv(
  video: RefObject<HTMLVideoElement | null>,
  { channelId, channels, onChoose, engine = createLiveEngine }: LiveTvOptions,
) {
  const [playerId] = useState(newPlayerId);
  // The pause control names the player the engine's requests name (none on the platform's own
  // HLS player): the server finds the pause only under the key of those requests.
  const [shown] = useState<{ engine: LiveEngine | null }>(() => ({ engine: null }));
  const [playback] = useState(
    () =>
      new LivePlayback(liveHlsUrl, (channel, wanted, keepalive) =>
        livePauseControl(shown.engine ? shown.engine.player : playerId)(channel, wanted, keepalive),
      ),
  );
  const [zapping] = useState(() => new LiveZapping(playback));
  const state = useSyncExternalStore(playback.subscribe, playback.getState);
  const zap = useSyncExternalStore(zapping.subscribe, zapping.getState);

  useEffect(() => {
    const element = video.current;
    if (!element) return;
    let gone = false;
    let attached: LiveEngine | undefined;
    engine(element, playerId, playback).then(
      (created) => {
        if (gone) {
          created.destroy();
          return;
        }
        attached = created;
        shown.engine = created;
        playback.attach(created);
      },
      (error: unknown) => {
        if (!gone && error instanceof LiveUnsupported) playback.unsupported();
      },
    );
    return () => {
      gone = true;
      playback.stop();
      zapping.cancel();
      playback.attach(null);
      attached?.destroy();
      shown.engine = null;
    };
  }, [engine, playback, playerId, shown, video, zapping]);

  useEffect(() => {
    if (channels) zapping.channels(channels.all, channels.ring);
  }, [channels, zapping]);

  // The address names a channel the player does not show (the first visit, a line of the list,
  // the browser's back and forward): it plays.
  const ready = channels !== null;
  useEffect(() => {
    if (ready && playback.getState().channelId !== channelId) zapping.play(channelId);
  }, [channelId, playback, ready, zapping]);

  // Zapping chose a channel: it goes into the address.
  useEffect(() => {
    if (zap.channelId !== null) onChoose(zap.channelId);
  }, [onChoose, zap.changes, zap.channelId]);

  return { state, zap, playback, zapping };
}
