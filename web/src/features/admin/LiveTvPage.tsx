import { useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Notice } from '@/ui';
import {
  AdminPage,
  AriaButton,
  StatusRegion,
  Tabs,
  useSearchSelection,
  useStatusMessage,
} from '@/ui/aria';
import { ChannelsTab } from './livetv/ChannelsTab';
import { GuideTab } from './livetv/GuideTab';
import { SettingsTab } from './livetv/SettingsTab';
import { SourceDialog } from './livetv/SourceDialog';
import { SourcesTab } from './livetv/SourcesTab';
import { liveTvKeys, type LiveSource } from './livetv/queries';

/**
 * The tabs of 11.6 that exist so far; the ids are part of links and stay stable. «Übersicht»
 * comes with package 8.
 */
const TABS = ['quellen', 'sender', 'programmdaten', 'einstellungen'] as const;

/**
 * «Fernsehen» in the administration (concept 31, 11.6; tabs as on the radio page): «Quellen»
 * (the sources with their reception slots and state, «Bearbeiten», «Entfernen»), «Sender» (every
 * channel of every source), «Programmdaten» (the mappings, their suggestions and the programme
 * sources, package 6) and «Einstellungen». The tab is `?tab=` (S-14). «Quelle hinzufügen» is
 * the page's main action from every tab; the new source stands in «Quellen».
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
  const [tab, selectTab] = useSearchSelection('tab', TABS, 'quellen', { normalise: true });
  // «Quelle hinzufügen»: the dialog of a new source; editing opens from a row of «Quellen».
  const [dialog, setDialog] = useState<LiveSource | 'new' | null>(null);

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
      <Tabs
        label={t('admin.tv.tabs.label')}
        selectedKey={tab}
        onSelectionChange={selectTab}
        tabs={[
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
            // A programme source added from «Programmdaten» shows there; any other in «Quellen».
            if (dialog === 'new' && tab !== 'programmdaten') selectTab('quellen');
            void queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
          }}
        />
      )}
    </AdminPage>
  );
}
