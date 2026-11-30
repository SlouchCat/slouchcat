import i18n from 'i18next';
import { describe, expect, it } from 'vitest';
import {
  channelStrategyText,
  deferralText,
  draftOfWindow,
  precautionText,
  windowOfDraft,
  windowProblem,
  windowsText,
} from './receptionFormat';

const t = i18n.t.bind(i18n);
const NOW = new Date(2026, 10, 28, 20, 41).getTime();
const at = (hours: number, minutes: number) => new Date(2026, 10, 28, hours, minutes).getTime();

describe('the reception in words (LA-09, concept 28 stage 3)', () => {
  it('names a channel that follows the default with the default', () => {
    expect(channelStrategyText(t, 'default', 'on_demand')).toBe('Standard (bei Bedarf)');
    expect(channelStrategyText(t, undefined, undefined)).toBe('Standard (bei Bedarf)');
    expect(channelStrategyText(t, 'permanent', 'on_demand')).toBe('Dauerhaft');
    expect(channelStrategyText(t, 'scheduled', 'on_demand', 'Abends')).toBe(
      'Nach Zeitplan «Abends»',
    );
  });

  it('writes the windows of a schedule as runs of weekdays, Monday first', () => {
    expect(
      windowsText(
        t,
        {
          windows: [
            { weekdays: [5, 1, 2, 3, 4], from: '18:00', to: '23:30' },
            { weekdays: [6, 7], from: '10:00', to: '24:00' },
            { weekdays: [1, 3], from: '06:00', to: '07:00' },
          ],
        },
        'de',
      ),
    ).toBe('Mo–Fr 18:00–23:30 · Sa–So 10:00–24:00 · Mo, Mi 06:00–07:00');
  });

  it('says why a channel is deferred, with the attempts and the next one', () => {
    expect(deferralText(t, { cause: 'yielded', since: at(20, 36), attempts: 0 }, NOW, 'de')).toBe(
      'zurückgestellt seit 20:36: hat einem Zuschauer Platz gemacht',
    );
    expect(
      deferralText(
        t,
        { cause: 'capacity', since: at(20, 30), attempts: 2, nextAttempt: at(20, 43) },
        NOW,
        'de',
      ),
    ).toBe(
      'zurückgestellt seit 20:30: konnte nicht starten, Obergrenze erreicht · 2 Versuche · nächster Versuch 20:43',
    );
  });

  it('shows the precautionary reception of a source: off, running or resting by pattern', () => {
    expect(precautionText(t, { preloadEnabled: false }, NOW, 'de')).toBe('aus');
    expect(precautionText(t, { preloadEnabled: true }, NOW, 'de')).toBe('an · läuft');
    const resting = {
      preloadEnabled: true,
      runtime: { precautionResting: { until: at(21, 28), pattern: 'rejection' as const } },
    };
    expect(precautionText(t, resting, NOW, 'de')).toBe(
      'an · ruht bis 21:28 · Muster A: Quelle lehnte eine weitere Verbindung ab',
    );
    expect(precautionText(t, resting, NOW, 'de', true)).toBe('an, ruht bis 21:28 (Muster A)');
    // Switched off, a resting source says «aus»: nothing is preloaded from it anyway.
    expect(precautionText(t, { ...resting, preloadEnabled: false }, NOW, 'de')).toBe('aus');
  });

  it('keeps midnight as 24:00 for the contract and 00:00 for the time field', () => {
    const draft = draftOfWindow({ weekdays: [7, 6], from: '10:00', to: '24:00' }, 'w1');
    expect(draft).toEqual({ key: 'w1', weekdays: [6, 7], from: '10:00', to: '00:00' });
    expect(windowOfDraft(draft)).toEqual({ weekdays: [6, 7], from: '10:00', to: '24:00' });
    // Over midnight stays as typed: 22:00 to 02:00 ends on the next day.
    expect(windowOfDraft({ ...draft, from: '22:00', to: '02:00' }).to).toBe('02:00');
  });

  it('refuses a window without a day, without a time or with start equal to end', () => {
    const ok = { key: 'w', weekdays: [1], from: '08:00', to: '09:00' };
    expect(windowProblem(ok)).toBeUndefined();
    expect(windowProblem({ ...ok, weekdays: [] })).toBe('noDay');
    expect(windowProblem({ ...ok, from: '' })).toBe('badFrom');
    expect(windowProblem({ ...ok, to: '25:00' })).toBe('badTo');
    expect(windowProblem({ ...ok, to: '08:00' })).toBe('sameTime');
    // 00:00 to 00:00 is the whole day (to 24:00).
    expect(windowProblem({ ...ok, from: '00:00', to: '00:00' })).toBeUndefined();
  });
});
