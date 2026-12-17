import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Skeleton, Text } from '@/ui';
import { AriaButton, ComboField, FormDialog, TextField, type ComboFieldItem } from '@/ui/aria';
import {
  applyLiveSourceList,
  liveGroupsQuery,
  previewLiveSourceListQuery,
  type LiveGroupTarget,
  type LiveListApplied,
  type LiveListStep,
  type LiveListSummary,
} from '../queries';
import { applyLabel, targetValue, valueTarget } from './draft';
import { listChanged, listErrorText } from '../listErrors';
import { RemovalFacts } from '../RemovalFacts';
import styles from './SourceList.module.css';
import { listKey } from './useListDraft';

// «Übernehmen …» of a source's channel list (concept 31 package 14, 20.3.5, mockup «Übernehmen»):
// what joins with the viewers' group per chosen source group (ComboField with «Neue Gruppe «…»» and
// «Keine Gruppe»), the group for singly marked channels, «Nummern ab» with the numbers the server
// would give, and before anything leaves the offer the removal facts. The button names the action
// with its counts. A 409 `live_list_changed` previews anew and keeps the draft's steps.

/** The ComboField ids of the fixed entries. */
const ASK = 'newask';
const NONE = 'none';

interface ApplyDialogProps {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  sourceId: number;
  sourceName: string;
  steps: readonly LiveListStep[];
  onApplied: (applied: LiveListApplied) => void;
}

export function ApplyDialog({
  isOpen,
  onOpenChange,
  sourceId,
  sourceName,
  steps,
  onApplied,
}: ApplyDialogProps) {
  const { t } = useTranslation();
  return (
    <FormDialog
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      title={t('admin.tv.sourceList.apply.title', { name: sourceName })}
      size="wide"
    >
      {isOpen && (
        <ApplyForm
          sourceId={sourceId}
          steps={steps}
          onApplied={onApplied}
          onCancel={() => onOpenChange(false)}
        />
      )}
    </FormDialog>
  );
}

interface ApplyFormProps {
  sourceId: number;
  steps: readonly LiveListStep[];
  onApplied: (applied: LiveListApplied) => void;
  onCancel: () => void;
}

