import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors, problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { Button, Notice, Text, useSpatialHold, VisuallyHidden } from '@/ui';
import { AriaButton, Choices, Form, FormDialog, RadioGroup } from '@/ui/aria';
import { ChannelLogo } from './NowNext';
import { clockTime, nowNextAt, type LiveProgramme } from './programme';
import {
  liveKey,
  liveRecordingStorageQuery,
  orderLiveRecording,
  orderLiveRecordingRule,
  type LiveChannel,
  type LiveRecording,
  type Ordered,
} from './queries';
import { dayLabel, recordingTitle } from './recordingText';
import styles from './Recordings.module.css';

// «Sendung aufnehmen» (concept 32, 14.5; `#web/sofortaufnahme`, `#web/sofortaufnahme-ohne-
// programmdaten`, `#web/kontingent-sofort`): an instant recording of the channel. With a programme
// running: «Nur diese Sendung» or «Serie aufnehmen» (E-M11: the rule, then the running episode as an
// instant recording); without programme data the length instead (7.5). At a reached quota the
// dialog warns, the button stays: the server decides and refuses with 409 (E-M5, rule 12).
//
// «Aufnahme programmieren» (14.3, 14.5; `#web/programm-auswahl-kuenftig`, `#web/kontingent-planen`):
// the same dialog for a programme of the guide that has not begun: a single recording of it
// (`programmeStart`) or its series rule; once it has begun, from then on as above. At a reached
// quota it warns that the recording begins only when there is room; planning stays allowed (E-M5,
// 8.2). A programme the server no longer knows (409 `programme_changed`) reads the guide anew.
// Loaded on demand from «Fernsehen»; it holds the page's arrow keys while open.

/** The lengths of an instant recording without programme data (7.5, `LiveRecordingCreate.minutes`). */
const MINUTES = [30, 60, 90, 120, 180] as const;
type Minutes = (typeof MINUTES)[number];

/** What the page says after the dialog closed (`danger`: an order that failed after «Abbrechen»). */
export interface RecordOutcome {
  tone: 'info' | 'warning' | 'danger';
  text: string;
  /** The message offers the way to «Aufnahmen» (a refusal for the quota, E-M5). */
  toRecordings?: boolean;
  /** Said at once although not a failure: the server refused the order (the quota, W-6). */
  urgent?: boolean;
}

/** The code the server gave the field `minutes` of a refused order (422), if any. */
const minutesCode = (error: unknown): string | undefined =>
  isApiError(error, 422)
    ? error.problem?.errors?.find((entry) => entry.field === 'minutes')?.code
    : undefined;

/** Whether a programme is over at the moment of the order (the page's clock may lag). */
const hasEnded = ({ end }: { end: string }) => Date.parse(end) <= Date.now();
/** Whether it has begun by now, maybe under the open dialog or while an order was on its way. */
const hasBegun = ({ start }: { start: string }) => Date.parse(start) <= Date.now();

type Result =
  | { kind: 'once'; ordered: Ordered<LiveRecording>; fallback: string }
  | { kind: 'series'; second: { ok: true } | { ok: false; error: unknown } }
  | { kind: 'planned'; ordered: Ordered<LiveRecording>; fallback: string }
  | { kind: 'rule'; title: string }
  | { kind: 'ended' };

interface RecordDialogProps {
  channel: LiveChannel;
  /**
   * The programme chosen in the guide: one that has not begun is planned («Aufnahme
   * programmieren»), a running one recorded from now. `null`: the channel has no programme data
   * there (the length is asked). Absent: the programme running on the channel now (the list).
   */
  programme?: LiveProgramme | null;
  /** The time now, at least that of the press that opened it: which programme runs. */
  now: number;
  onClose: () => void;
  /** Ordered: the dialog closes and the page says what happened. */
  onDone: (outcome: RecordOutcome) => void;
}

