import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { rangeBySize, usePagedList, type PlaceRange } from '@/lib/pagedList';
import {
  capSelection,
  clearSelection,
  emptySelection,
  isSelected,
  keepWithin,
  offersAllHits,
  selectAllHits,
  selectedCount,
  selectLoaded,
  selectRange,
  SELECTION_IDS_MAX,
  toggleRow,
  withoutAnchor,
  type Selection,
} from '@/lib/selection';
import {
  adminChannelsSource,
  type LiveAdminChannel,
  type LiveAdminChannelPage,
  type LiveAdminChannelSort,
  type WithinIds,
} from '../queries';
import { requestFilter, type ChannelFilter } from './filter';
import { narrows } from './narrowing';

// The list of «Alle Kanäle» with its filter and its selection (concept 31 package 14; the mockup's
// «Auswahl beim Filterwechsel»; the review of package 14, M2, M3 and M5).
//
// After a change of search or filters, what still matches stays chosen:
// - rows chosen one by one: page 0 of the new filter carries them as `withinIds`, and its
//   `withinMatching` says which still match, in the same request as the rows and the counts. A
//   newer change asks anew under its own key, so an older answer never applies; leaving the key
//   cancels its request (the query's signal). A row changed by hand while the request is out keeps
//   what it was given.
// - «Alle n Treffer auswählen»: when the new filter only narrows the old one (narrowing.ts), it
//   stays «all hits» with the same exceptions, and page 0 says which exceptions are still hits.
//   Otherwise the old hits cannot be named any more: the selection is lifted, and the page says so.
// One request carries at most SELECTION_IDS_MAX ids listed by hand; the page stops there and
// says why.

/** The request of a filter, as one text (the key of a change). */
const keyOf = (filter: ChannelFilter) => JSON.stringify(requestFilter(filter));

/** A filter change whose answer (page 0 of its filter) is still out. */
interface Waiting {
  /** The change's token in the list's key (WithinIds). */
  token: number;
  /** The form of the selection at the change. */
  mode: Selection<number>['mode'];
  /** The ids listed by hand at the change (chosen ids, or the exceptions of «all hits»). */
  within: readonly number[];
  /** How many were chosen before the change (before the first change still out). */
  before: number;
}

/** Why the selection stopped growing: ids chosen, or exceptions of «all hits», at the limit. */
type Limit = Selection<number>['mode'] | null;

