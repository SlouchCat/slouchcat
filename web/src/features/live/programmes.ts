import type { components } from '@slouchcat/api-client';
import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, imageUrl, request } from '@/api/client';
import { liveKeys } from './queries';

// The programme guide of live TV for viewers (contract 1.49.0, concept 28 stage 2, 14 LS-04 to
// LS-06, LS-13, LS-15): the guide, the day of a channel, the search, the details of a programme
// and the reminders. Every call answers 404 without the right «Live-TV» (rule 12), and 503
// `live_epg_rebuilding` while the server rebuilds the programme data (the channels keep playing).
// There is no age filter on programmes (LTV-015): the client filters nothing either.

export type LiveProgrammeBrief = components['schemas']['LiveProgrammeBrief'];
export type LiveProgrammeCard = components['schemas']['LiveProgrammeCard'];
export type LiveProgramme = components['schemas']['LiveProgramme'];
export type LiveGuide = components['schemas']['LiveGuide'];
export type LiveGuideRow = components['schemas']['LiveGuideRow'];
export type LiveDayProgramme = components['schemas']['LiveDayProgramme'];
export type LiveProgrammeSearchPage = components['schemas']['LiveProgrammeSearchPage'];
export type LiveReminder = components['schemas']['LiveReminder'];
export type LiveReminderLead = components['schemas']['LiveReminderLead'];

/** The lead times of a reminder (03 DR-08), 5 minutes by default. */
export const REMINDER_LEADS: readonly LiveReminderLead[] = [0, 5, 15, 30];
export const DEFAULT_LEAD: LiveReminderLead = 5;
/** The server keeps at most 200 open reminders per profile; one page holds them all. */
const REMINDER_PAGE = 200;

export const programmeKeys = {
  guide: [...liveKeys.all, 'guide'] as const,
  day: [...liveKeys.all, 'day'] as const,
  search: [...liveKeys.all, 'search'] as const,
  programme: (ref: string) => [...liveKeys.all, 'programme', ref] as const,
  reminders: [...liveKeys.all, 'reminders'] as const,
};

export interface GuideParams {
  from: number;
  to: number;
  group?: number[];
  favorites?: boolean;
  offset: number;
  limit: number;
}

/** One page of channels with their programmes between `from` and `to` (at most 6 hours). */
export const guideQuery = (params: GuideParams) =>
  queryOptions({
    queryKey: [...programmeKeys.guide, params] as const,
    queryFn: ({ signal }): Promise<LiveGuide> =>
      request(api.GET('/live/guide', { params: { query: params }, signal })),
    // A new window or page keeps the old one on screen until it is there (no empty grid).
    placeholderData: keepPreviousData,
    retry: false,
  });

/** The programme of one channel on one day in the time zone `tz` (LS-15). */
export const dayProgrammeQuery = (channelId: number, day: string, tz: string) =>
  queryOptions({
    queryKey: [...programmeKeys.day, channelId, day, tz] as const,
    queryFn: ({ signal }): Promise<LiveDayProgramme> =>
      request(
        api.GET('/live/channels/{channelId}/programmes', {
          params: { path: { channelId }, query: { day, tz } },
          signal,
        }),
      ),
    retry: false,
  });

export interface SearchParams {
  q?: string;
  genre?: string[];
  when?: 'now' | 'today' | 'tomorrow' | 'week';
  tz: string;
  group?: number[];
  favorites?: boolean;
}

/** The hits of a search over title and episode title, or the programmes of a genre (LS-05). */
export const programmeSearchQuery = (params: SearchParams) =>
  queryOptions({
    queryKey: [...programmeKeys.search, params] as const,
    queryFn: ({ signal }): Promise<LiveProgrammeSearchPage> =>
      request(
        api.GET('/live/programmes', { params: { query: { ...params, limit: 100 } }, signal }),
      ),
    placeholderData: keepPreviousData,
    retry: false,
  });

/** The details of a programme; 404 when it left the programme data (LS-06). */
export const programmeQuery = (ref: string) =>
  queryOptions({
    queryKey: programmeKeys.programme(ref),
    queryFn: ({ signal }): Promise<LiveProgramme> =>
      request(
        api.GET('/live/programmes/{programmeRef}', {
          params: { path: { programmeRef: ref } },
          signal,
        }),
      ),
    retry: false,
  });

/** The open reminders of the active profile by the start of the programme (LS-13). */
export const remindersQuery = queryOptions({
  queryKey: programmeKeys.reminders,
  queryFn: ({ signal }) =>
    request(api.GET('/live/reminders', { params: { query: { limit: REMINDER_PAGE } }, signal })),
  retry: false,
});

/** The image of a programme through the server, never from its source (09 9, SM-13). */
export const programmeImage = (
  image: LiveProgrammeCard['image'],
  size: 'w320' | 'w640' | 'w1280' = 'w640',
) =>
  image?.hash ? imageUrl({ url: image.url.replace(/\/w\d+(?=[/?]|$)/, `/${size}`) }) : undefined;

/** Reads the reminders and the details again after a reminder changed. */
function useRefreshReminders() {
  const client = useQueryClient();
  return (ref?: string) =>
    Promise.all([
      client.invalidateQueries({ queryKey: programmeKeys.reminders }),
      ref ? client.invalidateQueries({ queryKey: programmeKeys.programme(ref) }) : undefined,
    ]);
}

/** Sets a reminder for a future programme; the same programme again answers the open one. */
export function useCreateReminder() {
  const refresh = useRefreshReminders();
  return useMutation({
    mutationFn: ({
      programmeRef,
      leadMinutes,
    }: {
      programmeRef: string;
      leadMinutes: LiveReminderLead;
    }) => request(api.POST('/live/reminders', { body: { programmeRef, leadMinutes } })),
    onSettled: (_data, _error, { programmeRef }) => refresh(programmeRef),
  });
}

/** Changes the lead time of a reminder. */
export function useUpdateReminder() {
  const refresh = useRefreshReminders();
  return useMutation({
    mutationFn: ({
      id,
      leadMinutes,
    }: {
      id: string;
      leadMinutes: LiveReminderLead;
      ref?: string;
    }) =>
      request(
        api.PATCH('/live/reminders/{reminderId}', {
          params: { path: { reminderId: id } },
          body: { leadMinutes },
        }),
      ),
    onSettled: (_data, _error, { ref }) => refresh(ref),
  });
}

/** Removes a reminder. */
export function useDeleteReminder() {
  const refresh = useRefreshReminders();
  return useMutation({
    mutationFn: ({ id }: { id: string; ref?: string }) =>
      request(api.DELETE('/live/reminders/{reminderId}', { params: { path: { reminderId: id } } })),
    onSettled: (_data, _error, { ref }) => refresh(ref),
  });
}
