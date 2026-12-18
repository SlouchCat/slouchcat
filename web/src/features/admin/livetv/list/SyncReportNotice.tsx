import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { ButtonLink, Notice } from '@/ui';
import { AriaButton } from '@/ui/aria';
import type { LiveSource, LiveSyncReport } from '../queries';
import { reportLine } from './syncReport';

/** Whether a sync report names something new to look at in the channel list. */
export const hasNew = (report: LiveSyncReport) =>
  [report.newChosen, report.newMarked, report.newOther, report.newGroups].some(
    (part) => (part?.channels ?? 0) > 0,
  );

interface SyncReportNoticeProps {
  source: LiveSource;
  report: LiveSyncReport;
  /** «Schliessen» runs for this report. */
  dismissing: boolean;
  onDismiss: () => void;
  /** «Neue zeigen» into the channel list; left out on the channel list itself. */
  showNew?: boolean;
}

/**
 * The result of the last sync of a source (concept 31 package 14, 20.3.4; mockup «Quellen» and the
 * head of «Senderliste»): one sentence from the server's numbers, «Neue zeigen» when something new
 * waits in the channel list, and «Schliessen». It stays until closed or replaced by the next sync.
 */
export function SyncReportNotice({
  source,
  report,
  dismissing,
  onDismiss,
  showNew = true,
}: SyncReportNoticeProps) {
  const { t, i18n } = useTranslation();
  return (
    <Notice
      tone="info"
      live={false}
      title={source.name}
      actions={
        <>
          {showNew && hasNew(report) && (
            <ButtonLink
              size="sm"
              href={paths.adminTvSource(source.id, { isNew: true })}
              aria-label={t('admin.tv.syncReport.showNewLabel', { name: source.name })}
            >
              {t('admin.tv.syncReport.showNew')}
            </ButtonLink>
          )}
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.syncReport.dismissLabel', { name: source.name })}
            isPending={dismissing}
            onPress={onDismiss}
          >
            {t('common.close')}
          </AriaButton>
        </>
      }
    >
      {reportLine(t, report, intlLocale(i18n.language))}
    </Notice>
  );
}
