import { keepPreviousData, useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useDeferredValue } from 'react';
import { useTranslation } from 'react-i18next';
import { api, isApiError, request } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { clockOf } from '../time';
import { recordingKeys, type LiveRecordingCreate, type LiveRecordingPreview } from './api';
import { gb } from './format';

// The fields LD-01, LD-02 and LD-03 share (concept 28, 14 sections 5.1 to 5.3): the choices of pre-
// and post-roll with «Standard» of the administration, the refusals of the server in words, the
// preview of a recording and the line «Aufnahme von 20:13 bis 21:55 · etwa 6,4 GB».

/** The pre-roll choices in minutes (LD-01). */
export const PRE = [0, 1, 2, 5, 10, 15, 30] as const;
/** The post-roll choices in minutes (LD-01). */
export const POST = [0, 5, 10, 15, 30, 60] as const;
/** The choice «Standard»: nothing is sent, the server takes the default of the administration. */
export const DEFAULT = 'default';

/** The text of a refusal of the server, by its code. */
export function refusal(t: TFunction, error: unknown): string {
  if (isApiError(error)) {
    switch (error.code) {
      case 'live_programme_past':
        return t('live.recordings.plan.past');
      case 'live_no_epg':
        return t('live.recordings.plan.noEpg');
      case 'live_conflict':
        return t('live.recordings.plan.changed');
      case 'live_quota_full':
        return t('live.recordings.plan.quotaFull');
      case 'live_storage_full':
      case 'live_storage_unavailable':
        return t('live.recordings.plan.storage');
      default:
        break;
    }
  }
  return problemMessage(t, error);
}

/** The preview of a planned recording; it stores nothing (`previewLiveRecording`). */
export function useRecordingPreview(body: LiveRecordingCreate | null) {
  const deferred = useDeferredValue(body);
  return useQuery({
    queryKey: [...recordingKeys.all, 'preview', deferred] as const,
    queryFn: ({ signal }): Promise<LiveRecordingPreview> =>
      request(api.POST('/live/recordings/preview', { body: deferred!, signal })),
    enabled: deferred !== null,
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: 30_000,
  });
}

/** «Standard (2 Min.)» and the minutes. */
export function minuteOptions(
  t: TFunction,
  values: readonly number[],
  standard: number | undefined,
): { value: string; label: string }[] {
  return [
    ...(standard === undefined
      ? []
      : [{ value: DEFAULT, label: t('live.recordings.plan.standard', { minutes: standard }) }]),
    ...values.map((minutes) => ({
      value: String(minutes),
      label: t('live.recordings.plan.minutes', { count: minutes }),
    })),
  ];
}

/** Keeps a stored value that is not one of the choices (set elsewhere) choosable. */
export const withValue = (values: readonly number[], value: number | undefined) =>
  value === undefined || values.includes(value) ? values : [...values, value].sort((a, b) => a - b);

/** «Aufnahme von 20:13 bis 21:55 · etwa 6,4 GB». */
export function Summary({
  from,
  to,
  bytes,
}: {
  from: number;
  to: number;
  bytes: number | undefined;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const range = t('live.recordings.plan.summary', {
    from: clockOf(from, language),
    to: clockOf(to, language),
  });
  return (
    <p aria-live="polite">
      {bytes === undefined
        ? t('live.recordings.plan.summaryUnknown', { range })
        : t('live.recordings.plan.summarySize', { range, size: gb(bytes, language) })}
    </p>
  );
}
