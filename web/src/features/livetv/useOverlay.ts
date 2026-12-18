import { useCallback, useEffect, useState } from 'react';

/** The overlay stays this long from the first picture on (11.5). */
export const OVERLAY_MS = 4_000;

/**
 * The overlay of the full screen (11.5): it shows at once on every change of channel and when the
 * viewer asks for it (`show`); from the first picture on it stays OVERLAY_MS, without a picture it
 * stays. `hide` closes it (Escape) and says whether it was open.
 */
export function useOverlay(changes: number, playing: boolean) {
  const [asked, setAsked] = useState(0);
  const [hiddenFor, setHiddenFor] = useState<string | null>(null);
  const moment = `${changes}:${asked}:${playing}`;
  const visible = hiddenFor !== moment;

  useEffect(() => {
    if (!playing) return;
    const timer = setTimeout(() => setHiddenFor(moment), OVERLAY_MS);
    return () => clearTimeout(timer);
  }, [moment, playing]);

  const show = useCallback(() => setAsked((count) => count + 1), []);
  const hide = useCallback((): boolean => {
    if (!visible) return false;
    setHiddenFor(moment);
    return true;
  }, [moment, visible]);
  return { visible, show, hide };
}
