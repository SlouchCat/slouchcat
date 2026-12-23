import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Selection } from '@/lib/selection';
import { afterRender } from '@/ui/aria';
import type { GroupShare } from '../BulkGroupDialog';
import {
  invalidateLiveTv,
  updateLiveChannelsOnce,
  type LiveAdminChannel,
  type LiveAdminChannelFacets,
  type LiveAdminChannelFilter,
  type LiveChannelsUpdate,
  type LiveChannelsUpdated,
  type LiveRemovalViewer,
  type LiveSource,
} from '../queries';
import {
  bulkRefusal,
  bulkTarget,
  idsTarget,
  selectionChanged,
  type BulkTarget,
  type Refusal,
} from './bulk';

// The changes of «Alle Kanäle» (concept 31 package 14): the bulk actions of the bar, each one request
// with the selection now; the switches of a row, one request with its id; «Ausschalten» asks the
// server first who watches. A refusal of the bar stands in the bar, one of a row under the row,
// both until closed.

/** The bulk actions of the bar, in the mockup's order. */
export type BulkKey =
  'on' | 'off' | 'addGroup' | 'removeGroup' | 'warmOn' | 'warmOff' | 'number' | 'guide' | 'takeOut';

export type ChannelsDialog =
  | {
      kind: 'group';
      action: 'add' | 'remove';
      target: BulkTarget;
      shares: GroupShare[];
      known: LiveAdminChannel[];
    }
  | { kind: 'number' | 'guide' | 'takeOut'; target: BulkTarget }
  | {
      kind: 'off';
      target: BulkTarget;
      name?: string;
      watching: LiveRemovalViewer[];
      watchingCount: number;
      fromRow: boolean;
    };

/** A refused action of a row: under its name until closed; the focus goes back to `control`. */
export interface RowRefusal {
  id: number;
  refusal: Refusal;
  control: HTMLElement | null;
}

/** A row's channel as its switches send it. */
export interface RowChannel {
  id: number;
  name: string;
}

interface Options {
  /**
   * Places a focus lost by an action in the list, without a scroll: a row in view, the acted
   * rows first (rowFocus `refocusAfterListAction`); never the h1 while the list has rows.
   */
  refocus: (prefer?: ReadonlySet<string>) => void;
  /** What was done, for the quiet line at the bottom (a polite status). */
  onMessage: (text: string) => void;
  sources: readonly LiveSource[];
  selection: Selection<number>;
  request: LiveAdminChannelFilter;
  /** The number the bar shows. */
  chosen: number;
  facets: LiveAdminChannelFacets | undefined;
  /** The list's places: names and groups of chosen rows not drawn any more. */
  slots: readonly (LiveAdminChannel | undefined)[];
  /** Lifts the selection after a finished bulk action. */
  clearSelection: () => void;
  /** The rows a bulk action acts on, read before the selection goes: they take the focus. */
  actedRows?: () => ReadonlySet<string>;
}

