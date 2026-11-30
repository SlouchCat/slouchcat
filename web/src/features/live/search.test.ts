import { describe, expect, it } from 'vitest';
import {
  hasLiveFilter,
  listOf,
  liveQueryParams,
  searchOfList,
  validateLiveChannelsSearch,
  groupOfList,
  validateLiveWatchSearch,
  withValues,
} from './search';

// LS-02 keeps its filters in the URL (concept 28, 14 section 3.2, AK-L-187); the player zaps
// through the list it came from (4.8).
describe('channel list search', () => {
  it('keeps valid filters and drops the rest', () => {
    expect(
      validateLiveChannelsSearch({
        q: ' zdf ',
        country: 'ch,de,xx1',
        lang: 'DE',
        category: 'news,unknown',
        fav: '1',
        view: 'tiles',
        other: 'x',
      }),
    ).toEqual({
      q: 'zdf',
      country: 'CH,DE',
      lang: 'de',
      category: 'news',
      fav: true,
      view: 'tiles',
    });
    // A typed number stays a search text (a channel number).
    expect(validateLiveChannelsSearch({ q: 12 })).toEqual({ q: '12' });
    expect(validateLiveChannelsSearch({ view: 'grid' })).toEqual({});
  });

  it('maps the URL to the parameters of the contract', () => {
    expect(
      liveQueryParams({ q: 'srf', country: 'CH', lang: 'de,fr', category: 'news', fav: true }),
    ).toEqual({
      q: 'srf',
      country: ['CH'],
      language: ['de', 'fr'],
      category: ['news'],
      favorites: true,
    });
    expect(liveQueryParams({ view: 'tiles' })).toEqual({});
  });

  it('removes a facet without values', () => {
    expect(withValues({ country: 'CH', q: 'a' }, 'country', [])).toEqual({ q: 'a' });
    expect(hasLiveFilter({ view: 'tiles' })).toBe(false);
    expect(hasLiveFilter({ fav: true })).toBe(true);
  });

  it('names the zapping list of a filter and reads it back', () => {
    expect(listOf({})).toBeUndefined();
    expect(listOf({ fav: true })).toBe('fav');
    const list = listOf({ q: 'srf', country: 'CH' });
    expect(list).toBe('q=srf&country=CH');
    expect(searchOfList(list)).toEqual({ q: 'srf', country: 'CH' });
    expect(searchOfList('fav')).toEqual({ fav: true });
    expect(searchOfList('all')).toEqual({});
    expect(validateLiveWatchSearch({ list: 'fav' })).toEqual({ list: 'fav' });
    expect(validateLiveWatchSearch({ list: 'nonsense=1' })).toEqual({});
  });

  it('keeps one entry of «Gruppe»: a group or «Meine Sender», never both (stage 1b)', () => {
    expect(validateLiveChannelsSearch({ group: 4 })).toEqual({ group: 4 });
    expect(validateLiveChannelsSearch({ group: '17' })).toEqual({ group: 17 });
    // A group wins over «Meine Sender»; nonsense is dropped.
    expect(validateLiveChannelsSearch({ group: 4, fav: '1' })).toEqual({ group: 4 });
    for (const group of [0, -3, 1.5, 'x', '4a', '', null]) {
      expect(validateLiveChannelsSearch({ group })).toEqual({});
    }
    expect(hasLiveFilter({ group: 4 })).toBe(true);
    expect(liveQueryParams({ group: 4, country: 'CH' })).toEqual({ group: [4], country: ['CH'] });
  });

  it('zaps through a group as `group:<id>` and keeps it in a filtered list', () => {
    expect(listOf({ group: 4 })).toBe('group:4');
    expect(listOf({ group: 4, view: 'tiles' })).toBe('group:4');
    expect(searchOfList('group:4')).toEqual({ group: 4 });
    expect(groupOfList('group:4')).toBe(4);
    expect(groupOfList('fav')).toBeUndefined();
    expect(validateLiveWatchSearch({ list: 'group:4' })).toEqual({ list: 'group:4' });
    expect(validateLiveWatchSearch({ list: 'group:x' })).toEqual({});
    expect(validateLiveWatchSearch({ list: 'group:0' })).toEqual({});
    const filtered = listOf({ group: 4, q: 'srf' });
    expect(filtered).toBe('group=4&q=srf');
    expect(searchOfList(filtered)).toEqual({ q: 'srf', group: 4 });
  });
});
