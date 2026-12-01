import { hasShortcutModifier } from '@/features/player/keymap';
import {
  LIVE_SEEK_LONG_STEP_SECONDS as LONG_STEP,
  LIVE_SEEK_STEP_SECONDS as STEP,
  VOLUME_STEP,
} from '@/ui/aria';

// The key map of the live player (concept 28, 14 section 4.8 «Tastenkarte Web Live-Player»),
// beside the video player's (`features/player/keymap.ts`): 0–9 are channel numbers here, because a
// jump in per cent means nothing for live TV; N/P and Page↑/Page↓ change the channel, C opens the
// channel list. Pause (Space, K, Enter on the picture), seeking (←/→ ±10 s, with Shift ±60 s) and
// back to live (L, End) need a session buffer (stage 4): without one they only say so. G opens the
// guide over the picture (stage 2); R records (stage 5, LD-04), only where the server offers it.

export type LiveKeyAction =
  | { kind: 'zap'; step: -1 | 1 }
  | { kind: 'digit'; digit: string }
  | { kind: 'volume'; delta: number }
  /** ←/→ and with Shift, in seconds. */
  | { kind: 'seek'; seconds: number }
  | {
      kind:
        | 'pause'
        | 'toLive'
        | 'channelList'
        | 'guide'
        | 'record'
        | 'info'
        | 'mute'
        | 'audio'
        | 'subtitles'
        | 'quality'
        | 'fullscreen'
        | 'help'
        | 'commit'
        | 'back';
    };

type KeyInput = Pick<KeyboardEvent, 'key' | 'shiftKey' | 'altKey' | 'ctrlKey' | 'metaKey'> &
  Partial<Pick<KeyboardEvent, 'getModifierState'>>;

const letters: Record<string, LiveKeyAction> = {
  n: { kind: 'zap', step: 1 },
  p: { kind: 'zap', step: -1 },
  c: { kind: 'channelList' },
  g: { kind: 'guide' },
  r: { kind: 'record' },
  i: { kind: 'info' },
  m: { kind: 'mute' },
  t: { kind: 'audio' },
  u: { kind: 'subtitles' },
  q: { kind: 'quality' },
  f: { kind: 'fullscreen' },
  k: { kind: 'pause' },
  l: { kind: 'toLive' },
  '?': { kind: 'help' },
};

/** The action of a key in the live player, or null for a key it leaves alone. */
export function liveKeyAction(event: KeyInput): LiveKeyAction | null {
  if (hasShortcutModifier(event)) return null;
  const key = event.key.length === 1 ? event.key.toLowerCase() : event.key;
  switch (key) {
    case 'PageUp':
      return { kind: 'zap', step: 1 };
    case 'PageDown':
      return { kind: 'zap', step: -1 };
    case 'ArrowUp':
      return event.shiftKey ? null : { kind: 'volume', delta: VOLUME_STEP };
    case 'ArrowDown':
      return event.shiftKey ? null : { kind: 'volume', delta: -VOLUME_STEP };
    case ' ':
      return { kind: 'pause' };
    case 'ArrowLeft':
      return { kind: 'seek', seconds: -(event.shiftKey ? LONG_STEP : STEP) };
    case 'ArrowRight':
      return { kind: 'seek', seconds: event.shiftKey ? LONG_STEP : STEP };
    case 'End':
      return { kind: 'toLive' };
    case 'Enter':
      return { kind: 'commit' };
    case 'Escape':
    case 'Backspace':
      return { kind: 'back' };
    default:
      if (/^[0-9]$/.test(key)) return { kind: 'digit', digit: key };
      return letters[key] ?? null;
  }
}

/** The keys of the time shift, in the help panel only with a session buffer. */
export const LIVE_SHIFT_KEY_HELP = [
  { keys: ['K'], text: 'pause' },
  { keys: ['←', '→'], text: 'seek' },
  { keys: ['L'], text: 'toLive' },
] as const;

/** The key of the recording, in the help panel only with the right «Aufnahmen» (stage 5). */
export const LIVE_RECORD_KEY_HELP = [{ keys: ['R'], text: 'record' }] as const;

/** The keys of the help panel, in the order of the key map. */
export const LIVE_KEY_HELP = [
  { keys: ['N', 'P'], text: 'zap' },
  { keys: ['0–9'], text: 'number' },
  { keys: ['C'], text: 'list' },
  { keys: ['G'], text: 'guide' },
  { keys: ['I'], text: 'info' },
  { keys: ['↑', '↓'], text: 'volume' },
  { keys: ['M'], text: 'mute' },
  { keys: ['T'], text: 'audio' },
  { keys: ['Q'], text: 'quality' },
  { keys: ['F'], text: 'fullscreen' },
  { keys: ['?'], text: 'help' },
  { keys: ['Esc'], text: 'back' },
] as const;
