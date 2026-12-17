import { useMutation, useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, FormDialog } from '@/ui/aria';
import {
  liveChannelsDryRunQuery,
  updateLiveChannelsOnce,
  type LiveChannelsUpdated,
  type LiveRemovalFacts,
  type LiveSource,
} from '../queries';
import { bulkRefusal, type BulkTarget } from './bulk';
import styles from './Channels.module.css';

const quoted = (t: TFunction, names: readonly string[]) =>
  names.map((name) => `«${name}»`).join(t('admin.tv.removal.listSeparator'));

/**
 * The facts of channels that leave the offer (the mockup's `removalFacts`, the server's
 * `LiveRemovalFacts`): who watches, what is lost, what stays stored, and what of each source
 * stays in the offer.
 */
export function RemovalFacts({
  facts,
  numberOf,
}: {
  facts: LiveRemovalFacts;
  numberOf: (channelName: string) => number | undefined;
}) {
  const { t } = useTranslation();
  const sep = t('admin.tv.removal.listSeparator');
  const moreWatching = facts.watchingCount - facts.watching.length;
  const kept = [
    ...(facts.keptNames > 0 ? [t('admin.tv.removal.keptNames', { count: facts.keptNames })] : []),
    ...(facts.keptMappings > 0
      ? [t('admin.tv.removal.keptMappings', { count: facts.keptMappings })]
      : []),
  ];
  const exceptionNames = facts.exceptions.map((group) => group.title);
  const moreExceptions = facts.exceptionsCount - exceptionNames.length;
  return (
    <div className={styles.facts}>
      {facts.watchingCount > 0 && (
        <section className={styles.fact} data-tone="danger">
          <h3 className={styles.factTitle}>{t('admin.tv.removal.watchingTitle')}</h3>
          <ul className={styles.plain}>
            {facts.watching.map((viewer) => {
              const number = numberOf(viewer.channelName);
              const words = { who: viewer.profileName, channel: viewer.channelName };
              return (
                <li key={`${viewer.profileName}-${viewer.channelName}-${viewer.since}`}>
                  {number === undefined
                    ? t('admin.tv.removal.watchingNoNumber', words)
                    : t('admin.tv.removal.watching', { ...words, number })}
                </li>
              );
            })}
            {moreWatching > 0 && (
              <li>{t('admin.tv.removal.watchingMore', { count: moreWatching })}</li>
            )}
          </ul>
        </section>
      )}
      <section className={styles.fact}>
        <h3 className={styles.factTitle}>{t('admin.tv.removal.losesTitle')}</h3>
        <ul className={styles.plain}>
          {facts.numbers === 1 && facts.numberLow !== undefined && (
            <li>{t('admin.tv.removal.numberFree', { number: facts.numberLow })}</li>
          )}
          {facts.numbers > 1 && (
            <li>
              {t('admin.tv.removal.numbersFree', {
                count: facts.numbers,
                from: facts.numberLow,
                to: facts.numberHigh,
              })}
            </li>
          )}
          {facts.ownGroups.length > 0 && (
            <li>
              {t('admin.tv.removal.ownGroups', {
                list: facts.ownGroups
                  .map((group) =>
                    t('admin.tv.removal.ownGroup', { count: group.channels, name: group.name }),
                  )
                  .join(sep),
              })}
            </li>
          )}
          {facts.keepWarm > 0 && (
            <li>{t('admin.tv.removal.keepWarm', { count: facts.keepWarm })}</li>
          )}
          {facts.droppedGroupsCount > 0 && (
            <li>
              {facts.droppedGroups.length === facts.droppedGroupsCount
                ? t('admin.tv.removal.emptyGroupsNamed', {
                    count: facts.droppedGroupsCount,
                    names: quoted(t, facts.droppedGroups),
                  })
                : t('admin.tv.removal.emptyGroups', { count: facts.droppedGroupsCount })}
            </li>
          )}
          <li>{t('admin.tv.removal.noFetch')}</li>
        </ul>
      </section>
      <section className={styles.fact}>
        <h3 className={styles.factTitle}>{t('admin.tv.removal.keptTitle')}</h3>
        <ul className={styles.plain}>
          <li>
            {kept.length === 0
              ? t('admin.tv.removal.keptGeneric')
              : t('admin.tv.removal.kept', {
                  items:
                    kept.length === 2
                      ? t('admin.tv.removal.keptAnd', { first: kept[0], second: kept[1] })
                      : kept[0],
                })}
          </li>
          <li>{t('admin.tv.removal.stillInList')}</li>
          {exceptionNames.length > 0 && (
            <li>
              {moreExceptions > 0
                ? t('admin.tv.removal.exceptionsMore', {
                    names: quoted(t, exceptionNames),
                    count: moreExceptions,
                  })
                : exceptionNames.length === 1
                  ? t('admin.tv.removal.exceptionsOne', { name: exceptionNames[0] })
                  : t('admin.tv.removal.exceptionsMany', { names: quoted(t, exceptionNames) })}
            </li>
          )}
        </ul>
      </section>
      {facts.remaining.map((source) => {
        const shown = source.groups
          .map((group) =>
            t('admin.tv.removal.staysGroup', { name: group.name, count: group.channels }),
          )
          .join(sep);
        return (
          <section key={source.sourceId} className={styles.fact} data-tone="ok">
            <h3 className={styles.factTitle}>
              {source.channels > 0
                ? `${t('admin.tv.removal.stays', { count: source.channels })} · ${source.sourceName}`
                : `${t('admin.tv.removal.staysNone')} · ${source.sourceName}`}
            </h3>
            {source.channels > 0 && shown && <p className={styles.factText}>{shown}</p>}
          </section>
        );
      })}
    </div>
  );
}

interface TakeOutDialogProps {
  target: BulkTarget;
  numberOf: (channelName: string) => number | undefined;
  sources: readonly LiveSource[];
  onClose: () => void;
  onDone: (result: LiveChannelsUpdated) => void;
}

/**
 * «Aus dem Angebot nehmen …» always asks (the mockup's «Bestätigung»): the facts of the server's
 * dry run, then the danger button that names the action and the count.
 */
export function TakeOutDialog({ target, numberOf, sources, onClose, onDone }: TakeOutDialogProps) {
  const { t } = useTranslation();
  const plan = useQuery(liveChannelsDryRunQuery({ ...target.body, takeOut: true }));
  const take = useMutation({
    mutationFn: () => updateLiveChannelsOnce({ ...target.body, takeOut: true }),
    onSuccess: onDone,
  });
  const failure = take.error ?? plan.error;
  const refusal = failure ? bulkRefusal(t, failure, sources) : null;
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      size="wide"
      title={t('admin.tv.channelList.takeOutDialog.title', { count: target.count })}
      initialFocus="[data-dialog-cancel]"
    >
      <div className={styles.form}>
        {refusal && (
          <Notice tone="danger" title={refusal.title}>
            {refusal.text}
          </Notice>
        )}
        {plan.data?.removal ? (
          <RemovalFacts facts={plan.data.removal} numberOf={numberOf} />
        ) : (
          plan.isPending && <Skeleton shape="block" />
        )}
        {plan.data?.skipped ? (
          <Notice tone="info" live={false}>
            {t('admin.tv.channelList.bulk.done.skippedSingle', { count: plan.data.skipped })}
          </Notice>
        ) : null}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" data-dialog-cancel="" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            variant="danger"
            isPending={take.isPending}
            isDisabled={!plan.isSuccess}
            onPress={() => take.mutate()}
          >
            {t('admin.tv.channelList.takeOutDialog.confirm', {
              count: plan.data?.updated ?? target.count,
            })}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}