function ApplyForm({ sourceId, steps, onApplied, onCancel }: ApplyFormProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [numberText, setNumberText] = useState('');
  // «Nummern ab» takes 1 to 99999 (LiveListApply.numberFrom); «0» or «00000» is no number.
  const typedNumber = /^\d{1,5}$/.test(numberText.trim()) ? Number(numberText.trim()) : 0;
  const numberFrom = typedNumber >= 1 ? typedNumber : undefined;
  const numberInvalid = numberText.trim() !== '' && numberFrom === undefined;
  const [targets, setTargets] = useState<ReadonlyMap<number, string>>(() => new Map());
  const [single, setSingle] = useState<string | null>(null);
  const [refusal, setRefusal] = useState<string | null>(null);

  const preview = useQuery(
    previewLiveSourceListQuery(sourceId, {
      steps: [...steps],
      filter: {},
      limit: 1,
      numberFrom,
    }),
  );
  const page = preview.data;
  const summary: LiveListSummary | undefined = page?.summary;
  const groups = useQuery(liveGroupsQuery).data ?? [];
  const items: ComboFieldItem[] = groups.map((group) => ({
    id: `g:${group.id}`,
    label: group.name,
    ...(group.hidden ? { detail: t('admin.tv.groups.hiddenMark') } : {}),
  }));
  const fixed = (typed: string): ComboFieldItem[] =>
    typed
      ? groups.some((group) => group.name.toLocaleLowerCase() === typed.toLocaleLowerCase())
        ? []
        : [{ id: `new:${typed}`, label: t('admin.tv.groupPicker.newNamed', { name: typed }) }]
      : [
          {
            id: ASK,
            label: t('admin.tv.groupPicker.newAsk'),
            detail: t('admin.tv.groupPicker.newAskHint'),
          },
          { id: NONE, label: t('admin.tv.groupPicker.none') },
        ];
  // A suggested new group is shown as a fixed entry of its own.
  const suggested = (target: LiveGroupTarget): ComboFieldItem[] =>
    target.kind === 'new' && target.name
      ? [
          {
            id: `new:${target.name}`,
            label: t('admin.tv.groupPicker.newNamed', { name: target.name }),
          },
        ]
      : [];

  const apply = useMutation({
    mutationFn: () => {
      if (!page) throw new Error('no preview');
      return applyLiveSourceList(sourceId, {
        steps: [...steps],
        targets: [...targets].map(([sourceGroupId, value]) => ({
          sourceGroupId,
          target: valueTarget(value),
        })),
        single: page.summary?.singles ? valueTarget(single ?? NONE) : undefined,
        numberFrom,
        listVersion: page.listVersion,
      });
    },
    onSuccess: (applied) => {
      setRefusal(null);
      onApplied(applied);
    },
    onError: (error) => {
      setRefusal(listErrorText(t, error));
      // The list changed meanwhile: preview anew with the same steps, then «Übernehmen» again.
      if (listChanged(error)) void queryClient.invalidateQueries({ queryKey: listKey(sourceId) });
    },
  });

  if (preview.isPending) return <Skeleton shape="block" />;
  if (!summary) {
    return (
      <>
        <Notice tone="danger" title={listErrorText(t, preview.error)} />
        <div className={styles.dialogActions}>
          <AriaButton onPress={onCancel}>{t('common.close')}</AriaButton>
        </div>
      </>
    );
  }

  const added = summary.added;
  const removed = summary.removed;
  const restGroups = summary.groupsCount - summary.groups.length;
  const exceed = summary.numbersExceedMax;
  // The same conditions as the button's: Enter in a field must not send a second apply.
  const blocked = numberInvalid || exceed || preview.isFetching || apply.isPending;

  return (
    <form
      className={styles.applyForm}
      onSubmit={(event) => {
        event.preventDefault();
        if (!blocked) apply.mutate();
      }}
    >
      {added > 0 && (
        <section className={styles.applyPart} aria-labelledby="apply-joins">
          <h3 id="apply-joins" className={styles.factTitle}>
            {t('admin.tv.sourceList.apply.joins', { count: added })}
          </h3>
          {summary.groups.length > 0 && (
            <>
              <Text tone="secondary">
                {t('admin.tv.sourceList.apply.viaGroups', {
                  count: summary.groups.reduce((sum, group) => sum + group.added, 0),
                })}
              </Text>
              {summary.groups.map((group) => {
                const value = targets.get(group.id) ?? targetValue(group.suggestion);
                return (
                  <ComboField
                    key={group.id}
                    label={t('admin.tv.sourceList.apply.groupFor', { name: group.title })}
                    placeholder={t('admin.tv.groupPicker.placeholder')}
                    items={items}
                    fixedItems={(typed) =>
                      typed ? fixed(typed) : [...suggested(group.suggestion), ...fixed('')]
                    }
                    value={value}
                    onChange={(id) =>
                      setTargets((previous) => {
                        const next = new Map(previous);
                        if (id) next.set(group.id, id);
                        else next.delete(group.id);
                        return next;
                      })
                    }
                    promptIds={[ASK]}
                    openLabel={t('admin.tv.groupPicker.toggle')}
                    emptyLabel={t('admin.tv.sourceList.groups.empty')}
                    moreLabel={(hidden) => t('admin.tv.groupPicker.more', { count: hidden })}
                  />
                );
              })}
              {restGroups > 0 && (
                <Text tone="secondary">
                  {t('admin.tv.sourceList.apply.restGroups', { count: restGroups })}
                </Text>
              )}
            </>
          )}
          {summary.singles > 0 && (
            <ComboField
              label={t('admin.tv.sourceList.apply.singlesGroup', { count: summary.singles })}
              description={t('admin.tv.sourceList.apply.singlesHint')}
              placeholder={t('admin.tv.groupPicker.placeholder')}
              items={items}
              fixedItems={fixed}
              value={single ?? NONE}
              onChange={setSingle}
              promptIds={[ASK]}
              openLabel={t('admin.tv.groupPicker.toggle')}
              emptyLabel={t('admin.tv.sourceList.groups.empty')}
              moreLabel={(hidden) => t('admin.tv.groupPicker.more', { count: hidden })}
            />
          )}
          <TextField
            label={t('admin.tv.sourceList.apply.numbersFrom')}
            inputMode="numeric"
            value={numberText}
            maxLength={5}
            onChange={setNumberText}
            validationBehavior="aria"
            validate={() =>
              numberInvalid
                ? t('admin.tv.listErrors.numberFrom')
                : exceed
                  ? t('admin.tv.listErrors.numbers_exceed_max')
                  : null
            }
            description={
              summary.numberLast === undefined
                ? undefined
                : summary.numberLast === summary.numberFrom
                  ? t('admin.tv.sourceList.apply.numberOne', { number: summary.numberFrom })
                  : t('admin.tv.sourceList.apply.numbers', {
                      from: summary.numberFrom,
                      to: summary.numberLast,
                    })
            }
          />
          <Text tone="secondary">{t('admin.tv.sourceList.apply.fetch', { count: added })}</Text>
        </section>
      )}
      {summary.noLongerChosenCount > 0 && (
        <section className={styles.applyPart} aria-labelledby="apply-follow">
          <h3 id="apply-follow" className={styles.factTitle}>
            {t('admin.tv.sourceList.apply.followOffTitle')}
          </h3>
          <ul className={styles.factList}>
            {summary.noLongerChosen.map((group) => (
              <li key={group.id}>
                {t('admin.tv.sourceList.apply.followOff', { name: group.title })}
              </li>
            ))}
            {summary.noLongerChosenCount > summary.noLongerChosen.length && (
              <li>
                {t('admin.tv.sourceList.bar.moreUnchosen', {
                  count: summary.noLongerChosenCount - summary.noLongerChosen.length,
                })}
              </li>
            )}
          </ul>
        </section>
      )}
      {removed > 0 && summary.removal && (
        <section className={styles.applyPart} aria-labelledby="apply-leaves">
          <h3 id="apply-leaves" className={styles.factTitle}>
            {t('admin.tv.sourceList.apply.leaves', { count: removed })}
          </h3>
          <RemovalFacts facts={summary.removal} headingLevel={4} />
        </section>
      )}
      {refusal && (
        <Notice
          tone="danger"
          actions={
            <AriaButton variant="ghost" size="sm" onPress={() => setRefusal(null)}>
              {t('common.close')}
            </AriaButton>
          }
        >
          {refusal}
        </Notice>
      )}
      <div className={styles.dialogActions}>
        <AriaButton onPress={onCancel}>{t('common.cancel')}</AriaButton>
        <AriaButton type="submit" variant={removed > 0 ? 'danger' : 'primary'} isDisabled={blocked}>
          {applyLabel(t, summary)}
        </AriaButton>
      </div>
    </form>
  );
}
