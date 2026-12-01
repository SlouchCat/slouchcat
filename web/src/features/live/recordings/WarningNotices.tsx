import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import type { LiveRecordingBrief, LiveWarning } from './api';
import { warningKind, warningText } from './format';

// LD-07 «Konflikt oder Warnung» (concept 28, 14 section 5.7): the warnings of an appointment as a
// `Notice` inside LD-01 and LD-03 before the profile saves, the same words as on LS-12. They never
// stop the planning; the server decides at the start (E-4).

/** The tone of a notice for the severity the server names. */
export const noticeTone = (severity: LiveWarning['severity']) =>
  severity === 'danger' ? 'danger' : severity === 'warning' ? 'warning' : 'info';

export function WarningNotices({
  warnings,
  row,
}: {
  warnings: readonly LiveWarning[];
  row: Pick<LiveRecordingBrief, 'title' | 'channelName' | 'start' | 'end' | 'adjustedFrom'>;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  return warnings.map((warning) => (
    <Notice
      key={`${warning.kind}-${warning.otherRecordingId ?? ''}`}
      tone={noticeTone(warning.severity)}
      title={warningKind(t, warning.kind)}
    >
      {warningText(t, warning, row, language)}
    </Notice>
  ));
}
