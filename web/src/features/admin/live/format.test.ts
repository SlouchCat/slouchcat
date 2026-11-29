import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { mondayFirst } from './LiveDiagnosticsPage';
import { channelLabel, codecName, durationText, siteParts } from './format';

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
