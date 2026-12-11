// The keys of the full screen in the browser (concept 31, 11.5): the arrows as on the TV, digits,
// Enter, Escape. Pause (Space, `l`) and the guide (`g`) come with packages 7 and 6.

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
  | { kind: 'back' };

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
};

/** The action of a key, or null for one the page leaves to the browser (and every shortcut). */
export function liveTvKeyAction(event: KeyInput): LiveTvKeyAction | null {
  if (event.altKey || event.ctrlKey || event.metaKey) return null;
  if (/^[0-9]$/.test(event.key)) return { kind: 'digit', digit: Number(event.key) };
  return Object.prototype.hasOwnProperty.call(named, event.key) ? (named[event.key] ?? null) : null;
}
