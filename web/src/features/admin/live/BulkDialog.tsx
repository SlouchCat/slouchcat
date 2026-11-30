import { useMutation, useQueries } from '@tanstack/react-query';
import { useMemo, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, SelectField, Text } from '@/ui';
import { AriaButton, Form, FormDialog, RadioGroup, TextField } from '@/ui/aria';
import { liveProblem } from './format';
import { bulkUpdateLiveChannels, liveChannelQuery } from './queries';
import { CATEGORIES, type ChannelSort } from './search';
import type {
  LiveBulkFilter,
  LiveBulkRequest,
  LiveBulkResult,
  LiveCategory,
  LiveGroup,
} from './types';
import styles from './Live.module.css';

/**
 * The actions of the BulkBar (LA-05, stage 1b), each with its own small dialog. «Kategorie …» holds
 * adding and removing in one dialog; the receiving strategy («Empfang …») follows in stage 3.
 */
export const BULK_ACTIONS = [
  'enable',
  'disable',
  'add_group',
  'remove_group',
  'country',
  'language',
  'category',
  'numbers',
] as const;
export type BulkAction = (typeof BULK_ACTIONS)[number];

/** The chosen channels: their ids, or every match of the filters («Alle 412 Treffer»). */
export type BulkTarget = { ids: number[] } | { filter: LiveBulkFilter };

interface BulkDialogProps {
  action: BulkAction;
  target: BulkTarget;
  /** How many channels the target holds, for «Gilt für 23 Sender.». */
  count: number;
  /** The order of the table, the order «Nummern vergeben» counts in. */
  sort: ChannelSort;
  groups: readonly LiveGroup[];
  onClose: () => void;
  /** After the change: the table reads its rows anew and the page announces `message`. */
  onDone: (message: string) => Promise<void> | void;
}

interface Draft {
  groupId: string;
  value: string;
  categoryMode: 'add' | 'remove';
  category: LiveCategory;
  start: string;
  step: string;
  overwrite: boolean;
}

const digits = (value: string, max: number) => value.replace(/\D/g, '').slice(0, max);

/**
 * One action on many channels (LA-05 «Massenbearbeitung»): a field, the sentence «Gilt für 23
 * Sender.» and «Anwenden». The server changes them in one transaction and locks every field it
 * sets, so an import keeps it. A number another channel holds is no silent overwrite: those
 * channels stay as they were and the dialog lists them with the channel that holds the number.
 */
