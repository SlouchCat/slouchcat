import { describe, expect, it } from 'vitest';
import { emptyFilter, withFacet } from './filter';
import { filterFromSearch, searchFromFilter } from './search';

describe('filterFromSearch and searchFromFilter', () => {
  it('reads the tiles of «Programmdaten» into the facet and drops unknown values', () => {
    expect(filterFromSearch({ tab: 'sender', epg: 'byId,byName,manual,bogus,byId' })).toEqual({
      q: '',
      facets: { guide: ['byId', 'byName', 'manual'] },
    });
  });

  it('reads the search and «Neu im Angebot seit», ignoring a date that is none', () => {
    expect(filterFromSearch({ q: ' kino ', addedSince: '2026-12-17T08:00:00Z' })).toEqual({
      q: 'kino',
      facets: {},
      addedSince: '2026-12-17T08:00:00Z',
    });
    expect(filterFromSearch({ addedSince: 'gestern', epg: 7 })).toEqual(emptyFilter);
  });

  it('writes only what is set, and reads back what it wrote', () => {
    expect(searchFromFilter(emptyFilter)).toEqual({});
    const filter = withFacet({ ...emptyFilter, q: 'kino' }, 'guide', ['stale', 'none']);
    const search = searchFromFilter(filter);
    expect(search).toEqual({ q: 'kino', epg: 'stale,none' });
    expect(filterFromSearch({ ...search })).toEqual(filter);
  });
});
