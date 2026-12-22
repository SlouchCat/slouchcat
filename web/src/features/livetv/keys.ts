// The keys of the full screen in the browser (concept 31, 11.5): the arrows as on the TV, digits,
// Enter, Escape, Space (pause and resume), `l` (live, 12.1), `g` (the programme guide), `m`
// (mute) and `f` (full screen), the last two as in the library player, and `r` (record, concept
// 32, 14.5).

export type LiveTvKeyAction =
  /** Up, Down, Channel +/−: the next or the previous channel in the group. */
  | { kind: 'step'; delta: 1 | -1 }
  /** 0–9: direct entry. */
  | { kind: 'digit'; digit: number }
  /** Enter: ends a direct entry, otherwise the channel list over the picture. */
  | { kind: 'confirm' }
  /** Left: the channel list over the picture. */
  | { kind: 'list' }
  /** Right, Info, `i`: the overlay. */
  | { kind: 'info' }
  /** Escape, Backspace, the remote's back key: the overlay closes, otherwise the page is left. */
  | { kind: 'back' }
  /** Space, Play/Pause: pause, or resume where the picture stopped (12.1). */
  | { kind: 'pause' }
  /** `l`, Fast forward: to the live edge (12.1). */
  | { kind: 'live' }
  /** `g`, the remote's Guide key: the programme guide over the picture. */
  | { kind: 'guide' }
  /** `m`: sound off or on, as in the library player. */
  | { kind: 'mute' }
  /** `f`: full screen on or off, as in the library player. */
  | { kind: 'fullscreen' }
  /** `r`, the remote's Record key: record the programme now (with a recording folder). */
  | { kind: 'record' };

type KeyInput = Pick<KeyboardEvent, 'key' | 'altKey' | 'ctrlKey' | 'metaKey'>;

const named: Record<string, LiveTvKeyAction> = {
  ArrowUp: { kind: 'step', delta: 1 },
  ChannelUp: { kind: 'step', delta: 1 },
  ArrowDown: { kind: 'step', delta: -1 },
  ChannelDown: { kind: 'step', delta: -1 },
  ArrowLeft: { kind: 'list' },
  ArrowRight: { kind: 'info' },
  Info: { kind: 'info' },
  i: { kind: 'info' },
  Enter: { kind: 'confirm' },
  Escape: { kind: 'back' },
  Backspace: { kind: 'back' },
  BrowserBack: { kind: 'back' },
  GoBack: { kind: 'back' },
  ' ': { kind: 'pause' },
  MediaPlayPause: { kind: 'pause' },
  l: { kind: 'live' },
  MediaFastForward: { kind: 'live' },
  g: { kind: 'guide' },
  Guide: { kind: 'guide' },
  m: { kind: 'mute' },
  f: { kind: 'fullscreen' },
  r: { kind: 'record' },
  MediaRecord: { kind: 'record' },
};

/** The action of a key, or null for one the page leaves to the browser (and every shortcut). */
export function liveTvKeyAction(event: KeyInput): LiveTvKeyAction | null {
  if (event.altKey || event.ctrlKey || event.metaKey) return null;
  if (/^[0-9]$/.test(event.key)) return { kind: 'digit', digit: Number(event.key) };
  return Object.prototype.hasOwnProperty.call(named, event.key) ? (named[event.key] ?? null) : null;
}
