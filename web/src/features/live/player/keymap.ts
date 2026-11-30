import { hasShortcutModifier } from '@/features/player/keymap';
import { VOLUME_STEP } from '@/ui/aria';

// The key map of the live player (concept 28, 14 section 4.8 «Tastenkarte Web Live-Player»),
// beside the video player's (`features/player/keymap.ts`): 0–9 are channel numbers here, because a
// jump in per cent means nothing for live TV; N/P and Page↑/Page↓ change the channel, C opens the
// channel list. Pause and seeking (Space, K, ←/→, L) need the right «Timeshift» (stage 4): without
// it they only say so. G opens the guide over the picture (stage 2); the recording (R) comes with
// stage 5.

export type LiveKeyAction =
  | { kind: 'zap'; step: -1 | 1 }
  | { kind: 'digit'; digit: string }
  | { kind: 'volume'; delta: number }
  /** Space, K, ←/→, L, End: the time shift the profile does not have (14 section 4.7). */
  | { kind: 'timeshift' }
  | {
      kind:
        | 'channelList'
        | 'guide'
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
  i: { kind: 'info' },
  m: { kind: 'mute' },
  t: { kind: 'audio' },
  u: { kind: 'subtitles' },
  q: { kind: 'quality' },
  f: { kind: 'fullscreen' },
  k: { kind: 'timeshift' },
  l: { kind: 'timeshift' },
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
    case 'ArrowLeft':
    case 'ArrowRight':
    case 'End':
      return { kind: 'timeshift' };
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
