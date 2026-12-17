import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearch } from '@tanstack/react-router';
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import type { AdminTvSearch } from '@/app/router';
import { intlLocale } from '@/i18n';
import {
  clearSelection,
  emptySelection,
  headState,
  isSelected,
  keepMatching,
  offersAllHits,
  selectAllHits,
  selectRange,
  selectedCount,
  toggleRow,
  type Selection,
} from '@/lib/selection';
import { useWideScreen } from '@/lib/useWideScreen';
import {
  Chip,
  DisclosureTile,
  Notice,
  SelectField,
  Skeleton,
  Text,
  VisuallyHidden,
  useNearEnd,
} from '@/ui';
import {
  AriaButton,
  BulkBar,
  BulkDock,
  DataTable,
  afterDialogsClosed,
  afterRender,
  focusLost,
  RadioGroup,
  SelectCheck,
  Switch,
  TextField,
  type BulkRefusal,
  type DataColumn,
} from '@/ui/aria';
import { GroupColumns, type ColumnChoice } from './GroupColumns';
import { DeleteGroupsDialog, GroupDialog, MoveGroupDialog } from './GroupDialog';
import { listErrorText } from './listErrors';
import { chosenRowKeys, placeFocusInList, refocusAfterClose } from './rowFocus';
import { useSegmentsFit } from './useSegmentsFit';
import own from './GroupsTab.module.css';
import styles from './LiveTv.module.css';
import {
  invalidateLiveTv,
  liveGroupsQuery,
  liveSourcesQuery,
  moveLiveGroup,
  updateLiveGroup,
  updateLiveGroups,
  type LiveAdminGroup,
} from './queries';

/** The id of the region «Sender ordnen» opens. */
const TOOL_ID = 'live-groups-arrange';

/** Rows drawn at first and added each time the end of the list comes near (mockup: 100). */
export const GROUPS_WINDOW = 100;

/** Rows Page Up and Page Down move (the mockup's long lists). */
const PAGE_STEP = 10;

/** The controls of a row that take the focus (DataTable's own list). */
const FOCUSABLE = 'a[href], button:not(:disabled), input:not(:disabled), [tabindex]';

/** «Alle / Eingeblendete / Ausgeblendete / Leere». */
export type GroupShow = 'all' | 'shown' | 'hidden' | 'empty';

/** The filter of the list, applied in the browser: the list holds at most 2 000 groups. */
export interface GroupFilter {
  q: string;
  /** '' every group, 'own' the own ones, else the id of the source they come from. */
  origin: string;
  show: GroupShow;
}

const NO_FILTER: GroupFilter = { q: '', origin: '', show: 'all' };

/** The groups of the filter, in the order of the administration. */
export function filterGroups(
  groups: readonly LiveAdminGroup[],
  { q, origin, show }: GroupFilter,
): LiveAdminGroup[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  return groups.filter((group) => {
    const name = group.name.toLowerCase();
    if (!words.every((word) => name.includes(word))) return false;
    if (origin === 'own' && group.originSourceId !== undefined) return false;
    if (origin !== '' && origin !== 'own' && String(group.originSourceId) !== origin) return false;
    if (show === 'shown' && group.hidden) return false;
    if (show === 'hidden' && !group.hidden) return false;
    if (show === 'empty' && group.channelCount > 0) return false;
    return true;
  });
}

const isFiltered = (filter: GroupFilter) =>
  filter.q.trim() !== '' || filter.origin !== '' || filter.show !== 'all';

/** A refused change of one row: it stands below the row's name until closed. */
interface RowRefusal {
  id: number;
  text: string;
}

