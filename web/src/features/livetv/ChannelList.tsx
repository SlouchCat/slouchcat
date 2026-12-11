import { useEffect, useRef, type KeyboardEvent, type MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { AppLink, ChoiceChips, SpatialGroup, setSpatialFocus, useSpatialItem } from '@/ui';
import { ChannelLogo, NowNextLines } from './NowNext';
import { channelsOf, type LiveChannel } from './queries';
import styles from './LiveTv.module.css';

// The channel list (concept 31, 11.5): the group choice in a row («Alle», then the groups in the
// order of their smallest number), one line per channel with number and name. No preview while
// browsing (every preview would be a reception). Arrow keys move through the lines (spatial
// navigation); ← on a line goes to the group choice; digits jump to a number. Used by `/tv` and
// over the picture of `/tv/$channelId`.

/** The value of «Alle» among the group chips; a group's value is `g:<name>`. */
const ALL = 'all';
const groupValue = (group: string) => `g:${group}`;

/** A direct entry in the list waits this long for the next digit. */
const JUMP_DIGIT_MS = 1_500;

export const channelRowKey = (prefix: string, channelId: number) => `${prefix}-row-${channelId}`;
export const groupChipKey = (prefix: string, group: string | undefined) =>
  `${prefix}-group-${group === undefined ? ALL : groupValue(group)}`;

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
}: ChannelRowProps) {
  const { t } = useTranslation();
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({
    focusKey,
    onArrowPress: (direction) => {
      if (direction !== 'left') return true;
      setSpatialFocus(groupKey);
      return false;
    },
  });
  return (
    <li className={styles.rowItem}>
      <AppLink
        ref={ref}
        href={href}
        className={styles.row}
        aria-current={current ? 'true' : undefined}
        data-channel-number={channel.number}
        onFocus={onFocus}
        onClick={(event) => onWatch?.(channel, event)}
      >
        <span className={styles.number}>{channel.number}</span>
        <ChannelLogo channel={channel} reserve={reserveLogo} />
        <span className={styles.rowMain}>
          <span className={styles.rowName}>{channel.name}</span>
          <NowNextLines channel={channel} now={now} variant="list" />
        </span>
        {channel.unplayable && (
          <span className={styles.rowNote}>{t('liveTv.notPlayableHere')}</span>
        )}
      </AppLink>
    </li>
  );
}

interface ChannelListProps {
  channels: readonly LiveChannel[];
  groups: readonly string[];
  /** The group shown; undefined: «Alle». */
  group: string | undefined;
  onGroup: (group: string | undefined) => void;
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
}: ChannelListProps) {
  const { t } = useTranslation();
  const shown = channelsOf(channels, group);
  const reserveLogo = shown.some((channel) => channel.logoVersion !== undefined);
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
    { value: ALL, label: t('liveTv.all') },
    ...groups.map((name) => ({ value: groupValue(name), label: name })),
  ];
  return (
    // The digits of the lines and chips below bubble here: one handler for the whole list.
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions
    <div className={styles.list} onKeyDown={onKeyDown}>
      <ChoiceChips
        label={t('liveTv.groups')}
        options={options}
        value={group === undefined ? ALL : groupValue(group)}
        onChange={(value) => onGroup(value === ALL ? undefined : value.slice(2))}
        focusKey={`${focusKey}-group`}
      />
      {shown.length === 0 ? (
        <p className={styles.empty}>{t('liveTv.emptyGroup')}</p>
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
            />
          ))}
        </SpatialGroup>
      )}
    </div>
  );
}
