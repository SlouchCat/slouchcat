import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';

// The refusals of the live TV administration (concept 31 package 14, 20.3.7) in the words of
// `admin.tv.listErrors`: the server sends code and fields, the sentences stand in the locales. One
// way for every page (Senderliste, Sender, Gruppen): a code or a field with a sentence of its own
// gets it, a field without one the general sentence of the problem.

/** The fields of a 422 that have a sentence of their own, in the order they are named. */
const FIELDS = ['steps', 'filter', 'q', 'selection', 'numberFrom', 'targets', 'change'] as const;

/** What a 404 means where the refusal shows. */
type NotFound = 'not_found' | 'groupGone';

export interface ListErrorOptions {
  /**
   * The sentence of a 404 (and of the code `not_found`): the source is gone (`not_found`, the
   * default) or a group is (`groupGone`: «Gruppen», a change of channels).
   */
  notFound?: NotFound;
  /** The last place of «Verschieben …»: a refused `position` names it (without, no own sentence). */
  max?: number;
}

/** Whether the refusal says the list changed meanwhile (409 `live_list_changed`). */
export const listChanged = (error: unknown): boolean =>
  isApiError(error, 409) && error.code === 'live_list_changed';

/** Keys of `admin.tv.listErrors` that are not codes: fields and the sentences of a 404. */
const NOT_CODES = new Set<string>([...FIELDS, 'position', 'not_found', 'groupGone']);

/**
 * The sentence of a code under `admin.tv.listErrors`, when the locales have one (a code the server
 * adds gets its sentence by its key alone).
 */
function codeText(t: TFunction, code: string): string | undefined {
  if (code === '' || NOT_CODES.has(code)) return undefined;
  const text = t(`admin.tv.listErrors.${code}` as never, { defaultValue: '' }) as string;
  return text === '' ? undefined : text;
}

/** The sentence of a refused read or change of the live TV administration. */
export function listErrorText(
  t: TFunction,
  error: unknown,
  { notFound = 'not_found', max }: ListErrorOptions = {},
): string {
  if (!isApiError(error)) return problemMessage(t, error);
  const own = codeText(t, error.code ?? '');
  if (own !== undefined) return own;
  if (error.status === 404 || error.code === 'not_found') {
    return t(`admin.tv.listErrors.${notFound}`);
  }
  const fields = error.problem?.errors ?? [];
  if (fields.some((field) => field.code === 'numbers_exceed_max')) {
    return t('admin.tv.listErrors.numbers_exceed_max');
  }
  if (max !== undefined && fields.some((field) => field.field === 'position')) {
    return t('admin.tv.listErrors.position', { max });
  }
  for (const name of FIELDS) {
    if (fields.some((field) => field.field === name)) return t(`admin.tv.listErrors.${name}`);
  }
  return problemMessage(t, error);
}
