import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { FactList, Notice, Text } from '@/ui';
import { AriaButton, BandPanel, afterRender, focusTitleIfLost } from '@/ui/aria';
import { EpgChannelSearch } from './EpgChannelSearch';
import { dayText, mappingReason, mappingTarget } from './epgFormat';
import { clockText, liveProblem } from './format';
import {
  acceptLiveEpgSuggestions,
  liveAdminKeys,
  liveChannelQuery,
  removeLiveEpgMapping,
  setLiveEpgMapping,
} from './queries';
import type { AdminLiveChannel, LiveEpgChannel, LiveEpgMappingState } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** «XMLTV Beispiel › SRF 1 (SRF1.ch)», «bewusst ohne Programmdaten», «nicht zugeordnet». */
export function epgSummary(t: TFunction, state: LiveEpgMappingState | undefined): string {
  if (!state || state.mode === 'missing') return t('admin.live.epg.mapping.noTarget');
  if (state.mode === 'none') return t('admin.live.epg.mapping.mode.none');
  if (state.mode === 'suggested') return t('admin.live.epg.mapping.mode.suggested');
  return mappingTarget(t, state) ?? t('admin.live.epg.mapping.noTarget');
}

/**
 * «Programmdaten» of LA-06 (stage 2): the mapping of this channel as in LA-11, the next three
 * programmes, «Vorschlag übernehmen», «Dieser Sender hat keine Programmdaten» (bewusst ohne),
 * «Zuordnung entfernen» and the search over every EPG channel. A change applies at once (it is
 * its own resource, not part of «Speichern»); the panel stays folded with its summary.
 */
export function ChannelEpgPanel({
  channel,
  onMessage,
}: {
  channel: AdminLiveChannel;
  onMessage: (text: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  const state = channel.epg;
  // «Vorschlag übernehmen», «Ohne Programmdaten» and «Zuordnung entfernen» go with their change:
  // the focus moves to the heading of the search first, so it never falls out of the dialog.
  const anchor = useRef<HTMLHeadingElement>(null);
  const after = async (text: string, moveFocus = false) => {
    if (moveFocus) anchor.current?.focus();
    await queryClient.invalidateQueries({ queryKey: liveChannelQuery(channel.id).queryKey });
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.epgMappings });
    onMessage(text);
    await afterRender();
    focusTitleIfLost(anchor);
  };
  const pick = useMutation({
    mutationFn: (hit: LiveEpgChannel) =>
      setLiveEpgMapping(channel.id, {
        mode: 'manual',
        epgSourceId: hit.epgSourceId,
        xmltvId: hit.xmltvId,
      }),
    onSuccess: (saved) =>
      after(
        t('admin.live.epg.mapping.saved', {
          name: channel.name,
          target: mappingTarget(t, saved) ?? '',
        }),
      ),
  });
  const confirm = useMutation({
    mutationFn: () => acceptLiveEpgSuggestions({ channelIds: [channel.id] }),
    onSuccess: () => after(t('admin.live.epg.mapping.confirmed', { name: channel.name }), true),
  });
  const without = useMutation({
    mutationFn: () => setLiveEpgMapping(channel.id, { mode: 'none' }),
    onSuccess: () => after(t('admin.live.epg.mapping.withoutDone', { name: channel.name }), true),
  });
  const remove = useMutation({
    mutationFn: () => removeLiveEpgMapping(channel.id),
    onSuccess: () => after(t('admin.live.epg.mapping.removed', { name: channel.name }), true),
  });
  const error = pick.error ?? confirm.error ?? without.error ?? remove.error;
  const mode = state?.mode ?? 'missing';
  const best = state?.suggestions?.[0];
  const preview = state?.preview ?? [];
  const mapped = mode === 'auto' || mode === 'manual' || mode === 'orphaned';

  return (
    <BandPanel
      collapsible
      icon="book"
      title={t('admin.live.editor.panels.epg')}
      meta={epgSummary(t, state)}
    >
      <div className={styles.stack}>
        <FactList
          facts={[
            [t('admin.live.epg.mapping.columns.mode'), t(`admin.live.epg.mapping.mode.${mode}`)],
            ...(mapped || mode === 'none'
              ? ([
                  [
                    t('admin.live.epg.mapping.columns.reason'),
                    mappingReason(t, { mode, ...state }) ?? '–',
                  ],
                ] as const)
              : []),
            ...(mode === 'suggested' && best
              ? ([
                  [
                    t('admin.live.epg.editor.suggestion'),
                    mappingTarget(t, { mode: 'manual', ...best }) ?? '–',
                  ],
                ] as const)
              : []),
            ...(state?.until !== undefined
              ? ([[t('admin.live.epg.editor.until'), dayText(state.until, locale)]] as const)
              : []),
          ]}
        />
        {mode === 'none' ? (
          <Text tone="secondary">{t('admin.live.epg.editor.none')}</Text>
        ) : mapped ? (
          <section className={styles.stack} aria-labelledby={`live-epg-next-${channel.id}`}>
            <h4 id={`live-epg-next-${channel.id}`} className={styles.sectionTitle}>
              {t('admin.live.epg.editor.next')}
            </h4>
            {preview.length === 0 ? (
              <Text tone="secondary">{t('admin.live.epg.editor.noNext')}</Text>
            ) : (
              <ul className={styles.rows}>
                {preview.map((programme) => (
                  <li key={programme.start} className={styles.row}>
                    <span className={styles.rowHead}>
                      <span className={styles.rowTitle}>
                        {t('admin.live.epg.test.nowValue', {
                          time: clockText(programme.start, now, locale),
                          title: programme.title,
                        })}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </section>
        ) : null}
        <span className={styles.actions}>
          {mode === 'suggested' && best && (
            <AriaButton icon="check" isPending={confirm.isPending} onPress={() => confirm.mutate()}>
              {t('admin.live.epg.editor.confirm')}
            </AriaButton>
          )}
          {mode !== 'none' && (
            <AriaButton
              variant="ghost"
              isPending={without.isPending}
              onPress={() => without.mutate()}
            >
              {t('admin.live.epg.mapping.without')}
            </AriaButton>
          )}
          {(mapped || mode === 'none') && (
            <AriaButton
              variant="dangerQuiet"
              isPending={remove.isPending}
              onPress={() => remove.mutate()}
            >
              {t('admin.live.epg.mapping.remove')}
            </AriaButton>
          )}
        </span>
        {error && <Notice tone="danger" title={liveProblem(t, error)} />}
        <h4 ref={anchor} tabIndex={-1} className={`${styles.sectionTitle} ${styles.focusTitle}`}>
          {t('admin.live.epg.editor.change')}
        </h4>
        <EpgChannelSearch
          channelName={channel.name}
          onPick={(hit) => pick.mutate(hit)}
          pending={pick.isPending ? pick.variables : undefined}
        />
      </div>
    </BandPanel>
  );
}
