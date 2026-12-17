import { describe, expect, it } from 'vitest';
import { channelSearch, sourceListSearch } from '@/features/admin/livetv/address';
import { paths } from './paths';
import { adminSearch } from './router';

describe('adminSearch (concept 12, S-14)', () => {
  it('keeps ids in ?tab= and ?item=', () => {
    expect(adminSearch({ tab: 'failed', item: '01J9ZK3Q4V8M2N5P7R0S1T2W3X' })).toEqual({
      tab: 'failed',
      item: '01J9ZK3Q4V8M2N5P7R0S1T2W3X',
    });
    expect(adminSearch({ item: 'me' })).toEqual({ item: 'me' });
    // Job types are dotted codes.
    expect(adminSearch({ tab: 'failed', item: 'metadata.apply' })).toEqual({
      tab: 'failed',
      item: 'metadata.apply',
    });
    // The router parses ?item=12 as a number.
    expect(adminSearch({ item: 12 })).toEqual({ item: '12' });
  });

  it('drops anything that is not an id, and every other parameter', () => {
    expect(adminSearch({})).toEqual({});
    expect(adminSearch({ tab: '../admin', item: 'a b', library: 3, extra: 'x' })).toEqual({});
    expect(adminSearch({ tab: 'x'.repeat(65), item: 1.5 })).toEqual({});
    expect(adminSearch({ tab: ['failed'] })).toEqual({});
    expect(adminSearch({ item: 'a..b', tab: '.hidden' })).toEqual({});
  });
});

describe('the search of the live TV pages (concept 31 package 14)', () => {
  it('keeps the filter of «Sender» beside the tab on /admin/tv', () => {
    expect(
      channelSearch({
        q: '  sport hd ',
        epg: 'stale,bogus,none',
        addedSince: '2026-12-17T08:00:00Z',
      }),
    ).toEqual({ q: 'sport hd', epg: 'stale,none', addedSince: '2026-12-17T08:00:00Z' });
    expect(channelSearch({ q: '', epg: 'bogus', addedSince: 'gestern' })).toEqual({});
    expect(channelSearch({ q: 'x'.repeat(201) })).toEqual({});
    expect(channelSearch({ q: 'x'.repeat(200) })).toEqual({ q: 'x'.repeat(200) });
  });

  it('starts «Senderliste» with a search or the filter «Neu»', () => {
    expect(sourceListSearch({ q: 'kino', new: true, tab: 'x' })).toEqual({ q: 'kino', new: true });
    expect(sourceListSearch({ new: 'true' })).toEqual({ new: true });
    expect(sourceListSearch({ new: false, q: ['kino'] })).toEqual({});
    expect(sourceListSearch({ q: 7 })).toEqual({ q: '7' });
  });

  it('builds the address of «Senderliste» with its start', () => {
    expect(paths.adminTvSource(3)).toBe('/admin/tv/sources/3');
    expect(paths.adminTvSource(3, { q: 'sport hd' })).toBe('/admin/tv/sources/3?q=sport%20hd');
    expect(paths.adminTvSource(3, { isNew: true })).toBe('/admin/tv/sources/3?new=true');
    expect(paths.adminTvSource(3, { q: 'a&b', isNew: true })).toBe(
      '/admin/tv/sources/3?q=a%26b&new=true',
    );
  });
});
