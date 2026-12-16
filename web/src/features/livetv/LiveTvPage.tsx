import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths, tvGroupOf, tvGroupSearch } from '@/app/paths';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  Button,
  ButtonLink,
  Notice,
  setSpatialFocus,
  Skeleton,
  SpatialButtonLink,
  SpatialPage,
} from '@/ui';
import { ChannelList, channelRowKey, groupChipKey } from './ChannelList';
import { ProgrammeGuide } from './ProgrammeGuide';
import { channelsOf, liveTvChannelsQuery, shownGroupOf } from './queries';
import { useNowNextRefresh, useProgrammeClock } from './useProgrammeClock';
import styles from './LiveTv.module.css';

const route = getRouteApi('/_authed/_active/_chrome/tv');

/** Prefix of the list's focus keys on this page. */
const LIST_KEY = 'tv-list';
/** The focus key of «Programmführer» above the list. */
const GUIDE_KEY = `${LIST_KEY}-guide`;

/** Typing in a field is not a key of the page. */
const isEditable = (target: EventTarget | null) =>
  target instanceof HTMLElement &&
  (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName));

/**
 * «Fernsehen» (concept 31, 11.5): the channels the active profile may watch, by number, with the
 * group choice, the programme running now with its progress and the next one. A line opens the
 * channel in full screen; the chosen group goes with it as the ring of up and down. The second
 * view is the programme guide of the group (`?view=guide`, «Programmführer» or `g`); Enter on a
 * cell watches its channel, Escape returns to the list. What is listed is the server's answer
 * (rule 12): 404 means TV is not allowed; an empty list is a plain sentence, no error.
 */
export function LiveTvPage() {
  const { t } = useTranslation();
  const search = route.useSearch();
  const group = tvGroupOf(search);
  const view = search.view;
  const navigate = route.useNavigate();
  const list = useQuery(liveTvChannelsQuery);
  const clock = useProgrammeClock();
  const goBack = useGoBack(paths.tv(group));
  const guide = view === 'guide';
  useDocumentTitle(guide ? t('liveTv.guide') : t('liveTv.title'));

  const channels = list.data?.channels ?? [];
  const groups = list.data?.groups ?? [];
  // A group that is gone (renamed in the administration) shows «Alle».
  const shownGroup = shownGroupOf(group, groups);
  const shown = channelsOf(channels, shownGroup, groups);
  const first = shown[0];
  useNowNextRefresh(list.data?.channels, clock);

  // Back from the guide, the focus is on «Programmführer» again, where the guide was opened.
  const wasGuide = useRef(guide);
  useEffect(() => {
    const back = wasGuide.current && !guide;
    wasGuide.current = guide;
    if (!back) return undefined;
    const frame = requestAnimationFrame(() => setSpatialFocus(GUIDE_KEY));
    return () => cancelAnimationFrame(frame);
  }, [guide]);

  // `g` opens the guide from the list, as the Guide key of a remote does (11.5).
  useEffect(() => {
    if (guide || channels.length === 0) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      if (event.altKey || event.ctrlKey || event.metaKey) return;
      if (event.key !== 'g' && event.key !== 'Guide') return;
      event.preventDefault();
      void navigate({ href: paths.tvGuide(shownGroup) });
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [channels.length, guide, navigate, shownGroup]);

  // The guide's keys close the view wherever the focus is: while the list or the guide loads
  // there is no guide to hear them, and on «Senderliste» the focus is outside the guide.
  useEffect(() => {
    if (!guide) return undefined;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || isEditable(event.target)) return;
      if (event.altKey || event.ctrlKey || event.metaKey) return;
      if (!['Escape', 'Backspace', 'g', 'Guide'].includes(event.key)) return;
      event.preventDefault();
      goBack();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [goBack, guide]);

  const states: ReactNode = (
    <>
      {list.isPending && <Skeleton shape="block" />}
      {list.isError &&
        (isApiError(list.error, 404) ? (
          <Notice title={t('liveTv.notAllowed')} />
        ) : (
          <Notice
            tone="danger"
            title={problemMessage(t, list.error)}
            actions={
              <Button icon="refresh" onPress={() => void list.refetch()}>
                {t('common.retry')}
              </Button>
            }
          />
        ))}
      {/* No channel although TV is allowed: none set up yet, or away from home only channels
          «Nur im Heimnetz» (8.6); the list cannot tell which, so one plain sentence says both. */}
      {list.isSuccess && channels.length === 0 && (
        <p className={styles.empty}>{t('liveTv.noChannelHere')}</p>
      )}
    </>
  );

  if (guide) {
    // The guide moves its own focus (arrows by programme and channel); no spatial navigation.
    return (
      <main className={styles.page} aria-busy={list.isPending || undefined}>
        <div className={styles.head}>
          <h1 className={styles.title}>{t('liveTv.guide')}</h1>
          <ButtonLink variant="secondary" icon="list" href={paths.tv(shownGroup)}>
            {t('liveTv.channelList')}
          </ButtonLink>
        </div>
        {states}
        {shown.length > 0 && (
          <ProgrammeGuide
            channels={shown}
            onWatch={(channel) => void navigate({ href: paths.tvChannel(channel.id, shownGroup) })}
            onClose={goBack}
            className={styles.guidePage}
          />
        )}
      </main>
    );
  }

  return (
    <SpatialPage
      defaultFocusKey={
        first ? channelRowKey(LIST_KEY, first.id) : groupChipKey(LIST_KEY, undefined)
      }
    >
      <main className={styles.page} aria-busy={list.isPending || undefined}>
        <div className={styles.head}>
          <h1 className={styles.title}>{t('liveTv.title')}</h1>
          {channels.length > 0 && (
            <SpatialButtonLink
              focusKey={GUIDE_KEY}
              variant="secondary"
              icon="grid"
              href={paths.tvGuide(shownGroup)}
            >
              {t('liveTv.guide')}
            </SpatialButtonLink>
          )}
        </div>
        {states}
        {channels.length > 0 && (
          <ChannelList
            channels={channels}
            groups={groups}
            group={shownGroup}
            onGroup={(next) => void navigate({ search: tvGroupSearch(next), replace: true })}
            hrefOf={(channel) => paths.tvChannel(channel.id, shownGroup)}
            focusKey={LIST_KEY}
            now={clock}
          />
        )}
      </main>
    </SpatialPage>
  );
}