export function useChannelBulk({
  refocus,
  onMessage,
  sources,
  selection,
  request,
  chosen,
  facets,
  slots,
  clearSelection,
  actedRows,
}: Options) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  // Every channel the page has seen by id (read in handlers and dialogs only).
  const seen = useRef(new Map<number, LiveAdminChannel>());
  useEffect(() => {
    for (const channel of slots) if (channel) seen.current.set(channel.id, channel);
  }, [slots]);

  const [dialog, setDialog] = useState<ChannelsDialog | null>(null);
  const [refusal, setRefusal] = useState<Refusal | null>(null);
  const [rowRefusal, setRowRefusal] = useState<RowRefusal | null>(null);

  // After a change: the lists anew; a focus lost meanwhile (its control left with its row, or
  // «Schliessen» of the quiet line went while the lists came) goes to a row, the acted ones
  // first, never to the h1, which scrolled the page to its top (QA D2, review of round 5).
  const refresh = useCallback(
    async (acted?: ReadonlySet<string>) => {
      await invalidateLiveTv(queryClient);
      const signal = unmounted.current?.signal;
      await afterRender(signal);
      if (signal?.aborted) return;
      refocus(acted);
    },
    [queryClient, refocus],
  );

  const doneText = (
    key: BulkKey,
    result: LiveChannelsUpdated,
    extra: { name?: string; from?: number } = {},
  ) => {
    const count = result.updated;
    const base = 'admin.tv.channelList.bulk.done';
    const main = (() => {
      switch (key) {
        case 'takeOut':
          return t(`${base}.takeOut`, { count });
        case 'addGroup':
        case 'removeGroup':
          return t(`${base}.${key}`, { count, name: extra.name });
        case 'number':
          return t(`${base}.number`, { count, number: extra.from });
        case 'on':
          return t('admin.tv.channelList.bulk.done.on', { count });
        case 'off':
          return t('admin.tv.channelList.bulk.done.off', { count });
        case 'warmOn':
          return t('admin.tv.channelList.bulk.done.warmOn', { count });
        case 'warmOff':
          return t('admin.tv.channelList.bulk.done.warmOff', { count });
        default:
          return t('admin.tv.channels.bulkDone', { count });
      }
    })();
    return result.skipped
      ? `${main} ${t(`${base}.skippedSingle`, { count: result.skipped })}`
      : main;
  };

  /** A finished bulk action: its line, the selection gone, the lists anew, the focus in view. */
  const finished = (text: string) => {
    const acted = actedRows?.();
    onMessage(text);
    clearSelection();
    setRefusal(null);
    setDialog(null);
    void refresh(acted);
  };

  /** A refused bulk action: in the bar; changed hits reload the list and its counts. */
  const refused = (error: unknown) => {
    setRefusal(bulkRefusal(t, error, sources));
    if (selectionChanged(error)) void invalidateLiveTv(queryClient);
  };

  const bulk = useMutation({
    mutationFn: ({
      change: body,
      to,
    }: {
      key: BulkKey;
      change: LiveChannelsUpdate;
      to: BulkTarget;
    }) => updateLiveChannelsOnce({ ...to.body, ...body }),
    onSuccess: (result, { key }) => finished(doneText(key, result)),
    onError: refused,
  });

  // The switches of a row: one request with its id; a refusal stands under the row.
  const row = useMutation({
    mutationFn: ({
      channel,
      change: body,
    }: {
      channel: RowChannel;
      change: LiveChannelsUpdate;
      control: HTMLElement | null;
    }) => updateLiveChannelsOnce({ ...idsTarget([channel.id]).body, ...body }),
    onSuccess: (_result, { channel, change: body }) => {
      setRowRefusal(null);
      onMessage(
        'enabled' in body
          ? t(body.enabled ? 'admin.tv.channels.switchedOn' : 'admin.tv.channels.switchedOff', {
              name: channel.name,
            })
          : t(body.keepWarm ? 'admin.tv.channels.warmOn' : 'admin.tv.channels.warmOff', {
              name: channel.name,
            }),
      );
      void refresh();
    },
    onError: (error, { channel, control }) =>
      setRowRefusal({ id: channel.id, refusal: bulkRefusal(t, error, sources), control }),
  });

  // «Ausschalten» asks only while someone watches: the dry run says who.
  const offCheck = useMutation({
    mutationFn: (to: BulkTarget) =>
      updateLiveChannelsOnce({ ...to.body, enabled: false, dryRun: true }),
  });

  const runOff = (to: BulkTarget, fromRow?: RowChannel & { control: HTMLElement | null }) => {
    offCheck.mutate(to, {
      onSuccess: (plan) => {
        const watchingCount = plan.watchingCount ?? plan.watching?.length ?? 0;
        if (watchingCount > 0) {
          setDialog({
            kind: 'off',
            target: to,
            ...(fromRow ? { name: fromRow.name } : {}),
            watching: plan.watching ?? [],
            watchingCount,
            fromRow: fromRow !== undefined,
          });
        } else if (fromRow) {
          row.mutate({ channel: fromRow, change: { enabled: false }, control: fromRow.control });
        } else {
          bulk.mutate({ key: 'off', change: { enabled: false }, to });
        }
      },
      onError: (error) => {
        if (fromRow)
          setRowRefusal({
            id: fromRow.id,
            refusal: bulkRefusal(t, error, sources),
            control: fromRow.control,
          });
        else refused(error);
      },
    });
  };

  /** A row's switch «Ein»: on at once; off asks the server first who watches. */
  const switchEnabled = (channel: RowChannel, enabled: boolean) => {
    const control = document.activeElement as HTMLElement | null;
    if (enabled) row.mutate({ channel, change: { enabled }, control });
    else runOff(idsTarget([channel.id]), { id: channel.id, name: channel.name, control });
  };

  /** A row's switch «Bereithalten». */
  const switchWarm = (channel: RowChannel, keepWarm: boolean) =>
    row.mutate({
      channel,
      change: { keepWarm },
      control: document.activeElement as HTMLElement | null,
    });

  const closeRowRefusal = () => {
    const back = rowRefusal?.control;
    setRowRefusal(null);
    queueMicrotask(() => {
      if (back?.isConnected) back.focus();
      else refocus();
    });
  };

  /** The groups the chosen channels stand in, with their number («Aus Gruppe …»). */
  const shares = (): GroupShare[] => {
    if (selection.mode === 'filter') {
      return Object.entries(facets?.groups ?? {})
        .filter(([id, count]) => id !== '0' && count > 0)
        .map(([id, count]) => ({ id: Number(id), count }));
    }
    const counts = new Map<number, number>();
    for (const id of selection.ids) {
      for (const group of seen.current.get(id)?.groupIds ?? []) {
        counts.set(group, (counts.get(group) ?? 0) + 1);
      }
    }
    return [...counts].map(([id, count]) => ({ id, count }));
  };

  /** The channels chosen one by one; each was drawn once. */
  const known = (): LiveAdminChannel[] =>
    selection.mode === 'filter'
      ? []
      : [...selection.ids].flatMap((id) => seen.current.get(id) ?? []);

  /** An action of the bar, for the selection now with the number the bar shows. */
  const onBulk = (key: string) => {
    setRefusal(null);
    const to = bulkTarget(selection, request, chosen);
    switch (key as BulkKey) {
      case 'on':
        return bulk.mutate({ key: 'on', change: { enabled: true }, to });
      case 'off':
        return runOff(to);
      case 'warmOn':
        return bulk.mutate({ key: 'warmOn', change: { keepWarm: true }, to });
      case 'warmOff':
        return bulk.mutate({ key: 'warmOff', change: { keepWarm: false }, to });
      case 'addGroup':
        return setDialog({ kind: 'group', action: 'add', target: to, shares: [], known: [] });
      case 'removeGroup':
        return setDialog({
          kind: 'group',
          action: 'remove',
          target: to,
          shares: shares(),
          known: known(),
        });
      case 'number':
      case 'guide':
      case 'takeOut':
        return setDialog({ kind: key as 'number' | 'guide' | 'takeOut', target: to });
    }
  };

  return {
    dialog,
    setDialog,
    refusal,
    setRefusal,
    rowRefusal,
    closeRowRefusal,
    onBulk,
    switchEnabled,
    switchWarm,
    doneText,
    finished,
    refresh,
    /** A bulk action or its question is on its way. */
    isPending: bulk.isPending || offCheck.isPending,
  };
}