interface GroupsTabProps {
  /** The page's h1: it takes the focus when its control went (ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Gruppen» (concept 31 packages 10, 12 and 14, mockup «Gruppen»): hundreds of groups from big
 * sources, so the list has a search, the filter «Herkunft» (own, or from a source) and «Alle /
 * Eingeblendete / Ausgeblendete / Leere», all applied in the browser (at most 2 000 groups). A
 * selection reaches every hit; the bar above the list hides, shows or deletes them by id (deleting
 * after a dry run that names the channels and the groups a source makes again, 9.3). The list is
 * one Tab stop: ↑/↓, Page Up/Down, Home and End move between rows in the same column, Space
 * selects, Shift+Space selects up to the row chosen last. It draws 100 rows and more as its end
 * comes near. The arrows reorder only the unfiltered list; «Verschieben …» puts a group at a place
 * by number at any time. A refused change stands below its row and stays until closed. «Sender
 * ordnen» opens the two columns below the list (GroupColumns), kept in the address as
 * `?links=<id>&rechts=<id|alle>`.
 */
export function GroupsTab({ titleRef }: GroupsTabProps) {
  const { t, i18n } = useTranslation();
  const count = new Intl.NumberFormat(intlLocale(i18n.language));
  const wide = useWideScreen();
  const queryClient = useQueryClient();
  const groups = useQuery(liveGroupsQuery);
  const sources = useQuery(liveSourcesQuery);
  const stored = useMemo(() => groups.data ?? [], [groups.data]);

  const [filter, setFilter] = useState<GroupFilter>(NO_FILTER);
  const filtered = isFiltered(filter);
  const list = useMemo(() => filterGroups(stored, filter), [stored, filter]);
  // The order shown while a move by arrow is on its way to the server.
  const [order, setOrder] = useState<number[] | null>(null);
  // The places as shown: with a move on its way, an arrow at the new end turns off at once, so the
  // focus moves on before the server's list arrives.
  const position = useMemo(
    () => new Map((order ?? stored.map((group) => group.id)).map((id, index) => [id, index + 1])),
    [order, stored],
  );

  // The selection over every hit, and the line after a filter change.
  const [selection, setSelection] = useState<Selection<number>>(emptySelection);
  const [dropped, setDropped] = useState(0);
  // What was done here (groups hidden, a group moved, renamed, deleted, channels ordered) stands
  // as the quiet line at the bottom, in the place of the bulk bar, with «Schliessen»: nothing in
  // the list moves when it comes or goes (Marco's decision of 17 December 2026, «unten, am Platz
  // der Leiste»). The newest line wins over the line of groups a filter dropped; the next change
  // of the selection or the filter clears it.
  // While a selection stands it stands above the bar, so no message is lost; the bar's line of
  // the dropped groups stays independent of it. Each message has its own id, so the same text
  // twice («Die Reihenfolge … ist gespeichert.») is said twice.
  const [said, setSaid] = useState<{ text: string; id: number; selection: unknown } | null>(null);
  const sayings = useRef(0);
  const onMessage = useCallback((text: string) => {
    sayings.current += 1;
    setSaid({ text, id: sayings.current, selection: 'next' });
  }, []);
  const [refusal, setRefusal] = useState<BulkRefusal | null>(null);
  const changeFilter = (next: GroupFilter) => {
    const nextIds = new Set(filterGroups(stored, next).map((group) => group.id));
    if (selectedCount(selection, list.length) > 0) {
      const kept = keepMatching(selection, {
        oldTotal: list.length,
        oldHits: list.map((group) => group.id),
        matches: (id) => nextIds.has(id),
      });
      setSelection(kept.selection);
      setDropped(kept.dropped);
    }
    setSaid(null);
    setFilter(next);
    setShown(GROUPS_WINDOW);
  };
  const chosen = list.filter((group) => isSelected(selection, group.id));
  const chosenCount = selectedCount(selection, list.length);
  // Said in the same render as the change it reports (the selection lifted): it takes that one;
  // the next change of the selection takes the line away.
  if (said?.selection === 'next') setSaid({ ...said, selection });
  else if (said && said.selection !== selection) setSaid(null);
  const result = said?.text ?? null;

  // The rows drawn: a window that grows as its end comes near, or as a key goes past it.
  const [shown, setShown] = useState(GROUPS_WINDOW);
  const drawn = list.slice(0, shown);
  const [end, nearEnd] = useNearEnd();
  useEffect(() => {
    if (nearEnd && shown < list.length) setShown((value) => value + GROUPS_WINDOW);
  }, [nearEnd, shown, list.length]);

  // One Tab stop: the controls of the active row are in the Tab order, the others only by arrows.
  const [active, setActive] = useState<number | null>(null);
  const activeId = drawn.some((group) => group.id === active) ? active : (drawn[0]?.id ?? null);
  const skip = (group: LiveAdminGroup) => group.id !== activeId;
  const table = useRef<HTMLDivElement>(null);
  const pending = useRef<{ id: number; column: number } | null>(null);
  useLayoutEffect(() => {
    const move = pending.current;
    if (!move) return;
    const row = table.current?.querySelector<HTMLTableRowElement>(`tr[data-row-key="${move.id}"]`);
    if (!row) return;
    pending.current = null;
    const control =
      row.cells[move.column]?.querySelector<HTMLElement>(FOCUSABLE) ??
      row.querySelector<HTMLElement>(FOCUSABLE);
    control?.focus();
    control?.scrollIntoView({ block: 'nearest' });
  });
  const shift = useRef(false);
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
    const target = event.target as HTMLElement;
    if (target.closest('input:not([type="checkbox"]), select, textarea')) return;
    const row = target.closest<HTMLTableRowElement>('tr[data-row-key]');
    const cell = target.closest('td, th');
    if (!row || !(cell instanceof HTMLTableCellElement)) return;
    const index = list.findIndex((group) => String(group.id) === row.dataset.rowKey);
    if (index < 0) return;
    let next: number;
    switch (event.key) {
      case 'Home':
        next = 0;
        break;
      case 'End':
        next = list.length - 1;
        break;
      case 'PageDown':
        next = Math.min(list.length - 1, index + PAGE_STEP);
        break;
      case 'PageUp':
        next = Math.max(0, index - PAGE_STEP);
        break;
      // ↓ past the drawn rows (DataTable moves within them and marks the key as handled).
      case 'ArrowDown':
        if (event.shiftKey || index + 1 < drawn.length || index + 1 >= list.length) return;
        next = index + 1;
        break;
      default:
        return;
    }
    event.preventDefault();
    if (next === index) return;
    const id = list[next]!.id;
    if (next >= shown) setShown(next + 1);
    setActive(id);
    pending.current = { id, column: cell.cellIndex };
    // A row already drawn takes the focus at once (no render needed).
    const drawnRow = table.current?.querySelector(`tr[data-row-key="${id}"]`);
    if (drawnRow) {
      pending.current = null;
      const control =
        (drawnRow as HTMLTableRowElement).cells[cell.cellIndex]?.querySelector<HTMLElement>(
          FOCUSABLE,
        ) ?? drawnRow.querySelector<HTMLElement>(FOCUSABLE);
      control?.focus();
      control?.scrollIntoView({ block: 'nearest' });
    }
  };
  const onFocus = (event: FocusEvent) => {
    const row = (event.target as HTMLElement).closest<HTMLTableRowElement>('tr[data-row-key]');
    if (row) setActive(Number(row.dataset.rowKey));
  };
  // Native listeners on the frame of the table: the rows are not widgets, only their controls.
  // Shift is read in the capture phase, before a box takes the press (Shift+Space, Shift+click).
  const handlers = useRef({ onKeyDown, onFocus });
  useLayoutEffect(() => {
    handlers.current = { onKeyDown, onFocus };
  });
  const listReady = list.length > 0;
  useEffect(() => {
    const node = table.current;
    if (!node) return;
    const remember = (event: KeyboardEvent | PointerEvent) => {
      shift.current = event.shiftKey;
    };
    const keyDown = (event: KeyboardEvent) => handlers.current.onKeyDown(event);
    const focusIn = (event: FocusEvent) => handlers.current.onFocus(event);
    node.addEventListener('keydown', remember, true);
    node.addEventListener('pointerdown', remember, true);
    node.addEventListener('keydown', keyDown);
    node.addEventListener('focusin', focusIn);
    return () => {
      node.removeEventListener('keydown', remember, true);
      node.removeEventListener('pointerdown', remember, true);
      node.removeEventListener('keydown', keyDown);
      node.removeEventListener('focusin', focusIn);
    };
  }, [listReady, groups.isPending]);