export function BulkDialog({
  action,
  target,
  count,
  sort,
  groups,
  onClose,
  onDone,
}: BulkDialogProps) {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const [draft, setDraft] = useState<Draft>(() => ({
    groupId: groups[0] ? String(groups[0].id) : '',
    value: '',
    categoryMode: 'add',
    category: CATEGORIES[0],
    start: '1',
    step: '1',
    overwrite: true,
  }));
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) =>
    setDraft((previous) => ({ ...previous, [key]: value }));
  const [partial, setPartial] = useState<LiveBulkResult | null>(null);

  const body = (): LiveBulkRequest => {
    // `sort` is the order «Nummern vergeben» counts in; the other actions ignore it.
    const base: Pick<LiveBulkRequest, 'ids' | 'filter' | 'sort'> =
      'ids' in target ? { ids: target.ids, sort } : { filter: target.filter, sort };
    switch (action) {
      case 'enable':
      case 'disable':
        return { ...base, action };
      case 'add_group':
      case 'remove_group':
        return { ...base, action, groupId: Number(draft.groupId) };
      case 'country':
        return { ...base, action: 'set_country', value: draft.value.trim().toUpperCase() };
      case 'language':
        return { ...base, action: 'set_language', value: draft.value.trim().toLowerCase() };
      case 'category':
        return {
          ...base,
          action: draft.categoryMode === 'add' ? 'add_category' : 'remove_category',
          value: draft.category,
        };
      case 'numbers':
        return {
          ...base,
          action: 'assign_numbers',
          numbers: {
            start: Number(draft.start),
            step: Number(draft.step),
            overwrite: draft.overwrite,
          },
        };
    }
  };
  const apply = useMutation({
    mutationFn: () => bulkUpdateLiveChannels(body()),
    onSuccess: async (result) => {
      const message =
        action === 'numbers'
          ? t('admin.live.bulk.numbered', {
              count: result.changed,
              number: number.format(result.changed),
            })
          : t('admin.live.bulk.changed', {
              count: result.changed,
              number: number.format(result.changed),
            });
      await onDone(message);
      if (result.errors.length > 0) setPartial(result);
      else onClose();
    },
  });

  const noGroup = (action === 'add_group' || action === 'remove_group') && groups.length === 0;
  const startValid = Number(draft.start) >= 1 && Number(draft.step) >= 1;
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (noGroup || (action === 'numbers' && !startValid)) return;
    apply.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(`admin.live.bulk.title.${action}`)}
    >
      {partial ? (
        <div className={styles.stack}>
          <BulkErrors result={partial} />
          <span className={styles.footer}>
            <span />
            <AriaButton variant="primary" onPress={onClose}>
              {t('admin.live.bulk.close')}
            </AriaButton>
          </span>
        </div>
      ) : (
        <Form className={styles.stack} onSubmit={onSubmit}>
          <BulkFields action={action} draft={draft} set={set} groups={groups} sort={sort} />
          {noGroup && <Text tone="secondary">{t('admin.live.bulk.noGroups')}</Text>}
          <Text>
            {t('ids' in target ? 'admin.live.bulk.appliesTo' : 'admin.live.bulk.appliesToMatches', {
              count,
              number: number.format(count),
            })}
          </Text>
          {apply.error && <Notice tone="danger" title={liveProblem(t, apply.error)} />}
          <span className={styles.footer}>
            <span />
            <span className={styles.actions}>
              <AriaButton variant="ghost" onPress={onClose}>
                {t('common.cancel')}
              </AriaButton>
              <AriaButton
                type="submit"
                variant="primary"
                isPending={apply.isPending}
                isDisabled={noGroup}
              >
                {t(action === 'numbers' ? 'admin.live.bulk.assign' : 'admin.live.bulk.apply')}
              </AriaButton>
            </span>
          </span>
        </Form>
      )}
    </FormDialog>
  );
}

