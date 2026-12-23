import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Chip } from '@/ui';
import type { LiveListMember } from '../queries';
import { keyOf, refOf, type ListView, type RefKey } from '../setupState';
import { isUnread, type ChannelInfoStore } from './channelInfo';
import { DRAG_TYPE } from './drag';
import styles from './Lists.module.css';
import { LogoPlate } from './LogoPlate';

/** Small logos under the name of a list. */
const STRIP = 4;

interface ListColumnProps {
  views: readonly ListView[];
  /** The first channels of the stored lists, by group id. */
  first: ReadonlyMap<number, readonly LiveListMember[]>;
  info: ChannelInfoStore;
  /** The chosen list, or `without` for the channels in no list. */
  active: string;
  onPick: (id: string) => void;
  /** A tile dropped on a list; its reference as it was dragged. */
  onDropTile: (id: string, tile: string) => void;
  /** Channels in television without a list; 0 shows no row. */
  without: number;
}

/** The channel lists to choose from, each with its count and first logos. */
export function ListColumn({
  views,
  first,
  info,
  active,
  onPick,
  onDropTile,
  without,
}: ListColumnProps) {
  const { t, i18n } = useTranslation();
  const [over, setOver] = useState<string | null>(null);
  const count = (n: number) => new Intl.NumberFormat(intlLocale(i18n.language)).format(n);
  const strips = views.map((view) => {
    const removed = new Set(view.edit.remove);
    const stored = (view.groupId !== undefined ? (first.get(view.groupId) ?? []) : []).filter(
      (member) => !removed.has(keyOf(member.ref)),
    );
    const byKey = new Map(stored.map((member) => [keyOf(member.ref), member]));
    const order = view.edit.order ?? [];
    const keys: RefKey[] = [...new Set([...order, ...byKey.keys(), ...view.edit.add])].slice(
      0,
      STRIP,
    );
    return { keys, byKey };
  });
  const need = strips
    .flatMap(({ keys, byKey }) => keys.filter((key) => !byKey.has(key) && isUnread(info.get(key))))
    .join(',');
  useEffect(() => {
    if (need !== '') info.ask(need.split(','));
  }, [info, need]);

  return (
    <ul className={styles.lists} aria-label={t('admin.tv.lists.yours')}>
      {views.map((view, index) => {
        const { keys, byKey } = strips[index]!;
        return (
          <li key={view.id}>
            <button
              type="button"
              className={styles.list}
              aria-pressed={view.id === active}
              data-list={view.id}
              data-over={over === view.id || undefined}
              onClick={() => onPick(view.id)}
              onDragOver={(event) => {
                if (!event.dataTransfer.types.includes(DRAG_TYPE)) return;
                event.preventDefault();
                event.dataTransfer.dropEffect = 'copy';
                if (over !== view.id) setOver(view.id);
              }}
              onDragLeave={() => setOver(null)}
              onDrop={(event) => {
                setOver(null);
                const tile = event.dataTransfer.getData(DRAG_TYPE);
                if (!tile) return;
                event.preventDefault();
                onDropTile(view.id, tile);
              }}
            >
              <span className={styles.listHead}>
                <span className={styles.listName}>{view.name}</span>{' '}
                <span className={styles.listCount}>
                  {t('admin.tv.lists.channels', { count: view.count })}
                </span>
              </span>
              {view.hidden && <Chip tone="outline">{t('admin.tv.lists.hidden')}</Chip>}
              {view.count > 0 ? (
                <span className={styles.strip} aria-hidden="true">
                  {keys.map((key) => {
                    const known = byKey.get(key) ?? info.get(key);
                    const channel = typeof known === 'object' ? known : undefined;
                    return (
                      <LogoPlate
                        key={key}
                        size="xs"
                        name={channel?.name ?? ''}
                        channel={{ ref: refOf(key), hasLogo: channel?.hasLogo ?? false }}
                      />
                    );
                  })}
                  {view.count > keys.length && (
                    <span className={styles.stripMore}>+{count(view.count - keys.length)}</span>
                  )}
                </span>
              ) : (
                <span className={styles.hint}>{t('admin.tv.lists.stillEmpty')}</span>
              )}
            </button>
          </li>
        );
      })}
      {without > 0 && (
        <li>
          <button
            type="button"
            className={styles.list}
            aria-pressed={active === 'without'}
            data-list="without"
            onClick={() => onPick('without')}
          >
            <span className={styles.listHead}>
              <span className={styles.listName}>{t('admin.tv.lists.without.title')}</span>{' '}
              <span className={styles.listCount}>
                {t('admin.tv.lists.channels', { count: without })}
              </span>
            </span>
          </button>
        </li>
      )}
    </ul>
  );
}
