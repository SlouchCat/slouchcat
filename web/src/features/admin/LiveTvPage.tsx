import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Notice } from '@/ui';
import {
  AdminPage,
  afterRender,
  AriaButton,
  focusTitleIfLost,
  StatusRegion,
  Tabs,
  useSearchSelection,
  useStatusMessage,
} from '@/ui/aria';
import { ChannelsTab } from './livetv/ChannelsTab';
import { FirstChannel } from './livetv/FirstChannel';
import { GroupsTab } from './livetv/GroupsTab';
import { GuideTab } from './livetv/GuideTab';
import { OverviewTab } from './livetv/OverviewTab';
import { SettingsTab } from './livetv/SettingsTab';
import { SourceDialog } from './livetv/SourceDialog';
import { SourcesTab } from './livetv/SourcesTab';
import { liveTvKeys, type LiveSource } from './livetv/queries';

/** The tabs of 11.6; the ids are part of links and stay stable. */
const TABS = [
  'uebersicht',
  'quellen',
  'sender',
  'gruppen',
  'programmdaten',
  'einstellungen',
] as const;

/**
 * «Fernsehen» in the administration (concept 31, 11.6; tabs as on the radio page): «Übersicht»
 * (state, slots, viewers with «Beenden», channels kept warm, open grants, problems), «Quellen»
 * (the sources with their reception slots and state, «Bearbeiten», «Entfernen»), «Sender» (every
 * channel of every source), «Gruppen» (the channel groups, their order and names, package 10),
 * «Programmdaten» (the mappings, their suggestions and the programme
 * sources, package 6) and «Einstellungen». The tab is `?tab=` (S-14). «Quelle hinzufügen» is
 * the page's main action from every tab; the new source stands in «Quellen», and above the tabs
 * «Ersten Sender abspielen» leads to its first channel (K31-F-53: four actions to the picture).
 */
export function LiveTvPage() {
  const { t } = useTranslation();
  useDocumentTitle(t('admin.tv.title'));
  const session = useActiveSession();
  if (session.account.role !== 'admin' || !session.profile.isPrimary) {
    return (
      <AdminPage title={t('admin.tv.title')}>
        <Notice title={t('admin.access.notAllowed.title')}>
          {t('admin.access.notAllowed.body')}
        </Notice>
      </AdminPage>
    );
  }
  return <LiveTvContent />;
}

function LiveTvContent() {
  const { t } = useTranslation();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const [tab, selectTab] = useSearchSelection('tab', TABS, 'uebersicht', { normalise: true });
  // «Quelle hinzufügen»: the dialog of a new source; editing opens from a row of «Quellen».
  const [dialog, setDialog] = useState<LiveSource | 'new' | null>(null);
  // The source added last, for «Ersten Sender abspielen».
  const [added, setAdded] = useState<LiveSource | null>(null);
  // Ends the wait after «Schliessen» of that notice with the page, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  return (
    <AdminPage
      title={t('admin.tv.title')}
      help={t('admin.tv.intro')}
      titleRef={titleRef}
      actions={
        <AriaButton variant="primary" icon="plus" onPress={() => setDialog('new')}>
          {t('admin.tv.add')}
        </AriaButton>
      }
    >
      <StatusRegion message={message} />
      {added && (
        <FirstChannel
          source={added}
          onDismiss={() => {
            setAdded(null);
            const signal = unmounted.current?.signal;
            void afterRender(signal).then(() => {
              if (!signal?.aborted) focusTitleIfLost(titleRef);
            });
          }}
        />
      )}
      <Tabs
        label={t('admin.tv.tabs.label')}
        selectedKey={tab}
        onSelectionChange={selectTab}
        tabs={[
          {
            id: 'uebersicht',
            label: t('admin.tv.tabs.overview'),
            content: (
              <OverviewTab
                titleRef={titleRef}
                onMessage={setMessage}
                onShowGrants={() => selectTab('quellen')}
              />
            ),
          },
          {
            id: 'quellen',
            label: t('admin.tv.tabs.sources'),
            content: <SourcesTab titleRef={titleRef} onEdit={setDialog} onMessage={setMessage} />,
          },
          {
            id: 'sender',
            label: t('admin.tv.tabs.channels'),
            content: <ChannelsTab titleRef={titleRef} onMessage={setMessage} />,
          },
          {
            id: 'gruppen',
            label: t('admin.tv.tabs.groups'),
            content: <GroupsTab titleRef={titleRef} onMessage={setMessage} />,
          },
          {
            id: 'programmdaten',
            label: t('admin.tv.tabs.guide'),
            content: (
              <GuideTab titleRef={titleRef} onAdd={() => setDialog('new')} onMessage={setMessage} />
            ),
          },
          {
            id: 'einstellungen',
            label: t('admin.tv.tabs.settings'),
            content: <SettingsTab titleRef={titleRef} />,
          },
        ]}
      />
      {dialog !== null && (
        <SourceDialog
          source={dialog === 'new' ? undefined : dialog}
          onClose={() => setDialog(null)}
          onSaved={(saved, note) => {
            const done = t(dialog === 'new' ? 'admin.tv.created' : 'admin.tv.saved', {
              name: saved.name,
            });
            setMessage(note ? `${done} ${note}` : done);
            setDialog(null);
            if (dialog === 'new' && saved.kind !== 'guide') setAdded(saved);
            // A programme source added from «Programmdaten» shows there; any other in «Quellen».
            if (dialog === 'new' && tab !== 'programmdaten') selectTab('quellen');
            void queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
          }}
        />
      )}
    </AdminPage>
  );
}
