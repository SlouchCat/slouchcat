import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, Choices, Form, TextField, type Choice } from '@/ui/aria';
import {
  createLiveSource,
  invalidateLiveTv,
  liveEpgQuery,
  probeLiveSource,
  refreshLiveEpgSource,
  type LiveEpgSource,
  type LiveSource,
} from '../queries';
import { errorVerdict } from '../verdict';
import type { LiveSetup } from './queries';
import { StepFoot } from './StepFrame';
import styles from './Steps.module.css';

/** A programme source the server knows and creates by itself (W-4); its name is no text. */
const HINT_NAMES = { tv7: 'TV7 EPG' } as const;
const NAME_MAX = 100;

type Guide = NonNullable<LiveSetup['guide']>;

/** Why an own address gives no programme source; shown at its field. */
class AddressRefusal extends Error {
  constructor(readonly reason: 'noGuide' | 'local') {
    super(reason);
  }
}

/** The host names a new programme source; the address itself may carry a login. */
function nameOf(address: string, fallback: string): string {
  try {
    return new URL(address).hostname.slice(0, NAME_MAX) || fallback;
  } catch {
    return fallback;
  }
}

interface GuideChoiceProps {
  source: LiveSource;
  /** What is chosen so far. */
  guide: LiveSetup['guide'];
  onChosen: (guide: Guide) => void;
  /** The button of «Ohne Programm», which leads straight on. */
  noneLabel: string;
  /** Where it leads is not known yet: the button waits. */
  isAsking: boolean;
  /** Back to the programme that is chosen already. */
  onCancel?: () => void;
  /** The way back of the page, while nothing is chosen yet. */
  back?: ReactNode;
  /** What the foot says while the page saves. */
  note?: string;
}

/** Where the programme comes from: a source that is there, an own address, or none (4.4). */
export function GuideChoice(props: GuideChoiceProps) {
  const { t } = useTranslation();
  const overview = useQuery(liveEpgQuery);
  if (overview.isPending) return <Skeleton shape="block" />;
  return (
    <>
      {overview.isError && (
        <Notice
          tone="danger"
          title={problemMessage(t, overview.error)}
          actions={
            <AriaButton size="sm" onPress={() => void overview.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      <GuideForm {...props} sources={overview.data?.sources ?? []} />
    </>
  );
}

function GuideForm({
  source,
  guide,
  sources,
  onChosen,
  noneLabel,
  isAsking,
  onCancel,
  back,
  note,
}: GuideChoiceProps & { sources: readonly LiveEpgSource[] }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { guideHint, guideHintSourceId } = source;
  const offersHint = guideHint !== undefined && guideHintSourceId === undefined;
  const [value, setValue] = useState<string | null>(() => {
    if (guide) return guide.kind === 'none' ? 'none' : String(guide.sourceId);
    // The programme the source itself names is there already; a hint is only offered (W-4).
    const own = sources.find((entry) => entry.derivedFrom === source.id);
    return own ? String(own.id) : null;
  });
  const formId = useId();
  const [address, setAddress] = useState('');
  const [missing, setMissing] = useState(false);

  const helpOf = (entry: LiveEpgSource): string => {
    if (entry.id === guideHintSourceId) return t('admin.tv.setupGuide.fits');
    if (entry.derivedFrom === source.id) return t('admin.tv.setupGuide.ownGuide');
    return t('admin.tv.setupGuide.sourceHelp', { count: entry.channels });
  };
  const choices: Choice[] = [
    ...(offersHint
      ? [{ value: 'hint', label: HINT_NAMES[guideHint], help: t('admin.tv.setupGuide.fits') }]
      : []),
    ...sources.map((entry) => ({
      value: String(entry.id),
      label: entry.name,
      help: helpOf(entry),
    })),
    {
      value: 'own',
      label: t('admin.tv.setupGuide.own'),
      help: t('admin.tv.setupGuide.ownHelp'),
    },
    {
      value: 'none',
      label: t('admin.tv.setupGuide.none'),
      help: t('admin.tv.setupGuide.noneHelp'),
    },
  ];

  const take = useMutation({
    mutationFn: async (chosen: string): Promise<Guide> => {
      if (chosen === 'none') return { kind: 'none' };
      if (chosen !== 'own' && chosen !== 'hint')
        return { kind: 'source', sourceId: Number(chosen) };
      let created: LiveSource;
      if (chosen === 'hint' && guideHint) {
        created = await createLiveSource({ name: HINT_NAMES[guideHint], guideHint });
      } else {
        // An address of channels would become a source of channels: only programme data go on.
        const typed = address.trim();
        const found = await probeLiveSource(typed);
        if (found.localRead) throw new AddressRefusal('local');
        if (found.kind !== 'guide') throw new AddressRefusal('noGuide');
        const name = nameOf(typed, t('admin.tv.setupGuide.own'));
        created = await createLiveSource({ name, address: typed });
      }
      // The source is there from here on. When its first load does not start, the step says so and
      // offers another one; trying the whole again would only make a second source.
      await refreshLiveEpgSource(created.id).catch(() => undefined);
      return { kind: 'source', sourceId: created.id };
    },
    onSuccess: async (chosen) => {
      onChosen(chosen);
      await invalidateLiveTv(queryClient);
    },
  });
  const change = (next: () => void) => {
    next();
    setMissing(false);
    if (take.error) take.reset();
  };
  const waits = take.isPending || (value === 'none' && isAsking);
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (waits) return;
    if (value === null) setMissing(true);
    else take.mutate(value);
  };
  const { error } = take;
  const addressError = !error
    ? undefined
    : error instanceof AddressRefusal
      ? t(`admin.tv.setupGuide.addressErrors.${error.reason}`)
      : value === 'own'
        ? errorVerdict(t, error)?.text
        : undefined;

  return (
    <Form
      id={formId}
      className={styles.stack}
      onSubmit={onSubmit}
      validationErrors={addressError ? { address: addressError } : {}}
    >
      {error && !addressError && <Notice tone="danger">{problemMessage(t, error)}</Notice>}
      <Choices
        legend={t('admin.tv.setupGuide.legend')}
        choices={choices}
        value={value}
        onChange={(next) => change(() => setValue(next))}
        errorMessage={missing ? t('admin.tv.setupGuide.choose') : undefined}
        busy={take.isPending ? t('admin.tv.setupGuide.taking') : undefined}
      />
      {value === 'own' && (
        <TextField
          name="address"
          label={t('admin.tv.setupGuide.address')}
          value={address}
          onChange={(next) => change(() => setAddress(next))}
          isRequired
          isReadOnly={take.isPending}
          inputMode="url"
          autoComplete="off"
          spellCheck="false"
          maxLength={2048}
        />
      )}
      <StepFoot info={note}>
        {onCancel ? (
          <AriaButton variant="secondary" onPress={onCancel}>
            {t('common.cancel')}
          </AriaButton>
        ) : (
          back
        )}
        <AriaButton type="submit" form={formId} variant="primary" isPending={waits}>
          {value === 'none' ? noneLabel : t('admin.tv.setupGuide.take')}
        </AriaButton>
      </StepFoot>
    </Form>
  );
}
