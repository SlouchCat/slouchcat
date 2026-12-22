import type { AdminItem, MetadataCandidate, MetadataProvider } from '@slouchcat/api-client';
import { useMutation, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, request } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { MatchSearchForm, type MatchSearchInput } from '@/features/shared/MatchSearchForm';
import { CandidateCard, Notice } from '@/ui';
import { FormDialog, RadioGroup } from '@/ui/aria';
import styles from './maintenance/Maintenance.module.css';

type MatchKind = 'movie' | 'series';

interface Search {
  provider: MetadataProvider;
  kind: MatchKind;
  query: string;
  year?: number;
}

interface MatchDialogProps {
  itemId: string;
  /** Starting values of the search: the parsed title, its year and kind. */
  title: string;
  year?: number;
  kind: MatchKind;
  onClose: () => void;
  /** After the assignment was stored (202). */
  onMatched: (item: AdminItem) => void;
}

/**
 * Manual assignment of a title to a provider entry (B-6): search TMDB or TVDB, pick a candidate,
 * the server stores its id and refreshes the title. Shared by the maintenance and the item page.
 */
export function MatchDialog({ onClose, onMatched, ...search }: MatchDialogProps) {
  const { t } = useTranslation();
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.match.title')}
      description={t('admin.match.description')}
    >
      <MatchSearch
        {...search}
        onCancel={onClose}
        onMatched={(item) => {
          onMatched(item);
          onClose();
        }}
      />
    </FormDialog>
  );
}

interface MatchSearchProps extends Omit<MatchDialogProps, 'onClose'> {
  /** «Abbrechen» next to «Suchen»; without it there is none (the tab of the metadata editor). */
  onCancel?: () => void;
}

/** The search and the hits of the manual assignment, in MatchDialog or the metadata editor. */
export function MatchSearch({ itemId, title, year, kind, onCancel, onMatched }: MatchSearchProps) {
  const { t } = useTranslation();
  const [provider, setProvider] = useState<MetadataProvider>('tmdb');
  const candidateTitle = (candidate: MetadataCandidate) =>
    candidate.year !== undefined
      ? t('admin.titleYear', { title: candidate.title, year: candidate.year })
      : candidate.title;
  const [searchKind, setSearchKind] = useState<MatchKind>(kind);
  const [search, setSearch] = useState<Search | null>(null);

  const results = useQuery({
    queryKey: ['admin', 'metadata-search', search],
    queryFn: ({ signal }): Promise<MetadataCandidate[]> =>
      request(
        api.GET('/admin/metadata/search', {
          params: {
            query: {
              provider: search?.provider ?? 'tmdb',
              kind: search?.kind ?? 'movie',
              query: search?.query ?? '',
              year: search?.year,
            },
          },
          signal,
        }),
      ),
    enabled: search !== null,
    retry: false,
  });

  const match = useMutation({
    mutationFn: (candidate: MetadataCandidate): Promise<AdminItem> =>
      request(
        api.PUT('/admin/items/{id}/match', {
          params: { path: { id: itemId } },
          body: { provider: candidate.provider, providerId: candidate.providerId },
        }),
      ),
    onSuccess: (item) => onMatched(item),
  });

  const onSearch = ({ query, year: chosenYear }: MatchSearchInput) => {
    const next: Search = {
      provider,
      // TVDB knows series only.
      kind: provider === 'tvdb' ? 'series' : searchKind,
      query,
      year: chosenYear,
    };
    // The same search again (after "TMDB nicht erreichbar"): same query key, so ask anew.
    if (search !== null && JSON.stringify(next) === JSON.stringify(search)) void results.refetch();
    else setSearch(next);
  };

  return (
    <>
      {/* The search part shared with the correction of a TV recording (N-12). */}
      <MatchSearchForm
        query={title}
        queryLabel={t('admin.match.query')}
        year={{
          ...(year !== undefined ? { defaultValue: year } : {}),
          label: t('admin.match.year'),
          invalid: t('admin.match.yearInvalid'),
        }}
        searchLabel={t('admin.match.search')}
        searchingLabel={t('admin.match.searching')}
        searching={results.isFetching}
        {...(onCancel ? { onCancel } : {})}
        onSearch={onSearch}
      >
        <RadioGroup
          label={t('admin.match.provider')}
          value={provider}
          onChange={(value) => setProvider(value === 'tvdb' ? 'tvdb' : 'tmdb')}
          options={[
            { value: 'tmdb', label: t('admin.item.facts.tmdb') },
            { value: 'tvdb', label: t('admin.item.facts.tvdb') },
          ]}
        />
        <RadioGroup
          label={t('admin.match.kind')}
          value={provider === 'tvdb' ? 'series' : searchKind}
          onChange={(value) => setSearchKind(value === 'series' ? 'series' : 'movie')}
          options={[
            { value: 'movie', label: t('kind.movie'), isDisabled: provider === 'tvdb' },
            { value: 'series', label: t('kind.series') },
          ]}
        />
      </MatchSearchForm>

      {results.isError && <Notice tone="danger">{problemMessage(t, results.error)}</Notice>}
      {match.isError && <Notice tone="danger">{problemMessage(t, match.error)}</Notice>}
      {results.isSuccess && results.data.length === 0 && <Notice>{t('admin.match.none')}</Notice>}
      {results.isSuccess && results.data.length > 0 && (
        <section className={styles.candidates} aria-labelledby="match-results">
          <h3 id="match-results" className={styles.listTitle}>
            {t('admin.match.results')}
          </h3>
          <ul className={styles.candidateList}>
            {results.data.map((candidate) => (
              <li key={`${candidate.provider}-${candidate.providerId}`}>
                <CandidateCard
                  title={candidateTitle(candidate)}
                  subtitle={
                    candidate.originalTitle !== candidate.title
                      ? candidate.originalTitle
                      : undefined
                  }
                  overview={candidate.overview}
                  posterUrl={candidate.posterUrl}
                  aria-label={t('admin.match.choose', { title: candidateTitle(candidate) })}
                  isDisabled={match.isPending}
                  onPress={() => match.mutate(candidate)}
                />
              </li>
            ))}
          </ul>
        </section>
      )}
    </>
  );
}
