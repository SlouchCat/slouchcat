import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors, problemMessage } from '@/api/errors';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { Notice, Text, useSpatialHold } from '@/ui';
import { AriaButton, Choices, Form, FormDialog, RadioGroup } from '@/ui/aria';
import { ChannelLogo } from './NowNext';
import { nowNextAt } from './programme';
import {
  liveKey,
  liveRecordingStorageQuery,
  orderLiveRecording,
  orderLiveRecordingRule,
  type LiveChannel,
  type LiveRecording,
  type Ordered,
} from './queries';
import { recordingTitle } from './recordingText';
import styles from './Recordings.module.css';

// «Sendung aufnehmen» (concept 32, 14.5; `#web/sofortaufnahme`, `#web/sofortaufnahme-ohne-
// programmdaten`, `#web/kontingent-sofort`): an instant recording of the channel. With a programme
// running: «Nur diese Sendung» or «Serie aufnehmen» (E-M11: the rule, then the running episode as an
// instant recording); without programme data the length instead (7.5). At a reached quota the
// dialog warns, the button stays: the server decides and refuses with 409 (E-M5, rule 12). Loaded on
// demand from «Fernsehen»; it holds the page's arrow keys while open.

/** The lengths of an instant recording without programme data (7.5, `LiveRecordingCreate.minutes`). */
const MINUTES = [30, 60, 90, 120, 180] as const;
type Minutes = (typeof MINUTES)[number];

/** What the page says after the dialog closed (`danger`: an order that failed after «Abbrechen»). */
export interface RecordOutcome {
  tone: 'info' | 'warning' | 'danger';
  text: string;
}

/** The code the server gave the field `minutes` of a refused order (422), if any. */
const minutesCode = (error: unknown): string | undefined =>
  isApiError(error, 422)
    ? error.problem?.errors?.find((entry) => entry.field === 'minutes')?.code
    : undefined;

type Result =
  | { kind: 'once'; ordered: Ordered<LiveRecording>; fallback: string }
  | { kind: 'series'; second: { ok: true } | { ok: false; error: unknown } };

interface RecordDialogProps {
  channel: LiveChannel;
  /** The page's clock: which programme runs now. */
  now: number;
  onClose: () => void;
  /** Ordered: the dialog closes and the page says what happened. */
  onDone: (outcome: RecordOutcome) => void;
}

