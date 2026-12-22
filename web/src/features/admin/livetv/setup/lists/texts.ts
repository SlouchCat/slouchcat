import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import type { LiveListTheme, LiveQuality } from '../queries';

/** The themes of the server's suggestions, each with a name in the locales. */
export const THEMES = [
  'german',
  'sport',
  'kids',
  'news',
  'docs',
  'music',
  'film',
  'french',
  'italian',
  'english',
  'spanish',
  'portuguese',
  'turkish',
] as const satisfies readonly LiveListTheme[];

export const themeName = (t: TFunction, theme: LiveListTheme): string =>
  t(`admin.tv.lists.themes.${theme}`);

/** The theme a list is named after, so «Passend zu «Sport»» can show its suggestions. */
export const themeOfName = (t: TFunction, name: string): LiveListTheme | undefined =>
  THEMES.find((theme) => themeName(t, theme).toLowerCase() === name.trim().toLowerCase());

export const qualityText = (t: TFunction, quality: LiveQuality): string =>
  quality === '' ? t('admin.tv.lists.qualityNone') : quality;

/**
 * The sentence of a refused draft or save. `changes` with `too_many` is the only limit a reader can
 * meet; a list deleted elsewhere is a 404 («Gibt es nicht mehr»), a name taken meanwhile a field.
 */
export function changesErrorText(t: TFunction, error: unknown): string {
  if (!isApiError(error)) return problemMessage(t, error);
  if (error.status === 404) return t('admin.tv.lists.errors.gone');
  const fields = error.problem?.errors ?? [];
  if (fields.some((field) => field.code === 'too_many')) return t('admin.tv.lists.errors.tooMany');
  if (fields.some((field) => field.field.endsWith('.name'))) {
    return t('admin.tv.lists.errors.name');
  }
  if (fields.some((field) => field.field === 'mappings')) {
    return t('admin.tv.lists.errors.mappings');
  }
  return problemMessage(t, error);
}

export const setupDone = (error: unknown): boolean =>
  isApiError(error, 409) && error.code === 'live_setup_done';

/** The draft was stored anew elsewhere since this page read it. */
export const setupChanged = (error: unknown): boolean =>
  isApiError(error, 409) && error.code === 'live_setup_changed';
