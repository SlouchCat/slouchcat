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
import { afterDialogsClosed, ConfirmDialog, focusLost, type StatusMessage } from '@/ui/aria';
import { RESTART_POLL_MS } from '../restart';
import { companionView, isOrderRunning, isSameOrder, type CompanionDirection } from './companion';
import {
  CompanionContext,
  type Companion,
  type CompanionPlace,
  type CompanionRefusal,
} from './companionContext';
import { isCalm, refusalSentence, unansweredSentence } from './companionParts';
import {
  invalidateLiveTv,
  liveGrantsQuery,
  liveMulticastQuery,
  switchLiveMulticast,
  type LiveMulticast,
  type LiveMulticastOrder,
} from './queries';

/** While the updater is busy, no answer came yet, or an order just ended, the page asks on. */
const BUSY_POLL_MS = 5_000;
/** Otherwise it asks now and then while it is in sight: the state may change by hand. */
const SLOW_POLL_MS = 30_000;
/** The updater refuses for a minute after an order; the server remembers its answer for 10 s. */
const BUSY_FOR_MS = 75_000;
/** The updater gives an order up after about this long; a server still away then needs help. */
export const COMPANION_GIVE_UP_MS = 50 * 60_000;

/** A click on «Einschalten» or «Ausschalten», until its order runs or is known not to. */
interface Sent {
  direction: CompanionDirection;
  place: CompanionPlace;
  /** What the server reported before the click, with the last order it knew. */
  known: LiveMulticast | undefined;
  isOpen?: () => boolean;
  /** Settles `start`: true when the order runs. */
  settle: (started: boolean) => void;
  /** When its answer turned out lost, ms: it may run all the same, so the page asks on. */
  lostAt?: number;
  /** When the server first answered after that, without the order, ms. */
  answeredAt?: number;
}

/** A refusal with the time it came, ms; whether the server answered since follows from that. */
type Refused = Omit<CompanionRefusal, 'outcome'> & { at: number; lost: boolean };

/** An order the updater took: it runs and is past the checks, which may still refuse it. */
const isUnderway = (order: LiveMulticastOrder): boolean =>
  isOrderRunning(order) && order.phase !== 'checking';

/** Whether the order is a new one in the direction of the click: then it is the click's own. */
const isOwn = (sent: Sent, order: LiveMulticastOrder): boolean =>
  order.direction === sent.direction &&
  !(sent.known?.order && isSameOrder(order, sent.known.order));

