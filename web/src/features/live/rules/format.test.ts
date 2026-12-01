import i18n from 'i18next';
import { describe, expect, it } from 'vitest';
import type { LiveRecordingBrief } from '../recordings/api';
import { keepText, ruleOrigin, rowKindWord, skipReason, weekdaysText } from './format';

// The words of the rules (14 sections 3.11, 5.2, 5.3): weekdays with ranges, «behalte N», the
// origin of an appointment also after its rule ended, and the kind on LS-11.

describe('the words of the rules', () => {
  // The setup of the tests loads German (src/test/setup.ts).
  const t = i18n.t.bind(i18n);

  it('writes the weekdays with ranges of three or more', () => {
    expect(weekdaysText(t, [], 'de-CH')).toBe('täglich');
    expect(weekdaysText(t, [1, 2, 3, 4, 5, 6, 7], 'de-CH')).toBe('täglich');
    expect(weekdaysText(t, [5, 1, 2, 3, 4], 'de-CH')).toBe('Mo–Fr');
    expect(weekdaysText(t, [6, 7], 'de-CH')).toBe('Sa, So');
    expect(weekdaysText(t, [1, 3, 4, 5], 'de-CH')).toBe('Mo, Mi–Fr');
  });

  it('keeps all or the last N', () => {
    expect(keepText(t, undefined)).toBe('alle behalten');
    expect(keepText(t, 10)).toBe('behalte 10');
  });

  it('names the origin of an appointment of a rule, also of an ended one', () => {
    const row = (extra: Partial<LiveRecordingBrief>) =>
      ({ kind: 'rule', ...extra }) as Pick<
        LiveRecordingBrief,
        'kind' | 'ruleId' | 'ruleKind' | 'ruleName'
      >;
    expect(
      ruleOrigin(t, row({ ruleId: 'R', ruleKind: 'series', ruleName: 'Testserie Beta' })),
    ).toBe('Serienaufnahme «Testserie Beta»');
    expect(ruleOrigin(t, row({ ruleKind: 'recurring' }))).toBe(
      'Aus einer beendeten wiederkehrenden Aufnahme',
    );
    expect(ruleOrigin(t, row({}))).toBe('Aus einer beendeten Regel');
    expect(ruleOrigin(t, { kind: 'single' })).toBeUndefined();
    expect(rowKindWord(t, { kind: 'rule', ruleKind: 'recurring' })).toBe('Wiederkehrend');
    expect(rowKindWord(t, { kind: 'manual' })).toBe('Manuell');
    expect(rowKindWord(t, { kind: 'single', ruleKind: 'series' })).toBe('Einzeln');
  });

  it('shows a reason it does not know without the reason', () => {
    expect(skipReason(t, 'by_profile')).toBe('von dir ausgelassen');
    expect(skipReason(t, 'later' as never)).toBeUndefined();
  });
});
