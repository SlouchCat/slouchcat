import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { ButtonLink, Notice, Skeleton, TextLink } from '@/ui';
import { AdminPage, AriaButton, StatusRegion, afterRender, useStatusMessage } from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { clockText, codeText, liveProblem } from './format';
import { ImportView } from './ImportView';
import { targetsHref } from './netTargets';
import {
  applyHeldLiveImport,
  liveAdminKeys,
  liveImportQuery,
  liveSourceQuery,
  refreshLiveSource,
} from './queries';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/sources/$sourceId/import/$importId');

/**
 * LA-04, the result or the preview of an import run (15 section 3.4, stage 1a); since stage 1b a
 * held back list with «Liste trotzdem so übernehmen» and «So lassen».
 */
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
  const number = new Intl.NumberFormat(locale);
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 });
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
  const heldActions = useRef<HTMLSpanElement>(null);
  const apply = useMutation({
    mutationFn: () => applyHeldLiveImport(importId),
    onSuccess: async () => {
      setMessage(t('admin.live.import.held.applying', { name: source.data?.name ?? '' }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources });
      await queryClient.invalidateQueries({ queryKey: liveImportQuery(importId).queryKey });
    },
  });
  const data = run.data;
  const held = data?.outcome === 'held' ? data.heldReason : undefined;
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
        {data?.outcome === 'held' && (
          <Notice
            tone="warning"
            live={false}
            title={
              held?.kind === 'renamed'
                ? t('admin.live.import.held.renamed', {
                    count: held.after,
                    after: number.format(held.after),
                    before: number.format(held.before),
                  })
                : t('admin.live.import.held.missing', {
                    percent:
                      held && held.before > 0
                        ? percent.format((held.before - held.after) / held.before)
                        : '–',
                  })
            }
            actions={
              <span ref={heldActions} className={styles.actions}>
                {apply.isSuccess ? (
                  <TextLink href={`${paths.adminLiveSources}?open=${sourceId}`}>
                    {t('admin.live.import.held.toSource')}
                  </TextLink>
                ) : (
                  <>
                    <AriaButton
                      variant="primary"
                      isPending={apply.isPending}
                      onPress={() =>
                        apply.mutate(undefined, {
                          // The button gives way to «Zur Quelle»; the focus follows it.
                          onSuccess: () =>
                            void afterRender().then(() =>
                              heldActions.current?.querySelector<HTMLElement>('a[href]')?.focus(),
                            ),
                        })
                      }
                    >
                      {t('admin.live.import.held.apply')}
                    </AriaButton>
                    <ButtonLink
                      href={`${paths.adminLiveSources}?open=${sourceId}`}
                      variant="secondary"
                    >
                      {t('admin.live.import.held.keep')}
                    </ButtonLink>
                  </>
                )}
              </span>
            }
          >
            {apply.isSuccess
              ? t('admin.live.import.held.applied')
              : t('admin.live.import.held.body')}
          </Notice>
        )}
        {apply.error && <Notice tone="danger" title={liveProblem(t, apply.error)} />}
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
