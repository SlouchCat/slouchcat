/**
 * A phone in the hand: a touch screen that is narrow, or low when it is turned (the same limits as
 * the player's panels). Its own screen cannot be scanned with it (concept 35, 5.1).
 */
const HANDHELD = '(pointer: coarse) and (width < 768px), (pointer: coarse) and (height <= 500px)';

/** Whether the page is open on a phone; false in a browser without media queries (jsdom). */
export const isHandheld = (): boolean =>
  typeof window.matchMedia === 'function' && window.matchMedia(HANDHELD).matches;
