import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, Text } from '@/ui';
import { ConfirmDialog, RadioGroup } from '@/ui/aria';
import { conflictViewers, liveProblem } from './format';
import { deleteLiveSource, liveAdminKeys } from './queries';
import type { LiveSource } from './types';

/**
 * «Quelle entfernen» (LA-02, 15 section 3.2): how many channels come from the source and how many
 * of them have no other source, the choice to keep them (without source, hidden) or delete them,
 * and what runs over the source now; it ends within 5 seconds (04 T-29). The request carries the
 * number of viewers the question named; when it changed, the page reads the source anew and says
 * so (409 `confirm_running`).
 */
export function RemoveSourceDialog({
  source,
  onClose,
  onRemoved,
}: {
  source: LiveSource | null;
  onClose: () => void;
  onRemoved: (source: LiveSource) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [orphans, setOrphans] = useState<'keep' | 'delete'>('keep');
  const remove = useMutation({
    // The choice travels with the call: closing the dialog resets it before the call runs.
    mutationFn: ({ target, choice }: { target: LiveSource; choice: 'keep' | 'delete' }) =>
      deleteLiveSource(target.id, choice, target.running?.viewers ?? 0),
    onSuccess: async (_data, { target }) => {
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.all });
      await onRemoved(target);
    },
    onError: () => queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources }),
  });
  const viewers = source?.running?.viewers ?? 0;
  // A source names its running recordings as a number (11 12, stage 5).
  const recordings = source?.running?.recordings ?? 0;
  const changed = conflictViewers(remove.error);
  return (
    <>
      {remove.error && (
        <Notice tone="danger" title={liveProblem(t, remove.error)}>
          {changed !== undefined && t('admin.live.sources.viewersChanged', { count: changed })}
        </Notice>
      )}
      <ConfirmDialog
        isOpen={source !== null}
        onOpenChange={(isOpen) => {
          if (isOpen) return;
          setOrphans('keep');
          onClose();
        }}
        tone="danger"
        title={t('admin.live.sources.removeTitle', { name: source?.name ?? '' })}
        body={t('admin.live.sources.removeBody', {
          count: source?.counts.channels ?? 0,
          orphans: source?.counts.orphans ?? 0,
        })}
        confirmLabel={t('admin.live.sources.remove')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (source) remove.mutate({ target: source, choice: orphans });
        }}
      >
        {source && source.counts.orphans > 0 && (
          <RadioGroup
            label={t('admin.live.sources.orphans.label', { count: source.counts.orphans })}
            orientation="vertical"
            value={orphans}
            onChange={(value) => setOrphans(value === 'delete' ? 'delete' : 'keep')}
            options={[
              { value: 'keep', label: t('admin.live.sources.orphans.keep') },
              { value: 'delete', label: t('admin.live.sources.orphans.delete') },
            ]}
          />
        )}
        {viewers > 0 && (
          <Text tone="secondary">{t('admin.live.sources.removeRunning', { count: viewers })}</Text>
        )}
        {recordings > 0 && (
          <Text tone="secondary">
            {t('admin.live.sources.removeRecordings', { count: recordings })}
          </Text>
        )}
        <Text tone="secondary">{t('admin.live.sources.removeKept')}</Text>
      </ConfirmDialog>
    </>
  );
}
