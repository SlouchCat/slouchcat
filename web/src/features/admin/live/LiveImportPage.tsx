import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { ButtonLink, Notice, Skeleton, TextLink } from '@/ui';
import {
  AdminPage,
  AriaButton,
  ConfirmDialog,
  StatusRegion,
  afterDialogsClosed,
  afterRender,
  focusTitleIfLost,
  useStatusMessage,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { clockText, codeText, liveProblem } from './format';
import { ImportView } from './ImportView';
import { ProposalButton } from './NetTargetProposal';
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
  const params = route.useParams();
  const sourceId = Number(params.sourceId);
  const importId = Number(params.importId);
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const titleRef = useRef<HTMLHeadingElement>(null);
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
  // What taking over the held list changes: the channels that would go, or the new names.
  const affected = held ? (held.kind === 'renamed' ? held.after : held.before - held.after) : 0;
  const [confirming, setConfirming] = useState(false);
  const applyNow = () =>
    apply.mutate(undefined, {
      // The button gives way to «Zur Quelle»; the focus follows it.
      onSuccess: () =>
        void afterRender().then(() =>
          heldActions.current?.querySelector<HTMLElement>('a[href]')?.focus(),
        ),
    });
  const title = t('admin.live.import.heading', {
    name: source.data?.name ?? '',
    time: data ? clockText(data.startedAt, now, locale) : '',
  });
  return (
    <AdminPage title={title} help={t('admin.live.import.intro')} titleRef={titleRef}>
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
                    share:
                      held && held.before > 0
                        ? number.format(Math.round((affected / held.before) * 100))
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
                    {/* Leaving it as it is changes nothing: the main button. */}
                    <ButtonLink
                      href={`${paths.adminLiveSources}?open=${sourceId}`}
                      variant="primary"
                    >
                      {t('admin.live.import.held.keep')}
                    </ButtonLink>
                    <AriaButton
                      variant="secondary"
                      isPending={apply.isPending}
                      onPress={() => setConfirming(true)}
                    >
                      {t(
                        held?.kind === 'renamed'
                          ? 'admin.live.import.held.applyRenamed'
                          : 'admin.live.import.held.applyMissing',
                        { count: affected, number: number.format(affected) },
                      )}
                    </AriaButton>
                  </>
                )}
              </span>
            }
          >
            {apply.isSuccess
              ? t('admin.live.import.held.applied')
              : t(
                  held?.kind === 'renamed'
                    ? 'admin.live.import.held.bodyRenamed'
                    : 'admin.live.import.held.bodyMissing',
                )}
          </Notice>
        )}
        <ConfirmDialog
          isOpen={confirming}
          onOpenChange={setConfirming}
          tone="danger"
          title={t('admin.live.import.held.confirmTitle', { name: source.data?.name ?? '' })}
          body={t(
            held?.kind === 'renamed'
              ? 'admin.live.import.held.confirmRenamed'
              : 'admin.live.import.held.confirmMissing',
            { count: affected, number: number.format(affected) },
          )}
          confirmLabel={t('admin.live.import.held.confirmAction')}
          cancelLabel={t('common.cancel')}
          onConfirm={applyNow}
        />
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
            source={source.data}
            freeTargets={
              // The proposal of the server once the source is read (ninth addendum to question 37).
              source.data ? (
                <ProposalButton
                  source={source.data}
                  onDone={async (text) => {
                    setMessage(text);
                    await afterDialogsClosed();
                    focusTitleIfLost(titleRef);
                  }}
                />
              ) : (
                <ButtonLink href={targetsHref(sourceId)} variant="secondary" icon="home">
                  {t('admin.live.netTargets.free')}
                </ButtonLink>
              )
            }
          />
        )}
      </div>
    </AdminPage>
  );
}
