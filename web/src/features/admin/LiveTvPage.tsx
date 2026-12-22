import { useQueryClient } from '@tanstack/react-query';
import { useRouter } from '@tanstack/react-router';
import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Notice } from '@/ui';
import {
  AdminPage,
  afterDialogsClosed,
  afterRender,
  AriaButton,
  focusTitleIfLost,
  StatusRegion,
  Tabs,
  useSearchSelection,
  useStatusMessage,
} from '@/ui/aria';
import { ChannelsTab } from './livetv/ChannelsTab';
import type { CompanionPlace } from './livetv/companionContext';
import { CompanionProgress } from './livetv/CompanionProgress';
import { CompanionProvider } from './livetv/CompanionProvider';
import { GroupsTab } from './livetv/GroupsTab';
import { GuideTab } from './livetv/GuideTab';
import { OverviewTab } from './livetv/OverviewTab';
import { RecordingsTab } from './livetv/RecordingsTab';
import { SettingsTab } from './livetv/SettingsTab';
import { SourceDialog } from './livetv/SourceDialog';
import { SourcesTab } from './livetv/SourcesTab';
import { invalidateLiveTv, type LiveSource } from './livetv/queries';
import { ChannelInfoStore } from './livetv/setup/lists/channelInfo';
import { ListsTab } from './livetv/setup/lists/ListsTab';
import { isDirty, NO_EDITS, type Edits } from './livetv/setup/setupState';

/** The tabs of 11.6; the ids are part of links and stay stable. */
const TABS = [
  'uebersicht',
  'kanallisten',
  'quellen',
  'sender',
  'gruppen',
  'programmdaten',
  'einstellungen',
  'aufnahmen',
] as const;

/**
 * «Fernsehen» in the administration (concept 31, 11.6; tabs as on the radio page): «Übersicht»
 * (state, slots, viewers with «Beenden», channels kept warm, open grants, problems),
 * «Kanallisten» (concept 34: the lists with their channels, changed and saved in one go), «Quellen»
 * (the sources with their reception slots and state, «Bearbeiten», «Entfernen»), «Sender» (every
 * channel of every source), «Gruppen» (the channel groups, their order and names, package 10),
 * «Programmdaten» (the mappings, their suggestions and the programme
 * sources, package 6), «Einstellungen» and «Aufnahmen» (concept 32, 14.7: the recording folder,
 * the quotas and what the recordings do now). The tab is `?tab=` (S-14). «Kanäle hinzufügen» is
 * the page's main action from every tab and leads into the guided steps (concept 34, /admin/tv/neu);
 * «Programmdaten» adds its programme sources in a dialog. An order that switches the multicast
 * companion (concept 33) shows its steps above the tabs from every tab, since it restarts the
 * server.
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
  const router = useRouter();
  const [message, setMessage] = useStatusMessage();
  const [tab, selectTab] = useSearchSelection('tab', TABS, 'uebersicht', { normalise: true });
  // «Sender» and «Gruppen» say what was done at the bottom, in the bar's place: a line of another
  // tab would stand stale above their tabs, since nothing there replaces it any more. Whenever the
  // shown tab becomes one of them (a click, Back/Forward, a link, selectTab), the line goes; derived
  // from the tab in render, so it holds for every way the tab changes.
  const [shownTab, setShownTab] = useState(tab);
  // The changes of «Kanallisten» live here: leaving the tab discards them, «Rückgängig» brings them
  // (and the names of their channels) back.
  const [listEdits, setListEdits] = useState<Edits>(NO_EDITS);
  const [listInfo] = useState(() => new ChannelInfoStore());
  if (shownTab !== tab) {
    setShownTab(tab);
    if (tab === 'sender' || tab === 'gruppen') setMessage(null);
    if (shownTab === 'kanallisten' && isDirty(listEdits)) {
      const discarded = listEdits;
      setListEdits(NO_EDITS);
      setMessage(
        <>
          {t('admin.tv.lists.discarded')}{' '}
          <AriaButton
            variant="secondary"
            size="sm"
            onPress={() => {
              setListEdits(discarded);
              setMessage(null);
              selectTab('kanallisten');
              // The button goes with its line; the focus goes on in the list.
              void afterRender().then(() =>
                document.querySelector<HTMLElement>('[data-list][aria-pressed="true"]')?.focus(),
              );
            }}
          >
            {t('admin.tv.lists.undo')}
          </AriaButton>
        </>,
      );
    }
  }
  // Editing opens from a row of «Quellen»; `new` is a programme source from «Programmdaten». A
  // source with channels is made in the guided steps (concept 34).
  const [dialog, setDialog] = useState<LiveSource | 'new' | null>(null);
  // Where the companion's order leads back to, until that tab has taken the focus there.
  const [arrival, setArrival] = useState<CompanionPlace | null>(null);
  const arrive = useCallback(
    (place: CompanionPlace) => {
      setArrival(place);
      selectTab(place.sourceId === undefined ? 'einstellungen' : 'quellen');
    },
    [selectTab],
  );
  const arrived = useCallback(() => setArrival(null), []);
  const progressRef = useRef<HTMLDivElement>(null);
  const page = (
    <AdminPage
      title={t('admin.tv.title')}
      help={t('admin.tv.intro')}
      titleRef={titleRef}
      actions={
        <AriaButton
          variant="primary"
          icon="plus"
          onPress={() => void router.navigate({ href: paths.adminTvNew })}
        >
          {t('admin.tv.overview.home.add')}
        </AriaButton>
      }
    >
      <CompanionProgress ref={progressRef} />
      <StatusRegion message={message} />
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
            id: 'kanallisten',
            label: t('admin.tv.tabs.lists'),
            content: (
              <ListsTab
                edits={listEdits}
                onEdits={setListEdits}
                info={listInfo}
                onMessage={setMessage}
              />
            ),
          },
          {
            id: 'quellen',
            label: t('admin.tv.tabs.sources'),
            content: (
              <SourcesTab
                titleRef={titleRef}
                onEdit={setDialog}
                onMessage={setMessage}
                arriveAt={arrival?.sourceId}
                onArrived={arrived}
              />
            ),
          },
          {
            id: 'sender',
            label: t('admin.tv.tabs.channels'),
            content: <ChannelsTab titleRef={titleRef} />,
          },
          {
            id: 'gruppen',
            label: t('admin.tv.tabs.groups'),
            content: <GroupsTab titleRef={titleRef} />,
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
            content: (
              <SettingsTab
                titleRef={titleRef}
                showCompanion={arrival !== null && arrival.sourceId === undefined}
                onArrived={arrived}
              />
            ),
          },
          {
            id: 'aufnahmen',
            label: t('admin.tv.tabs.recordings'),
            content: <RecordingsTab titleRef={titleRef} onMessage={setMessage} />,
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
            // A programme source shows in «Programmdaten», where it was added; any other in «Quellen»,
            // and the button the dialog gives the focus back to goes with the tab.
            if (dialog === 'new' && saved.kind !== 'guide') {
              selectTab('quellen');
              void afterDialogsClosed().then(() => focusTitleIfLost(titleRef));
            }
            void invalidateLiveTv(queryClient);
          }}
        />
      )}
    </AdminPage>
  );
  return (
    <CompanionProvider onMessage={setMessage} onReturn={arrive} progressRef={progressRef}>
      {page}
    </CompanionProvider>
  );
}