export function RecordDialog({ channel, now, onClose, onDone }: RecordDialogProps) {
  const { t } = useTranslation();
  useSpatialHold(true);
  // The account's limits come as a field of the order (`planned_limit_reached`,
  // `rule_limit_reached` on `programmeStart`); everything else as the problem's sentence.
  const failureOf = (error: unknown) =>
    formErrors(t, error).fields.programmeStart ?? problemMessage(t, error);
  const queryClient = useQueryClient();
  const storage = useQuery(liveRecordingStorageQuery);
  const running = nowNextAt(channel, now).now;
  // The server may know no programme any more (it ended meanwhile): then the length is asked.
  const [noProgramme, setNoProgramme] = useState(false);
  const programme = noProgramme ? undefined : running;
  const [what, setWhat] = useState<'once' | 'series'>('once');
  const [minutes, setMinutes] = useState<Minutes>(60);
  // Closed with «Abbrechen» while the order was on its way: its result goes to the page.
  const closed = useRef(false);
  // One order at a time, also for a second press before the pending state is shown.
  const busy = useRef(false);
  const close = () => {
    closed.current = true;
    onClose();
  };

  /**
   * The instant recording. With a length the server may know a programme the client does not
   * (422 `minutes` `not_allowed`): then once more without the length, the server records the
   * programme. Only once: the second answer stands.
   */
  const instant = async (withMinutes: boolean): Promise<Ordered<LiveRecording>> => {
    try {
      return await orderLiveRecording(
        withMinutes
          ? { channelId: channel.id, instant: true, minutes }
          : { channelId: channel.id, instant: true },
      );
    } catch (error) {
      if (!withMinutes || minutesCode(error) !== 'not_allowed') throw error;
      return orderLiveRecording({ channelId: channel.id, instant: true });
    }
  };

  const order = useMutation({
    mutationFn: async (): Promise<Result> => {
      if (programme && what === 'series') {
        // E-M11: the rule first; only when it stands, the running episode from now.
        await orderLiveRecordingRule(channel.id, programme.start);
        try {
          await orderLiveRecording({ channelId: channel.id, instant: true });
          return { kind: 'series', second: { ok: true } };
        } catch (error) {
          return { kind: 'series', second: { ok: false, error } };
        }
      }
      const ordered = await instant(programme === undefined);
      return { kind: 'once', ordered, fallback: programme?.title ?? channel.name };
    },
    // The options' callbacks run after «Abbrechen» as well (the mutation's, not the observer's).
    onSuccess: (result) => {
      // The page says it at once; the lists are read anew behind it, not awaited (W-2).
      if (result.kind === 'series') {
        onDone(
          result.second.ok
            ? { tone: 'info', text: t('liveTv.recordings.done.series') }
            : {
                tone: 'warning',
                text: t('liveTv.recordings.done.seriesHalf', {
                  reason: problemMessage(t, result.second.error),
                }),
              },
        );
      } else {
        onDone({
          tone: 'info',
          text: result.ordered.hidden
            ? t('liveTv.recordings.done.hidden')
            : t('liveTv.recordings.done.started', {
                title: recordingTitle(result.ordered.value) || result.fallback,
              }),
        });
      }
      void invalidateAfterChange(queryClient, { queryKey: liveKey });
    },
    onError: (error) => {
      // The quota the dialog warns of comes from the storage: read it anew (H-8).
      if (isApiError(error, 409) && error.code === 'recording_quota_reached') {
        void queryClient.invalidateQueries({ queryKey: liveRecordingStorageQuery.queryKey });
      }
      if (closed.current) {
        onDone({ tone: 'danger', text: failureOf(error) });
        return;
      }
      // 422 `minutes` `required`: the channel has no programme now; ask for the length.
      if (programme && minutesCode(error) === 'required') {
        setNoProgramme(true);
        order.reset();
      }
    },
    onSettled: () => {
      busy.current = false;
    },
  });

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy.current) return;
    busy.current = true;
    order.mutate();
  };

  const failure = order.isError ? failureOf(order.error) : null;
  const reached = storage.data?.level === 'reached';
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t('liveTv.recordings.dialog.title')}
    >
      <Form className={styles.dialogForm} onSubmit={onSubmit}>
        <div className={styles.dialogHead}>
          <ChannelLogo channel={channel} className={styles.dialogLogo} />
          <div className={styles.dialogText}>
            <p className={styles.dialogProgramme}>{programme?.title ?? channel.name}</p>
            <Text tone="secondary" variant="caption">
              {[
                channel.name,
                programme
                  ? t('liveTv.recordings.dialog.untilEnd')
                  : t('liveTv.recordings.dialog.noGuide'),
              ].join(t('format.separator'))}
            </Text>
          </div>
        </div>
        {reached && (
          <Notice tone="warning" title={t('liveTv.recordings.dialog.quotaReachedTitle')}>
            {t('liveTv.recordings.dialog.quotaReached')}
          </Notice>
        )}
        {failure && <Notice tone="danger">{failure}</Notice>}
        {programme ? (
          <Choices
            legend={t('liveTv.recordings.dialog.what')}
            name="what"
            value={what}
            onChange={(value) => {
              order.reset();
              setWhat(value === 'series' ? 'series' : 'once');
            }}
            choices={[
              {
                value: 'once',
                label: t('liveTv.recordings.dialog.once'),
                help: t('liveTv.recordings.dialog.onceHelp'),
              },
              {
                value: 'series',
                label: t('liveTv.recordings.dialog.series'),
                help: t('liveTv.recordings.dialog.seriesHelp', { channel: channel.name }),
              },
            ]}
          />
        ) : (
          <RadioGroup
            label={t('liveTv.recordings.dialog.duration')}
            description={t('liveTv.recordings.dialog.durationHelp')}
            orientation="vertical"
            name="minutes"
            value={String(minutes)}
            onChange={(value) => {
              order.reset();
              setMinutes(MINUTES.find((entry) => String(entry) === value) ?? 60);
            }}
            options={MINUTES.map((entry) => ({
              value: String(entry),
              label: t('liveTv.recordings.dialog.minutes', { count: entry }),
            }))}
          />
        )}
        <Text tone="secondary" variant="caption">
          {t('liveTv.recordings.dialog.quality')}
        </Text>
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={close}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" icon="record" isPending={order.isPending}>
            {order.isPending
              ? t('liveTv.recordings.dialog.submitting')
              : t('liveTv.recordings.dialog.submit')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
