import { useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  ChoiceChips,
  GenreChip,
  Notice,
  ProgrammeRow,
  SearchField,
  SelectField,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
} from '@/ui';
import { groupParams, groupValue, withGroup, type LiveProgrammeSearch } from './guideSearch';
import { channelLogo, channelProgress, isBlocked, programmeStatus } from './labels';
import { LiveNotFound } from './LiveNotFound';
import { LiveTabs } from './LiveTabs';
import {
  programmeSearchQuery,
  remindersQuery,
  type LiveProgrammeCard,
  type LiveReminder,
} from './programmes';
import { liveFacetsQuery, liveHomeQuery } from './queries';
import { clockOf, dayLabel, isRunning, localDay, rangeOf } from './time';
import { leadLabel, useReminderDialog } from './useReminderDialog';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/guide/search');

const SEARCH_KEY = 'live-programme-search';
/** Typing settles this long before the address and the search follow. */
const TYPE_MS = 300;

/** Hits by the day of their start, in their order. */
function byDay(items: readonly LiveProgrammeCard[]) {
  const days = new Map<string, LiveProgrammeCard[]>();
  for (const item of items) {
    const day = localDay(item.start);
    days.set(day, [...(days.get(day) ?? []), item]);
  }
  return [...days.entries()];
}

/** What the data say about a hit: its genres and «Neu». */
const metaOf = (t: TFunction, item: { genres?: string[]; flags?: string[] }) =>
  [...(item.genres ?? []), ...(item.flags?.includes('new') ? [t('live.epg.new')] : [])].join(
    ' · ',
  ) || undefined;

/**
 * LS-05, the search of the programme guide (concept 28, 14 section 3.5; stage 2): over the titles
 * and episode titles of every visible channel (not the descriptions, E-28-23 (a), Z-4), or the
 * programmes of a genre; «Wann», «Genre» and the group narrow it. Hits by day, each with its
 * reminder and, while it runs, «Einschalten». The channels without programme data are counted
 * (AK-L-190). Everything lives in the URL.
 */
