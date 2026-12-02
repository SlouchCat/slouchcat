import { describe, expect, it } from 'vitest';
import { scheduledPath, validateLiveScheduledSearch } from './search';

describe('the tabs of LS-11 in the address', () => {
  it('keeps «Serien» and «Wiederkehrend» and drops everything else', () => {
    expect(validateLiveScheduledSearch({ tab: 'series' })).toEqual({ tab: 'series' });
    expect(validateLiveScheduledSearch({ tab: 'recurring', other: 1 })).toEqual({
      tab: 'recurring',
    });
    expect(validateLiveScheduledSearch({ tab: 'upcoming' })).toEqual({});
    expect(validateLiveScheduledSearch({ tab: '../x' })).toEqual({});
  });

  it('leaves the default tab out of the address', () => {
    expect(scheduledPath()).toBe('/live/scheduled');
    expect(scheduledPath('series')).toBe('/live/scheduled?tab=series');
  });
});
