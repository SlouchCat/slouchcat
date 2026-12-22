import type { TFunction } from 'i18next';
import type { ComboFieldItem } from '@/ui/aria';
import type { LiveAdminGroup } from '../queries';

// The group picker of the dialogs of «Alle Kanäle» (the mockup's «Gruppenwahl in Dialogen»): the
// groups to search, «Neue Gruppe «getippter Name»» on top, «Neue Gruppe …» without input.

/** The id of «Neue Gruppe …»: picking it only asks for a name. */
export const NEW_ASK = 'new:';
const NEW_PREFIX = 'new:';

/** The name of a picked «Neue Gruppe «…»», or null for an existing group. */
export const newGroupName = (id: string | null): string | null =>
  id !== null && id.startsWith(NEW_PREFIX) && id.length > NEW_PREFIX.length
    ? id.slice(NEW_PREFIX.length)
    : null;

/**
 * The row of the short list a pick stands for: a typed name another listed typed name has
 * without regard to case («kino», «Kino») is that row, not a second new group; else `id` itself.
 */
export const listedAs = (listed: readonly string[], id: string): string => {
  const typed = newGroupName(id)?.toLocaleLowerCase();
  if (typed === undefined) return id;
  return listed.find((row) => newGroupName(row)?.toLocaleLowerCase() === typed) ?? id;
};

/** The groups as entries of the picker; a hidden one says so. */
export const groupItems = (t: TFunction, groups: readonly LiveAdminGroup[]): ComboFieldItem[] =>
  groups.map((group) => ({
    id: String(group.id),
    label: group.name,
    ...(group.hidden ? { detail: t('admin.tv.groups.hiddenMark') } : {}),
  }));

/** The entries above the list: «Neue Gruppe «…»» while typing a name no group has. */
export const newGroupItems =
  (t: TFunction, groups: readonly LiveAdminGroup[]) =>
  (typed: string): ComboFieldItem[] => {
    if (typed === '') {
      return [
        {
          id: NEW_ASK,
          label: t('admin.tv.groupPicker.newAsk'),
          detail: t('admin.tv.groupPicker.newAskHint'),
        },
      ];
    }
    const name = typed.slice(0, 100);
    const taken = groups.some(
      (group) => group.name.toLocaleLowerCase() === name.toLocaleLowerCase(),
    );
    return taken
      ? []
      : [{ id: `${NEW_PREFIX}${name}`, label: t('admin.tv.groupPicker.newNamed', { name }) }];
  };

/** The texts of the picker that do not change per dialog. */
export const pickerTexts = (t: TFunction) => ({
  placeholder: t('admin.tv.groupPicker.placeholder'),
  openLabel: t('admin.tv.groupPicker.toggle'),
  emptyLabel: t('admin.tv.filter.noValue'),
  moreLabel: (hidden: number) => t('admin.tv.groupPicker.more', { count: hidden }),
  promptIds: [NEW_ASK],
});
