import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { problemExtension } from '@/api/errors';
import { SELECTION_IDS_MAX, selectionRequest, type Selection } from '@/lib/selection';
import { listErrorText } from '../listErrors';
import type { LiveAdminChannelFilter, LiveChannelsUpdate, LiveSource } from '../queries';

// The one way a change of «Alle Kanäle» reaches the server (concept 31, 20.3.6): the chosen ids, or
// «nach Filter, ausser diesen» after «Alle n Treffer auswählen», with exactly one change. The
// refusals of these requests read the same wherever they show (under a row, in the bulk bar, in
// a dialog).

/** The channels a change is for, and how many the page showed for them. */
export interface BulkTarget {
  /** `ids`, or `selection` with the filter now and the ids taken out by hand. */
  body: Pick<LiveChannelsUpdate, 'ids' | 'selection'>;
  /** The number the bar and the dialog showed («1'969 ausgewählt»). */
  count: number;
}

/**
 * The target of a bulk change. A selection by filter is only ever sent from «Alle n Treffer
 * auswählen» (mode `filter`), with the filter the page shows at that moment; ids otherwise.
 */
export function bulkTarget(
  selection: Selection<number>,
  filter: LiveAdminChannelFilter,
  count: number,
): BulkTarget {
  return { body: selectionRequest(selection, filter, count), count };
}

/** A target of single channels (a row's switch, the dialog of one channel). */
export const idsTarget = (ids: readonly number[]): BulkTarget => ({
  body: { ids: [...ids] },
  count: ids.length,
});

/** The refusal of a change: a title and a sentence (role=alert where it shows). */
export interface Refusal {
  title: string;
  text?: string;
}

/** Whether the hits of a selection by filter changed between the dialog and the write. */
export const selectionChanged = (error: unknown): boolean =>
  isApiError(error) && error.status === 409 && error.code === 'live_selection_changed';

/**
 * The refusal of a change of channels. «Bereithalten» beyond the slots names the source and its
 * slots (the server's extensions); a group deleted meanwhile, a number past 99999 and a filter
 * that does not go have their sentence; every other field gets the general one.
 */
export function bulkRefusal(t: TFunction, error: unknown, sources: readonly LiveSource[]): Refusal {
  const generic = { title: t('admin.tv.channelList.bulk.refused') };
  if (!isApiError(error)) return { ...generic, text: t('errors.code.network') };
  if (error.code === 'keep_warm_exceeds_slots') {
    const sourceId = problemExtension(error, 'sourceId');
    const slots = problemExtension(error, 'slots');
    const source = sources.find((s) => s.id === sourceId)?.name;
    const title = t('admin.tv.channelList.keepWarmRefused.title');
    if (source === undefined || slots === undefined) {
      return { title, text: t('admin.tv.channels.errors.keep_warm_exceeds_slots') };
    }
    if (slots <= 1)
      return { title, text: t('admin.tv.channelList.keepWarmRefused.oneSlot', { source }) };
    return {
      title,
      text: t('admin.tv.channelList.keepWarmRefused.text', {
        count: slots - 1,
        source,
        slots: t('admin.tv.channelList.keepWarmRefused.slots', { count: slots }),
      }),
    };
  }
  // More ids than one request takes (the page stops at the limit; a guard all the same).
  if (error.problem?.errors?.some((field) => field.field === 'ids' && field.code === 'too_long')) {
    return {
      ...generic,
      text: t('admin.tv.channelList.selection.idLimitOnly', { max: SELECTION_IDS_MAX }),
    };
  }
  // The hits changed meanwhile (live_selection_changed), a group gone, a field with a sentence.
  return { ...generic, text: listErrorText(t, error, { notFound: 'groupGone' }) };
}
