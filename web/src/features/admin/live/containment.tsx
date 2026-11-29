import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Notice } from '@/ui';
import type { LiveContainmentState, StripTile } from './types';

/** The reasons the server names; another code is said in general words. */
const REASONS = new Set(['landlock_missing', 'seccomp_missing']);

export function containmentReason(t: TFunction, containment: LiveContainmentState): string {
  return containment.reason && REASONS.has(containment.reason)
    ? t(
        `admin.live.containment.reason.${containment.reason}` as 'admin.live.containment.reason.landlock_missing',
      )
    : t('admin.live.containment.reason.other');
}

/**
 * «FFmpeg-Sperre» in the strip of LA-01: «aktiv», or «Eindämmung nicht verfügbar» with the
 * consequence (12 SM-22, 04 T-27; E-28-04 (b): transcoding only with the containment in force,
 * there is no switch for transcoding without it).
 */
export function containmentTile(
  t: TFunction,
  containment: LiveContainmentState | undefined,
): StripTile {
  const base = { key: 'containment', label: t('admin.live.containment.label') };
  if (!containment) return { ...base, value: '–' };
  return containment.state === 'available'
    ? {
        ...base,
        value: t('admin.live.containment.active'),
        note: t('admin.live.containment.activeNote'),
      }
    : {
        ...base,
        value: t('admin.live.containment.unavailable'),
        note: t('admin.live.containment.unavailableNote'),
        tone: 'danger' as const,
      };
}

/** The same state as a notice with the reason, only while the containment is missing. */
export function ContainmentNotice({ containment }: { containment: LiveContainmentState }) {
  const { t } = useTranslation();
  if (containment.state === 'available') return null;
  return (
    <Notice tone="warning" live={false} title={t('admin.live.containment.noticeTitle')}>
      {t('admin.live.containment.noticeBody', { reason: containmentReason(t, containment) })}
    </Notice>
  );
}
