import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useBackKeys } from '@/lib/useBackKeys';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  Button,
  ChoiceChips,
  Notice,
  Skeleton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
} from '@/ui';
import discover from '@/features/discover/Discover.module.css';
import { liveRecordingRulesQuery, liveRecordingsQuery, type LiveRecordingsFilter } from './queries';
import { RECORDINGS_VIEWS, type RecordingsParams } from './recordingsParams';

const route = getRouteApi('/_authed/_active/_chrome/tv/recordings');

/** The focus key of the way back to «Fernsehen» above the title. */
const RECORDINGS_BACK_KEY = 'recordings-back';
/** Prefix of the tabs' focus keys; each tab gets `<prefix>-<part>`. */
const RECORDINGS_TABS_KEY = 'recordings-tabs';

/** The four parts in the order of the tabs (concept 32, 14.4). */
const PARTS = ['library', ...RECORDINGS_VIEWS] as const;
type Part = (typeof PARTS)[number];

/** The sentence of an empty part that says how a first one comes about. */
const EMPTY_BODY: Partial<
  Record<Part, 'liveTv.recordings.empty.library.body' | 'liveTv.recordings.empty.rules.body'>
> = {
  library: 'liveTv.recordings.empty.library.body',
  rules: 'liveTv.recordings.empty.rules.body',
};

/** The shortest search the server takes (listLiveRecordings `q`, V-4). */
const Q_MIN = 2;

/**
 * «Aufnahmen» (concept 32, 14.4) under «Fernsehen»: the recordings of the account in four parts,
 * «Fertig», «Läuft gerade», «Geplant» and «Serienregeln», each tab with its number (`total` of the
 * view, the length of the rule list). The part, and for «Fertig» the kind and the search, live in
 * the address. What is listed is the server's answer (9.2, 9.3, rule 12): 404 means TV is not
 * allowed; an empty part says so in a sentence.
 */
export function RecordingsPage() {
  const { t, i18n } = useTranslation();
  useDocumentTitle(t('liveTv.recordings.title'));
  const goBack = useGoBack(paths.tv());
  useBackKeys(goBack);
  const params = route.useSearch();
  const navigate = route.useNavigate();
  const part: Part = params.view ?? 'library';

  // The narrowed list of «Fertig»; a search of one character is no search yet (V-4).
  const filter: LiveRecordingsFilter = {
    ...(params.media ? { media: params.media } : {}),
    ...(params.q && params.q.length >= Q_MIN ? { q: params.q } : {}),
  };
  const narrowed = filter.media !== undefined || filter.q !== undefined;

  // Every tab counts its whole part, so all four lists ask for their first page.
  const library = useInfiniteQuery(liveRecordingsQuery('library'));
  const running = useInfiniteQuery(liveRecordingsQuery('running'));
  const upcoming = useInfiniteQuery(liveRecordingsQuery('upcoming'));
  const rules = useQuery(liveRecordingRulesQuery);
  const filtered = useInfiniteQuery({
    ...liveRecordingsQuery('library', filter),
    enabled: part === 'library' && narrowed,
  });

  const numbers = new Intl.NumberFormat(intlLocale(i18n.language));
  const counts: Record<Part, number | undefined> = {
    library: library.data?.pages[0]?.total,
    running: running.data?.pages[0]?.total,
    upcoming: upcoming.data?.pages[0]?.total,
    rules: rules.data?.items.length,
  };

  const lists = { running, upcoming };
  const shown =
    part === 'rules'
      ? { query: rules, total: counts.rules }
      : part === 'library'
        ? narrowed
          ? { query: filtered, total: filtered.data?.pages[0]?.total }
          : { query: library, total: counts.library }
        : { query: lists[part], total: counts[part] };
  const emptyBody = EMPTY_BODY[part];
  const notAllowed = [library, running, upcoming, rules].some((query) =>
    isApiError(query.error, 404),
  );

  const select = (value: string) =>
    void navigate({
      search: (): RecordingsParams =>
        RECORDINGS_VIEWS.some((view) => view === value)
          ? { view: value as (typeof RECORDINGS_VIEWS)[number] }
          : {},
      replace: true,
    });

  return (
    <SpatialPage defaultFocusKey={RECORDINGS_BACK_KEY}>
      <main className={discover.page} aria-busy={shown.query.isPending || undefined}>
        <div className={discover.head}>
          {/* The way back as a link above the title: «Fernsehen › Aufnahmen» (14.2). */}
          <SpatialButtonLink
            focusKey={RECORDINGS_BACK_KEY}
            variant="ghost"
            icon="back"
            href={paths.tv()}
          >
            {t('liveTv.title')}
          </SpatialButtonLink>
          <h1 className={discover.title}>{t('liveTv.recordings.title')}</h1>
          <p className={discover.overview}>{t('liveTv.recordings.overview')}</p>
          <SpatialGroup className={discover.actions}>
            <SpatialButtonLink variant="secondary" icon="grid" href={paths.tvGuide()}>
              {t('liveTv.guide')}
            </SpatialButtonLink>
          </SpatialGroup>
        </div>

        {notAllowed ? (
          <Notice title={t('liveTv.notAllowed')} />
        ) : (
          <>
            <ChoiceChips
              variant="tabs"
              label={t('liveTv.recordings.tabs.label')}
              focusKey={RECORDINGS_TABS_KEY}
              value={part}
              onChange={select}
              options={PARTS.map((entry) => {
                const count = counts[entry];
                return {
                  value: entry,
                  label: t(`liveTv.recordings.tabs.${entry}`),
                  ...(count === undefined ? {} : { count: numbers.format(count) }),
                };
              })}
            />

            {shown.query.isPending && <Skeleton shape="block" />}
            {shown.query.isError && !shown.query.data && (
              <Notice
                tone="danger"
                title={problemMessage(t, shown.query.error)}
                actions={
                  <Button icon="refresh" onPress={() => void shown.query.refetch()}>
                    {t('common.retry')}
                  </Button>
                }
              />
            )}
            {shown.total === 0 &&
              (part === 'library' && narrowed ? (
                <Notice title={t('liveTv.recordings.emptyFilter')} />
              ) : emptyBody ? (
                <Notice title={t(`liveTv.recordings.empty.${part}.title`)}>{t(emptyBody)}</Notice>
              ) : (
                <Notice title={t(`liveTv.recordings.empty.${part}.title`)} />
              ))}
          </>
        )}
      </main>
    </SpatialPage>
  );
}
