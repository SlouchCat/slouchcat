import { useEffect, useRef, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { TV_FAVORITES, type TvGroup } from '@/app/paths';
import {
  AppLink,
  ChoiceChips,
  SpatialButton,
  SpatialGroup,
  setSpatialFocus,
  useSpatialItem,
} from '@/ui';
import { useLiveFavorite } from './favorites';
import { ChannelLogo, NowNextLines } from './NowNext';
import { channelsOf, type LiveChannel, type LiveGroup } from './queries';
import styles from './LiveTv.module.css';

// The channel list (concept 31, 11.5): the group choice in a row («Favoriten» while the profile
// has a star or while it is chosen, «Alle», then the groups in the order the server names them,
// package 10), one line per channel with number, logo, name, now and next, and its star. No preview
// while browsing (every preview would be a reception). Arrow keys move through the lines (spatial
// navigation); ← on a line goes to the group choice, → to its star; digits jump to a number. A
// star changes at once and goes back with a sentence when the server refuses it (K31-F-52). Used
// by `/tv` and over the picture of `/tv/$channelId`.

/** The value of «Alle» and «Favoriten» among the group chips; a group's value is `g:<id>`. */
const ALL = 'all';
const FAVORITES = 'fav';
const groupValue = (group: Exclude<TvGroup, undefined>) =>
  group === TV_FAVORITES ? FAVORITES : `g:${group}`;

/** A direct entry in the list waits this long for the next digit. */
const JUMP_DIGIT_MS = 1_500;

export const channelRowKey = (prefix: string, channelId: number) => `${prefix}-row-${channelId}`;
export const groupChipKey = (prefix: string, group: TvGroup) =>
  `${prefix}-group-${group === undefined ? ALL : groupValue(group)}`;
const starKey = (rowKey: string) => `${rowKey}-star`;
const actionKey = (rowKey: string) => `${rowKey}-action`;

/** The focus keys of a line, for a button the holder puts after the star (rowAction). */
export interface ChannelRowKeys {
  row: string;
  star: string;
  action: string;
}

/** A button after the star of a line (concept 32, E-M4: «Aufnehmen» on /tv). */
export type ChannelRowAction = (channel: LiveChannel, keys: ChannelRowKeys) => ReactNode;

interface ChannelRowProps {
  channel: LiveChannel;
  href: string;
  current: boolean;
  focusKey: string;
  /** ← on the line: the group choice. */
  groupKey: string;
  /** The clock of the progress bars. */
  now: number;
  /** Another line of the list has a logo: this one keeps the logo's place, so the names line up. */
  reserveLogo: boolean;
  onWatch?: (channel: LiveChannel, event: MouseEvent<HTMLAnchorElement>) => void;
  onFavorite: (channel: LiveChannel) => void;
  /** Words in the line after the name (a recording of the channel, concept 32, 14.2). */
  note?: ReactNode;
  action?: ChannelRowAction;
}

function ChannelRow({
  channel,
  href,
  current,
  focusKey,
  groupKey,
  now,
  reserveLogo,
  onWatch,
  onFavorite,
  note,
  action,
}: ChannelRowProps) {
  const { t } = useTranslation();
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({
    focusKey,
    onArrowPress: (direction) => {
      if (direction === 'left') setSpatialFocus(groupKey);
      else if (direction === 'right') setSpatialFocus(starKey(focusKey));
      else return true;
      return false;
    },
  });
  return (
    <li className={styles.rowItem}>
      <AppLink
        ref={ref}
        href={href}
        className={action ? `${styles.row} ${styles.rowWithAction}` : styles.row}
        aria-current={current ? 'true' : undefined}
        data-channel-number={channel.number}
        onFocus={onFocus}
        onClick={(event) => onWatch?.(channel, event)}
      >
        <span className={styles.number}>{channel.number}</span>
        <ChannelLogo channel={channel} reserve={reserveLogo} />
        <span className={styles.rowMain}>
          {note === undefined ? (
            <span className={styles.rowName}>{channel.name}</span>
          ) : (
            // The holder's words stand right after the name (concept 32, A4.3), under it when
            // the list is narrow.
            <span className={styles.rowNameLine}>
              <span className={styles.rowName}>{channel.name}</span>
              {note}
            </span>
          )}
          <NowNextLines channel={channel} now={now} />
        </span>
        {channel.unplayable && (
          <span className={styles.rowNote}>{t('liveTv.notPlayableHere')}</span>
        )}
      </AppLink>
      {/* The star stands over the end of the line, a button of its own beside the link; a
          holder's button (rowAction) after it, → from the star (E-M4). */}
      <span className={styles.star}>
        <SpatialButton
          focusKey={starKey(focusKey)}
          onArrowPress={(direction) => {
            if (direction === 'left') setSpatialFocus(focusKey);
            else if (direction === 'right' && action) setSpatialFocus(actionKey(focusKey));
            else return true;
            return false;
          }}
          variant="ghost"
          size="sm"
          iconOnly
          icon="star"
          aria-label={t('liveTv.favoriteLabel', { name: channel.name })}
          aria-pressed={channel.favorite}
          title={t(channel.favorite ? 'liveTv.removeFavorite' : 'liveTv.addFavorite')}
          onPress={() => onFavorite(channel)}
        />
        {action?.(channel, {
          row: focusKey,
          star: starKey(focusKey),
          action: actionKey(focusKey),
        })}
      </span>
    </li>
  );
}

interface ChannelListProps {
  channels: readonly LiveChannel[];
  /** The groups of the list, in the order of the administration. */
  groups: readonly LiveGroup[];
  /** The group shown; undefined: «Alle». */
  group: TvGroup;
  onGroup: (group: TvGroup) => void;
  /** Where a line leads (`/tv/$channelId` with the group). */
  hrefOf: (channel: LiveChannel) => string;
  /** The channel on screen, marked as current. */
  current?: number;
  /** A line chosen: over the picture the player switches instead of following the link. */
  onWatch?: (channel: LiveChannel, event: MouseEvent<HTMLAnchorElement>) => void;
  /** Prefix of the focus keys. */
  focusKey: string;
  /** The clock of the progress bars (useProgrammeClock). */
  now: number;
  /** Words after a line's name (concept 32, 14.2); none over the picture. */
  rowNote?: (channel: LiveChannel) => ReactNode;
  /** A button after a line's star (concept 32, E-M4); none over the picture. */
  rowAction?: ChannelRowAction;
}

export function ChannelList({
  channels,
  groups,
  group,
  onGroup,
  hrefOf,
  current,
  onWatch,
  focusKey,
  now,
  rowNote,
  rowAction,
}: ChannelListProps) {
  const { t } = useTranslation();
  const shown = channelsOf(channels, group, groups);
  const reserveLogo = shown.some((channel) => channel.logoVersion !== undefined);
  const favorite = useLiveFavorite();
  // «Favoriten» first while the profile has a star, and while it is chosen (also once the last
  // star went, so the choice does not jump away under the reader).
  const withFavorites = group === TV_FAVORITES || channels.some((channel) => channel.favorite);
  const typed = useRef('');
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  // Digits jump to the first line whose number starts with what was typed (11.5).
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (!/^[0-9]$/.test(event.key) || event.altKey || event.ctrlKey || event.metaKey) return;
    event.preventDefault();
    clearTimeout(timer.current);
    typed.current = `${typed.current}${event.key}`;
    timer.current = setTimeout(() => {
      typed.current = '';
    }, JUMP_DIGIT_MS);
    const prefix = typed.current.replace(/^0+/, '');
    const target = shown.find((channel) => String(channel.number).startsWith(prefix));
    if (target) setSpatialFocus(channelRowKey(focusKey, target.id));
  };

  const options = [
    ...(withFavorites ? [{ value: FAVORITES, label: t('liveTv.favorites') }] : []),
    { value: ALL, label: t('liveTv.all') },
    ...groups.map((entry) => ({ value: groupValue(entry.id), label: entry.name })),
  ];
  const chosen = (value: string): TvGroup =>
    value === ALL ? undefined : value === FAVORITES ? TV_FAVORITES : Number(value.slice(2));
  return (
    // The digits of the lines and chips below bubble here: one handler for the whole list.
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions
    <div className={styles.list} onKeyDown={onKeyDown}>
      <ChoiceChips
        label={t('liveTv.groups')}
        options={options}
        value={group === undefined ? ALL : groupValue(group)}
        onChange={(value) => onGroup(chosen(value))}
        focusKey={`${focusKey}-group`}
      />
      <p className={styles.favoriteNote} role="status">
        {favorite.failed}
      </p>
      {shown.length === 0 ? (
        <p className={styles.empty}>
          {t(group === TV_FAVORITES ? 'liveTv.noFavorites' : 'liveTv.emptyGroup')}
        </p>
      ) : (
        <SpatialGroup as="ul" focusKey={`${focusKey}-rows`} className={styles.rows}>
          {shown.map((channel) => (
            <ChannelRow
              key={channel.id}
              channel={channel}
              href={hrefOf(channel)}
              current={channel.id === current}
              focusKey={channelRowKey(focusKey, channel.id)}
              groupKey={groupChipKey(focusKey, group)}
              now={now}
              reserveLogo={reserveLogo}
              onWatch={onWatch}
              note={rowNote?.(channel)}
              action={rowAction}
              onFavorite={(chosenChannel) => {
                favorite.change(chosenChannel, !chosenChannel.favorite);
                // In «Favoriten» the line goes with its star: the focus waits on the chip.
                if (group === TV_FAVORITES && chosenChannel.favorite) {
                  setSpatialFocus(groupChipKey(focusKey, TV_FAVORITES));
                }
              }}
            />
          ))}
        </SpatialGroup>
      )}
    </div>
  );
}
