import { useCallback, useEffect, useRef, type RefObject } from 'react';
import { useVolume } from '@/features/player/useVolume';

/**
 * sessionStorage key of a mute the viewer chose in the live player. A reload of the tab keeps it;
 * a new visit starts audible, as the next title of the library player does (PlayerPrefs).
 */
export const LIVE_MUTED_KEY = 'slouchcat.liveTv.muted';

function readLiveMuted(): boolean {
  try {
    return sessionStorage.getItem(LIVE_MUTED_KEY) === '1';
  } catch {
    return false;
  }
}

function writeLiveMuted(muted: boolean): void {
  try {
    if (muted) sessionStorage.setItem(LIVE_MUTED_KEY, '1');
    else sessionStorage.removeItem(LIVE_MUTED_KEY);
  } catch {
    // Nothing to do: the player keeps the mute in its state.
  }
}

// A module function: the React compiler does not let a hook write to an object it received.
function applySound(
  video: RefObject<HTMLMediaElement | null>,
  muted: boolean,
  volume?: number,
): void {
  const element = video.current;
  if (!element) return;
  if (volume !== undefined) element.volume = Math.min(1, volume);
  element.muted = muted;
}

export interface LiveVolume {
  volume: number;
  muted: boolean;
  /** The slider: sets the level and unmutes. */
  setVolume: (volume: number) => void;
  /** The wheel over the picture: changes the level by `delta` and unmutes. */
  step: (delta: number) => void;
  /** M and the mute button. */
  toggleMute: () => void;
}

/**
 * The volume of the live player: the library player's level (useVolume, the same stored value per
 * device, F-2), up to 100 % (no Web Audio graph on the live picture). A mute the viewer chose
 * stays over a channel change, a pause and a reload of the tab. When the browser allowed the start
 * only muted (the engine mutes on NotAllowedError), the control follows and shows «muted»; that
 * mute is not the viewer's and is not stored. The element is set in the handler as well, so an
 * unmute happens within the viewer's gesture.
 */
export function useLiveVolume(video: RefObject<HTMLVideoElement | null>): LiveVolume {
  const sound = useVolume(video, { initialMuted: readLiveMuted() });
  const { volume, muted, setVolume: setLevel, step: stepLevel, toggleMute: toggle } = sound;
  // The state's mute for the element's listener, which is bound once.
  const mutedNow = useRef(muted);
  useEffect(() => {
    mutedNow.current = muted;
  }, [muted]);

  // The browser's forced mute: the state follows the element.
  useEffect(() => {
    const element = video.current;
    if (!element) return undefined;
    const onVolume = () => {
      if (element.muted && !mutedNow.current) {
        mutedNow.current = true;
        toggle();
      }
    };
    element.addEventListener('volumechange', onVolume);
    return () => element.removeEventListener('volumechange', onVolume);
  }, [toggle, video]);

  const setVolume = useCallback(
    (next: number) => {
      const value = setLevel(next);
      mutedNow.current = false;
      writeLiveMuted(false);
      applySound(video, false, value);
    },
    [setLevel, video],
  );
  const step = useCallback(
    (delta: number) => {
      const value = stepLevel(delta);
      mutedNow.current = false;
      writeLiveMuted(false);
      applySound(video, false, value);
    },
    [stepLevel, video],
  );
  const toggleMute = useCallback(() => {
    const next = toggle();
    mutedNow.current = next;
    writeLiveMuted(next);
    applySound(video, next);
  }, [toggle, video]);

  return { volume, muted, setVolume, step, toggleMute };
}
