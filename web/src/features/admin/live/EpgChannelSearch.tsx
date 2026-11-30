import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, SearchField, Skeleton, Text } from '@/ui';
import { AriaButton, EditorDialog } from '@/ui/aria';
import { previewText } from './epgFormat';
import { liveProblem } from './format';
import { liveEpgChannelsQuery, setLiveEpgMapping } from './queries';
import type { LiveEpgChannel, LiveEpgMapping } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** Typing in the search waits this long before it asks the server. */
const DEBOUNCE_MS = 300;

/** The search needs two characters (contract `searchLiveEpgChannels`). */
const MIN_QUERY = 2;

/**
 * «Ändern …» of LA-11 and the panel «Programmdaten» of LA-06: a search over every channel of every
 * EPG source («ZDFinfo» finds «ZDFinfo.de» and «zdf.info.de»), each hit with its source and the
 * next two programmes as a check, and «Zuordnen» per hit. One source per channel (DR-19).
 */
export function EpgChannelSearch({
  channelName,
  initial = '',
  onPick,
  pending,
  autoFocus = false,
}: {
  /** The channel the choice is for: the buttons name it. */
  channelName: string;
  initial?: string;
  onPick: (hit: LiveEpgChannel) => void;
  /** The hit whose mapping is being saved. */
  pending?: LiveEpgChannel;
  autoFocus?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const [text, setText] = useState(initial);
  const [query, setQuery] = useState(initial.trim());
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(text.trim()), DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  const found = useQuery({ ...liveEpgChannelsQuery(query), placeholderData: keepPreviousData });
  const hits = query.length >= MIN_QUERY ? (found.data ?? []) : [];
  return (
    // Enter in the search looks, it never submits a form around it (the editor of LA-06).
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions -- only stops Enter
    <div
      className={styles.stack}
      onKeyDown={(event) => {
        if (event.key === 'Enter' && event.target instanceof HTMLInputElement)
          event.preventDefault();
      }}
    >
      <SearchField
        label={t('admin.live.epg.search.label')}
        placeholder={t('admin.live.epg.search.placeholder')}
        value={text}
        onChange={setText}
        showLabel
        focusOnMount={autoFocus}
      />
      {query.length < MIN_QUERY ? (
        <Text tone="secondary">{t('admin.live.epg.search.min')}</Text>
      ) : found.isError ? (
        <Notice tone="danger" title={liveProblem(t, found.error)} />
      ) : !found.data ? (
        <Skeleton shape="block" />
      ) : hits.length === 0 ? (
        <Text tone="secondary">{t('admin.live.epg.search.none')}</Text>
      ) : (
        <ul className={styles.rows} aria-label={t('admin.live.epg.search.results')}>
          {hits.map((hit) => {
            const name =
              hit.displayName === hit.xmltvId
                ? hit.xmltvId
                : t('admin.live.epg.mapping.channelWithId', {
                    name: hit.displayName,
                    id: hit.xmltvId,
                  });
            return (
              <li key={`${hit.epgSourceId}:${hit.xmltvId}`} className={styles.hit}>
                <span className={styles.nameText}>
                  <span className={styles.rowTitle}>{name}</span>
                  <span className={styles.detail}>
                    {[
                      hit.sourceName,
                      previewText(t, hit.next, now, locale) ?? t('admin.live.epg.search.noNext'),
                    ].join(t('format.separator'))}
                  </span>
                </span>
                <AriaButton
                  size="sm"
                  aria-label={t('admin.live.epg.search.pickLabel', {
                    channel: name,
                    source: hit.sourceName,
                    name: channelName,
                  })}
                  isPending={
                    pending?.epgSourceId === hit.epgSourceId && pending.xmltvId === hit.xmltvId
                  }
                  onPress={() => onPick(hit)}
                >
                  {t('admin.live.epg.search.pick')}
                </AriaButton>
              </li>
            );
          })}
        </ul>
      )}
      <Text tone="secondary" variant="caption">
        {t('admin.live.epg.search.help')}
      </Text>
    </div>
  );
}

/** «EPG-Kanal für ‹SRF 1› wählen» (LA-11 «Ändern …»): the choice saves as «von Hand». */
export function EpgMappingDialog({
  mapping,
  onClose,
  onSaved,
}: {
  mapping: LiveEpgMapping;
  onClose: () => void;
  onSaved: (saved: LiveEpgMapping) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  const save = useMutation({
    mutationFn: (hit: LiveEpgChannel) =>
      setLiveEpgMapping(mapping.channelId, {
        mode: 'manual',
        epgSourceId: hit.epgSourceId,
        xmltvId: hit.xmltvId,
      }),
    onSuccess: async (saved) => {
      await onSaved(saved);
      onClose();
    },
  });
  return (
    <EditorDialog
      onClose={onClose}
      title={t('admin.live.epg.search.title', { name: mapping.channelName })}
      subtitle={t('admin.live.epg.search.subtitle')}
      imageShape="none"
      closeLabel={t('admin.live.epg.form.close')}
    >
      <div className={styles.stack}>
        <EpgChannelSearch
          channelName={mapping.channelName}
          initial={mapping.channelName}
          onPick={(hit) => save.mutate(hit)}
          pending={save.isPending ? save.variables : undefined}
          autoFocus
        />
        {save.error && <Notice tone="danger" title={liveProblem(t, save.error)} />}
        <span className={styles.footer}>
          <span />
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
        </span>
      </div>
    </EditorDialog>
  );
}
