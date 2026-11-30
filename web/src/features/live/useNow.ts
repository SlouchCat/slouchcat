import { useEffect, useState } from 'react';

/**
 * The wall clock for the programme pages, renewed every `every` ms: the line of the current time
 * wanders every minute (14 section 4.1), progress bars follow it.
 */
export function useNow(every = 30_000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), every);
    return () => window.clearInterval(timer);
  }, [every]);
  return now;
}
