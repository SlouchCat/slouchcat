import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Text } from '@/ui';
import { AriaButton, Form, FormDialog, RadioGroup, TextField } from '@/ui/aria';
import {
  liveChannelsDryRunQuery,
  liveLastNumberQuery,
  updateLiveChannelsOnce,
  type LiveChannelsUpdated,
  type LiveNumberPlan,
  type LiveSource,
} from '../queries';
import { bulkRefusal, type BulkTarget } from './bulk';
import styles from './Channels.module.css';

/** The highest channel number (contract). */
const NUMBER_MAX = 99999;
/** Typing waits this long before the preview follows. */
const PREVIEW_DELAY_MS = 250;

type Order = 'number' | 'name';

const valid = (text: string) =>
  /^\d+$/.test(text) && Number(text) >= 1 && Number(text) <= NUMBER_MAX;

interface NumberDialogProps {
  target: BulkTarget;
  sources: readonly LiveSource[];
  onClose: () => void;
  onDone: (result: LiveChannelsUpdated, from: number) => void;
}

/**
 * «Nummerieren …» (the mockup's dialog «bulkNumber»): the first number (the last one in the offer
 * plus one), the order (as numbered so far, or by name) and the preview of the server's dry run:
 * the first four and the last channel, the numbers of other channels it skips, and a last number
 * past 99999 refused before sending.
 */
export function NumberDialog({ target, sources, onClose, onDone }: NumberDialogProps) {
  const { t } = useTranslation();
  const last = useQuery(liveLastNumberQuery);
  const [start, setStart] = useState<string | null>(null);
  const text =
    start ?? (last.data === undefined ? '' : String(Math.min(NUMBER_MAX, last.data + 1)));
  const [order, setOrder] = useState<Order>('number');
  const [asked, setAsked] = useState(text);
  useEffect(() => {
    const timer = window.setTimeout(() => setAsked(text), PREVIEW_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  const ok = valid(text);
  const change = {
    numberFrom: Number(asked),
    ...(order === 'name' ? { numberOrder: order } : {}),
  } as const;
  const preview = useQuery({
    ...liveChannelsDryRunQuery({ ...target.body, ...change }, valid(asked)),
    placeholderData: keepPreviousData,
  });
  const plan: LiveNumberPlan | undefined = preview.data?.numbers;
  const save = useMutation({
    mutationFn: () =>
      updateLiveChannelsOnce({
        ...target.body,
        numberFrom: Number(text),
        ...(order === 'name' ? { numberOrder: order } : {}),
      }),
    onSuccess: (result) => onDone(result, Number(text)),
  });
  const refusal = save.error ? bulkRefusal(t, save.error, sources) : null;
  const previewRefusal = preview.error ? bulkRefusal(t, preview.error, sources) : null;
  const exceeds = plan?.exceedsMax === true;

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending || !ok || exceeds) return;
    save.mutate();
  };

  const rows = plan ? [...plan.first, ...(plan.last ? [null, plan.last] : [])] : [];
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.channelList.numberDialog.title', { count: target.count })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {refusal && (
          <Notice tone="danger" title={refusal.title}>
            {refusal.text}
          </Notice>
        )}
        <TextField
          label={t('admin.tv.channelList.numberDialog.first')}
          description={t('admin.tv.channelList.numberDialog.hint')}
          inputMode="numeric"
          value={text}
          onChange={(value) => {
            setStart(value);
            if (save.error) save.reset();
          }}
          isInvalid={text !== '' && !ok}
          validationBehavior="aria"
          validate={(value) =>
            valid(value.trim()) ? null : t('admin.tv.channels.dialog.numberRange')
          }
          autoComplete="off"
        />
        <RadioGroup
          label={t('admin.tv.channelList.numberDialog.order')}
          orientation="vertical"
          value={order}
          onChange={(value) => setOrder(value as Order)}
          options={[
            { value: 'number', label: t('admin.tv.channelList.numberDialog.orderNumber') },
            { value: 'name', label: t('admin.tv.channelList.numberDialog.orderName') },
          ]}
        />
        {ok && plan && (
          <section className={styles.preview} aria-live="polite">
            <p className={styles.previewTitle}>{t('admin.tv.channelList.numberDialog.preview')}</p>
            <ol className={styles.plan}>
              {rows.map((item, index) =>
                item === null ? (
                  <li key="gap" className={styles.gap}>
                    {t('admin.tv.channelList.numberDialog.ellipsis')}
                  </li>
                ) : (
                  <li key={`${item.channelId}-${index}`}>
                    <span className={styles.planNumber}>{item.number}</span>
                    <span>{item.name}</span>
                    {item.before !== undefined && (
                      <span className={styles.muted}>
                        {t('admin.tv.channelList.numberDialog.before', { number: item.before })}
                      </span>
                    )}
                  </li>
                ),
              )}
            </ol>
            <Text tone="secondary">
              {plan.skipped > 0
                ? t('admin.tv.channelList.numberDialog.skipped', { count: plan.skipped })
                : t('admin.tv.channelList.numberDialog.noneSkipped')}
            </Text>
            {exceeds && (
              <p className={styles.error}>{t('admin.tv.listErrors.numbers_exceed_max')}</p>
            )}
          </section>
        )}
        {previewRefusal && !exceeds && (
          <Notice tone="warning" live={false} title={previewRefusal.title}>
            {previewRefusal.text}
          </Notice>
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            type="submit"
            variant="primary"
            isPending={save.isPending}
            isDisabled={!ok || exceeds}
          >
            {t('admin.tv.channelList.numberDialog.confirm', { count: target.count })}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
