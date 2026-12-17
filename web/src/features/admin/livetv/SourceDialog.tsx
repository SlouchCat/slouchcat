import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRouter } from '@tanstack/react-router';
import { useEffect, useRef, useState, type FormEvent, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { fieldMessage, formErrors } from '@/api/errors';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { Notice, SelectField, Text, VisuallyHidden } from '@/ui';
import {
  afterRender,
  AriaButton,
  DisclosureGroup,
  Form,
  FormDialog,
  Switch,
  TextField,
} from '@/ui/aria';
import { proposalsOf } from './GrantDecisions';
import { FirstChannel } from './FirstChannel';
import { GrantStep } from './GrantDialog';
import { Choices } from './list/Choices';
import styles from './LiveTv.module.css';
import {
  createLiveSource,
  createLiveSourceFile,
  liveGrantsQuery,
  liveSourcesQuery,
  probeLiveSource,
  updateLiveSource,
  type LiveProbe,
  type LiveSource,
  type LiveSourceCreate,
  type LiveSourceUpdate,
} from './queries';
import { hasSlots, inRange, slotsInRange, slotsUpdate } from './slots';
import { errorVerdict, probeVerdict, type Verdict } from './verdict';

/** Typing waits this long before the address is checked (at most 10 checks a minute, B.17). */
export const PROBE_DELAY_MS = 700;

/** An address worth checking: a scheme and something after it. */
const CHECKABLE = /^[a-z][a-z0-9+.-]*:\/\/\S+$/i;

/**
 * An address with a login in it: a user (and password) before the host (`user:secret@host`; not
 * the empty one of multicast, `udp://@group`) or a `password=` parameter (Xtream's `get.php`).
 * A half-typed password would reach the provider as a failed login, again and again while
 * typing, so such an address is checked only once the focus leaves its field.
 */
export const hasLogin = (address: string): boolean =>
  /^[a-z][a-z0-9+.-]*:\/\/[^/?#@]+@/i.test(address) || /[?&;]password=/i.test(address);

/** The upload frame of a list: 50 MB after unpacking plus 1 MB (B.19); larger never fits. */
const MAX_FILE_BYTES = 51 * 1024 * 1024;

/**
 * From this many channels «Auswählen …» is preselected (concept 31 package 14, the owner's
 * decision); below it «Alles übernehmen».
 */
export const TAKE_CHOOSE_FROM = 200;

/** The lock time a source may have (contract 1.59.0); its slots are in `slots.ts`. */
const LOCK_MAX = 30;
/** The longest identifier (User-Agent) towards the provider. */
const USER_AGENT_MAX = 256;

/**
 * An Xtream login the check found in an address (B.18): server and user to show, and the address
 * itself, kept in memory only, so that «Hinzufügen» sends it with `asXtream` and the server reads
 * the password from it. The address field is cleared; the password is never shown.
 */
interface FoundLogin {
  address: string;
  server: string;
  username: string;
}

/** The last check of an address, kept with the address it answers. */
type ProbeState =
  | { address: string; state: 'checking' }
  | { address: string; state: 'done'; result: LiveProbe }
  | { address: string; state: 'failed'; error: unknown };

interface SourceDialogProps {
  /** The source to edit; none adds a new one. */
  source?: LiveSource;
  onClose: () => void;
  /**
   * The source as the server stored it; `note` is the sentence of a network decision made in the
   * step after «Hinzufügen».
   */
  onSaved: (source: LiveSource, note?: string) => void;
}

/**
 * Whether two server addresses have the same scheme, host and port, a missing port being the
 * scheme's (server/internal/live/xtream.go, sameOrigin): the server keeps the stored password of
 * an Xtream source only for the same origin and wants a new one otherwise.
 */
export function sameOrigin(a: string, b: string): boolean {
  let first: URL;
  let second: URL;
  try {
    first = new URL(a.trim());
    second = new URL(b.trim());
  } catch {
    return false;
  }
  if (first.host === '') return false;
  const port = (url: URL) => url.port || (url.protocol === 'https:' ? '443' : '80');
  return (
    first.protocol === second.protocol &&
    first.hostname === second.hostname &&
    port(first) === port(second)
  );
}

/** A list from a file: no address, so nothing is fetched (B.19). */
const isFileList = (source: LiveSource) => source.kind === 'list' && source.origin === '';

/**
 * «Quelle hinzufügen» and «Quelle bearbeiten» (concept 31, 9.1, 9.3 and 11.6): a name, and an
 * address or a file. The address is checked by itself once typing pauses (an address with a login
 * once the focus leaves its field, hasLogin), and one sentence under it says what it is (a stream,
 * a list with its channels and groups) or why it cannot become a source. A list, a file or a
 * login then asks «Alles übernehmen» or «Auswählen …» (preselected from TAKE_CHOOSE_FROM channels);
 * «Auswählen …» leads into the channel list of the new source, «Alles übernehmen» ends in the step
 * «ist hinzugefügt» with «Ersten Sender abspielen» (FirstChannel). «Empfangsplätze» (collapsed) holds
 * the slots, the lock time and «teilt Plätze mit» (5.6). The address is never shown again:
 * editing leaves it empty, and an empty field keeps the stored one. A list from a file gets a new
 * version from its row in «Quellen». A new source that needs network grants (8.4) is stored by
 * «Hinzufügen»; the dialog then shows its proposals as the next step (11.6: five actions to the
 * picture with a grant), and closing it leaves them open.
 *
 * Xtream (section 10, B.18): «Xtream-Zugang eingeben» shows server, user and password in place
 * of the address; a check that finds a login in an address proposes it with server and user and
 * clears the field. The password is write-only throughout.
 *
 * «Heimnetz und Kennung» (collapsed, 8.6 and 10.2): «Nur im Heimnetz» (by default on for
 * multicast, off for the other kinds; the help names the provider's terms) and the identifier
 * (User-Agent) towards the provider; empty is the server's default.
 */
export function SourceDialog({ source, onClose, onSaved }: SourceDialogProps) {
  const { t, i18n } = useTranslation();
  const [name, setName] = useState(source?.name ?? '');
  const [address, setAddress] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [fileTooLarge, setFileTooLarge] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const addressInput = useRef<HTMLInputElement>(null);
  const [probe, setProbe] = useState<ProbeState | null>(null);
  const [found, setFound] = useState<FoundLogin | null>(null);
  // The three fields of an Xtream login (K31-F-05): «Xtream-Zugang eingeben» for a new source, the
  // stored login of an Xtream source (the stored server with its path, the user; the password
  // write-only).
  const isXtream = source?.kind === 'xtream';
  const [xtreamMode, setXtreamMode] = useState(false);
  const loginServer = source?.xtream?.server ?? source?.origin ?? '';
  const loginUser = source?.xtream?.username ?? '';
  const [server, setServer] = useState(loginServer);
  const [username, setUsername] = useState(loginUser);
  const [password, setPassword] = useState('');
  const serverInput = useRef<HTMLInputElement>(null);
  const showLogin = xtreamMode || isXtream;
  // Another server than the stored one needs the password again (the server keeps it only for
  // the same origin and answers 422 on xtream.password otherwise).
  const otherServer = isXtream && !sameOrigin(server, loginServer);
  // «Alles übernehmen» / «Auswählen …» of a new list or login; null keeps the preselection.
  const [takeChoice, setTakeChoice] = useState<'all' | 'choose' | null>(null);
  const [takeMissing, setTakeMissing] = useState(false);
  const [slots, setSlots] = useState(source ? String(source.slots) : '');
  const [lock, setLock] = useState(source ? String(source.lockSeconds) : '');
  const [shares, setShares] = useState(
    source?.sharesSlotsWith === undefined ? '' : String(source.sharesSlotsWith),
  );
  // «Nur im Heimnetz»: null keeps the default of the kind for a new source (multicast on).
  const [onlyAtHome, setOnlyAtHome] = useState<boolean | null>(source?.onlyAtHome ?? null);
  const [userAgent, setUserAgent] = useState(source?.userAgent ?? '');
  const sources = useQuery(liveSourcesQuery);
  const queryClient = useQueryClient();
  // The new source while its network proposals wait for a decision.
  const [created, setCreated] = useState<LiveSource | null>(null);
  // The new source taken whole: the step «ist hinzugefügt» with «Ersten Sender abspielen».
  const [done, setDone] = useState<LiveSource | null>(null);
  const router = useRouter();
  const introRef = useRef<HTMLParagraphElement>(null);
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  // The sentences of the decisions made in that step, for the page's status line.
  const [notes, setNotes] = useState<readonly string[]>([]);
  const finish = (stored: LiveSource, all: readonly string[]) =>
    onSaved(stored, all.length > 0 ? all.join(' ') : undefined);

  // An address field exists for a new source and for a source with an address of its own; a list
  // from a file has none (its new version is a new file).
  const hasAddress = !source || (source.origin !== '' && ['stream', 'list'].includes(source.kind));
  const typed = address.trim();

  // The address whose field the focus left: an address with a login is checked then (hasLogin).
  const [left, setLeft] = useState<string | null>(null);
  const withLogin = hasLogin(typed);
  const leftNow = withLogin && left === typed;

  // The check runs by itself once typing pauses, an address with a login only once the focus
  // left its field (at once then); a newer address aborts the older check, and an answer counts
  // only for the address it was asked for. The three fields of a login are never checked by
  // themselves.
  useEffect(() => {
    if (file || xtreamMode || !CHECKABLE.test(typed)) return undefined;
    if (withLogin && !leftNow) return undefined;
    const wait = leftNow ? 0 : PROBE_DELAY_MS;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      setProbe({ address: typed, state: 'checking' });
      probeLiveSource(typed, controller.signal).then(
        (result) => {
          if (controller.signal.aborted) return;
          if (result.kind === 'xtream' && result.xtream) {
            // An Xtream login in the address: the proposal names server and user, and the field
            // no longer holds the address with its password.
            setFound({ address: typed, ...result.xtream });
            setAddress('');
            setProbe(null);
            return;
          }
          setProbe({ address: typed, state: 'done', result });
        },
        (error: unknown) => {
          if (!controller.signal.aborted) setProbe({ address: typed, state: 'failed', error });
        },
      );
    }, wait);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [file, leftNow, typed, withLogin, xtreamMode]);
  const current = !file && probe?.address === typed ? probe : null;
  const recognised = current?.state === 'done' ? current.result : undefined;
  // What the source holds decides the take choice: a list or a login offers it. The check counts
  // the channels of an address; a file, a login or the three login fields have no count before
  // «Hinzufügen», so «Auswählen …» is preselected there as from TAKE_CHOOSE_FROM channels: a hasty
  // «Hinzufügen» never takes a big list whole. «Alles übernehmen» only for a counted small list.
  const offersTake =
    !source &&
    (Boolean(file) ||
      xtreamMode ||
      Boolean(found) ||
      recognised?.kind === 'list' ||
      recognised?.kind === 'xtream');
  const count = recognised?.kind === 'list' ? recognised.channels : undefined;
  const preset = count !== undefined && count < TAKE_CHOOSE_FROM ? 'all' : 'choose';
  // A choice belongs to the checked address it was made for: the answer of a check for another
  // address forgets it, so a newly checked list gets its preselection again. A file or a login
  // has no count; a choice made for them stays while they are typed or swapped.
  const checked = current?.state === 'done' ? current.address : null;
  const [takeChoiceFor, setTakeChoiceFor] = useState(checked);
  if (checked !== null && takeChoiceFor !== checked) {
    setTakeChoiceFor(checked);
    setTakeChoice(null);
    setTakeMissing(false);
  }
  const take = offersTake ? (takeChoice ?? preset) : null;
  const atHome = onlyAtHome ?? recognised?.kind === 'multicast';

  const save = useMutation({
    mutationFn: (): Promise<LiveSource> => {
      const trimmedName = name.trim();
      // «Alles übernehmen» or «Auswählen …»: the groups are chosen in the channel list of the source
      // (package 14.4); the form asks before a list comes in.
      if (!source && file) return createLiveSourceFile(trimmedName, file, take ?? 'choose');
      if (!source) {
        const body: LiveSourceCreate = { name: trimmedName };
        if (xtreamMode) body.xtream = { server: server.trim(), username, password };
        else if (found) {
          body.address = found.address;
          body.asXtream = true;
        } else body.address = typed;
        // «Auswählen …»: nothing is taken until the channel list of the source chooses (package
        // 14.4, `take`); a source other than a list or login takes no choice.
        if (take) body.take = take;
        if (slots.trim()) body.slots = Number(slots);
        if (lock.trim()) body.lockSeconds = Number(lock);
        if (shares) body.sharesSlotsWith = Number(shares);
        if (onlyAtHome !== null) body.onlyAtHome = onlyAtHome;
        if (userAgent.trim()) body.userAgent = userAgent.trim();
        return createLiveSource(body);
      }
      const body: LiveSourceUpdate = {};
      if (trimmedName !== source.name) body.name = trimmedName;
      if (typed) body.address = typed;
      // New login fields log in first; an empty password keeps the stored one (same server only).
      if (isXtream && (server.trim() !== loginServer || username !== loginUser || password)) {
        body.xtream = { server: server.trim(), username, ...(password ? { password } : {}) };
      }
      // An emptied field goes back to the default of the kind, to learning, to own slots.
      const newSlots = slotsUpdate(slots, source);
      if (newSlots !== undefined) body.slots = newSlots;
      if (lock.trim() !== String(source.lockSeconds)) body.lockSeconds = Number(lock.trim() || 0);
      if (shares !== (source.sharesSlotsWith === undefined ? '' : String(source.sharesSlotsWith))) {
        body.sharesSlotsWith = Number(shares || 0);
      }
      if (onlyAtHome !== null && onlyAtHome !== source.onlyAtHome) body.onlyAtHome = onlyAtHome;
      // An emptied identifier goes back to the server's default.
      if (userAgent.trim() !== source.userAgent) body.userAgent = userAgent.trim();
      return updateLiveSource(source.id, body);
    },
    onSuccess: async (saved) => {
      if (source) {
        onSaved(saved);
        return;
      }
      // Whether the new source waits for a grant: a list or a multicast address names its targets
      // only once it is stored. Without an answer the dialog closes as without a proposal; the
      // source's row in «Quellen» offers the proposal then.
      const overview = await queryClient
        .fetchQuery({ ...liveGrantsQuery, staleTime: 0 })
        .catch(() => undefined);
      if (proposalsOf(overview?.proposals, saved.id).length === 0) {
        next(saved, []);
        return;
      }
      setCreated(saved);
      // The form went with its submit button; the sentence of the step takes the focus.
      const signal = unmounted.current?.signal;
      void afterRender(signal).then(() => {
        if (!signal?.aborted) introRef.current?.focus();
      });
    },
  });

  // A refusal that names a class stands at the address as the same sentence the check gives; for
  // a file or a login it stands above the form.
  const onAddress = !file && !showLogin && !found;
  const refusal = save.error ? errorVerdict(t, save.error) : null;
  const errors = save.error && !refusal ? formErrors(t, save.error) : null;
  const fields = {
    ...errors?.fields,
    ...(refusal && onAddress ? { address: refusal.text } : {}),
  };
  const formError = errors?.form ?? (refusal && !onAddress ? refusal.text : null);

  const reset = () => {
    // A server error sits on its field until the value changes (CreateStationDialog).
    if (save.error) save.reset();
  };
  const change = (set: (value: string) => void) => (value: string) => {
    set(value);
    reset();
  };
  const changeAddress = (value: string) => {
    // A new address replaces the login found in the old one.
    if (value.trim()) setFound(null);
    change(setAddress)(value);
  };
  const enterLogin = (on: boolean) => {
    reset();
    setXtreamMode(on);
    setFound(null);
    setAddress('');
    setPassword('');
    const signal = unmounted.current?.signal;
    void afterRender(signal).then(() => {
      if (!signal?.aborted) (on ? serverInput : addressInput).current?.focus();
    });
  };

  const pick = (picked: File | undefined) => {
    if (!picked) return;
    reset();
    setFileTooLarge(picked.size > MAX_FILE_BYTES);
    setFile(picked);
    setAddress('');
    if (!name.trim()) setName(picked.name.replace(/\.[^.]+$/, '').slice(0, 100));
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // A second Enter while the first save runs would store the source twice.
    if (save.isPending || fileTooLarge) return;
    if (offersTake && !take) {
      // The choice is asked: the focus goes to its first radio, where the message stands.
      setTakeMissing(true);
      event.currentTarget.querySelector<HTMLInputElement>('input[name="take"]')?.focus();
      return;
    }
    save.mutate();
  };

  const verdict = verdictOf();
  function verdictOf(): Verdict | null {
    if (file) {
      if (fileTooLarge) return { tone: 'danger', text: t('admin.tv.dialog.fileTooLarge') };
      const size = new Intl.NumberFormat(intlLocale(i18n.language), {
        style: 'unit',
        unit: 'kilobyte',
        maximumFractionDigits: 0,
      }).format(Math.max(1, Math.round(file.size / 1024)));
      return { tone: 'info', text: t('admin.tv.verdict.file', { name: file.name, size }) };
    }
    if (showLogin || !current) return null;
    if (current.state === 'checking') return { tone: 'info', text: t('admin.tv.verdict.checking') };
    if (current.state === 'done') return probeVerdict(t, current.result);
    const known = errorVerdict(t, current.error);
    if (known) return known;
    const field =
      isApiError(current.error) &&
      current.error.problem?.errors?.find((entry) => entry.field === 'address');
    return {
      tone: 'danger',
      text: field ? fieldMessage(t, field.code) : t('admin.tv.verdict.failed'),
    };
  }

  const others = (sources.data ?? []).filter(
    (other) => other.id !== source?.id && other.kind !== 'guide',
  );
  const showSlots = !(file && !source) && !(source && !hasSlots(source));
  // A programme source has no channels to keep at home; a list from a file fetches nothing, so it
  // has no identifier (a new upload is a file as well).
  const showHome = source?.kind !== 'guide' && recognised?.kind !== 'guide';
  const showUserAgent = !file && !(source && isFileList(source));

  /**
   * After «Hinzufügen» (and its network step): «Auswählen …» leads into the channel list of the
   * new source; a source taken whole shows the step «ist hinzugefügt» with its first channel.
   */
  function next(stored: LiveSource, all: readonly string[]) {
    setCreated(null);
    if (take === 'choose') {
      finish(stored, all);
      void router.navigate({ href: paths.adminTvSource(stored.id) });
      return;
    }
    if (stored.kind === 'guide') {
      finish(stored, all);
      return;
    }
    setNotes(all);
    setDone(stored);
  }

  const close = (open: boolean) => {
    if (open) return;
    // Closing the step keeps the stored source; its proposals stay open.
    if (done) finish(done, notes);
    else if (created) finish(created, notes);
    else onClose();
  };

  if (done) {
    return (
      <FormDialog
        isOpen
        onOpenChange={close}
        title={t('admin.tv.sourceForm.done.title', { name: done.name })}
      >
        <FirstChannel source={done} onClose={() => finish(done, notes)} />
      </FormDialog>
    );
  }

  if (created) {
    return (
      <FormDialog
        isOpen
        onOpenChange={close}
        title={t('admin.tv.grants.dialogTitle', { name: created.name })}
      >
        <GrantStep
          source={created}
          intro={t('admin.tv.grants.introCreated', { name: created.name })}
          introRef={introRef}
          onDecided={(sentence, open) => {
            const all = [...notes, sentence];
            setNotes(all);
            if (open === 0) next(created, all);
          }}
          onLater={() => next(created, notes)}
        />
      </FormDialog>
    );
  }

  return (
    <FormDialog
      isOpen
      onOpenChange={close}
      title={t(source ? 'admin.tv.dialog.editTitle' : 'admin.tv.dialog.createTitle')}
    >
      <Form className={styles.form} onSubmit={onSubmit} validationErrors={fields}>
        {formError && <Notice tone="danger">{formError}</Notice>}
        <TextField
          name="name"
          label={t('admin.tv.dialog.name')}
          description={t('admin.tv.sourceForm.nameHelp')}
          value={name}
          onChange={change(setName)}
          isRequired
          maxLength={100}
          autoComplete="off"
          validate={(value) => (value.trim() ? null : t('errors.field.required'))}
        />
        {hasAddress && !file && !xtreamMode && (
          <TextField
            name="address"
            // Text with the URL keyboard: the browser's own URL check would stand in for the
            // server's texts (invalid_address, scheme_not_supported).
            type="text"
            inputMode="url"
            label={t(source ? 'admin.tv.dialog.address' : 'admin.tv.dialog.addressOrFile')}
            description={
              source
                ? `${t('admin.tv.dialog.addressHelp')} ${t('admin.tv.dialog.addressEditHelp')}`
                : t('admin.tv.dialog.addressHelp')
            }
            value={address}
            onChange={changeAddress}
            onBlur={() => setLeft(typed)}
            inputRef={addressInput}
            autoComplete="off"
            spellCheck="false"
            mono
            isRequired={!source && !found}
            maxLength={2048}
            validate={(value) =>
              source || found || value.trim() ? null : t('errors.field.required')
            }
          />
        )}
        {xtreamMode && (
          <LoginFields
            server={server}
            username={username}
            password={password}
            serverRef={serverInput}
            onServer={change(setServer)}
            onUsername={change(setUsername)}
            onPassword={change(setPassword)}
            passwordRule="new"
          />
        )}
        {!source && xtreamMode && (
          <div className={styles.fileRow}>
            <AriaButton variant="secondary" size="sm" onPress={() => enterLogin(false)}>
              {t('admin.tv.xtream.leave')}
            </AriaButton>
          </div>
        )}
        {!source && !xtreamMode && (
          <div className={styles.fileRow}>
            {!file && <Text tone="secondary">{t('admin.tv.dialog.fileOr')}</Text>}
            {/* One button for the first and every later choice keeps the focus where it is. */}
            <AriaButton variant="secondary" size="sm" onPress={() => fileInput.current?.click()}>
              {t(file ? 'admin.tv.dialog.filePickOther' : 'admin.tv.dialog.filePick')}
            </AriaButton>
            {!file && (
              <AriaButton variant="secondary" size="sm" onPress={() => enterLogin(true)}>
                {t('admin.tv.xtream.enter')}
              </AriaButton>
            )}
            {file && (
              <AriaButton
                variant="ghost"
                size="sm"
                onPress={() => {
                  setFile(null);
                  setFileTooLarge(false);
                  reset();
                  // The button goes with the file; the address field comes back and takes over.
                  const signal = unmounted.current?.signal;
                  void afterRender(signal).then(() => {
                    if (!signal?.aborted) addressInput.current?.focus();
                  });
                }}
              >
                {t('admin.tv.dialog.fileRemove')}
              </AriaButton>
            )}
            <input
              ref={fileInput}
              type="file"
              accept=".m3u,.m3u8,.txt,.gz,audio/x-mpegurl,application/vnd.apple.mpegurl"
              hidden
              aria-label={t('admin.tv.dialog.filePick')}
              onChange={(event) => {
                const picked = event.currentTarget.files?.[0];
                // The same file again is a new choice.
                event.currentTarget.value = '';
                pick(picked);
              }}
            />
          </div>
        )}
        <div aria-live="polite">
          {save.isPending && <VisuallyHidden>{t('admin.tv.dialog.saving')}</VisuallyHidden>}
          {verdict && (
            <Notice tone={verdict.tone} live={false}>
              {verdict.text}
            </Notice>
          )}
          {found && (
            <Notice
              tone="info"
              live={false}
              title={t('admin.tv.xtream.foundTitle')}
              actions={
                <AriaButton
                  variant="ghost"
                  size="sm"
                  onPress={() => {
                    setFound(null);
                    reset();
                    addressInput.current?.focus();
                  }}
                >
                  {t('admin.tv.xtream.discard')}
                </AriaButton>
              }
            >
              {t('admin.tv.xtream.found', { server: found.server, username: found.username })}
            </Notice>
          )}
        </div>
        {isXtream && (
          <DisclosureGroup title={t('admin.tv.xtream.section')}>
            <LoginFields
              server={server}
              username={username}
              password={password}
              onServer={change(setServer)}
              onUsername={change(setUsername)}
              onPassword={change(setPassword)}
              passwordRule={otherServer ? 'otherServer' : 'keep'}
            />
          </DisclosureGroup>
        )}
        {offersTake && (
          <Choices
            legend={t('admin.tv.sourceForm.take.legend')}
            name="take"
            value={take}
            onChange={(value) => {
              setTakeChoice(value === 'choose' ? 'choose' : 'all');
              setTakeMissing(false);
            }}
            errorMessage={takeMissing && !take ? t('admin.tv.sourceForm.take.missing') : undefined}
            description={
              count === undefined
                ? t('admin.tv.sourceForm.take.unknownCount')
                : t(
                    count >= TAKE_CHOOSE_FROM
                      ? 'admin.tv.sourceForm.take.presetBig'
                      : 'admin.tv.sourceForm.take.presetSmall',
                    { threshold: TAKE_CHOOSE_FROM },
                  )
            }
            choices={[
              {
                value: 'all',
                label: t('admin.tv.sourceForm.take.all'),
                help:
                  count === undefined
                    ? undefined
                    : t(
                        count >= TAKE_CHOOSE_FROM
                          ? 'admin.tv.sourceForm.take.allHelpBig'
                          : 'admin.tv.sourceForm.take.allHelpSmall',
                        { count },
                      ),
              },
              {
                value: 'choose',
                label: t('admin.tv.sourceForm.take.choose'),
                help: t('admin.tv.sourceForm.take.chooseHelp'),
              },
            ]}
          />
        )}
        {showSlots && (
          <DisclosureGroup title={t('admin.tv.dialog.slotsSection')}>
            <div className={styles.form}>
              <TextField
                name="slots"
                label={t('admin.tv.dialog.slots')}
                description={t('admin.tv.dialog.slotsHelp')}
                inputMode="numeric"
                value={slots}
                onChange={change(setSlots)}
                validate={(value) => (slotsInRange(value) ? null : t('admin.tv.dialog.slotsRange'))}
              />
              <TextField
                name="lockSeconds"
                label={t('admin.tv.dialog.lock')}
                description={t('admin.tv.dialog.lockHelp')}
                inputMode="numeric"
                value={lock}
                onChange={change(setLock)}
                validate={(value) =>
                  inRange(value, 0, LOCK_MAX) ? null : t('admin.tv.dialog.lockRange')
                }
              />
              <SelectField
                label={t('admin.tv.dialog.shares')}
                value={shares}
                options={[
                  { value: '', label: t('admin.tv.dialog.sharesNone') },
                  ...others.map((other) => ({ value: String(other.id), label: other.name })),
                ]}
                onChange={(value) => {
                  setShares(value);
                  reset();
                }}
              />
              <Text tone="secondary">{t('admin.tv.dialog.sharesHelp')}</Text>
            </div>
          </DisclosureGroup>
        )}
        {(showHome || showUserAgent) && (
          <DisclosureGroup
            title={t('admin.tv.dialog.homeSection')}
            count={
              showHome
                ? t(atHome ? 'admin.tv.dialog.homeOn' : 'admin.tv.dialog.homeOff')
                : undefined
            }
          >
            <div className={styles.form}>
              {showHome && (
                <div className={styles.switchField}>
                  <Switch
                    isSelected={atHome}
                    onChange={(on) => {
                      setOnlyAtHome(on);
                      reset();
                    }}
                  >
                    {t('admin.tv.dialog.onlyAtHome')}
                  </Switch>
                  <Text variant="caption" tone="secondary">
                    {t('admin.tv.dialog.onlyAtHomeHelp')}
                  </Text>
                </div>
              )}
              {showUserAgent && (
                <TextField
                  name="userAgent"
                  label={t('admin.tv.dialog.userAgent')}
                  description={t('admin.tv.dialog.userAgentHelp')}
                  value={userAgent}
                  onChange={change(setUserAgent)}
                  autoComplete="off"
                  spellCheck="false"
                  mono
                  maxLength={USER_AGENT_MAX}
                />
              )}
            </div>
          </DisclosureGroup>
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          {/* No `isPending`: react-aria would announce the button by its id, and the button is gone
              with the form a moment later (the step «ist hinzugefügt», a closed dialog), which
              leaves an image without a name in the announcer (axe role-img-alt). The label
              changes, the live region above says it, and onSubmit takes no second press. */}
          <AriaButton type="submit" variant="primary" icon={source ? undefined : 'plus'}>
            {save.isPending
              ? t('admin.tv.dialog.saving')
              : take === 'choose'
                ? t('admin.tv.sourceForm.addAndChoose')
                : t(source ? 'admin.tv.dialog.save' : 'admin.tv.dialog.create')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}

interface LoginFieldsProps {
  server: string;
  username: string;
  password: string;
  serverRef?: RefObject<HTMLInputElement | null>;
  onServer: (value: string) => void;
  onUsername: (value: string) => void;
  onPassword: (value: string) => void;
  /**
   * The password of the login: a new login needs it, editing keeps the stored one when the field
   * stays empty, and another server than the stored one needs it again.
   */
  passwordRule: 'new' | 'keep' | 'otherServer';
}

/**
 * The three fields of an Xtream login (10.3, K31-F-05): the server as typed, the user, and the
 * password, which is write-only: it stands only in its own password field, is never filled in
 * from the server and never goes into an address, a text or the router.
 */
function LoginFields({
  server,
  username,
  password,
  serverRef,
  onServer,
  onUsername,
  onPassword,
  passwordRule,
}: LoginFieldsProps) {
  const { t } = useTranslation();
  const required = passwordRule !== 'keep';
  const passwordHelp = {
    new: 'admin.tv.xtream.passwordHelp',
    keep: 'admin.tv.xtream.passwordKeep',
    otherServer: 'admin.tv.xtream.passwordOtherServer',
  } as const;
  const needed = (value: string) => (value.trim() ? null : t('errors.field.required'));
  return (
    <div className={styles.form}>
      <TextField
        name="xtream.server"
        type="text"
        inputMode="url"
        label={t('admin.tv.xtream.server')}
        description={t('admin.tv.xtream.serverHelp')}
        value={server}
        onChange={onServer}
        inputRef={serverRef}
        autoComplete="off"
        spellCheck="false"
        mono
        isRequired
        maxLength={2048}
        validate={needed}
      />
      <TextField
        name="xtream.username"
        label={t('admin.tv.xtream.username')}
        value={username}
        onChange={onUsername}
        autoComplete="off"
        spellCheck="false"
        isRequired
        maxLength={256}
        validate={needed}
      />
      <TextField
        name="xtream.password"
        type="password"
        label={t('admin.tv.xtream.password')}
        description={t(passwordHelp[passwordRule])}
        value={password}
        onChange={onPassword}
        autoComplete="new-password"
        isRequired={required}
        maxLength={256}
        validate={required ? needed : undefined}
      />
    </div>
  );
}
