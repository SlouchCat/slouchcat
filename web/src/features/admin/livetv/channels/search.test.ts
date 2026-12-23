import { describe, expect, it } from 'vitest';
import { emptyFilter, withFacet } from './filter';
import { filterFromSearch, searchFromFilter, searchKey } from './search';

describe('filterFromSearch and searchFromFilter', () => {
  it('reads the tiles of «Programmdaten» into the facet and drops unknown values', () => {
    const search: Record<string, unknown> = { tab: 'sender', epg: 'byId,byName,manual,bogus,byId' };
    expect(filterFromSearch(search)).toEqual({
      q: '',
      facets: { guide: ['byId', 'byName', 'manual'] },
    });
  });

  it('reads the search and «Neu im Fernsehen seit», ignoring a date that is none', () => {
    expect(filterFromSearch({ q: ' kino ', addedSince: '2026-12-17T08:00:00Z' })).toEqual({
      q: 'kino',
      facets: {},
      addedSince: '2026-12-17T08:00:00Z',
    });
    expect(filterFromSearch({ addedSince: 'gestern', epg: 7 })).toEqual(emptyFilter);
    // The router parses `?q=2026` as a number; it is the text that was typed.
    expect(filterFromSearch({ q: 2026 }).q).toBe('2026');
    // Longer than the contract allows: no search at all rather than a cut one.
    expect(filterFromSearch({ q: 'x'.repeat(201) }).q).toBe('');
  });

  it('writes only what is set, and reads back what it wrote', () => {
    expect(searchFromFilter(emptyFilter)).toEqual({});
    const filter = withFacet({ ...emptyFilter, q: 'kino' }, 'guide', ['stale', 'none']);
    const search = searchFromFilter(filter);
    expect(search).toEqual({ q: 'kino', epg: 'stale,none' });
    expect(filterFromSearch({ ...search })).toEqual(filter);
    expect(searchKey(search)).toBe(searchKey(searchFromFilter(filterFromSearch(search))));
  });

  it('keys two addresses alike only when the filter is the same', () => {
    expect(searchKey({})).toBe(searchKey({ q: undefined }));
    expect(searchKey({ epg: 'none' })).not.toBe(searchKey({ q: 'none' }));
  });
});
