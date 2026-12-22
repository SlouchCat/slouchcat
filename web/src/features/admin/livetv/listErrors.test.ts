import { describe, expect, it } from 'vitest';
import { ApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import i18n from '@/i18n';
import { listChanged, listErrorText } from './listErrors';

// One way from a refusal of the live TV administration to its sentence (20.3.7): a code or a
// field with a sentence of its own under `admin.tv.listErrors`, the general one otherwise.

const t = i18n.getFixedT('de');

const refusal = (status: number, code: string, fields: { field: string; code: string }[] = []) =>
  new ApiError(status, {
    type: 'about:blank',
    title: code,
    status,
    code,
    ...(fields.length > 0 ? { errors: fields } : {}),
  });

describe('listErrorText', () => {
  it('names a code with a sentence of its own', () => {
    const changed = refusal(409, 'live_list_changed');
    expect(listErrorText(t, changed)).toBe(t('admin.tv.listErrors.live_list_changed'));
    expect(listChanged(changed)).toBe(true);
    expect(listErrorText(t, refusal(422, 'no_source_list'))).toBe(
      t('admin.tv.listErrors.no_source_list'),
    );
  });

  it('says what is gone on a 404: the source by default, a group where asked', () => {
    expect(listErrorText(t, refusal(404, 'not_found'))).toBe(
      'Diese Quelle gibt es nicht mehr. Die Liste zeigt den aktuellen Stand.',
    );
    expect(listErrorText(t, refusal(404, 'not_found'), { notFound: 'groupGone' })).toBe(
      'Diese Kanalliste gibt es nicht mehr. Die Anzeige zeigt den aktuellen Stand.',
    );
  });

  it('gives a field with a sentence of its own that sentence', () => {
    const field = (name: string, code = 'invalid') =>
      refusal(422, 'validation', [{ field: name, code }]);
    expect(listErrorText(t, field('q'))).toBe(
      'Diese Suche geht nicht: höchstens 200 Zeichen und 10 Wörter.',
    );
    expect(listErrorText(t, field('selection'))).toBe(
      'Die Auswahl geht nicht. Wähle neu und versuch es noch einmal.',
    );
    expect(listErrorText(t, field('numberFrom', 'numbers_exceed_max'))).toBe(
      t('admin.tv.listErrors.numbers_exceed_max'),
    );
    expect(listErrorText(t, field('position'), { max: 12 })).toBe(
      'Diese Stelle gibt es nicht. Wähle eine Stelle von 1 bis 12.',
    );
  });

  it('gives a field without a sentence of its own the general one', () => {
    const ids = refusal(422, 'validation', [{ field: 'ids', code: 'x' }]);
    const general = listErrorText(t, ids);
    expect(general).toBe(problemMessage(t, ids));
    // `position` without the last place has no sentence of its own either.
    expect(listErrorText(t, refusal(422, 'validation', [{ field: 'position', code: 'x' }]))).toBe(
      general,
    );
    expect(listErrorText(t, new Error('offline'))).toBe(t('errors.code.network'));
  });
});
