import { useNavigate } from '@tanstack/react-router';
import type { MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import itemStyles from '@/features/catalog/ItemPage.module.css';
import { Notice, Skeleton, SpatialButtonLink, SpatialGroup, SpatialPage } from '@/ui';

// The states of the page of a recording and of a series without their content (code review
// B5/B6, hint 9): loading, not there (404), and gone after an action on the page.

/** The way back after the recording or the last episode went: the fixed target of the focus. */
export const GONE_KEY = 'recording-gone';

/** The page while the recording or the series is on its way. */
export function RecordingSkeleton() {
  return (
    <main className={itemStyles.detail} aria-busy="true">
      <div className={itemStyles.loading}>
        <Skeleton shape="title" />
        <Skeleton shape="line" />
        <Skeleton shape="block" />
      </div>
    </main>
  );
}

const plainClick = (event: MouseEvent) =>
  event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;

/**
 * A sentence and «Zu den Aufnahmen»: the recording or series is not there (404, 9.3, rule 12), or
 * it went by an action on this page (`replace`: the way back takes the place of the page in the
 * history, so Back does not lead to what is gone, hint 3). The sentence is a polite live region;
 * the focus waits on the way back.
 */
export function RecordingNotice({ title, replace = false }: { title: string; replace?: boolean }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const href = paths.tvRecordings();
  return (
    <SpatialPage defaultFocusKey={GONE_KEY}>
      <main className={`${itemStyles.detail} ${itemStyles.message}`}>
        <Notice
          tone="info"
          title={title}
          actions={
            <SpatialGroup>
              <SpatialButtonLink
                focusKey={GONE_KEY}
                href={href}
                variant="primary"
                icon="back"
                onClick={
                  replace
                    ? (event) => {
                        if (!plainClick(event)) return;
                        event.preventDefault();
                        void navigate({ href, replace: true });
                      }
                    : undefined
                }
              >
                {t('liveTv.recordings.detail.toRecordings')}
              </SpatialButtonLink>
            </SpatialGroup>
          }
        />
      </main>
    </SpatialPage>
  );
}
