import type { TFunction } from 'i18next';
import { isSelected, type Selection } from '@/lib/selection';
import { Chip, Notice, VisuallyHidden } from '@/ui';
import { AriaButton, SelectCheck, Switch, type DataColumn } from '@/ui/aria';
import type { LiveAdminChannel } from '../queries';
import styles from './Channels.module.css';
import type { RowChannel, RowRefusal } from './useChannelBulk';

// The columns of «Alle Kanäle» (concept 31 package 14, 20.3.8): the box, Nr., the name with its source,
// its group of the source and its marks (and, narrow, its groups), Gruppen from 1400 px,
// Programmdaten, Ein, Bereithalten, Bearbeiten. A refusal of a row stands under its name.

const DAY_MS = 86_400_000;

const GUIDE_LABEL = {
  id: 'byId',
  name: 'byName',
  manual: 'manual',
  none: 'none',
  stale: 'stale',
} as const;

/** The letters of the logo tile of a channel without a picture. */
const initials = (name: string) =>
  name
    .replace(/^[A-Z]{2,3}\s*[:|]\s*/, '')
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => word[0]?.toLocaleUpperCase() ?? '')
    .join('');

interface ColumnOptions {
  t: TFunction;
  selection: Selection<number>;
  slots: readonly (LiveAdminChannel | undefined)[];
  /** A row's box changed (`index` is its place in the list). */
  onChoose: (id: number, index: number, on: boolean) => void;
  /** The Gruppen column stands beside the name (wide), else the groups go below the name. */
  groupsColumn: boolean;
  /** «Fehlt seit n Tagen» counts from here. */
  now: number;
  sourceName: (id: number) => string;
  groupNames: (channel: LiveAdminChannel) => string;
  guideSourceName: (id?: number) => string | undefined;
  rowRefusal: RowRefusal | null;
  onCloseRowRefusal: () => void;
  onSwitchEnabled: (channel: RowChannel, enabled: boolean) => void;
  onSwitchWarm: (channel: RowChannel, keepWarm: boolean) => void;
  onEdit: (channel: LiveAdminChannel) => void;
}

export function channelColumns({
  t,
  selection,
  slots,
  onChoose,
  groupsColumn,
  now,
  sourceName,
  groupNames,
  guideSourceName,
  rowRefusal,
  onCloseRowRefusal,
  onSwitchEnabled,
  onSwitchWarm,
  onEdit,
}: ColumnOptions): DataColumn<LiveAdminChannel>[] {
  return [
    {
      key: 'select',
      header: t('admin.tv.channels.columns.select'),
      hideHeader: true,
      width: '3rem',
      cell: (channel) => (
        <span className={styles.touch}>
          <SelectCheck
            label={t('admin.tv.channels.selectLabel', { name: channel.name })}
            isSelected={isSelected(selection, channel.id)}
            onChange={(on) => onChoose(channel.id, slots.indexOf(channel), on)}
          />
        </span>
      ),
    },
    {
      key: 'number',
      width: '4.5rem',
      header: t('admin.tv.channelList.columns.number'),
      align: 'end',
      cell: (channel) => channel.number,
    },
    {
      key: 'name',
      header: t('admin.tv.channels.columns.name'),
      rowHeader: true,
      cell: (channel) => {
        const days = channel.missingSince
          ? Math.max(1, Math.floor((now - Date.parse(channel.missingSince)) / DAY_MS))
          : 0;
        const sub = [
          sourceName(channel.sourceId),
          channel.sourceGroupTitle,
          ...(groupsColumn
            ? []
            : [
                t('admin.tv.channelList.row.groups', {
                  list: groupNames(channel) || t('admin.tv.channelList.row.groupsNone'),
                }),
              ]),
        ]
          .filter(Boolean)
          .join(t('format.separator'));
        const refused = rowRefusal?.id === channel.id ? rowRefusal : null;
        return (
          <div>
            <span className={styles.nameCell}>
              <span className={styles.logo} aria-hidden="true">
                {initials(channel.name)}
              </span>
              <span className={styles.nameText}>
                <span className={styles.name}>{channel.name}</span>
                <span className={styles.sub}>{sub}</span>
                {(days > 0 || channel.unplayable || channel.groupHidden) && (
                  <span className={styles.marks}>
                    {days > 0 && (
                      <Chip tone="warning">
                        {t('admin.tv.channelList.row.missingSince', { count: days })}
                      </Chip>
                    )}
                    {channel.unplayable && (
                      <Chip tone="danger">{t('admin.tv.channels.states.unplayable')}</Chip>
                    )}
                    {channel.groupHidden && (
                      <Chip tone="warning">{t('admin.tv.channels.states.groupHidden')}</Chip>
                    )}
                  </span>
                )}
              </span>
            </span>
            {refused && (
              <div className={styles.rowRefusal}>
                <Notice
                  tone="danger"
                  title={refused.refusal.title}
                  actions={
                    <AriaButton variant="secondary" size="sm" onPress={onCloseRowRefusal}>
                      {t('common.close')}
                    </AriaButton>
                  }
                >
                  {refused.refusal.text}
                </Notice>
              </div>
            )}
          </div>
        );
      },
    },
    ...(groupsColumn
      ? [
          {
            key: 'groups',
            width: '13%',
            header: t('admin.tv.channels.columns.groups'),
            cell: (channel: LiveAdminChannel) => (
              <span className={styles.clip}>
                {groupNames(channel) || t('admin.tv.channelList.columns.groupsEmpty')}
              </span>
            ),
          },
        ]
      : []),
    {
      key: 'guide',
      width: '8.5rem',
      header: t('admin.tv.channelList.columns.guide'),
      cell: (channel) => {
        const from = guideSourceName(channel.epgSourceId);
        return (
          <span className={styles.guide}>
            <span className={styles.clip}>
              {t(`admin.tv.filter.facets.guide.${GUIDE_LABEL[channel.epgMode]}`)}
            </span>
            {from && channel.epgMode !== 'none' && (
              <span className={`${styles.muted} ${styles.clip}`}>{from}</span>
            )}
          </span>
        );
      },
    },
    {
      key: 'enabled',
      width: '4.5rem',
      header: t('admin.tv.channels.columns.enabled'),
      cell: (channel) => (
        <span className={styles.touch}>
          <Switch
            isSelected={channel.enabled}
            onChange={(enabled) => onSwitchEnabled(channel, enabled)}
          >
            <VisuallyHidden>
              {t('admin.tv.channels.enabledLabel', { name: channel.name })}
            </VisuallyHidden>
          </Switch>
        </span>
      ),
    },
    {
      key: 'keepWarm',
      width: '6.5rem',
      header: t('admin.tv.channels.columns.keepWarm'),
      cell: (channel) => (
        <span className={styles.touch}>
          <Switch isSelected={channel.keepWarm} onChange={(on) => onSwitchWarm(channel, on)}>
            <VisuallyHidden>
              {t('admin.tv.channels.keepWarmLabel', { name: channel.name })}
            </VisuallyHidden>
          </Switch>
        </span>
      ),
    },
    {
      key: 'actions',
      // «Bearbeiten» (about 6.2rem as a small ghost button) and the cell's padding of 2rem: at
      // 7rem it stood 2 px past the frame at 1440 (QA N4).
      width: '8.5rem',
      header: t('admin.tv.channels.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (channel) => (
        <span className={styles.rowAction}>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.channelList.row.editLabel', { name: channel.name })}
            onPress={() => onEdit(channel)}
          >
            {t('admin.tv.edit')}
          </AriaButton>
        </span>
      ),
    },
  ];
}
