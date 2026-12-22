import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { companionReason } from '@/api/errors';
import { Text } from '@/ui';
import { afterDialogsClosed, ConfirmDialog, focusLost, type StatusMessage } from '@/ui/aria';
import { RESTART_POLL_MS } from '../restart';
import { companionView, isOrderRunning, type CompanionDirection } from './companion';
import {
  CompanionContext,
  type Companion,
  type CompanionPlace,
  type CompanionRefusal,
} from './companionContext';
import {
  invalidateLiveTv,
  liveGrantsQuery,
  liveMulticastQuery,
  switchLiveMulticast,
  type LiveMulticastOrder,
} from './queries';

/** While the updater is busy, and for the time after an order in which it is, the page asks on. */
const BUSY_POLL_MS = 5_000;
/** The updater refuses for a minute after an order; the server remembers its answer for 10 s. */
const BUSY_FOR_MS = 75_000;
/** The updater gives an order up after about this long; a server still away then needs help. */
export const COMPANION_GIVE_UP_MS = 50 * 60_000;

interface CompanionProviderProps {
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
  /** Leads to a source or to the card in «Einstellungen», and puts the focus there. */
  onReturn: (place: CompanionPlace) => void;
  /** The panel of the running order (CompanionProgress). */
  progressRef: RefObject<HTMLDivElement | null>;
  children: ReactNode;
}

/**
 * The multicast companion for the whole page «Fernsehen» (concept 33, 7.3 and 7.4). An order
 * restarts the server and outlives it: the updater keeps its state in a file, so the page keeps
 * asking, shows the phase it was told last while the server is away, and says how it ended. It
 * then leads back to where the order was asked for, unless the reader went elsewhere meanwhile.
 * An order that was started in another window is followed as well, without leading anywhere.
 */