  // The columns of «Sender ordnen» in the address; closed without `links`.
  const search: AdminTvSearch = useSearch({ strict: false });
  const navigate = useNavigate();
  const setColumns = (links: number | undefined, rechts: ColumnChoice | undefined) =>
    void navigate({
      to: '.',
      replace: true,
      search: ((previous: AdminTvSearch) => ({ ...previous, links, rechts })) as never,
    });
  const left = stored.find((group) => group.id === search.links) ?? stored[0];
  const right: ColumnChoice =
    search.rechts !== undefined &&
    search.rechts !== left?.id &&
    (search.rechts === 'alle' || stored.some((group) => group.id === search.rechts))
      ? search.rechts
      : 'alle';
  const toolOpen = search.links !== undefined && stored.length > 0;
  const arrange = (group: LiveAdminGroup) =>
    setColumns(group.id, right === group.id ? 'alle' : right);

  // A refused change of a row; the server's list stands again.
  const [rowRefusal, setRowRefusal] = useState<RowRefusal | null>(null);
  const refuse = (group: LiveAdminGroup, error: unknown, max?: number) =>
    setRowRefusal({ id: group.id, text: listErrorText(t, error, { notFound: 'groupGone', max }) });

  // The switch while its change is on its way; a refusal drops it, so the switch goes back.
  const [hiding, setHiding] = useState<ReadonlyMap<number, boolean>>(() => new Map());
  const hide = useMutation({
    mutationFn: ({ group, hidden }: { group: LiveAdminGroup; hidden: boolean }) =>
      updateLiveGroup(group.id, { hidden }),
    onMutate: ({ group, hidden }) => {
      setRowRefusal(null);
      setHiding((previous) => new Map(previous).set(group.id, hidden));
    },
    onSuccess: (_saved, { group, hidden }) =>
      onMessage(
        t(hidden ? 'admin.tv.groups.hiddenOn' : 'admin.tv.groups.hiddenOff', { name: group.name }),
      ),
    onError: (error, { group }) => refuse(group, error),
    onSettled: async (_saved, _error, { group }) => {
      await invalidateLiveTv(queryClient);
      setHiding((previous) => {
        const next = new Map(previous);
        next.delete(group.id);
        return next;
      });
    },
  });