export function useChannelSelection(entry: ChannelFilter, span: PlaceRange) {
  const { t } = useTranslation();

  const [filter, setFilterState] = useState<ChannelFilter>(entry);
  const filterRef = useRef(entry);
  const [sort, setSortState] = useState<LiveAdminChannelSort>('number');
  const request = useMemo(() => requestFilter(filter), [filter]);

  // The ids page 0 checks: set with a filter change, kept until the next one (so a new sort or a
  // reload asks with them again rather than under another key).
  const [asked, setAsked] = useState<WithinIds | undefined>();
  const token = useRef(0);
  const source = useMemo(() => adminChannelsSource(request, sort, asked), [request, sort, asked]);
  const list = usePagedList(source, rangeBySize(span));
  const page = list.first.data;
  const current = list.first.isSuccess && !list.first.isPlaceholderData;
  const matching = page?.matching ?? 0;
  const offered = page?.total ?? 0;
  const loadedIds = useMemo(
    () => list.slots.filter((c): c is LiveAdminChannel => c !== undefined).map((c) => c.id),
    [list.slots],
  );
  const rowIds = useMemo(() => list.slots.map((c) => c?.id), [list.slots]);

  // The selection, written through `commit` only: handlers read the newest one from the ref.
  const [selection, setSelectionState] = useState<Selection<number>>(emptySelection);
  const selectionRef = useRef(selection);
  const commit = useCallback((next: Selection<number>) => {
    selectionRef.current = next;
    setSelectionState(next);
  }, []);
  const [waiting, setWaitingState] = useState<Waiting | null>(null);
  const waitingRef = useRef(waiting);
  const setWaiting = useCallback((next: Waiting | null) => {
    waitingRef.current = next;
    setWaitingState(next);
  }, []);
  // Shift with a click on a box: the range from the last chosen row.
  const shiftClick = useRef(false);
  // Rows changed by hand since the request of the change went out.
  const touched = useRef(new Set<number>());
  const [info, setInfo] = useState<string | undefined>();
  const [limit, setLimit] = useState<Limit>(null);
  // The hit count as last drawn, for the count before a change.
  const drawn = useRef(matching);
  useEffect(() => {
    drawn.current = matching;
  });

  /** A change by hand: held to the limit, and remembered as touched while a check is out. */
  const apply = useCallback(
    (change: (previous: Selection<number>) => Selection<number>) => {
      const previous = selectionRef.current;
      const { selection: next, capped } = capSelection(
        previous,
        change(previous),
        SELECTION_IDS_MAX,
      );
      const out = waitingRef.current;
      if (out) {
        for (const id of out.within) {
          if (isSelected(previous, id) !== isSelected(next, id)) touched.current.add(id);
        }
      }
      commit(next);
      setLimit(capped ? next.mode : null);
      // The line of a filter change belongs to that change; the next choice by hand ends it.
      setInfo(undefined);
    },
    [commit],
  );

  // The answer to a change: page 0 of its filter, with the ids it checked. Only the change still
  // waiting takes it (a newer change has its own token; a read again under the same token, after a
  // new sort or a bulk action, finds nothing waiting).
  const answer = useCallback(
    (answered: number, page: LiveAdminChannelPage) => {
      const out = waitingRef.current;
      if (out?.token !== answered) return;
      setWaiting(null);
      if (out.within.length > 0 && page.withinMatching === undefined) return;
      const matches = new Set(page.withinMatching ?? []);
      const kept = out.within.filter((id) => matches.has(id)).length;
      // Chosen one by one: the ids that match. «All hits»: the new hits without the exceptions.
      const after = out.mode === 'ids' ? kept : Math.max(0, page.matching - kept);
      commit(
        after === 0 && out.mode === 'filter'
          ? clearSelection()
          : keepWithin(selectionRef.current, out.mode, out.within, matches, touched.current),
      );
      const dropped = Math.max(0, out.before - after);
      setInfo(
        dropped === 0
          ? undefined
          : after === 0
            ? t('admin.tv.channelList.selection.cleared', { count: out.before })
            : t('admin.tv.channelList.selection.dropped', {
                count: dropped,
                kept: t('admin.tv.channelList.selection.kept', { count: after }),
              }),
      );
    },
    [commit, setWaiting, t],
  );

  /** Every change of search and filters; the selection follows (see the top of the file). */
  const changeFilter = useCallback(
    (next: (previous: ChannelFilter) => ChannelFilter) => {
      const previous = filterRef.current;
      const updated = next(previous);
      filterRef.current = updated;
      setFilterState(updated);
      if (keyOf(updated) === keyOf(previous)) return;
      const out = waitingRef.current;
      const chosen = withoutAnchor(selectionRef.current);
      touched.current = new Set();
      setLimit(null);
      setInfo(undefined);
      commit(chosen);
      /** Page 0 of the new filter checks `within`; its answer goes to this change only. */
      const ask = (mode: Waiting['mode'], within: readonly number[], before: number) => {
        token.current += 1;
        const mine = token.current;
        setWaiting({ token: mine, mode, within, before });
        setAsked({ token: mine, ids: within, onAnswer: (page) => answer(mine, page) });
      };
      const forget = () => {
        setWaiting(null);
        setAsked(undefined);
      };
      if (chosen.mode === 'ids') {
        if (chosen.ids.size === 0) forget();
        else ask('ids', [...chosen.ids], chosen.ids.size);
        return;
      }
      if (!narrows(previous, updated)) {
        forget();
        commit(clearSelection());
        setInfo(t('admin.tv.channelList.selection.lifted'));
        return;
      }
      // Narrowed: the count before the first change still out, the exceptions checked.
      ask(
        'filter',
        [...chosen.except],
        out?.mode === 'filter' ? out.before : selectedCount(chosen, drawn.current),
      );
    },
    [answer, commit, setWaiting, t],
  );

  const setSort = useCallback(
    (next: LiveAdminChannelSort) => {
      setSortState(next);
      commit(withoutAnchor(selectionRef.current));
    },
    [commit],
  );

  const keeping = waiting !== null;
  const chosen = selectedCount(selection, matching);
  const offerAllHits =
    current &&
    !keeping &&
    (offersAllHits(selection, loadedIds, matching) ||
      (limit === 'ids' && selection.mode === 'ids' && selection.ids.size < matching));
  const allHitsLabel = t('admin.tv.channelList.selection.allHits', { count: matching });
  const status =
    limit === 'ids'
      ? offerAllHits
        ? t('admin.tv.channelList.selection.idLimit', {
            max: SELECTION_IDS_MAX,
            allHits: allHitsLabel,
          })
        : t('admin.tv.channelList.selection.idLimitOnly', { max: SELECTION_IDS_MAX })
      : limit === 'filter'
        ? t('admin.tv.channelList.selection.exceptLimit', { max: SELECTION_IDS_MAX })
        : info;

  return {
    filter,
    request,
    changeFilter,
    sort,
    setSort,
    list,
    page,
    current,
    matching,
    offered,
    loadedIds,
    rowIds,
    selection,
    chosen,
    /** A filter change waits for its answer: the bar's actions wait with it. */
    keeping,
    /** The line in the bar after a filter change or at the limit (a polite status). */
    status,
    offerAllHits,
    allHitsLabel,
    /** Whether the press that comes is a click with Shift (pointer down on the list). */
    markShift: (on: boolean) => {
      shiftClick.current = on;
    },
    /** A row's box: a click (with Shift, the range from the anchor) or Space. */
    choose: (id: number, index: number, on: boolean) => {
      const range = shiftClick.current;
      shiftClick.current = false;
      apply((previous) =>
        range ? selectRange(previous, index, rowIds, on) : toggleRow(previous, id, index, on),
      );
    },
    /** Shift+Space in the row at `index`. */
    chooseRange: (index: number) => apply((previous) => selectRange(previous, index, rowIds)),
    /** The head box: every loaded row, or none. */
    chooseLoaded: (on: boolean) => {
      setInfo(undefined);
      if (on) apply((previous) => selectLoaded(previous, loadedIds));
      else {
        setWaiting(null);
        setLimit(null);
        commit(clearSelection());
      }
    },
    /** «Alle n Treffer auswählen». */
    chooseAllHits: () => {
      setInfo(undefined);
      setLimit(null);
      commit(selectAllHits());
    },
    /** «Schliessen» of the line that stands in the bar's place once nothing is chosen. */
    dismissInfo: () => setInfo(undefined),
    /** «Auswahl aufheben», and after a bulk action. */
    clear: () => {
      setInfo(undefined);
      setLimit(null);
      setWaiting(null);
      commit(clearSelection());
    },
  };
}
