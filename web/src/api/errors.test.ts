import type { Problem } from '@slouchcat/api-client';
import { describe, expect, it } from 'vitest';
import { ApiError } from './client';
import i18n from '@/i18n';
import { podcastProblemMessage } from '@/features/admin/podcasts/downloads';
import { wishProblemMessage } from '@/features/wishes/state';
import { problemMessage, retryAfterSeconds } from './errors';

const locked = (extra: Partial<Problem> = {}): Problem => ({
  type: 'about:blank',
  title: 'pin_locked',
  status: 429,
  code: 'pin_locked',
  ...extra,
});

describe('retryAfterSeconds', () => {
  it('prefers the problem member over the header', () => {
    const error = new ApiError(429, locked({ retryAfterSeconds: 30 }), 60_000);
    expect(retryAfterSeconds(error)).toBe(30);
  });

  it('falls back to Retry-After and rounds up', () => {
    expect(retryAfterSeconds(new ApiError(429, locked(), 12_000))).toBe(12);
    expect(retryAfterSeconds(new ApiError(429, locked(), 1_500))).toBe(2);
  });

  it('is null when the server named no pause or the error is not an API error', () => {
    expect(retryAfterSeconds(new ApiError(429, locked()))).toBeNull();
    expect(retryAfterSeconds(new Error('network'))).toBeNull();
  });
});

describe('problemMessage', () => {
  it('says what sandbox mode refuses (concept 29)', () => {
    const error = new ApiError(409, {
      type: 'about:blank',
      title: 'sandbox',
      status: 409,
      code: 'sandbox',
    });
    const t = i18n.t.bind(i18n);
    expect(problemMessage(t, error)).toBe(
      'Im Testbetrieb ist das abgeschaltet: Dieser Server verschickt nichts und ändert nichts in Seerr, Radarr und Sonarr.',
    );
    expect(wishProblemMessage(t, error)).toBe('Im Testbetrieb werden keine Wünsche gestellt.');
    expect(podcastProblemMessage(t, error)).toBe('Im Testbetrieb werden keine Folgen geladen.');
  });
});