  // The drawn rows in that order.
  const rows = order
    ? order
        .map((id) => drawn.find((group) => group.id === id))
        .filter((group): group is LiveAdminGroup => group !== undefined)
    : drawn;
  const step = useMutation({
    mutationFn: ({ group, to }: { group: LiveAdminGroup; to: number; ids: number[] }) =>
      moveLiveGroup(group.id, to),
    onMutate: () => setRowRefusal(null),
    onSuccess: async (_done, { group, to }) => {
      onMessage(t('admin.tv.groups.moved', { name: group.name, position: to }));
      await invalidateLiveTv(queryClient);
    },
    onError: (error, { group }) => refuse(group, error, stored.length),
    // Stored or refused: the list shows what the server has.
    onSettled: (_done, _error, { ids }) =>
      setOrder((current) => (current?.join() === ids.join() ? null : current)),
  });
  // The pressed arrow keeps the focus once the rows swapped, or the other arrow of the row when the
  // pressed one turned off at an end of the list.
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const pressed = useRef<{ id: number; delta: -1 | 1 } | null>(null);
  const shownOrder = rows.map((group) => group.id).join();
  useLayoutEffect(() => {
    const last = pressed.current;
    if (!last) return;
    pressed.current = null;
    const mine = buttons.current.get(`${last.id}:${last.delta}`);
    const other = buttons.current.get(`${last.id}:${-last.delta}`);
    (mine && !mine.disabled ? mine : other)?.focus();
  }, [shownOrder]);
  const buttonRef = (id: number, delta: -1 | 1) => (node: HTMLButtonElement | null) => {
    if (node) buttons.current.set(`${id}:${delta}`, node);
    else buttons.current.delete(`${id}:${delta}`);
  };
  const arrow = (group: LiveAdminGroup, delta: -1 | 1) => {
    if (step.isPending) return;
    const ids = stored.map((entry) => entry.id);
    const index = ids.indexOf(group.id);
    const target = index + delta;
    if (index < 0 || target < 0 || target >= ids.length) return;
    [ids[index], ids[target]] = [ids[target]!, ids[index]!];
    pressed.current = { id: group.id, delta };
    setOrder(ids);
    step.mutate({ group, to: target + 1, ids });
  };

