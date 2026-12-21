import type { KeyboardEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { TV_FAVORITES, type TvGroup } from '@/app/paths';
import { ChoiceChips } from '@/ui';
import type { LiveChannel, LiveGroup } from './queries';

// The group choice of «Fernsehen» (concept 31, 11.5, package 10): «Favoriten» while the profile
// has a star or while it is chosen, «Alle», then the groups in the order the server names them.
// The channel list and the page of the programme guide show the same chips.

/** The value of «Alle» and «Favoriten» among the group chips; a group's value is `g:<id>`. */
const ALL = 'all';
const FAVORITES = 'fav';

/** The chip value of a group (also the end of its focus key). */
export const groupChoiceValue = (group: TvGroup): string =>
  group === undefined ? ALL : group === TV_FAVORITES ? FAVORITES : `g:${group}`;

const groupOfValue = (value: string): TvGroup =>
  value === ALL ? undefined : value === FAVORITES ? TV_FAVORITES : Number(value.slice(2));

interface GroupChoiceProps {
  /** All channels of the list: a star among them offers «Favoriten». */
  channels: readonly LiveChannel[];
  /** The groups of the list, in the order of the administration. */
  groups: readonly LiveGroup[];
  /** The group shown; undefined: «Alle». */
  group: TvGroup;
  onGroup: (group: TvGroup) => void;
  /** Focus key prefix of the chips (spatial navigation); none outside a spatial page. */
  focusKey?: string;
}

export function GroupChoice({ channels, groups, group, onGroup, focusKey }: GroupChoiceProps) {
  const { t } = useTranslation();
  // «Favoriten» first while the profile has a star, and while it is chosen (also once the last
  // star went, so the choice does not jump away under the reader).
  const withFavorites = group === TV_FAVORITES || channels.some((channel) => channel.favorite);
  const options = [
    ...(withFavorites ? [{ value: FAVORITES, label: t('liveTv.favorites') }] : []),
    { value: ALL, label: t('liveTv.all') },
    ...groups.map((entry) => ({ value: groupChoiceValue(entry.id), label: entry.name })),
  ];
  return (
    <ChoiceChips
      label={t('liveTv.groups')}
      options={options}
      value={groupChoiceValue(group)}
      onChange={(value) => onGroup(groupOfValue(value))}
      {...(focusKey === undefined ? {} : { focusKey })}
    />
  );
}

/**
 * The chips on a page without spatial navigation (the programme guide, which moves its own focus):
 * ← and → walk the chips in their order, as on the list, and stop at the ends; the arrows go no
 * further (no scrolling, nothing for the grid). Tab, Enter and Space stay the browser's.
 */
export function ChipArrows({ children }: { children: ReactNode }) {
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const chips = [...event.currentTarget.querySelectorAll<HTMLButtonElement>('button')];
    const index = chips.findIndex((chip) => chip === event.target);
    if (index < 0) return;
    event.preventDefault();
    event.stopPropagation();
    chips[index + (event.key === 'ArrowRight' ? 1 : -1)]?.focus();
  };
  // The arrows of the buttons inside bubble here: one handler for the row.
  // eslint-disable-next-line jsx-a11y/no-static-element-interactions
  return <div onKeyDown={onKeyDown}>{children}</div>;
}