export function CompanionProvider({
  onMessage,
  onReturn,
  progressRef,
  children,
}: CompanionProviderProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  // When the updater was last seen busy or about to be (an order ended or was refused), ms.
  const busySince = useRef(0);
  // Where the running order was asked for; null follows an order of another window.
  const followed = useRef<{ place: CompanionPlace | null } | null>(null);
  // The answer to an order was lost (the server went away with it): it may run all the same.
  const unanswered = useRef<CompanionPlace | null>(null);
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  const query = useQuery({
    ...liveMulticastQuery,
    // The server is away during an order: the next question comes by itself.
    retry: false,
    refetchInterval: ({ state: { data } }) => {
      if (data?.order && isOrderRunning(data.order)) return RESTART_POLL_MS;
      const busy = data?.switch.state === 'refuses' && data.switch.code === 'busy';
      return busy || Date.now() - busySince.current < BUSY_FOR_MS ? BUSY_POLL_MS : false;
    },
  });
  const { data } = query;
  const view = useMemo(() => data && companionView(data), [data]);
  const running = view?.running ?? null;
  const away = running !== null && query.isError;
  const silent = away && query.errorUpdatedAt - query.dataUpdatedAt >= COMPANION_GIVE_UP_MS;

  const [refusal, setRefusal] = useState<CompanionRefusal | null>(null);
  const order = useMutation({
    mutationFn: ({ direction }: { direction: CompanionDirection; place: CompanionPlace }) =>
      switchLiveMulticast(direction),
    onMutate: () => setRefusal(null),
    onSuccess: async (accepted, { place }) => {
      // An answer from before the order must not land on top of it.
      await queryClient.cancelQueries({ queryKey: liveMulticastQuery.queryKey });
      followed.current = { place };
      queryClient.setQueryData(
        liveMulticastQuery.queryKey,
        (known) => known && { ...known, order: accepted },
      );
    },
    onError: (error, { direction, place }) => {
      setRefusal({ direction, place, error });
      unanswered.current = isApiError(error) ? null : place;
      busySince.current = Date.now();
      void queryClient.invalidateQueries({ queryKey: liveMulticastQuery.queryKey });
    },
  });

  const ended = useCallback(
    async (result: LiveMulticastOrder, place: CompanionPlace | null) => {
      busySince.current = Date.now();
      setRefusal(null);
      // Also asks for the companion once more: the interval above goes on from that answer.
      await invalidateLiveTv(queryClient);
      const signal = unmounted.current?.signal;
      if (signal?.aborted) return;
      if (result.phase === 'done') {
        onMessage(t(`admin.tv.companion.done.${result.direction}`));
      } else {
        onMessage(
          `${t(`admin.tv.companion.failed.${result.direction}`)}: ${companionReason(t, result.code, result.message)}`,
          'danger',
        );
      }
      if (!place) return;
      await afterDialogsClosed(signal);
      // The panel took the focus with it; a reader who works elsewhere stays there.
      if (!signal?.aborted && focusLost()) onReturn(place);
    },
    [onMessage, onReturn, queryClient, t],
  );

  const current = data?.order;
  useEffect(() => {
    if (!current) {
      followed.current = null;
      return;
    }
    if (isOrderRunning(current)) {
      followed.current ??= { place: unanswered.current };
      unanswered.current = null;
      return;
    }
    if (!followed.current) return;
    const { place } = followed.current;
    followed.current = null;
    void ended(current, place);
  }, [current, ended]);

  const focusProgress = useCallback(async () => {
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    if (!signal?.aborted) progressRef.current?.focus();
  }, [progressRef]);

  const { mutateAsync } = order;
  const start = useCallback(
    (direction: CompanionDirection, place: CompanionPlace) =>
      mutateAsync({ direction, place }).then(
        () => true,
        () => false,
      ),
    [mutateAsync],
  );

  const [asked, setAsked] = useState<{
    direction: CompanionDirection;
    place: CompanionPlace;
  } | null>(null);
  const [askOpen, setAskOpen] = useState(false);
  const ask = useCallback((direction: CompanionDirection, place: CompanionPlace) => {
    setAsked({ direction, place });
    setAskOpen(true);
  }, []);
  // How many sources receive nothing without the companion.
  const grants = useQuery({ ...liveGrantsQuery, enabled: asked?.direction === 'off' });
  const affected = new Set(
    grants.data?.grants
      .filter((grant) => grant.kind === 'multicast' && grant.state === 'granted')
      .map((grant) => grant.sourceId),
  ).size;
  const confirm = async ({ direction, place }: NonNullable<typeof asked>) => {
    if (!(await start(direction, place))) return;
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    // The button went with the order; the reader may have gone on during the checks.
    if (!signal?.aborted && focusLost()) progressRef.current?.focus();
  };

  const pending = order.isPending ? order.variables.direction : null;
  const firstError = data ? null : query.error;
  const companion = useMemo<Companion>(
    () => ({
      data,
      view,
      error: firstError,
      pending,
      refusal: running ? null : refusal,
      away,
      silent,
      ask,
      start,
      showCard: () => onReturn({ at: 'card' }),
      focusProgress,
    }),
    [
      data,
      view,
      firstError,
      pending,
      running,
      refusal,
      away,
      silent,
      ask,
      start,
      onReturn,
      focusProgress,
    ],
  );

  return (
    <CompanionContext value={companion}>
      {children}
      {asked && (
        <ConfirmDialog
          isOpen={askOpen}
          onOpenChange={setAskOpen}
          title={t(`admin.tv.companion.confirm.${asked.direction}Title`)}
          body={t('admin.tv.companion.confirm.body')}
          confirmLabel={t(
            asked.direction === 'on' ? 'admin.tv.companion.enable' : 'admin.tv.companion.disable',
          )}
          cancelLabel={t('common.cancel')}
          tone={asked.direction === 'on' ? 'primary' : 'danger'}
          onConfirm={() => void confirm(asked)}
        >
          {asked.direction === 'off' && affected > 0 && (
            <Text>{t('admin.tv.companion.confirm.sources', { count: affected })}</Text>
          )}
        </ConfirmDialog>
      )}
    </CompanionContext>
  );
}
