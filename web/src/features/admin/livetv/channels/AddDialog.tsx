import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { AppLink, Text } from '@/ui';
import { AriaButton, FormDialog, TextField } from '@/ui/aria';
import { liveOutsideQuery, type LiveSource } from '../queries';
import styles from './Channels.module.css';

/** Typing waits this long before the counts follow. */
const DEBOUNCE_MS = 300;

/** Sources that bring a channel list (a single address and a programme source bring none). */
export const hasList = (source: LiveSource) => source.kind === 'list' || source.kind === 'xtream';

interface AddDialogProps {
  sources: readonly LiveSource[];
  onClose: () => void;
}

/**
 * «Sender hinzufügen …» (the mockup's dialog «addChannel»): channels come from the channel list of
 * their source. Without a search every source with a list and what of it is not in the offer;
 * with one the hits outside the offer per source (the server's `outside`), each with «Dort
 * suchen», the source's channel list with that search.
 */
export function AddDialog({ sources, onClose }: AddDialogProps) {
  const { t } = useTranslation();
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setQ(text.trim()), DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  const outside = useQuery(liveOutsideQuery(q));
  const hits = q === '' ? [] : (outside.data ?? []);
  const total = hits.reduce((sum, hit) => sum + hit.entries, 0);
  const listed = sources.filter(hasList);
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.channelList.addDialog.title')}
      description={t('admin.tv.channelList.addDialog.intro')}
    >
      <div className={styles.form}>
        <TextField
          type="search"
          label={t('admin.tv.channelList.addDialog.search')}
          placeholder={t('admin.tv.channelList.addDialog.placeholder')}
          value={text}
          onChange={setText}
          maxLength={200}
          autoComplete="off"
        />
        {q !== '' && outside.isSuccess && (
          <p className={styles.hint} aria-live="polite">
            {t('admin.tv.channelList.addDialog.hits', { count: total })}
          </p>
        )}
        <ul className={styles.sourceHits}>
          {q !== ''
            ? hits.map((hit) => (
                <li key={hit.sourceId} className={styles.sourceHit}>
                  <span>
                    <strong>{hit.sourceName}</strong>{' '}
                    <span className={styles.muted}>
                      {t('admin.tv.channelList.addDialog.notOffered', { count: hit.entries })}
                    </span>
                  </span>
                  <AppLink
                    href={paths.adminTvSource(hit.sourceId, { q })}
                    aria-label={t('admin.tv.channelList.addDialog.searchThereLabel', {
                      name: hit.sourceName,
                    })}
                  >
                    {t('admin.tv.channelList.addDialog.searchThere')}
                  </AppLink>
                </li>
              ))
            : listed.map((source) => (
                <li key={source.id} className={styles.sourceHit}>
                  <span>
                    <strong>{source.name}</strong>{' '}
                    {source.offer && (
                      <span className={styles.muted}>
                        {t('admin.tv.channelList.addDialog.notOffered', {
                          count: Math.max(0, source.offer.total - source.offer.offered),
                        })}
                      </span>
                    )}
                  </span>
                  <AppLink
                    href={paths.adminTvSource(source.id)}
                    aria-label={t('admin.tv.channelList.addDialog.openListLabel', {
                      name: source.name,
                    })}
                  >
                    {t('admin.tv.sourceForm.listRow.open')}
                  </AppLink>
                </li>
              ))}
        </ul>
        {q === '' && listed.length === 0 && (
          <Text tone="secondary">{t('admin.tv.listErrors.no_source_list')}</Text>
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.close')}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}