export function LiveProgrammeSearchPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.search.title'));
  const search = route.useSearch();
  const navigate = route.useNavigate();
  const now = useNow();
  const goBack = useGoBack(paths.liveGuide);
  const today = localDay(now);
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;

  const [text, setText] = useState(search.q ?? '');
  const [seen, setSeen] = useState(search.q);
  if (search.q !== seen) {
    setSeen(search.q);
    // Back or a link changed the search; the address following the typing changes nothing.
    if ((search.q ?? '') !== text.trim()) setText(search.q ?? '');
  }
  const update = (next: LiveProgrammeSearch, replace = false) =>
    void navigate({ search: next, replace });
  useEffect(() => {
    const typed = text.trim();
    if (typed === (search.q ?? '')) return;
    const timer = window.setTimeout(
      () => void navigate({ search: { ...search, q: typed || undefined }, replace: true }),
      TYPE_MS,
    );
    return () => window.clearTimeout(timer);
  }, [navigate, search, text]);

  const q = search.q && search.q.length >= 2 ? search.q : undefined;
  const asked = q !== undefined || search.genre !== undefined;
  const results = useQuery({
    ...programmeSearchQuery({
      q,
      genre: search.genre ? [search.genre] : undefined,
      when: search.when ?? 'week',
      tz,
      ...groupParams(search),
    }),
    enabled: asked,
  });
  const home = useQuery(liveHomeQuery);
  const facets = useQuery(liveFacetsQuery({}));
  const reminderList = useQuery(remindersQuery);
  const reminders = useMemo(
    () =>
      new Map<string, LiveReminder>(
        (reminderList.data?.items ?? []).map((entry) => [entry.programme.ref, entry]),
      ),
    [reminderList.data],
  );
  const reminder = useReminderDialog();

  if (isApiError(results.error, 404) || isApiError(home.error, 404)) return <LiveNotFound />;

  const genreNames = [
    ...new Set([
      ...(results.data?.genres ?? []).map((entry) => entry.name),
      ...(home.data?.genres ?? []).map((entry) => entry.name),
      ...(search.genre ? [search.genre] : []),
    ]),
  ];
  const groups = (facets.data?.group ?? []).filter((entry) => entry.count > 0);
  const items = results.data?.items ?? [];
  const missing = results.data?.missingEpgChannels ?? 0;

  const row = (item: LiveProgrammeCard) => {
    const running = isRunning(item.start, item.stop, now);
    const set = reminders.get(item.ref);
    const future = item.start > now;
    const playing = running && !isBlocked(item.channel);
    return (
      <li key={item.ref}>
        <ProgrammeRow
          time={rangeOf(t, item.start, item.stop, language)}
          title={item.title}
          subtitle={item.subtitle}
          channel={{
            name: item.channel.name,
            number: item.channel.number,
            logoUrl: channelLogo(item.channel),
          }}
          meta={metaOf(t, item)}
          state={playing ? 'live' : running || future ? 'upcoming' : 'past'}
          stateText={playing ? t('live.epg.running') : undefined}
          progress={playing ? channelProgress(t, item, now) : undefined}
          status={running || future ? programmeStatus(t, item.channel, running) : undefined}
          reminder={
            set ? t('live.reminders.reminds', { lead: leadLabel(t, set.leadMinutes) }) : undefined
          }
          href={paths.liveProgramme(item.ref)}
          focusKey={`live-hit-${item.ref}`}
          actions={
            <SpatialGroup className={styles.actions} ordered>
              {running && (
                <SpatialButtonLink
                  variant="secondary"
                  size="sm"
                  icon="play"
                  href={paths.liveWatch(item.channel.id)}
                  aria-label={t('live.programme.watchLabel', {
                    title: item.title,
                    channel: item.channel.name,
                  })}
                >
                  {t('live.reminder.switchOn')}
                </SpatialButtonLink>
              )}
              {future && item.channel.hasEpg !== false && (
                <SpatialButton
                  variant="ghost"
                  size="sm"
                  icon="reminder"
                  aria-label={t(set ? 'live.reminders.editLabel' : 'live.reminder.setLabel', {
                    title: item.title,
                  })}
                  onPress={() =>
                    reminder.edit({
                      ref: item.ref,
                      title: item.title,
                      when: `${dayLabel(t, localDay(item.start), today, language)}, ${clockOf(item.start, language)}`,
                      channel: item.channel.name,
                      reminder: set && { id: set.id, leadMinutes: set.leadMinutes },
                    })
                  }
                >
                  {set ? t('live.reminder.edit') : t('live.reminder.set')}
                </SpatialButton>
              )}
            </SpatialGroup>
          }
        />
      </li>
    );
  };

  return (
    <SpatialPage defaultFocusKey={SEARCH_KEY}>
      <main className={styles.page}>
        <div className={styles.head}>
          <LiveTabs current="guide" />
          <SpatialGroup>
            <SpatialButton variant="ghost" icon="back" onPress={goBack}>
              {t('common.back')}
            </SpatialButton>
          </SpatialGroup>
          <h1 className={styles.title}>{t('live.search.title')}</h1>
        </div>

        <section className={styles.controls} aria-label={t('live.search.filters')}>
          <SpatialGroup focusKey="live-programme-search-box">
            <SearchField
              label={t('live.search.field')}
              placeholder={t('live.search.placeholder')}
              value={text}
              onChange={setText}
              focusKey={SEARCH_KEY}
              focusOnMount
            />
          </SpatialGroup>
          <ChoiceChips
            label={t('live.search.when')}
            focusKey="live-search-when"
            value={search.when ?? 'week'}
            onChange={(when) =>
              update({
                ...search,
                when: when === 'week' ? undefined : (when as LiveProgrammeSearch['when']),
              })
            }
            options={[
              { value: 'now', label: t('live.guide.jumpNow') },
              { value: 'today', label: t('live.guide.today') },
              { value: 'tomorrow', label: t('live.guide.tomorrow') },
              { value: 'week', label: t('live.search.week') },
            ]}
          />
          <SpatialGroup className={styles.facets} ordered>
            <SelectField<string>
              label={t('live.search.genre')}
              value={search.genre ?? ''}
              focusKey="live-search-genre"
              options={[
                { value: '', label: t('live.search.allGenres') },
                ...genreNames.map((name) => ({ value: name, label: name })),
              ]}
              onChange={(genre) => update({ ...search, genre: genre || undefined })}
            />
            <SelectField<string>
              label={t('live.channels.group')}
              value={groupValue(search)}
              focusKey="live-search-group"
              options={[
                { value: 'all', label: t('live.channels.allChannels') },
                { value: 'fav', label: t('live.channels.myChannels') },
                ...groups.map((entry) => ({ value: String(entry.id), label: entry.name })),
                ...(search.group !== undefined && !groups.some((entry) => entry.id === search.group)
                  ? [{ value: String(search.group), label: t('live.channels.group') }]
                  : []),
              ]}
              onChange={(value) => update(withGroup(search, value))}
            />
          </SpatialGroup>
        </section>
        {reminder.status}

        {missing > 0 && <Notice title={t('live.search.missing', { count: missing })} />}
        {isApiError(results.error, 503) && <Notice title={t('live.epg.rebuilding')} />}
        {results.isError && !isApiError(results.error, 503) && (
          <Notice tone="danger" title={problemMessage(t, results.error)} />
        )}

        {!asked && (
          <section className={styles.section} aria-labelledby="live-search-start">
            <p id="live-search-start" className={styles.hint} role="status">
              {text.trim().length === 1 ? t('search.tooShort') : t('live.search.start')}
            </p>
            {(home.data?.genres ?? []).length > 0 && (
              <SpatialGroup className={styles.chips} ordered>
                {(home.data?.genres ?? []).map((genre) => (
                  <GenreChip
                    key={genre.name}
                    name={genre.name}
                    href={paths.liveGuideSearch({ genre: genre.name, when: 'now' })}
                  />
                ))}
              </SpatialGroup>
            )}
          </section>
        )}

        {asked && results.isPending && <Skeleton shape="block" />}
        {asked && results.isSuccess && (
          <p className={styles.hint} role="status">
            {items.length > 0
              ? t('live.search.count', { count: results.data.total })
              : t('live.search.none')}
          </p>
        )}
        {items.length > 0 &&
          byDay(items).map(([day, hits]) => (
            <section key={day} className={styles.section} aria-labelledby={`live-hits-${day}`}>
              <h2 id={`live-hits-${day}`} className={styles.dayHead}>
                {dayLabel(t, day, today, language)}
              </h2>
              <ul className={styles.programmeList}>{hits.map(row)}</ul>
            </section>
          ))}
        {reminder.dialog}
      </main>
    </SpatialPage>
  );
}
