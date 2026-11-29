import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { ButtonLink, Notice, Skeleton, TextLink } from '@/ui';
import { AdminPage, AriaButton, StatusRegion, useStatusMessage } from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { clockText, codeText, liveProblem } from './format';
import { ImportView } from './ImportView';
import { targetsHref } from './netTargets';
import { liveAdminKeys, liveImportQuery, liveSourceQuery, refreshLiveSource } from './queries';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/sources/$sourceId/import/$importId');

/** LA-04, the result or the preview of an import run (15 section 3.4, stage 1a). */
export function LiveImportPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.import.title')}>
      <ImportContent />
    </AdminOnly>
  );
}

function ImportContent() {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const params = route.useParams();
  const sourceId = Number(params.sourceId);
  const importId = Number(params.importId);
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const source = useQuery(liveSourceQuery(sourceId));
  const run = useQuery({
    ...liveImportQuery(importId),
    refetchInterval: (query) => (query.state.data?.outcome === 'running' ? 2000 : false),
  });
  const retry = useMutation({
    mutationFn: () => refreshLiveSource(sourceId),
    onSuccess: async () => {
      setMessage(t('admin.live.sources.refreshing', { name: source.data?.name ?? '' }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources });
    },
  });
  const data = run.data;
  const title = t('admin.live.import.heading', {
    name: source.data?.name ?? '',
    time: data ? clockText(data.startedAt, now, locale) : '',
  });
  return (
    <AdminPage title={title} help={t('admin.live.import.intro')}>
      <div className={styles.page}>
        <StatusRegion message={message} />
        <span>
          <TextLink href={`${paths.adminLiveSources}?open=${sourceId}`}>
            {t('admin.live.import.back')}
          </TextLink>
        </span>
        {(run.isError || source.isError) && (
          <Notice tone="danger" title={liveProblem(t, run.error ?? source.error)} />
        )}
        {retry.error && <Notice tone="danger" title={liveProblem(t, retry.error)} />}
        {run.isPending && <Skeleton shape="block" />}
        {data?.outcome === 'failed' && (
          <Notice
            tone="danger"
            live={false}
            title={t('admin.live.import.failedTitle', {
              reason: [
                codeText(t, data.error),
                data.errorLine !== undefined
                  ? t('admin.live.test.line', { line: data.errorLine })
                  : undefined,
              ]
                .filter(Boolean)
                .join(' '),
            })}
            actions={
              <AriaButton icon="refresh" isPending={retry.isPending} onPress={() => retry.mutate()}>
                {t('admin.live.import.retry')}
              </AriaButton>
            }
          >
            {t('admin.live.import.failedBody', { count: source.data?.counts.channels ?? 0 })}
          </Notice>
        )}
        {data?.outcome === 'running' && (
          <Notice tone="info" title={t('admin.live.sources.importState.running')} />
        )}
        {data && data.outcome !== 'failed' && (
          <ImportView
            run={data}
            localNotAllowed={source.data?.localNotAllowed}
            freeTargets={
              <ButtonLink href={targetsHref(sourceId)} variant="secondary" icon="home">
                {t('admin.live.netTargets.free')}
              </ButtonLink>
            }
          />
        )}
      </div>
    </AdminPage>
  );
}
