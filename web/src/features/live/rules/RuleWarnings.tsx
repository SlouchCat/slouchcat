import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import type { LiveWarning } from '../recordings/api';
import { warningKind, warningText } from '../recordings/format';
import { noticeTone } from '../recordings/WarningNotices';
import type { LiveRulePreviewItem } from './api';

// LD-07 inside LD-02 and LD-03 «wiederkehrend» (14 sections 5.2, 5.3, 5.7): the warnings of the
// preview of a rule before it is stored. A rule has no single appointment, so the change of the
// clock (`dst_gap`) and an overlap say «ein Termin»; the others read as on LS-12 with the first
// coming appointment. They never stop the saving.

export function RuleWarnings({
  warnings,
  first,
  title,
}: {
  warnings: readonly LiveWarning[];
  first: LiveRulePreviewItem | undefined;
  title: string;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  return warnings.map((warning) => {
    let text: string;
    if (warning.kind === 'dst_gap') text = t('live.rules.warning.dst_gap');
    else if (warning.kind === 'overlap') text = t('live.rules.warning.overlap');
    else
      text = warningText(
        t,
        warning,
        {
          title,
          channelName: first?.channelName ?? '',
          start: first?.start ?? 0,
          end: first?.end,
        },
        language,
      );
    return (
      <Notice
        key={`${warning.kind}-${warning.otherRecordingId ?? ''}`}
        tone={noticeTone(warning.severity)}
        title={warningKind(t, warning.kind)}
      >
        {text}
      </Notice>
    );
  });
}