  // The search field takes the focus when the bar of the selection goes with its control.
  const searchRef = useRef<HTMLInputElement>(null);
  /**
   * When an action takes the focused control away: a row in view, the acted rows first, else the
   * list's Tab stop; the search (or the h1) only when the list has no row (rowFocus).
   */
  const focusInView = (acted?: ReadonlySet<string>) =>
    placeFocusInList(table.current, searchRef.current ?? titleRef.current, acted);
  // The rows a finished bulk action acted on: one of them takes the focus once the list is new
  // (the page stays where it is; the search at the top would scroll it there, QA D2).
  const acted = useRef<ReadonlySet<string> | null>(null);
  const bulk = useMutation({
    mutationFn: ({ ids, hidden }: { ids: number[]; hidden: boolean }) =>
      updateLiveGroups(ids, hidden),
    onMutate: () => setRefusal(null),
    onSuccess: (_done, { ids, hidden }) => {
      onMessage(
        t(hidden ? 'admin.tv.groupList.bulk.hidden' : 'admin.tv.groupList.bulk.shown', {
          count: ids.length,
        }),
      );
      acted.current = chosenRowKeys(table.current);
      setSelection(clearSelection());
      setDropped(0);
    },
    onError: (error) =>
      setRefusal({
        title: t('admin.tv.channelList.bulk.refused'),
        text: listErrorText(t, error, { notFound: 'groupGone' }),
      }),
    onSettled: async () => {
      await invalidateLiveTv(queryClient);
      const rows = acted.current;
      acted.current = null;
      if (!rows) return;
      await afterRender();
      if (focusLost()) focusInView(rows);
    },
  });

  const [editing, setEditing] = useState<LiveAdminGroup | 'new' | null>(null);
  const [moving, setMoving] = useState<LiveAdminGroup | null>(null);
  const [deleting, setDeleting] = useState<readonly LiveAdminGroup[] | null>(null);

  const select = (group: LiveAdminGroup, on: boolean) => {
    const index = list.indexOf(group);
    setDropped(0);
    setSelection((current) =>
      shift.current
        ? selectRange(
            current,
            index,
            list.map((entry) => entry.id),
            on,
          )
        : toggleRow(current, group.id, index, on),
    );
  };

  const originName = (id: number) =>
    sources.data?.find((source) => source.id === id)?.name ?? String(id);
  const origins = [
    ...new Set(stored.map((group) => group.originSourceId).filter((id) => id !== undefined)),
  ];
  const hiddenCount = stored.filter((group) => group.hidden).length;
  const emptyCount = stored.filter((group) => group.channelCount === 0).length;
  // The segments «Alle / Eingeblendete / …» while they fit on one line beside the count, else
  // the list of radios (also from 768 px, when the pane is narrow). Their width on one line is
  // measured anew whenever a label (a count) changes.
  const showOptions = [
    { value: 'all', label: t('admin.tv.sourceList.groups.show.all', { count: stored.length }) },
    { value: 'shown', label: t('admin.tv.groupList.show.shown') },
    { value: 'hidden', label: t('admin.tv.groupList.show.hidden', { count: hiddenCount }) },
    { value: 'empty', label: t('admin.tv.groupList.show.empty', { count: emptyCount }) },
  ];
  const [segmentsFit, showRef] = useSegmentsFit(showOptions.map((o) => o.label).join('\n'));

