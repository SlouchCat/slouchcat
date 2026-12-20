import type { Problem } from '@slouchcat/api-client';
import { describe, expect, it } from 'vitest';
import { ApiError } from './client';
import i18n from '@/i18n';
import { podcastProblemMessage } from '@/features/admin/podcasts/downloads';
import { wishProblemMessage } from '@/features/wishes/state';
import { fieldMessage, formErrors, problemMessage, retryAfterSeconds } from './errors';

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

describe('the problems of TV recordings (concept 32)', () => {
  const t = i18n.t.bind(i18n);
  const problem = (status: number, code: string, extra: Partial<Problem> = {}) =>
    new ApiError(status, { type: 'about:blank', title: code, status, code, ...extra });

  it('says each code of the recording operations in its own sentence', () => {
    const codes: [number, string, string][] = [
      [
        409,
        'recording_quota_reached',
        'Das Aufnahmekontingent des Kontos ist erreicht. Aufgenommen wird erst wieder, wenn Platz frei ist.',
      ],
      [
        409,
        'recording_storage_unavailable',
        'Der Aufnahmeordner ist gerade nicht verfügbar. Es kann nicht aufgenommen werden.',
      ],
      [409, 'recording_active', 'Die Aufnahme läuft noch. Beende sie, bevor du sie löschst.'],
      [409, 'recording_not_playable', 'Diese Aufnahme lässt sich nicht abspielen.'],
      [409, 'programme_changed', 'Diese Sendung steht nicht mehr in den Programmdaten.'],
      [
        403,
        'recording_not_yours',
        'Nur das Profil, das die Aufnahme angelegt hat, und das Hauptprofil dürfen sie ändern.',
      ],
      [422, 'programme_too_long', 'Eine Aufnahme dauert höchstens 12 Stunden.'],
      [409, 'recording_folder_invalid', 'Dieser Ordner eignet sich nicht als Aufnahmeordner.'],
    ];
    for (const [status, code, sentence] of codes) {
      expect(problemMessage(t, problem(status, code))).toBe(sentence);
    }
  });

  it('puts the limits of an account at the programme', () => {
    expect(fieldMessage(t, 'planned_limit_reached')).toBe(
      'Das Konto hat schon 500 geplante Aufnahmen. Mehr gehen nicht.',
    );
    const rules = problem(422, 'validation_failed', {
      errors: [{ field: 'programmeStart', code: 'rule_limit_reached' }],
    });
    expect(formErrors(t, rules).fields).toEqual({
      programmeStart: 'Das Konto hat schon 100 Serienregeln. Mehr gehen nicht.',
    });
  });
});
