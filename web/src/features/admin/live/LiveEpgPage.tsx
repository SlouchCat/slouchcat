import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice } from '@/ui';
import {
  AdminPage,
  AriaButton,
  StatusRegion,
  Tabs,
  useSearchSelection,
  useStatusMessage,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { EpgMappingTab } from './EpgMappingTab';
import { EpgSourcesTab, type EpgDialogState } from './EpgSourcesTab';
import { liveProblem } from './format';
import {
  liveAdminKeys,
  liveEpgMappingsSource,
  liveEpgSourcesQuery,
  liveSourcesQuery,
  runLiveEpgAutoMapping,
} from './queries';
import { EPG_TABS, type LiveEpgSearch } from './search';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/epg');

/**
 * «EPG» (concept 28, 15 section 1.1, stage 2): the EPG sources (LA-10, `?tab=sources`) and the
 * mapping of channels to EPG channels (LA-11, `?tab=mapping`). The address keeps the tab, the
 * filter of the mapping and an open source; `?offer=` opens «EPG-Quelle hinzufügen» with the XMLTV
 * address a list names (Z-6).
 */
export function LiveEpgPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.epg.title')}>
      <EpgContent />
    </AdminOnly>
  );
}

function EpgContent() {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const search = route.useSearch();
  const navigate = route.useNavigate();
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [tab, selectTab] = useSearchSelection('tab', EPG_TABS, 'sources', { normalise: true });
  const setSearch = (patch: Partial<LiveEpgSearch>) =>
    void navigate({ search: (previous) => ({ ...previous, ...patch }), replace: true });

  const sources = useQuery(liveEpgSourcesQuery);
  // The counts of the mapping for the tab (the first page without a filter).
  const all = useMemo(() => liveEpgMappingsSource({}), []);
  const counts = useQuery({
    queryKey: [...liveAdminKeys.epgMappings, 'counts'],
    queryFn: ({ signal }) => all.fetch(0, 1, signal),
  });
  const waiting = (counts.data?.counts.suggested ?? 0) + (counts.data?.counts.missing ?? 0);

  // «EPG-Quelle anlegen» of a list (`?offer=`): the dialog stands open while the address names
  // the list; closing it or opening another one drops the offer from the address.
  const channelSources = useQuery({ ...liveSourcesQuery, enabled: search.offer !== undefined });
  const offered =
    search.offer === undefined
      ? undefined
      : channelSources.data?.find((source) => source.id === search.offer && source.epgOffer);
  const [chosen, setChosen] = useState<EpgDialogState | null>(null);
  const dialog: EpgDialogState | null =
    chosen ?? (offered ? { kind: 'new', offer: offered } : null);
  const changeDialog = (next: EpgDialogState | null) => {
    setChosen(next);
    if (search.offer !== undefined) setSearch({ offer: undefined });
  };

  const auto = useMutation({
    mutationFn: runLiveEpgAutoMapping,
    onSuccess: async (result) => {
      setMessage(
        t('admin.live.epg.mapping.autoDone', {
          mapped: number.format(result.mapped),
          count: result.remaining,
          remaining: number.format(result.remaining),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.epgMappings });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
  });

  return (
    <AdminPage
      title={t('admin.live.epg.title')}
      titleRef={titleRef}
      help={t(tab === 'mapping' ? 'admin.live.epg.mapping.intro' : 'admin.live.epg.intro')}
      actions={
        tab === 'mapping' ? (
          <AriaButton
            variant="secondary"
            icon="refresh"
            isPending={auto.isPending}
            onPress={() => auto.mutate()}
          >
            {t('admin.live.epg.mapping.auto')}
          </AriaButton>
        ) : (
          <AriaButton variant="primary" icon="plus" onPress={() => changeDialog({ kind: 'new' })}>
            {t('admin.live.epg.sources.add')}
          </AriaButton>
        )
      }
    >
      <div className={styles.page}>
        <StatusRegion message={message} />
        {auto.error && <Notice tone="danger" title={liveProblem(t, auto.error)} />}
        <Tabs
          label={t('admin.live.epg.tabs.label')}
          selectedKey={tab}
          onSelectionChange={selectTab}
          tabs={[
            {
              id: 'sources',
              label: t('admin.live.epg.tabs.sources'),
              count: sources.data ? number.format(sources.data.length) : undefined,
              tone: sources.data?.some(
                (source) => source.state === 'failed' || source.state === 'held',
              )
                ? 'warning'
                : undefined,
              content: (
                <EpgSourcesTab
                  open={search.open}
                  dialog={dialog}
                  onDialogChange={changeDialog}
                  onMessage={setMessage}
                  titleRef={titleRef}
                />
              ),
            },
            {
              id: 'mapping',
              label: t('admin.live.epg.tabs.mapping'),
              count: counts.data ? number.format(counts.data.counts.all) : undefined,
              tone: waiting > 0 ? 'warning' : undefined,
              content: (
                <EpgMappingTab
                  mode={search.mode}
                  q={search.q}
                  onFilter={(patch) => setSearch(patch)}
                  onMessage={setMessage}
                  titleRef={titleRef}
                />
              ),
            },
          ]}
        />
      </div>
    </AdminPage>
  );
}
