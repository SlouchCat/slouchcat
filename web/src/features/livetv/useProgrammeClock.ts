import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { nowNextPassed, MINUTE_MS, type NowNext } from './programme';
import { liveTvChannelsQuery } from './queries';

/** The clock of the progress bars and the line «jetzt»: often enough for a minute's step. */
export const PROGRAMME_TICK_MS = 15_000;

/** The time now, renewed every PROGRAMME_TICK_MS. */
export function useProgrammeClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), PROGRAMME_TICK_MS);
    return () => clearInterval(timer);
  }, []);
  return now;
}

/**
 * Loads the channel list again once a shown «now» has ended (13.4: the server renews now and next
 * at programme boundaries), at most once a minute while the server still has the old one.
 */
export function useNowNextRefresh(channels: readonly NowNext[] | undefined, now: number): void {
  const queryClient = useQueryClient();
  const last = useRef(0);
  const passed = channels?.some((channel) => nowNextPassed(channel, now)) ?? false;
  useEffect(() => {
    if (!passed || now - last.current < MINUTE_MS) return;
    last.current = now;
    void queryClient.invalidateQueries({ queryKey: liveTvChannelsQuery.queryKey });
  }, [now, passed, queryClient]);
}
