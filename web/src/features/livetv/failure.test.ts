import { describe, expect, it } from 'vitest';
import { finalError, offersRetry, pendingError, readProblem } from './failure';

describe('finalError', () => {
  it.each([
    [{ status: 401 }, 'signedOut'],
    [{ status: 404, code: 'not_found' }, 'notAllowed'],
    [{ status: 403, code: 'watch_limit_reached' }, 'watchLimit'],
    [{ status: 409, code: 'stream_limit_reached' }, 'streamLimit'],
    [{ status: 409, code: 'sandbox' }, 'sandbox'],
    [{ status: 409, code: 'live_conversions_busy' }, 'conversionsBusy'],
    [{ status: 409 }, 'disturbed'],
    [{ status: 415, code: 'live_not_playable' }, 'notPlayable'],
    [{ status: 400 }, 'disturbed'],
    [{ media: true }, 'notPlayable'],
  ] as const)('%o ends at once as %s', (failure, error) => {
    expect(finalError(failure)).toBe(error);
  });

  it.each([
    // B.12: 429 is treated like a 5xx.
    { status: 429, code: 'live_too_many_requests' },
    { status: 409, code: 'live_slots_busy' },
    { status: 503, code: 'live_no_signal' },
    { status: 502 },
    { status: 0 },
    {},
    // Damaged pictures are a disturbance, not a codec the browser lacks.
    { damaged: true },
  ])('%o stays in the sequence of attempts', (failure) => {
    expect(finalError(failure)).toBeNull();
  });

  it('names the message of the sequence by the last code', () => {
    expect(pendingError({ status: 409, code: 'live_slots_busy' })).toBe('slotsBusy');
    expect(pendingError({ status: 503, code: 'live_no_signal' })).toBe('noSignal');
    expect(pendingError({ status: 429, code: 'live_too_many_requests' })).toBe('disturbed');
  });

  it('offers «Nochmals» only where another attempt may help', () => {
    expect(offersRetry.conversionsBusy).toBe(true);
    expect(offersRetry.slotsBusy).toBe(true);
    expect(offersRetry.notPlayable).toBe(false);
    expect(offersRetry.notAllowed).toBe(false);
  });
});

describe('readProblem', () => {
  it('reads the code and the running channels at the top level', () => {
    const body = JSON.stringify({
      code: 'live_slots_busy',
      channels: [{ id: 2, name: 'Zwei' }, { id: 'x' }, { id: 3, name: 'Drei' }],
    });
    expect(readProblem(body)).toEqual({
      code: 'live_slots_busy',
      channels: [
        { id: 2, name: 'Zwei' },
        { id: 3, name: 'Drei' },
      ],
    });
  });

  it('reads nothing from a body that is no problem', () => {
    expect(readProblem('#EXTM3U')).toEqual({});
    expect(readProblem('')).toEqual({});
    expect(readProblem(null)).toEqual({});
    expect(readProblem('42')).toEqual({});
  });
});