function BulkFields({
  action,
  draft,
  set,
  groups,
  sort,
}: {
  action: BulkAction;
  draft: Draft;
  set: <K extends keyof Draft>(key: K, value: Draft[K]) => void;
  groups: readonly LiveGroup[];
  sort: ChannelSort;
}) {
  const { t } = useTranslation();
  switch (action) {
    case 'enable':
      return <Text tone="secondary">{t('admin.live.bulk.enableBody')}</Text>;
    case 'disable':
      return <Text tone="secondary">{t('admin.live.bulk.disableBody')}</Text>;
    case 'add_group':
    case 'remove_group':
      return groups.length === 0 ? null : (
        <SelectField
          label={t('admin.live.bulk.group')}
          value={draft.groupId}
          options={groups.map((group) => ({ value: String(group.id), label: group.name }))}
          onChange={(value) => set('groupId', value)}
        />
      );
    case 'country':
      return (
        <TextField
          name="country"
          label={t('admin.live.editor.country')}
          description={t('admin.live.bulk.countryHelp')}
          value={draft.value}
          onChange={(value) => set('value', value.replace(/[^A-Za-z]/g, '').slice(0, 2))}
          autoComplete="off"
          autoFocus
        />
      );
    case 'language':
      return (
        <TextField
          name="language"
          label={t('admin.live.editor.language')}
          description={t('admin.live.bulk.languageHelp')}
          value={draft.value}
          onChange={(value) => set('value', value.replace(/[^A-Za-z]/g, '').slice(0, 3))}
          autoComplete="off"
          autoFocus
        />
      );
    case 'category':
      return (
        <>
          <RadioGroup
            label={t('admin.live.bulk.categoryMode')}
            value={draft.categoryMode}
            onChange={(value) => set('categoryMode', value === 'remove' ? 'remove' : 'add')}
            options={[
              { value: 'add', label: t('admin.live.bulk.categoryAdd') },
              { value: 'remove', label: t('admin.live.bulk.categoryRemove') },
            ]}
          />
          <SelectField<LiveCategory>
            label={t('admin.live.editor.category')}
            value={draft.category}
            options={CATEGORIES.map((category) => ({
              value: category,
              label: t(`admin.live.category.${category}`),
            }))}
            onChange={(value) => set('category', value)}
          />
        </>
      );
    case 'numbers':
      return (
        <>
          <div className={styles.fieldRow}>
            <TextField
              name="start"
              label={t('admin.live.bulk.start')}
              inputMode="numeric"
              value={draft.start}
              onChange={(value) => set('start', digits(value, 4))}
              isRequired
              autoFocus
            />
            <TextField
              name="step"
              label={t('admin.live.bulk.step')}
              inputMode="numeric"
              value={draft.step}
              onChange={(value) => set('step', digits(value, 3))}
              isRequired
            />
          </div>
          <RadioGroup
            label={t('admin.live.bulk.existing')}
            orientation="vertical"
            value={draft.overwrite ? 'overwrite' : 'fill'}
            onChange={(value) => set('overwrite', value === 'overwrite')}
            options={[
              { value: 'overwrite', label: t('admin.live.bulk.overwrite') },
              { value: 'fill', label: t('admin.live.bulk.fill') },
            ]}
          />
          <Text tone="secondary">
            {t('admin.live.bulk.order', { sort: t(`admin.live.channels.sort.${sort}`) })}
          </Text>
        </>
      );
  }
}

/** At most this many channels a partial result names one by one. */
const NAMED_ERRORS = 10;

/**
 * What stayed unchanged in a partial success: «Testkanal 5: Nummer 12 hat schon Testkanal 40.»
 * The names come from the channels themselves (the result carries ids only).
 */
function BulkErrors({ result }: { result: LiveBulkResult }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const shown = result.errors.slice(0, NAMED_ERRORS);
  const ids = [
    ...new Set(
      shown.flatMap((error) =>
        error.otherChannelId === undefined
          ? [error.channelId]
          : [error.channelId, error.otherChannelId],
      ),
    ),
  ];
  const channels = useQueries({ queries: ids.map((id) => liveChannelQuery(id)) });
  const channelOf = (id: number) => channels[ids.indexOf(id)]?.data;
  const nameOf = (id: number) => channelOf(id)?.name ?? t('admin.live.import.channelId', { id });
  return (
    <Notice
      tone="warning"
      live={false}
      title={t('admin.live.bulk.partial', {
        count: result.errors.length,
        number: number.format(result.errors.length),
      })}
    >
      <ul className={styles.rows}>
        {shown.map((error) => (
          <li key={error.channelId} className={styles.detail}>
            {error.code === 'number_taken' && error.otherChannelId !== undefined
              ? t('admin.live.bulk.numberTaken', {
                  name: nameOf(error.channelId),
                  number: channelOf(error.otherChannelId)?.number ?? '–',
                  other: nameOf(error.otherChannelId),
                })
              : t('admin.live.bulk.otherError', {
                  name: nameOf(error.channelId),
                  code: error.code,
                })}
          </li>
        ))}
      </ul>
      {result.errors.length > NAMED_ERRORS && (
        <Text tone="secondary">
          {t('admin.live.bulk.more', {
            number: number.format(result.errors.length - NAMED_ERRORS),
          })}
        </Text>
      )}
    </Notice>
  );
}