/** Whether a refusal says nothing any more: it is as wanted, or the updater is ready again. */
function isSettled(refusal: Refused, data: LiveMulticast, answeredAt: number): boolean {
  if (answeredAt <= refusal.at) return false;
  const reached =
    refusal.direction === 'on'
      ? data.companion === 'running'
      : data.companion === 'missing' && data.configured !== 'yes';
  if (reached) return true;
  // The first answers may still be the one the server remembers from before.
  const isReady = data.switch.state === 'ready' && answeredAt - refusal.at >= BUSY_POLL_MS;
  return isReady && !refusal.lost && isCalm(refusal.error);
}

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
 *
 * Orders are told apart by their start. The updater reports an order while it still checks it and
 * puts the one before back when it refuses, so another order in its place is no end of it. The
 * answer to a click can get lost while its order runs (the server restarts, a proxy gives up): a
 * new order in the same direction is then taken for the click's own, also when it already ended.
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
  // The running order and where it was asked for; without a place it is one of another window.
  const followed = useRef<{ order: LiveMulticastOrder; place: CompanionPlace | null } | null>(null);
  const sent = useRef<Sent | null>(null);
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
    // Only while the page is in sight (refetchIntervalInBackground stays off).
    refetchInterval: ({ state: { data } }) => {
      if (!data) return BUSY_POLL_MS;
      if (data.order && isOrderRunning(data.order)) return RESTART_POLL_MS;
      const isLost = sent.current?.lostAt !== undefined;
      const busy = data.switch.state === 'refuses' && data.switch.code === 'busy';
      return isLost || busy || Date.now() - busySince.current < BUSY_FOR_MS
        ? BUSY_POLL_MS
        : SLOW_POLL_MS;
    },
  });
  const { dataUpdatedAt } = query;

  const [refusal, setRefusal] = useState<Refused | null>(null);
  if (refusal && query.data && isSettled(refusal, query.data, dataUpdatedAt)) setRefusal(null);

  const order = useMutation({
    mutationFn: ({ direction }: Sent) => switchLiveMulticast(direction),
    onMutate: (asked) => {
      sent.current?.settle(false);
      sent.current = asked;
      setRefusal(null);
    },
    onSuccess: async (accepted, asked) => {
      // An answer from before the order must not land on top of it.
      await queryClient.cancelQueries({ queryKey: liveMulticastQuery.queryKey });
      sent.current = null;
      followed.current = { order: accepted, place: asked.place };
      queryClient.setQueryData(
        liveMulticastQuery.queryKey,
        (known) => known && { ...known, order: accepted },
      );
      asked.settle(true);
    },
    onError: (error, asked) => {
      // Only a problem body is an answer of Slouchcat; anything else is a proxy's or none.
      const lost = !isApiError(error) || error.problem === null;
      // Its order already ran to its end, and the page said so.
      if (lost && sent.current !== asked) return;
      const { direction, place, isOpen } = asked;
      const at = Date.now();
      if (lost) {
        asked.lostAt = at;
      } else {
        sent.current = null;
        asked.settle(false);
      }
      const refused: Refused = { direction, place, error, at, lost };
      const isAlready = !lost && ['already_on', 'already_off'].includes(error.code);
      if (isAlready || (isOpen && !isOpen())) {
        // The notice would vanish with the next answer, or its place is gone.
        const outcome = lost ? 'asking' : 'refused';
        onMessage(refusalSentence(t, { ...refused, outcome }), isAlready ? 'info' : 'danger');
      } else {
        setRefusal(refused);
      }
      busySince.current = at;
      void queryClient.invalidateQueries({ queryKey: liveMulticastQuery.queryKey });
    },
  });

  /** Leads back once the panel took the focus with it; a reader who works elsewhere stays there. */
  const goBack = useCallback(
    async (place: CompanionPlace) => {
      const signal = unmounted.current?.signal;
      await afterDialogsClosed(signal);
      if (!signal?.aborted && focusLost()) onReturn(place);
    },
    [onReturn],
  );

  const ended = useCallback(
    async (result: LiveMulticastOrder, place: CompanionPlace | null) => {
      busySince.current = Date.now();
      setRefusal(null);
      // Also asks for the companion once more: the interval above goes on from that answer.
      await invalidateLiveTv(queryClient);
      if (unmounted.current?.signal.aborted) return;
      if (result.phase === 'done') {
        onMessage(t(`admin.tv.companion.done.${result.direction}`));
      } else {
        const title = t(`admin.tv.companion.failed.${result.direction}`);
        // A message of the updater may come without its full stop.
        const reason = companionReason(t, result.code, result.message).replace(/[^.!?]$/, '$&.');
        onMessage(`${title}: ${reason} ${t('admin.tv.companion.failed.more')}`, 'danger');
      }
      if (place) await goBack(place);
    },
    [goBack, onMessage, queryClient, t],
  );

  /** Takes in what an answer says about orders: one that runs, one that ended, or none. */
  const track = useCallback(
    (current: LiveMulticastOrder | undefined, updatedAt: number) => {
      const asked = sent.current;
      const isLost = asked?.lostAt !== undefined;
      const own = asked && current && isOwn(asked, current) ? asked : null;
      const before = followed.current;
      const isSame = before !== null && current !== undefined && isSameOrder(before.order, current);
      if (current && isOrderRunning(current)) {
        followed.current = { order: current, place: isSame ? before.place : null };
        if (own && isLost) {
          sent.current = null;
          followed.current.place = own.place;
          own.settle(true);
        }
        return;
      }
      followed.current = null;
      if (own && (isLost || isSame)) {
        // It ended before its answer or the next one came.
        sent.current = null;
        own.settle(false);
        void ended(current!, own.place);
        return;
      }
      if (isSame) {
        void ended(current, before.place);
      } else if (before?.place) {
        // The updater refused it after its answer was lost: the notice says so where it was asked.
        if (before.place.at === 'dialog') onMessage(unansweredSentence(t, 'none'), 'danger');
        void goBack(before.place);
      }
      if (!asked || !isLost || updatedAt <= asked.lostAt!) return;
      // An answer without the order: it may still turn up, but not for ever.
      asked.answeredAt ??= updatedAt;
      if (updatedAt - asked.answeredAt >= BUSY_FOR_MS) {
        sent.current = null;
        asked.settle(false);
      }
    },
    [ended, goBack, onMessage, t],
  );
  const reported = query.data?.order;
  useEffect(() => {
    if (dataUpdatedAt > 0) track(reported, dataUpdatedAt);
  }, [reported, dataUpdatedAt, track]);

  const focusProgress = useCallback(async () => {
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    if (!signal?.aborted) progressRef.current?.focus();
  }, [progressRef]);

  // While the updater checks a click it already reports the order and calls itself busy. The
  // button says that; the panel comes once the order is taken.
  const { isPending, variables, mutate } = order;
  const data =
    isPending && variables.known && (!reported || !isUnderway(reported))
      ? variables.known
      : query.data;
  const view = useMemo(() => data && companionView(data), [data]);
  const running = view?.running ?? null;
  const away = running !== null && query.isError;
  const silent = away && query.errorUpdatedAt - dataUpdatedAt >= COMPANION_GIVE_UP_MS;

  const start = useCallback(
    (direction: CompanionDirection, place: CompanionPlace, isOpen?: () => boolean) =>
      new Promise<boolean>((settle) => {
        const known = queryClient.getQueryData(liveMulticastQuery.queryKey);
        mutate({ direction, place, known, isOpen, settle });
      }),
    [mutate, queryClient],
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
  const affected =
    grants.data &&
    new Set(
      grants.data.grants
        .filter((grant) => grant.kind === 'multicast' && grant.state === 'granted')
        .map((grant) => grant.sourceId),
    ).size;
  const consequence =
    asked?.direction !== 'off' || affected === 0
      ? undefined
      : affected === undefined
        ? t('admin.tv.companion.confirm.someSources')
        : t('admin.tv.companion.confirm.sources', { count: affected });
  const confirm = async ({ direction, place }: NonNullable<typeof asked>) => {
    if (!(await start(direction, place))) return;
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    // The button went with the order; the reader may have gone on during the checks.
    if (!signal?.aborted && focusLost()) progressRef.current?.focus();
  };

  const pending = isPending ? variables.direction : null;
  const firstError = data ? null : query.error;
  const shownRefusal = useMemo<CompanionRefusal | null>(() => {
    if (!refusal || running) return null;
    const { lost, at } = refusal;
    const outcome = !lost ? 'refused' : dataUpdatedAt > at ? 'none' : 'asking';
    return { ...refusal, outcome };
  }, [refusal, running, dataUpdatedAt]);
  const companion = useMemo<Companion>(
    () => ({
      data,
      view,
      error: firstError,
      pending,
      refusal: shownRefusal,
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
      shownRefusal,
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
          body={[t('admin.tv.companion.confirm.body'), consequence].filter(Boolean).join(' ')}
          confirmLabel={t(
            asked.direction === 'on' ? 'admin.tv.companion.enable' : 'admin.tv.companion.disable',
          )}
          cancelLabel={t('common.cancel')}
          tone={asked.direction === 'on' ? 'primary' : 'danger'}
          onConfirm={() => void confirm(asked)}
        />
      )}
    </CompanionContext>
  );
}
