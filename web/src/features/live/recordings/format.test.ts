import i18n from 'i18next';
import { describe, expect, it } from 'vitest';
import { retentionText } from './format';

// The retention line of a card and of LS-09 (14 sections 3.8, 3.9; Z-12): the period, «bis du
// löschst», «behalten» and «Behalte die letzten N» of a rule.

describe('retentionText', () => {
  // The setup of the tests loads German (src/test/setup.ts).
  const t = i18n.t.bind(i18n);

  it('names the N of a rule', () => {
    expect(retentionText(t, { mode: 'keep_last', keepLast: 10 }, 'de-CH')).toBe(
      'Behalte die letzten 10 Folgen',
    );
    expect(retentionText(t, { mode: 'keep_last', keepLast: 1 }, 'de-CH')).toBe(
      'Behalte die letzte Folge',
    );
  });

  it('lets a period and «behalten» go first (mode by the server)', () => {
    expect(
      retentionText(
        t,
        { mode: 'days', days: 30, deleteAt: Date.parse('2026-12-27T22:00:00+01:00'), keepLast: 10 },
        'de-CH',
      ),
    ).toBe('Wird am 27.12. gelöscht');
    expect(retentionText(t, { mode: 'kept', keepLast: 10 }, 'de-CH')).toBe(
      'Behalten, bis du löschst',
    );
  });
});
