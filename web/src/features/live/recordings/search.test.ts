import { describe, expect, it } from 'vitest';
import { validateLiveRecordingsSearch } from './search';

describe('validateLiveRecordingsSearch', () => {
  it('keeps a known filter and order', () => {
    expect(validateLiveRecordingsSearch({ state: 'failed', sort: 'size' })).toEqual({
      state: 'failed',
      sort: 'size',
    });
  });

  it('drops the defaults and anything unknown', () => {
    expect(validateLiveRecordingsSearch({ state: 'all', sort: 'newest' })).toEqual({});
    expect(validateLiveRecordingsSearch({ state: 'scheduled', sort: 'random', q: 'x' })).toEqual(
      {},
    );
    expect(validateLiveRecordingsSearch({ state: ['failed'] })).toEqual({});
  });
});
