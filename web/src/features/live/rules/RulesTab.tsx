import { useInfiniteQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { Button, ButtonLink, Notice, Skeleton } from '@/ui';
import recordingStyles from '../recordings/Recordings.module.css';
import { ruleListQuery, type LiveRuleKind } from './api';
import { RuleTable, type RuleActions } from './RuleTable';

// The tabs «Serien» and «Wiederkehrend» of LS-11 (concept 28, 14 section 3.11): the own rules of
// one kind with «Ändern» (LD-02 or LD-03) and «Beenden» (LD-06), or the empty state: «Keine
// Serienaufnahmen. Öffne eine Sendung und wähle ‹Serie aufnehmen›.» with «Zum Programm», «Keine
// wiederkehrenden Aufnahmen.» with «Neue Aufnahme».

export function RulesTab({
  kind,
  actions,
  onCreate,
}: {
  kind: LiveRuleKind;
  actions: RuleActions;
  /** «Neue Aufnahme» of the empty recurring tab (LD-03). */
  onCreate: () => void;
}) {
  const { t } = useTranslation();
  const list = useInfiniteQuery(ruleListQuery(kind));
  const rules = list.data?.pages.flatMap((page) => page.items) ?? [];
  return (
    <div className={recordingStyles.tabBody} aria-busy={list.isPending || undefined}>
      {list.isPending && <Skeleton shape="block" />}
      {list.isError && (
        <Notice
          tone="danger"
          title={problemMessage(t, list.error)}
          actions={
            <div className={recordingStyles.actionRow}>
              <Button variant="secondary" icon="refresh" onPress={() => void list.refetch()}>
                {t('live.errors.retry')}
              </Button>
            </div>
          }
        />
      )}
      {list.isSuccess && rules.length === 0 && (
        <Notice
          title={t(`live.rules.empty.${kind}`)}
          actions={
            <div className={recordingStyles.actionRow}>
              {kind === 'series' ? (
                <ButtonLink variant="secondary" href={paths.liveGuide}>
                  {t('live.programme.toGuide')}
                </ButtonLink>
              ) : (
                <Button variant="secondary" icon="plus" onPress={onCreate}>
                  {t('live.recordings.newRecording')}
                </Button>
              )}
            </div>
          }
        >
          {kind === 'series' ? t('live.rules.empty.seriesBody') : undefined}
        </Notice>
      )}
      {rules.length > 0 && (
        <RuleTable
          rules={rules}
          kind={kind}
          caption={t(`live.rules.caption.${kind}`)}
          actions={actions}
        />
      )}
      {list.hasNextPage && (
        <div className={recordingStyles.actionRow}>
          <Button
            variant="secondary"
            isDisabled={list.isFetchingNextPage}
            onPress={() => void list.fetchNextPage()}
          >
            {t('live.recordings.more')}
          </Button>
        </div>
      )}
    </div>
  );
}