  const columns: DataColumn<LiveAdminGroup>[] = [
    {
      key: 'select',
      width: '3.5rem',
      header: t('admin.tv.channels.columns.select'),
      hideHeader: true,
      cell: (group) => (
        <span className={own.selectCell}>
          <SelectCheck
            label={t('admin.tv.channels.selectLabel', { name: group.name })}
            isSelected={isSelected(selection, group.id)}
            onChange={(on) => select(group, on)}
            excludeFromTabOrder={skip(group)}
          />
        </span>
      ),
    },
    {
      key: 'order',
      width: '6rem',
      header: t('admin.tv.groupList.columns.order'),
      hideHeader: true,
      cell: (group) => {
        const at = position.get(group.id) ?? 0;
        return (
          <span className={own.arrows}>
            <AriaButton
              ref={buttonRef(group.id, -1)}
              variant="ghost"
              size="sm"
              icon="chevronUp"
              iconOnly
              aria-label={t('admin.tv.groups.moveUp', { name: group.name })}
              isDisabled={filtered || at <= 1}
              excludeFromTabOrder={skip(group)}
              onPress={() => arrow(group, -1)}
            />
            <AriaButton
              ref={buttonRef(group.id, 1)}
              variant="ghost"
              size="sm"
              icon="chevronDown"
              iconOnly
              aria-label={t('admin.tv.groups.moveDown', { name: group.name })}
              isDisabled={filtered || at >= stored.length}
              excludeFromTabOrder={skip(group)}
              onPress={() => arrow(group, 1)}
            />
          </span>
        );
      },
    },
    {
      key: 'name',
      header: t('admin.tv.channels.columns.name'),
      rowHeader: true,
      cell: (group) => (
        <span className={own.name}>
          <span className={styles.nameCell}>
            <span className={own.position} aria-hidden="true">
              {position.get(group.id)}
            </span>
            <span className={styles.clip}>{group.name}</span>
            {group.hidden && <Chip tone="warning">{t('admin.tv.groups.hiddenMark')}</Chip>}
          </span>
          <span className={own.origin}>
            {group.originSourceId === undefined
              ? t('admin.tv.groupList.origin.rowOwn')
              : t('admin.tv.groupList.origin.rowFrom', { name: originName(group.originSourceId) })}
          </span>
          {rowRefusal?.id === group.id && (
            <Notice
              tone="danger"
              title={rowRefusal.text}
              actions={
                <AriaButton
                  variant="secondary"
                  size="sm"
                  excludeFromTabOrder={skip(group)}
                  onPress={() => setRowRefusal(null)}
                >
                  {t('common.close')}
                </AriaButton>
              }
            />
          )}
        </span>
      ),
    },
    {
      key: 'channels',
      width: '7rem',
      header: t('admin.tv.channels.caption'),
      align: 'end',
      cell: (group) => count.format(group.channelCount),
    },
    {
      key: 'hidden',
      width: '8rem',
      header: t('admin.tv.groups.hiddenColumn'),
      cell: (group) => (
        <span className={own.switchCell}>
          <Switch
            isSelected={hiding.get(group.id) ?? group.hidden}
            excludeFromTabOrder={skip(group)}
            onChange={(hidden) => hide.mutate({ group, hidden })}
          >
            <VisuallyHidden>
              {t('admin.tv.groups.hiddenLabel', { name: group.name })}
            </VisuallyHidden>
          </Switch>
        </span>
      ),
    },
    {
      key: 'actions',
      width: '30rem',
      header: t('admin.tv.channels.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (group) => (
        <span className={own.rowActions}>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.groupList.move.label', {
              name: group.name,
              position: position.get(group.id) ?? 0,
            })}
            excludeFromTabOrder={skip(group)}
            onPress={() => setMoving(group)}
          >
            {t('admin.tv.groupList.move.action')}
          </AriaButton>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.groupList.arrangeLabel', { name: group.name })}
            aria-controls={toolOpen ? TOOL_ID : undefined}
            excludeFromTabOrder={skip(group)}
            onPress={() => arrange(group)}
          >
            {t('admin.tv.groups.arrange')}
          </AriaButton>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.groupList.renameLabel', { name: group.name })}
            excludeFromTabOrder={skip(group)}
            onPress={() => setEditing(group)}
          >
            {t('admin.tv.groups.rename')}
          </AriaButton>
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.groupList.deleteLabel', { name: group.name })}
            excludeFromTabOrder={skip(group)}
            onPress={() => setDeleting([group])}
          >
            {t('admin.tv.groups.remove')}
          </AriaButton>
        </span>
      ),
    },
  ];

  const head = headState(selection, list.length);
  const droppedLine =
    dropped > 0 ? t('admin.tv.groupList.selection.dropped', { count: dropped }) : undefined;

  return (
    <div className={styles.tab}>
      <Text tone="secondary">{t('admin.tv.groupList.lead')}</Text>
      {/* The look of the Senderliste's filters (list/GroupPane.tsx): a labelled search here, the
          segments «Alle / Eingeblendete / Ausgeblendete / Leere» beside the count (a list of
          radio buttons below 768 px and wherever four segments with counts would wrap). */}
      <div className={own.toolbar}>
        <div className={own.search}>
          <TextField
            inputRef={searchRef}
            type="search"
            label={t('admin.tv.sourceList.groups.search')}
            placeholder={t('admin.tv.sourceList.groups.searchPlaceholder')}
            value={filter.q}
            onChange={(q) => changeFilter({ ...filter, q })}
            autoComplete="off"
          />
        </div>
        <SelectField
          label={t('admin.tv.groupList.origin.label')}
          value={filter.origin}
          options={[
            { value: '', label: t('admin.tv.groupList.origin.all') },
            { value: 'own', label: t('admin.tv.groupList.origin.own') },
            ...origins.map((id) => ({
              value: String(id),
              label: t('admin.tv.groupList.origin.from', { name: originName(id) }),
            })),
          ]}
          onChange={(origin) => changeFilter({ ...filter, origin })}
        />
        <div className={own.add}>
          <AriaButton variant="primary" icon="plus" onPress={() => setEditing('new')}>
            {t('admin.tv.groups.add')}
          </AriaButton>
        </div>
      </div>
      {groups.isError && <Notice tone="danger" title={problemMessage(t, groups.error)} />}
      {groups.isPending ? (
        <Skeleton shape="block" />
      ) : stored.length === 0 ? (
        !groups.isError && <Text tone="secondary">{t('admin.tv.groups.empty')}</Text>
      ) : (
        <>
          <div className={own.countRow}>
            {list.length > 0 && (
              // A 44 px target below 600 px, as the boxes of the rows (own.selectCell).
              <span className={own.selectCell}>
                <SelectCheck
                  label={t('admin.tv.channelList.selection.allHits', { count: list.length })}
                  isSelected={head === true}
                  isIndeterminate={head === 'mixed'}
                  onChange={(on) => {
                    setDropped(0);
                    setSelection(on ? selectAllHits() : clearSelection());
                  }}
                />
              </span>
            )}
            <p className={own.count} aria-live="polite">
              <strong>{t('admin.tv.groupList.count', { count: list.length })}</strong>
              {filtered && ` ${t('admin.tv.groupList.ofTotal', { total: stored.length })}`}
            </p>
            {filtered && <span className={own.hint}>{t('admin.tv.groupList.arrowsHint')}</span>}
            <div ref={showRef} className={own.show}>
              <RadioGroup
                label={t('admin.tv.sourceList.groups.show.label')}
                hideLabel
                orientation={wide && segmentsFit ? 'horizontal' : 'vertical'}
                value={filter.show}
                onChange={(show) => changeFilter({ ...filter, show: show as GroupShow })}
                options={showOptions}
              />
            </div>
          </div>
          {list.length === 0 ? (
            <Text tone="secondary">{t('admin.tv.sourceList.groups.empty')}</Text>
          ) : (
            <div ref={table} className={styles.groupsTable}>
              <DataTable
                caption={t('admin.tv.groups.caption')}
                columns={columns}
                rows={rows}
                rowKey={(group) => String(group.id)}
                layout="fixed"
              />
            </div>
          )}
          {list.length > 0 && (
            <p ref={end} className={own.hint}>
              {drawn.length < list.length
                ? t('admin.tv.window.loadedSome', { shown: drawn.length, total: list.length })
                : t('admin.tv.window.loadedAll', { count: list.length })}
            </p>
          )}
        </>
      )}
      {stored.length > 0 && (
        <DisclosureTile
          title={t('admin.tv.groups.tool.title')}
          subtitle={t('admin.tv.groups.tool.summary')}
          isExpanded={toolOpen}
          controls={toolOpen ? TOOL_ID : undefined}
          onToggle={() =>
            toolOpen ? setColumns(undefined, undefined) : setColumns(stored[0]!.id, 'alle')
          }
        />
      )}
      {toolOpen && (
        <div id={TOOL_ID}>
          <GroupColumns
            groups={stored}
            left={left!.id}
            right={right}
            onChoose={setColumns}
            onMessage={onMessage}
          />
        </div>
      )}
      {/* The bar at the bottom of the window (BulkDock): it covers the rows, it does not push
          them. Once nothing is chosen, the line of the groups that fell out of the selection
          stands in its place until closed or the next change. */}
      <BulkDock
        note={result ?? (chosenCount === 0 ? droppedLine : undefined)}
        noteKey={said ? said.id : 'dropped'}
        closeLabel={t('common.close')}
        onCloseNote={(back) => {
          setSaid(null);
          // The bar's line of the dropped groups stays while the bar stands.
          if (chosenCount === 0) setDropped(0);
          void afterRender().then(() =>
            refocusAfterClose(back, table.current, searchRef.current ?? titleRef.current),
          );
        }}
      >
        {chosenCount > 0 && !groups.isPending && stored.length > 0 && (
          <BulkBar
            label={t('admin.tv.groupList.bulk.label')}
            countLabel={t('admin.tv.groupList.selection.selected', { count: chosenCount })}
            {...(selection.mode === 'filter'
              ? { note: t('admin.tv.channelList.selection.allNote') }
              : {})}
            {...(offersAllHits(
              selection,
              drawn.map((group) => group.id),
              list.length,
            )
              ? {
                  selectAll: {
                    label: t('admin.tv.channelList.selection.allHits', { count: list.length }),
                    onPress: () => setSelection(selectAllHits()),
                  },
                }
              : {})}
            clear={{
              label: t('admin.tv.channels.selectNone'),
              onPress: () => {
                setSelection(clearSelection());
                setDropped(0);
                focusInView();
              },
            }}
            {...(droppedLine ? { info: droppedLine } : {})}
            refusal={refusal}
            onCloseRefusal={() => setRefusal(null)}
            closeLabel={t('common.close')}
            actions={[
              { key: 'hide', label: t('admin.tv.groupList.bulk.hide') },
              { key: 'show', label: t('admin.tv.groupList.bulk.show') },
              {
                key: 'delete',
                label: t('admin.tv.groupList.bulk.delete'),
                shortLabel: t('admin.tv.groups.remove'),
                variant: 'dangerQuiet',
              },
            ]}
            onAction={(key) => {
              if (key === 'delete') setDeleting(chosen);
              else bulk.mutate({ ids: chosen.map((group) => group.id), hidden: key === 'hide' });
            }}
            pickLabel={t('admin.tv.channelList.bulk.pick')}
            runLabel={t('admin.tv.channelList.bulk.run')}
            isPending={bulk.isPending}
          />
        )}
      </BulkDock>
      {editing !== null && (
        <GroupDialog
          group={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(null)}
          onSaved={(saved) => {
            onMessage(
              t(editing === 'new' ? 'admin.tv.groups.created' : 'admin.tv.groups.renamed', {
                name: saved.name,
              }),
            );
            setEditing(null);
            void invalidateLiveTv(queryClient);
          }}
        />
      )}
      {moving && (
        <MoveGroupDialog
          group={moving}
          order={stored}
          onClose={() => setMoving(null)}
          onMoved={(group, to) => {
            onMessage(t('admin.tv.groups.moved', { name: group.name, position: to }));
            // The moved row stays drawn, so «Verschieben …» of its row gets the focus back.
            const at = filterGroups(stored, filter).findIndex((entry) => entry.id === group.id);
            if (!filtered) setShown((value) => Math.max(value, to));
            else if (at >= 0) setShown((value) => Math.max(value, at + 1));
            setActive(group.id);
            setMoving(null);
            void invalidateLiveTv(queryClient);
          }}
        />
      )}
      {deleting && (
        <DeleteGroupsDialog
          groups={deleting}
          onClose={() => setDeleting(null)}
          onDeleted={(result) => {
            onMessage(t('admin.tv.groupList.bulk.deleted', { count: result.deleted }));
            setDeleting(null);
            setSelection(clearSelection());
            setDropped(0);
            void invalidateLiveTv(queryClient)
              .then(() => afterDialogsClosed())
              .then(() => {
                if (focusLost()) focusInView();
              });
          }}
        />
      )}
    </div>
  );
}
