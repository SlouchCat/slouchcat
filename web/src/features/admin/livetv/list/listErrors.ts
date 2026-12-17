import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';

// The refusals of the channel list (concept 31 package 14, 20.3.7) in the words of
// `admin.tv.listErrors`: the server sends code and fields, the sentences stand in the locales.

/** The fields of a 422 that have a sentence of their own. */
const FIELDS = ['steps', 'filter', 'numberFrom', 'targets', 'change'] as const;

/** Whether the refusal says the list changed meanwhile (409 `live_list_changed`). */
export const listChanged = (error: unknown): boolean =>
  isApiError(error, 409) && error.code === 'live_list_changed';

/** The sentence of a refusal of a read or an action of the channel list. */
export function listErrorText(t: TFunction, error: unknown): string {
  if (!isApiError(error)) return problemMessage(t, error);
  if (error.code === 'live_list_changed') return t('admin.tv.listErrors.live_list_changed');
  if (error.code === 'no_source_list') return t('admin.tv.listErrors.no_source_list');
  if (error.status === 404) return t('admin.tv.listErrors.not_found');
  const fields = error.problem?.errors ?? [];
  if (fields.some((field) => field.code === 'numbers_exceed_max')) {
    return t('admin.tv.listErrors.numbers_exceed_max');
  }
  for (const name of FIELDS) {
    if (fields.some((field) => field.field === name)) return t(`admin.tv.listErrors.${name}`);
  }
  // A search the server refuses (more than 200 characters or 10 words): no sentence of its own
  // yet, the one of a filter fits (field `q`).
  if (fields.some((field) => field.field === 'q')) return t('admin.tv.listErrors.filter');
  return problemMessage(t, error);
}
