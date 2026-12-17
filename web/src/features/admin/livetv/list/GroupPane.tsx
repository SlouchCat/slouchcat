import { useQuery } from '@tanstack/react-query';
import { useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { PAGED_LIST_VIRTUAL_FROM, type PagedList, type PlaceRange } from '@/lib/pagedList';
import { useWideScreen } from '@/lib/useWideScreen';
import { Chip, Icon, Notice, SelectField, Skeleton, Text } from '@/ui';
import { AriaButton, DataTable, RadioGroup, TextField, type DataColumn } from '@/ui/aria';
import {
  liveSourceGroupsQuery,
  type LiveListGroup,
  type LiveListGroupFilter,
  type LiveListGroupMode,
  type LiveListGroupPage,
} from '../queries';
import { GroupCheck } from './Choices';
import { groupWords } from './draft';
import styles from './SourceList.module.css';
import { DRAFT_SETTLE_MS, type ListDraft } from './useListDraft';
import { useSettledText } from '../useSettledText';
import { listErrorText } from '../listErrors';

/** The longest search text the server takes (`LiveListGroupFilter.q.maxLength`). */
export const LIST_SEARCH_MAX = 200;

export type GroupShow = NonNullable<LiveListGroupFilter['show']>;

interface GroupPaneProps {
  sourceId: number;
  /** The groups of the filter, read page by page as the table draws them. */
  paged: PagedList<LiveListGroupPage, LiveListGroup>;
  onRange: (span: PlaceRange) => void;
  draft: ListDraft;
  filter: LiveListGroupFilter;
  onFilter: (filter: LiveListGroupFilter) => void;
  /** The group open on the right; null is «Alle Sender der Quelle». */
  current: number | null;
  onOpen: (groupId: number | null) => void;
  /** The mode of a group from its box (with the exceptions it had). */
  onMode: (group: LiveListGroup, mode: LiveListGroupMode) => void;
  /** The group whose exceptions are read before its mode changes: its box waits. */
  modeLoading: number | null;
  /** «Alle n wählen / abwählen» for the groups of the filter. */
  onModeMatching: (mode: LiveListGroupMode, count: number) => void;
  /** The entries of the source, for «Alle n Sender der Quelle durchsuchen». */
  totalEntries: number;
  /** The button «Alle … durchsuchen», for the way back of the narrow view. */
  allRef: RefObject<HTMLButtonElement | null>;
  /** A refusal of an action of this pane (a full draft); stays until closed. */
  refusal: string | null;
  onCloseRefusal: () => void;
}

/**
 * «Gruppen der Quelle» (mockup, left pane): search, «Alle / Im Angebot / Mit Neuem», prefix, «Alle n
 * wählen / abwählen», «Alle n Sender der Quelle durchsuchen», and the groups as a virtual table that
 * is one stop in the Tab order: per group its box with three states and its name, which opens its
 * channels on the right. The words of a group come from the server's numbers as the draft has them.
 */
export function GroupPane({
  sourceId,
  paged,
  onRange,
  draft,
  filter,
  onFilter,
  current,
  onOpen,
  onMode,
  modeLoading,
  onModeMatching,
  totalEntries,
  allRef,
  refusal,
  onCloseRefusal,
}: GroupPaneProps) {
  const { t } = useTranslation();
  const wide = useWideScreen();
  const [text, setText] = useState(filter.q ?? '');
  // The search asks the server once typing rests.
  useSettledText(
    text,
    (typed) => {
      const q = typed.trim() || undefined;
      if (q !== filter.q) onFilter({ ...filter, q });
    },
    DRAFT_SETTLE_MS,
  );

  const first = paged.first.data;
  const groupsTotal = first?.total ?? 0;

  // The counts of «Im Angebot» and «Mit Neuem» under the same search and prefix (one entry each).
  const countOf = (show: GroupShow) =>
    liveSourceGroupsQuery(sourceId, {
      steps: [...draft.settled],
      filter: { ...filter, show },
      limit: 1,
    });
  const offered = useQuery(countOf('offered')).data?.matching;
  const withNew = useQuery(countOf('new')).data?.matching;
  const all = useQuery({ ...countOf('all'), enabled: (filter.show ?? 'all') !== 'all' }).data;
  const allCount = (filter.show ?? 'all') === 'all' ? first?.matching : all?.matching;

  const prefixes = Object.entries(first?.prefixes ?? {}).sort(([a], [b]) => a.localeCompare(b));
  const chosenPrefix = filter.prefixes?.[0];

  const mode = (group: LiveListGroup): LiveListGroupMode => {
    const shown = draft.shown(`g:${group.id}`);
    return typeof shown === 'string' ? shown : group.mode;
  };

  const columns: DataColumn<LiveListGroup>[] = [
    {
      key: 'box',
      width: '3rem',
      header: t('admin.tv.sourceList.channels.columns.marked'),
      hideHeader: true,
      cell: (group) => (
        <GroupCheck
          label={t('admin.tv.sourceList.groups.choose', { name: group.title })}
          state={mode(group)}
          busy={modeLoading === group.id}
          onChange={(chosen) => onMode(group, chosen ? 'all' : 'none')}
        />
      ),
    },
    {
      key: 'name',
      header: t('admin.tv.columns.name'),
      hideHeader: true,
      rowHeader: true,
      cell: (group) => {
        const shownMode = mode(group);
        const busy = modeLoading === group.id;
        const words = groupWords(t, { ...group, mode: shownMode });
        const changed = group.changed || shownMode !== group.mode;
        return (
          <button
            type="button"
            className={styles.groupName}
            aria-current={current === group.id ? 'true' : undefined}
            data-group-id={group.id}
            aria-busy={busy || undefined}
            onClick={() => onOpen(group.id)}
          >
            <span className={styles.groupTitle}>
              <span className={styles.clip} title={group.title}>
                {group.title}
              </span>
              {group.isNew ? (
                <Chip tone="info">{t('admin.tv.sourceList.groups.new')}</Chip>
              ) : group.new > 0 ? (
                <Chip tone="info">
                  {t('admin.tv.sourceList.groups.newCount', { count: group.new })}
                </Chip>
              ) : null}
            </span>
            <span className={styles.groupMeta}>
              {t('admin.tv.sourceList.groups.channels', { count: group.entries })}
              {(busy || words || changed) && t('format.separator')}
              {busy ? (
                // Its exceptions are read for a change of mode: the row says so meanwhile.
                <span className={styles.muted}>{t('admin.tv.sourceList.mode.loading')}</span>
              ) : changed ? (
                <span className={styles.changed}>
                  {words
                    ? t('admin.tv.sourceList.groups.draft', { words })
                    : t('admin.tv.sourceList.groups.draftNothing')}
                </span>
              ) : (
                words && <span className={styles.taken}>{words}</span>
              )}
            </span>
          </button>
        );
      },
    },
  ];

  const matching = first?.matching ?? 0;

  return (
    <section className={styles.pane} aria-labelledby="source-list-groups">
      <div className={styles.paneHead}>
        <h3 id="source-list-groups" className={styles.paneTitle}>
          {t('admin.tv.sourceList.groups.title')}
        </h3>
        <Text tone="secondary">
          {t('admin.tv.sourceList.groups.count', { shown: matching, total: groupsTotal })}
        </Text>
      </div>
      <div className={styles.controls}>
        <TextField
          label={t('admin.tv.sourceList.groups.search')}
          hideLabel
          type="search"
          placeholder={t('admin.tv.sourceList.groups.searchPlaceholder')}
          value={text}
          maxLength={LIST_SEARCH_MAX}
          autoComplete="off"
          onChange={setText}
        />
        <RadioGroup
          label={t('admin.tv.sourceList.groups.show.label')}
          hideLabel
          // Below 768 px the three segments with their counts wrap inside their frame: a plain
          // list of radio buttons there (RadioGroup `vertical`), the segments from 768 px.
          orientation={wide ? 'horizontal' : 'vertical'}
          value={filter.show ?? 'all'}
          onChange={(value) => onFilter({ ...filter, show: value as GroupShow })}
          options={[
            {
              value: 'all',
              label: t('admin.tv.sourceList.groups.show.all', { count: allCount ?? groupsTotal }),
            },
            {
              value: 'offered',
              label: t('admin.tv.sourceList.groups.show.offered', { count: offered ?? 0 }),
            },
            {
              value: 'new',
              label: t('admin.tv.sourceList.groups.show.new', { count: withNew ?? 0 }),
            },
          ]}
        />
        <div className={styles.prefixRow}>
          {prefixes.length > 1 && (
            <SelectField
              label={t('admin.tv.sourceList.groups.prefix.label')}
              value={chosenPrefix === undefined ? '*' : chosenPrefix === '' ? '-' : chosenPrefix}
              options={[
                {
                  value: '*',
                  label: t('admin.tv.sourceList.groups.prefix.all', { count: prefixes.length }),
                },
                ...prefixes.map(([prefix, count]) => ({
                  value: prefix === '' ? '-' : prefix,
                  label: prefix
                    ? t('admin.tv.sourceList.groups.prefix.value', { prefix, count })
                    : t('admin.tv.sourceList.groups.prefix.none', { count }),
                })),
              ]}
              onChange={(value) =>
                onFilter({
                  ...filter,
                  prefixes: value === '*' ? undefined : [value === '-' ? '' : value],
                })
              }
            />
          )}
          <span className={styles.bulk}>
            <AriaButton
              variant="ghost"
              size="sm"
              isDisabled={matching === 0}
              onPress={() => onModeMatching('all', matching)}
            >
              {t('admin.tv.sourceList.groups.chooseAll', { count: matching })}
            </AriaButton>
            <AriaButton
              variant="ghost"
              size="sm"
              isDisabled={matching === 0}
              onPress={() => onModeMatching('none', matching)}
            >
              {t('admin.tv.sourceList.groups.unchooseAll', { count: matching })}
            </AriaButton>
          </span>
        </div>
      </div>
      <button
        ref={allRef}
        type="button"
        className={styles.allRow}
        aria-current={current === null ? 'true' : undefined}
        onClick={() => onOpen(null)}
      >
        <Icon name="search" size="sm" />
        <span>{t('admin.tv.sourceList.groups.searchAll', { count: totalEntries })}</span>
      </button>
      {refusal && (
        <div role="alert" className={styles.refusal}>
          <Notice
            tone="danger"
            live={false}
            actions={
              <AriaButton variant="ghost" size="sm" onPress={onCloseRefusal}>
                {t('common.close')}
              </AriaButton>
            }
          >
            {refusal}
          </Notice>
        </div>
      )}
      {paged.first.isError && <Notice tone="danger" title={listErrorText(t, paged.first.error)} />}
      {paged.first.isPending ? (
        <Skeleton shape="block" />
      ) : matching === 0 ? (
        <Text tone="secondary">{t('admin.tv.sourceList.groups.empty')}</Text>
      ) : (
        <div className={styles.groupTable}>
          <DataTable
            caption={t('admin.tv.sourceList.groups.title')}
            columns={columns}
            rows={paged.slots}
            rowKey={(group) => String(group.id)}
            layout="fixed"
            virtual={matching > PAGED_LIST_VIRTUAL_FROM}
            rowKeys
            onRange={onRange}
          />
        </div>
      )}
      {paged.failed && (
        <Notice
          tone="danger"
          title={t('library.page.pageFailed')}
          actions={
            <AriaButton icon="refresh" onPress={paged.retry}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
    </section>
  );
}