export function RecordDialog({
  channel,
  programme: chosen,
  now,
  onClose,
  onDone,
}: RecordDialogProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  useSpatialHold(true);
  // The account's limits come as a field of the order (`planned_limit_reached`,
  // `rule_limit_reached` on `programmeStart`); everything else as the problem's sentence.
  const failureOf = (error: unknown) =>
    formErrors(t, error).fields.programmeStart ?? problemMessage(t, error);
  const queryClient = useQueryClient();
  const storage = useQuery(liveRecordingStorageQuery);
  // The programme and the words are fixed when the dialog opens. What is ordered is decided when
  // the order is sent: a programme that began meanwhile is recorded from then on.
  const [opened] = useState(() => {
    if (chosen === null) return { programme: undefined, plan: false };
    if (chosen === undefined) return { programme: nowNextAt(channel, now).now, plan: false };
    return { programme: chosen, plan: Date.parse(chosen.start) > now };
  });
  // The server may know no programme any more (it ended meanwhile): then the length is asked, for
  // a recording from now.
  const [noProgramme, setNoProgramme] = useState(false);
  const plan = opened.plan && !noProgramme;
  const programme = noProgramme ? undefined : opened.programme;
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
      // A programme that ended while the dialog stood open: «from now» would record the one after
      // it (R-2).
      if (programme && hasEnded(programme)) return { kind: 'ended' };
      if (programme && what === 'series') {
        // E-M11: the rule first; only when it stands, the running episode from now. The rule plans
        // only what has not begun, so this is asked once it is there.
        await orderLiveRecordingRule(channel.id, programme.start);
        if (!hasBegun(programme)) return { kind: 'rule', title: programme.title };
        try {
          await orderLiveRecording({ channelId: channel.id, instant: true });
          return { kind: 'series', second: { ok: true } };
        } catch (error) {
          return { kind: 'series', second: { ok: false, error } };
        }
      }
      if (programme && !hasBegun(programme)) {
        try {
          const ordered = await orderLiveRecording({
            channelId: channel.id,
            programmeStart: programme.start,
          });
          return { kind: 'planned', ordered, fallback: programme.title };
        } catch (error) {
          // The server plans no programme that has begun: did it begin on the way, it runs now.
          const refused = isApiError(error, 409) && error.code === 'programme_changed';
          if (!refused || !hasBegun(programme)) throw error;
        }
      }
      const ordered = await instant(programme === undefined);
      return { kind: 'once', ordered, fallback: programme?.title ?? channel.name };
    },
    // The options' callbacks run after «Abbrechen» as well (the mutation's, not the observer's).
    onSuccess: (result) => {
      // The page says it at once; the lists are read anew behind it, not awaited (W-2).
      if (result.kind === 'ended') {
        onDone({ tone: 'info', text: t('liveTv.recordings.choice.ended') });
      } else if (result.kind === 'rule') {
        onDone({ tone: 'info', text: t('liveTv.recordings.done.rule', { title: result.title }) });
      } else if (result.kind === 'planned') {
        onDone({
          tone: 'info',
          text: result.ordered.hidden
            ? t('liveTv.recordings.done.hidden')
            : t('liveTv.recordings.done.planned', {
                title: recordingTitle(result.ordered.value) || result.fallback,
              }),
        });
      } else if (result.kind === 'series') {
        onDone(
          result.second.ok
            ? { tone: 'info', text: t('liveTv.recordings.done.series') }
            : {
                tone: 'warning',
                text: t('liveTv.recordings.done.seriesHalf', {
                  reason: problemMessage(t, result.second.error),
                }),
                toRecordings: true,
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
      // The guide shows a programme the server no longer has: read it anew (14.3).
      if (isApiError(error, 409) && error.code === 'programme_changed') {
        void queryClient.invalidateQueries({ queryKey: ['live', 'guide'] });
      }
      if (closed.current) {
        onDone({ tone: 'danger', text: failureOf(error) });
        return;
      }
      // An instant recording at the quota (E-M5, `#web/kontingent-sofort`; a planned one is never
      // refused for it): the dialog closes and the page says it with the way to «Aufnahmen», where
      // room is made.
      if (isApiError(error, 409) && error.code === 'recording_quota_reached') {
        onDone({
          tone: 'warning',
          text: problemMessage(t, error),
          toRecordings: true,
          urgent: true,
        });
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

  // The episode line of the guide's programme (the channel list's programme has none).
  const subtitle =
    programme && 'subtitle' in programme && typeof programme.subtitle === 'string'
      ? programme.subtitle
      : undefined;
  const failure = order.isError ? failureOf(order.error) : null;
  const reached = storage.data?.level === 'reached';
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t(plan ? 'liveTv.recordings.dialog.planTitle' : 'liveTv.recordings.dialog.title')}
    >
      <Form className={styles.dialogForm} onSubmit={onSubmit}>
        <div className={styles.dialogHead}>
          <ChannelLogo channel={channel} className={styles.dialogLogo} />
          <div className={styles.dialogText}>
            <p className={styles.dialogProgramme}>{programme?.title ?? channel.name}</p>
            {subtitle && (
              <Text tone="secondary" variant="caption">
                {subtitle}
              </Text>
            )}
            <Text tone="secondary" variant="caption">
              {[
                channel.name,
                plan && programme
                  ? `${dayLabel(t, programme.start, now, locale)} ${t('liveTv.times', {
                      start: clockTime(Date.parse(programme.start), locale),
                      end: clockTime(Date.parse(programme.end), locale),
                    })}`
                  : programme
                    ? t('liveTv.recordings.dialog.untilEnd')
                    : t('liveTv.recordings.dialog.noGuide'),
              ].join(t('format.separator'))}
            </Text>
          </div>
        </div>
        {reached && (
          <Notice tone="warning" title={t('liveTv.recordings.dialog.quotaReachedTitle')}>
            {t(
              plan
                ? 'liveTv.recordings.dialog.quotaReachedPlan'
                : 'liveTv.recordings.dialog.quotaReached',
            )}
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
                help: t(
                  plan
                    ? 'liveTv.recordings.dialog.onceHelpPlan'
                    : 'liveTv.recordings.dialog.onceHelp',
                ),
              },
              {
                value: 'series',
                label: t('liveTv.recordings.dialog.series'),
                help: t(
                  plan
                    ? 'liveTv.recordings.dialog.seriesHelpPlan'
                    : 'liveTv.recordings.dialog.seriesHelp',
                  { channel: channel.name },
                ),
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
          {/* The waiting state said politely, as the focused button's new label is not (H-h of the
              review of the correction round); empty it says nothing. */}
          <VisuallyHidden role="status">
            {order.isPending ? t('liveTv.recordings.dialog.submitting') : null}
          </VisuallyHidden>
          {/* Its own waiting state, not react-aria's `isPending`: that one announces the button by
              `aria-labelledby` and leaves a nameless `role="img"` behind when the dialog closes
              with the button (axe `role-img-alt`, W-7). The label says it is on its way. */}
          <Button
            type={order.isPending ? 'button' : 'submit'}
            variant="primary"
            icon={plan ? 'clock' : 'record'}
            isWaiting={order.isPending}
            aria-busy={order.isPending || undefined}
          >
            {order.isPending
              ? t('liveTv.recordings.dialog.submitting')
              : t(plan ? 'liveTv.recordings.dialog.plan' : 'liveTv.recordings.dialog.submit')}
          </Button>
        </div>
      </Form>
    </FormDialog>
  );
}
