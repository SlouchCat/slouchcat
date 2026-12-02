import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { mondayFirst } from './LiveDiagnosticsPage';
import { STATUS_DOT, channelLabel, codecName, durationText, siteParts } from './format';
import { CHANNEL_STATUSES, liveChannelsSearch } from './search';
import { enableLocked } from './SourceEnabled';

describe('siteParts (15 Grundsatz 5: scheme, host and port only)', () => {
  it('names the port of the scheme when the server leaves it out', () => {
    expect(siteParts('https://iptv.example.invalid')).toEqual([
      'https',
      'iptv.example.invalid',
      '443',
    ]);
    expect(siteParts('http://xtream.example.invalid:8080')).toEqual([
      'http',
      'xtream.example.invalid',
      '8080',
    ]);
  });

  it('shows nothing for no site or something that is no address', () => {
    expect(siteParts(undefined)).toBeUndefined();
    expect(siteParts('keine Adresse')).toBeUndefined();
  });
});

describe('the small texts', () => {
  const t = ((key: string, values?: Record<string, unknown>) =>
    `${key}:${JSON.stringify(values ?? {})}`) as unknown as TFunction;

  it('puts the number before the channel name', () => {
    expect(channelLabel({ channelId: 2, number: 2, channelName: 'Testkanal' })).toBe('2 Testkanal');
    expect(channelLabel({ channelId: 9 })).toBe('#9');
  });

  it('names codecs in the administration’s words', () => {
    expect(codecName('h264')).toBe('H.264');
    expect(codecName('ac3')).toBe('AC-3');
    expect(codecName('xyz')).toBe('XYZ');
  });

  it('rounds a runtime to minutes, hours, days', () => {
    expect(durationText(t, 5 * 60_000)).toBe('admin.live.duration.minutes:{"minutes":5}');
    expect(durationText(t, 101 * 60_000)).toBe(
      'admin.live.duration.hours:{"hours":1,"minutes":41}',
    );
    expect(durationText(t, (3 * 1440 + 20 * 60) * 60_000)).toBe(
      'admin.live.duration.days:{"days":3,"hours":20}',
    );
  });
});

describe('mondayFirst (LA-13: the last 7 days into the weekday grid)', () => {
  it('puts each day, oldest first from the server, on its weekday', () => {
    // Sunday, 29 November 2026: the last row is Sunday, the first Monday.
    const now = new Date(2026, 10, 29, 12).getTime();
    const heat = Array.from({ length: 7 }, (_, day) => Array.from({ length: 24 }, () => day));
    const grid = mondayFirst(heat, now);
    expect(grid).toHaveLength(168);
    expect(grid[0]).toBe(0);
    expect(grid[6 * 24]).toBe(6);
  });
});

describe('seventh addendum to question 37, points 7 and 8 (contract 1.54.0)', () => {
  it('keeps «Quelle ausgeschaltet» in the address and gives it a quiet dot', () => {
    expect(liveChannelsSearch({ status: 'source_off' })).toEqual({ status: 'source_off' });
    expect(CHANNEL_STATUSES).toContain('source_off');
    expect(STATUS_DOT.source_off).toBe('pending');
  });

  it('locks «Aktiv» only for a source that is off and misses its interface', () => {
    expect(enableLocked({ enabled: false, interfaceMissing: true })).toBe(true);
    // On from an older state: the switch turns it off.
    expect(enableLocked({ enabled: true, interfaceMissing: true })).toBe(false);
    expect(enableLocked({ enabled: false, interfaceMissing: false })).toBe(false);
    // An older server sends no field: nothing is locked.
    expect(enableLocked({ enabled: false })).toBe(false);
  });
});
