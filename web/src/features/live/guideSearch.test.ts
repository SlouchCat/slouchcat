import { describe, expect, it } from 'vitest';
import {
  groupParams,
  validateLiveChannelProgrammeSearch,
  validateLiveGuideSearch,
  validateLiveProgrammeSearch,
  withGroup,
} from './guideSearch';
import { addDays, atTime, localDay, progressOf, timeOfDay } from './time';

describe('the URL of the programme pages', () => {
  it('keeps a valid day, time and group of the guide and drops the rest', () => {
    expect(validateLiveGuideSearch({ day: '2026-11-29', time: '20:15', group: '4', x: 1 })).toEqual(
      { day: '2026-11-29', time: '20:15', group: 4 },
    );
    expect(validateLiveGuideSearch({ day: '2026-13-01', time: '25:00', fav: 'true' })).toEqual({
      fav: true,
    });
    // A group wins over «Meine Sender»: one entry at a time.
    expect(validateLiveGuideSearch({ group: 2, fav: true })).toEqual({ group: 2 });
  });

  it('keeps the search, its «Wann» and genre; «week» is the default and absent', () => {
    expect(
      validateLiveProgrammeSearch({ q: '  krimi ', when: 'tomorrow', genre: 'Krimi' }),
    ).toEqual({ q: 'krimi', when: 'tomorrow', genre: 'Krimi' });
    expect(validateLiveProgrammeSearch({ q: 42, when: 'week' })).toEqual({ q: '42' });
    expect(validateLiveProgrammeSearch({ q: '', when: 'yesterday' })).toEqual({});
  });

  it('keeps the day of a channel only when it is a day', () => {
    expect(validateLiveChannelProgrammeSearch({ day: '2026-11-30' })).toEqual({
      day: '2026-11-30',
    });
    expect(validateLiveChannelProgrammeSearch({ day: 'today' })).toEqual({});
  });

  it('turns the group of the select into the filter of the contract', () => {
    expect(groupParams(withGroup({}, 'fav'))).toEqual({ favorites: true });
    expect(groupParams(withGroup({ fav: true }, '7'))).toEqual({ group: [7] });
    expect(groupParams(withGroup({ group: 7 }, 'all'))).toEqual({});
  });
});

describe('days and times of the guide', () => {
  it('counts calendar days across the change to winter time', () => {
    expect(addDays('2026-10-24', 1)).toBe('2026-10-25');
    expect(addDays('2026-10-25', 1)).toBe('2026-10-26');
    expect(localDay(atTime('2026-11-28', '20:15'))).toBe('2026-11-28');
    expect(timeOfDay(atTime('2026-11-28', '20:15'))).toBe('20:15');
  });

  it('gives the progress of a running programme, none without an end', () => {
    expect(progressOf(0, 100, 25)).toBe(25);
    expect(progressOf(0, 100, 200)).toBe(100);
    expect(progressOf(0, undefined, 50)).toBeUndefined();
  });
});
