import { ApiError } from '@/api/client';
import {
  LIVE_CHANNELS_PAGE,
  searchLiveAdminChannels,
  type LiveAdminChannel,
  type LiveEntryRef,
} from '../queries';
import type { BulkTarget } from './bulk';

/** How the channel lists name a channel: by its entry, a single address by itself. */
export const refOfChannel = (channel: LiveAdminChannel): LiveEntryRef =>
  channel.entryId !== undefined ? { entryId: channel.entryId } : { channelId: channel.id };

/**
 * The chosen channels that are in the channel list `groupId`. Saving the lists takes channels, never
 * a filter: a selection by filter is read page by page, and refused as every bulk change when it
 * finds another number of channels than the page showed. `known` holds the channels of `ids`.
 */
export async function chosenInList(
  { body }: BulkTarget,
  groupId: number,
  known: readonly LiveAdminChannel[],
): Promise<LiveAdminChannel[]> {
  const isIn = (channel: LiveAdminChannel) => channel.groupIds.includes(groupId);
  const { selection } = body;
  if (!selection) return known.filter(isIn);
  const except = new Set(selection.exceptIds);
  const { filter } = selection;
  const all = await searchLiveAdminChannels({ filter, limit: 1 });
  if (all.matching - except.size !== selection.expected) {
    throw new ApiError(409, {
      type: 'about:blank',
      title: 'Conflict',
      status: 409,
      code: 'live_selection_changed',
    });
  }
  // Only the list's own pages, unless the filter asks for other lists; then their channels are read.
  const groupIds = !filter.groupIds || filter.groupIds.includes(groupId) ? [groupId] : undefined;
  const narrowed = groupIds ? { ...filter, groupIds } : filter;
  const found: LiveAdminChannel[] = [];
  for (let offset = 0; ; offset += LIVE_CHANNELS_PAGE) {
    const { channels } = await searchLiveAdminChannels({
      filter: narrowed,
      offset,
      limit: LIVE_CHANNELS_PAGE,
    });
    found.push(...channels.filter((channel) => isIn(channel) && !except.has(channel.id)));
    if (channels.length < LIVE_CHANNELS_PAGE) return found;
  }
}
