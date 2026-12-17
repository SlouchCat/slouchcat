import { useMutation, useQuery } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, SelectField, Text } from '@/ui';
import { AriaButton, Form, FormDialog, RadioGroup } from '@/ui/aria';
import {
  liveChannelsDryRunQuery,
  liveEpgQuery,
  updateLiveChannelsOnce,
  type LiveChannelsUpdated,
  type LiveSource,
} from '../queries';
import { bulkRefusal, type BulkTarget } from './bulk';
import styles from './Channels.module.css';

type How = 'confirmSuggestions' | 'searchSource' | 'none';

interface GuideDialogProps {
  target: BulkTarget;
  sources: readonly LiveSource[];
  onClose: () => void;
  /** The answer and what was done, with the programme source of «suchen». */
  onDone: (result: LiveChannelsUpdated, how: How, sourceName: string) => void;
}

/**
 * «Programmdaten …» (the mockup's dialog «bulkGuide»): confirm the suggestions (how many of the
 * chosen have one comes from a dry run), search in one programme source (one never loaded is
 * loaded now), or no programme data. The server decides which channels a way touches; the result
 * names its number, also 0.
 */
export function GuideDialog({ target, sources, onClose, onDone }: GuideDialogProps) {
  const { t } = useTranslation();
  const suggestions = useQuery(
    liveChannelsDryRunQuery({ ...target.body, epg: { mode: 'confirmSuggestions' } }),
  );
  const epg = useQuery(liveEpgQuery);
  const guides = epg.data?.sources ?? [];
  const suggested = suggestions.data?.suggested ?? 0;
  const [chosen, setHow] = useState<How | null>(null);
  const how: How =
    chosen ?? (suggestions.isSuccess && suggested > 0 ? 'confirmSuggestions' : 'searchSource');
  const [picked, setPicked] = useState<string>('');
  const sourceId = picked || (guides[0] ? String(guides[0].id) : '');
  const source = guides.find((g) => String(g.id) === sourceId);
  const never = source !== undefined && source.lastFetch === undefined;
  const save = useMutation({
    mutationFn: () =>
      updateLiveChannelsOnce({
        ...target.body,
        epg: how === 'searchSource' ? { mode: how, sourceId: Number(sourceId) } : { mode: how },
      }),
    onSuccess: (result) => onDone(result, how, source?.name ?? ''),
  });
  const refusal = save.error ? bulkRefusal(t, save.error, sources) : null;
  const canRun =
    (how === 'confirmSuggestions' && suggested > 0) ||
    how === 'none' ||
    (how === 'searchSource' && sourceId !== '');

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending || !canRun) return;
    save.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.channelList.guideDialog.title', { count: target.count })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {refusal && (
          <Notice tone="danger" title={refusal.title}>
            {refusal.text}
          </Notice>
        )}
        <RadioGroup
          label={t('admin.tv.channelList.guideDialog.legend')}
          orientation="vertical"
          value={how}
          onChange={(value) => {
            setHow(value as How);
            if (save.error) save.reset();
          }}
          options={[
            {
              value: 'confirmSuggestions',
              label: `${t('admin.tv.channelList.guideDialog.confirm')} ${t(
                'admin.tv.channelList.guideDialog.confirmCount',
                { count: suggested },
              )}`,
              isDisabled: suggested === 0,
            },
            { value: 'searchSource', label: t('admin.tv.channelList.guideDialog.search') },
            { value: 'none', label: t('admin.tv.channelList.guideDialog.none') },
          ]}
        />
        {how === 'searchSource' && (
          <>
            <SelectField
              label={t('admin.tv.channelList.guideDialog.source')}
              value={sourceId}
              options={guides.map((g) => ({
                value: String(g.id),
                label:
                  g.lastFetch === undefined
                    ? t('admin.tv.channelList.guideDialog.sourceNever', { name: g.name })
                    : g.name,
              }))}
              onChange={setPicked}
            />
            {/* `guideDialog.searchHint` promises every channel; the server only searches those
                without programme data (stale mappings stay): its sentence waits for a new key. */}
            {never && (
              <Notice tone="info" live={false}>
                {t('admin.tv.channelList.guideDialog.neverLoaded', { name: source.name })}
              </Notice>
            )}
          </>
        )}
        {how === 'none' && (
          <Text tone="secondary">{t('admin.tv.channelList.guideDialog.noneHint')}</Text>
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            type="submit"
            variant="primary"
            isPending={save.isPending}
            isDisabled={!canRun}
          >
            {how === 'confirmSuggestions'
              ? t('admin.tv.channelList.guideDialog.actionConfirm', { count: suggested })
              : how === 'none'
                ? t('admin.tv.channelList.guideDialog.actionNone')
                : t('admin.tv.channelList.guideDialog.actionSearch')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
