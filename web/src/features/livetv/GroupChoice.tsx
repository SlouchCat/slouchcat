import { useTranslation } from 'react-i18next';
import { TV_FAVORITES, type TvGroup } from '@/app/paths';
import { ChoiceChips } from '@/ui';
import type { LiveChannel, LiveGroup } from './queries';
import styles from './LiveTv.module.css';

// The group choice of «Fernsehen» (concept 31, 11.5, package 10): «Favoriten» while the profile
// has a star or while it is chosen, «Alle», then the groups in the order the server names them.
// The channel list and the programme guide show the same choice.

/** The value of «Alle» and «Favoriten» among the group chips; a group's value is `g:<id>`. */
const ALL = 'all';
const FAVORITES = 'fav';

/** `g` closes the programme guide, also on a chip. */
const GUIDE_KEYS = 'g';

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
  /**
   * One row that scrolls, with one stop of Tab, instead of chips that wrap: above the grid of the
   * programme guide, where hundreds of groups would push it out of view (M-2).
   */
  row?: boolean;
}

export function GroupChoice({
  channels,
  groups,
  group,
  onGroup,
  focusKey,
  row = false,
}: GroupChoiceProps) {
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
      onChange={(value) => {
        // The group shown already: nothing to choose (L-1).
        if (row && value === groupChoiceValue(group)) return;
        onGroup(groupOfValue(value));
      }}
      {...(row ? { variant: 'tabs' as const, roving: true, pageKeys: GUIDE_KEYS } : {})}
      {...(focusKey === undefined ? {} : { focusKey })}
    />
  );
}

/** The sentence in place of the channels of a group that has none here. */
export function EmptyGroup({ group }: { group: TvGroup }) {
  const { t } = useTranslation();
  return (
    <p className={styles.empty}>
      {t(group === TV_FAVORITES ? 'liveTv.noFavorites' : 'liveTv.emptyGroup')}
    </p>
  );
}
