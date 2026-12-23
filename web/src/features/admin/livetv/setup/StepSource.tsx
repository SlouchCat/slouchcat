import { useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { fieldMessage, formErrors } from '@/api/errors';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { AppLink, Chip, Notice, SelectField, VisuallyHidden } from '@/ui';
import { AriaButton, DisclosureGroup, Form, TextField } from '@/ui/aria';
import {
  createLiveSource,
  liveSourcesQuery,
  probeLiveSource,
  type LiveProbe,
  type LiveSource,
  type LiveSourceCreate,
} from '../queries';
import { slotsInRange, SLOTS_MAX } from '../slots';
import { hasLogin, PROBE_DELAY_MS, sameOrigin } from '../SourceDialog';
import { errorVerdict, type Verdict } from '../verdict';
import { createSetupFile } from './queries';
import styles from './Setup.module.css';

/** An address worth checking: a scheme and something after it. */
const CHECKABLE = /^[a-z][a-z0-9+.-]*:\/\/\S+$/i;
/** What an address begins with; the start of one of these is no mistake while somebody types. */
const SCHEMES = ['http://', 'https://', 'udp://', 'rtp://'];
/** 50 MB after unpacking plus the frame of the upload (B.19). */
const MAX_FILE_BYTES = 51 * 1024 * 1024;

/** What the source is made from; the login of an address or the fields stays in memory only. */
type Input =
  | { kind: 'address' }
  | { kind: 'file'; file: File }
  | { kind: 'login' }
  /** The login found in an address: the address goes back to the server with `asXtream`. */
  | { kind: 'found'; address: string; server: string; username: string };

type ProbeState =
  | { address: string; state: 'checking' }
  | { address: string; state: 'done'; result: LiveProbe }
  | { address: string; state: 'failed'; error: unknown };

/** A name to start with: the provider's domain without its ending, or the number of the server. */
export function suggestedName(address: string): string {
  let host: string;
  try {
    host = new URL(address.replace(/^(udp|rtp):/i, 'http:')).hostname;
  } catch {
    return '';
  }
  if (host.startsWith('[')) return host.slice(1, -1);
  if (/^[\d.]+$/.test(host)) return host;
  const parts = host.split('.');
  return parts.length > 1 ? parts.at(-2)! : host;
}

/** What the foot of the page needs: why the way on is closed, and whether the source is made. */
export interface SourceState {
  missing: string | null;
  pending: boolean;
}

interface StepSourceProps {
  /** The source is stored with a draft. */
  onCreated: (source: LiveSource) => void;
  /** «Weiter: Kanallisten» of the frame submits this form. */
  formId: string;
  onState: (state: SourceState) => void;
}

/**
 * Step 1 of «Kanäle hinzufügen» (concept 34, 4.1): one field for the link, or a file. Slouchcat
 * recognises what it is; whether the channels come by multicast or unicast follows from the
 * channels, not from the link. An address with a login is checked only once the focus leaves the
 * field, and its password goes nowhere but to the server: not into the draft, the address bar or a
 * message. An address in the home network is read only after a yes.
 */
export function StepSource({ onCreated, formId, onState }: StepSourceProps) {
  const { t } = useTranslation();
  const sources = useQuery(liveSourcesQuery);
  const [input, setInput] = useState<Input>({ kind: 'address' });
  const [address, setAddress] = useState('');
  const [left, setLeft] = useState<string | null>(null);
  /** The address at the last pause of the typing, when it is no address. */
  const [paused, setPaused] = useState<string | null>(null);
  const [probe, setProbe] = useState<ProbeState | null>(null);
  const [server, setServer] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  /** The address in the home network the administrator allowed to read. */
  const [allowed, setAllowed] = useState<string | null>(null);
  const [ownName, setOwnName] = useState<string | null>(null);
  const [home, setHome] = useState<boolean | null>(null);
  const [slots, setSlots] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);

  const typed = address.trim();
  const withLogin = hasLogin(typed);
  const leftNow = withLogin && left === typed;
  const checking = input.kind === 'address' && CHECKABLE.test(typed) && (!withLogin || leftNow);
  // Not an address at all: said when the field is left, or when the typing pauses after something
  // that will not become one.
  const isNoAddress = input.kind === 'address' && typed !== '' && !CHECKABLE.test(typed);
  const isBeginning = SCHEMES.some((scheme) => scheme.startsWith(typed.toLowerCase()));
  useEffect(() => {
    if (!isNoAddress) return undefined;
    const timer = window.setTimeout(() => setPaused(typed), PROBE_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [isNoAddress, typed]);
  const saysNoAddress = isNoAddress && (left === typed || (paused === typed && !isBeginning));
  // As in SourceDialog: once typing pauses; a newer address ends the older check.
  useEffect(() => {
    if (!checking) return undefined;
    const controller = new AbortController();
    const timer = window.setTimeout(
      () => {
        setProbe({ address: typed, state: 'checking' });
        probeLiveSource(typed, controller.signal).then(
          (result) => {
            if (controller.signal.aborted) return;
            if (result.kind === 'xtream' && result.xtream) {
              // The field no longer holds the address with its password.
              setInput({ kind: 'found', address: typed, ...result.xtream });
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
      },
      leftNow ? 0 : PROBE_DELAY_MS,
    );
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [checking, leftNow, typed]);
  const current = input.kind === 'address' && probe?.address === typed ? probe : null;
  const result = current?.state === 'done' ? current.result : undefined;
  const isGuide = result?.kind === 'guide';
  const local = result?.localRead === true;
  const askLocal = local && allowed !== typed;

  const suggestion =
    input.kind === 'file'
      ? input.file.name.replace(/(\.[^.]+)+$/, '').slice(0, 100)
      : suggestedName(
          input.kind === 'found' ? input.server : input.kind === 'login' ? server : typed,
        );
  const name = ownName ?? suggestion;
  const atHome = home ?? result?.kind === 'multicast';
  const tooLarge = input.kind === 'file' && input.file.size > MAX_FILE_BYTES;

  const create = useMutation({
    // No variables: the login would stay in the mutation cache.
    mutationFn: () => {
      const wanted = name.trim();
      if (input.kind === 'file') return createSetupFile(wanted, input.file);
      const body: LiveSourceCreate = { name: wanted, setup: true };
      if (input.kind === 'login') body.xtream = { server: server.trim(), username, password };
      else if (input.kind === 'found') {
        body.address = input.address;
        body.asXtream = true;
      } else {
        body.address = typed;
        if (local && allowed === typed) body.allowLocal = true;
      }
      if (home !== null) body.onlyAtHome = home;
      if (slots.trim()) body.slots = Number(slots);
      return createLiveSource(body);
    },
    onSuccess: (source) => onCreated(source),
  });

  const isWrongFile = input.kind === 'file' && errorVerdict(t, create.error)?.tone === 'danger';

  const known =
    input.kind === 'login'
      ? CHECKABLE.test(server.trim()) && username.trim() !== '' && password !== ''
      : input.kind === 'address'
        ? result !== undefined && !isGuide && !askLocal
        : !tooLarge && !isWrongFile;
  // The server names the origin of a stored address only, not its path: the same provider is a
  // hint; the same user on it is the same access.
  const same = sources.data?.find((source) => {
    if (input.kind === 'found' || input.kind === 'login') {
      const [at, user] =
        input.kind === 'found' ? [input.server, input.username] : [server, username.trim()];
      return (
        source.kind === 'xtream' &&
        source.xtream?.username === user &&
        sameOrigin(source.xtream?.server ?? source.origin, at)
      );
    }
    if (input.kind !== 'address' || !result || isGuide || source.kind === 'guide') return false;
    return source.origin !== '' && sameOrigin(source.origin, typed);
  });

  const hasSlots = slots.trim() === '' || slotsInRange(slots);
  const missing = missingText();
  const ready = missing === null;
  useEffect(
    () => onState({ missing, pending: create.isPending }),
    [create.isPending, missing, onState],
  );

  /** Why «Weiter» is closed, one thing at a time; null when nothing is missing. */
  function missingText(): string | null {
    if (!known) {
      if (input.kind === 'login') return t('admin.tv.setup.source.missing.login');
      if (input.kind === 'file') return t('admin.tv.setup.source.missing.file');
      if (typed === '') return t('admin.tv.setup.source.missing.link');
      if (isNoAddress) return t('admin.tv.setup.source.missing.address');
      if (isGuide) return t('admin.tv.setup.source.missing.guide');
      if (askLocal) return t('admin.tv.setup.source.missing.local');
      if (current?.state === 'failed') return t('admin.tv.setup.source.missing.other');
      return t('admin.tv.setup.source.missing.check');
    }
    if (name.trim() === '') return t('admin.tv.setup.source.missing.name');
    return hasSlots ? null : t('admin.tv.setup.source.missing.slots');
  }

  const isNoList =
    input.kind === 'file' && isApiError(create.error) && create.error.code === 'not_tv_data';
  const refusal: Verdict | null = isNoList
    ? {
        tone: 'danger',
        text: t('admin.tv.setup.source.fileNoList', { name: input.file.name }),
      }
    : create.error
      ? errorVerdict(t, create.error)
      : null;
  const errors = create.error && !refusal ? formErrors(t, create.error) : null;
  const verdict = refusal ?? probeProblem();
  function probeProblem(): Verdict | null {
    if (tooLarge) return { tone: 'danger', text: t('admin.tv.dialog.fileTooLarge') };
    if (current?.state !== 'failed') return null;
    const code = isApiError(current.error)
      ? current.error.problem?.errors?.find((entry) => entry.field === 'address')?.code
      : undefined;
    return (
      errorVerdict(t, current.error) ?? {
        tone: 'danger',
        text: code ? fieldMessage(t, code) : t('admin.tv.verdict.failed'),
      }
    );
  }

  const start = (next: Input) => {
    create.reset();
    setInput(next);
    setProbe(null);
    setAddress('');
    setPassword('');
    setAllowed(null);
    setOwnName(null);
  };
  /** A refusal stands until the reader changes something. */
  const changed = (set: (value: string) => void) => (value: string) => {
    if (create.error) create.reset();
    set(value);
  };
  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (ready && !create.isPending) create.mutate();
  };

  return (
    <Form
      id={formId}
      className={styles.source}
      onSubmit={onSubmit}
      validationErrors={errors?.fields}
    >
      {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
      {input.kind === 'login' ? (
        <div className={styles.fields}>
          <TextField
            name="xtream.server"
            type="text"
            inputMode="url"
            label={t('admin.tv.xtream.server')}
            description={t('admin.tv.xtream.serverHelp')}
            value={server}
            onChange={changed(setServer)}
            autoComplete="off"
            spellCheck="false"
            mono
            maxLength={2048}
            autoFocus
          />
          <TextField
            name="xtream.username"
            label={t('admin.tv.xtream.username')}
            value={username}
            onChange={changed(setUsername)}
            autoComplete="off"
            spellCheck="false"
            maxLength={256}
          />
          <TextField
            name="xtream.password"
            type="password"
            label={t('admin.tv.xtream.password')}
            description={t('admin.tv.xtream.passwordHelp')}
            value={password}
            onChange={changed(setPassword)}
            autoComplete="new-password"
            maxLength={256}
          />
        </div>
      ) : (
        <TextField
          name="address"
          type="text"
          inputMode="url"
          label={t('admin.tv.setup.source.link')}
          // The notice below the field says the same once the address is wrong.
          description={saysNoAddress ? undefined : t('admin.tv.setup.source.linkHelp')}
          value={address}
          onChange={(value) => {
            // A new link takes the place of the file or the login found.
            if (input.kind !== 'address' && value.trim() !== '') setInput({ kind: 'address' });
            changed(setAddress)(value);
          }}
          onBlur={() => setLeft(typed)}
          autoComplete="off"
          spellCheck="false"
          mono
          maxLength={2048}
        />
      )}
      {/* Right at the field it is about, above the other ways: a phone shows it without scrolling. */}
      <div aria-live="polite">
        {saysNoAddress && (
          <Notice tone="danger" live={false}>
            {t('admin.tv.setup.source.noAddress')}
          </Notice>
        )}
      </div>
      <div className={styles.ways}>
        <AriaButton variant="secondary" size="sm" onPress={() => fileInput.current?.click()}>
          {t('admin.tv.setup.source.file')}
        </AriaButton>
        <AriaButton
          variant="secondary"
          size="sm"
          onPress={() => start(input.kind === 'login' ? { kind: 'address' } : { kind: 'login' })}
        >
          {t(input.kind === 'login' ? 'admin.tv.xtream.leave' : 'admin.tv.setup.source.login')}
        </AriaButton>
        <input
          ref={fileInput}
          type="file"
          accept=".m3u,.m3u8,.txt,.gz,audio/x-mpegurl,application/vnd.apple.mpegurl"
          hidden
          aria-label={t('admin.tv.setup.source.file')}
          onChange={(event) => {
            const file = event.currentTarget.files?.[0];
            // The same file again is a new choice.
            event.currentTarget.value = '';
            if (file) start({ kind: 'file', file });
          }}
        />
      </div>

      <div className={styles.result} aria-live="polite">
        {create.isPending && <VisuallyHidden>{t('admin.tv.setup.source.creating')}</VisuallyHidden>}
        {current?.state === 'checking' && (
          <Notice tone="info" live={false}>
            {t('admin.tv.setup.source.checking')}
          </Notice>
        )}
        {verdict && (
          <Notice tone={verdict.tone} live={false}>
            {verdict.text}
          </Notice>
        )}
        {isGuide && (
          <Notice
            tone="info"
            live={false}
            title={t('admin.tv.setup.source.guideTitle')}
            actions={
              <AppLink href={paths.adminTvGuide}>{t('admin.tv.setup.source.guideLink')}</AppLink>
            }
          >
            {t('admin.tv.setup.source.guideBody')}
          </Notice>
        )}
        {askLocal && (
          <Notice
            tone="warning"
            live={false}
            title={t('admin.tv.setup.source.localTitle')}
            actions={
              <>
                <AriaButton variant="primary" size="sm" onPress={() => setAllowed(typed)}>
                  {t('admin.tv.setup.source.localYes')}
                </AriaButton>
                <AriaButton variant="ghost" size="sm" onPress={() => start({ kind: 'address' })}>
                  {t('admin.tv.setup.source.localNo')}
                </AriaButton>
              </>
            }
          >
            {t('admin.tv.setup.source.localBody')}
          </Notice>
        )}
        {same && (
          <Notice
            tone="info"
            live={false}
            title={t('admin.tv.setup.source.sameTitle', { name: same.name })}
            actions={
              <AppLink href={same.setup ? paths.adminTvSetup(same.id) : paths.adminTvLists}>
                {t(
                  same.setup
                    ? 'admin.tv.setup.source.sameContinue'
                    : 'admin.tv.setup.source.sameEdit',
                )}
              </AppLink>
            }
          >
            {t('admin.tv.setup.source.sameBody')}
          </Notice>
        )}
        {known && input.kind !== 'login' && <Found input={input} result={result} />}
      </div>

      {known && (
        <>
          <div className={styles.name}>
            <TextField
              name="name"
              label={t('admin.tv.setup.source.name')}
              description={t('admin.tv.setup.source.nameHelp')}
              value={name}
              onChange={changed(setOwnName)}
              maxLength={100}
              autoComplete="off"
              isRequired
              validate={(value) => (value.trim() ? null : t('errors.field.required'))}
            />
          </div>
          {input.kind !== 'file' && (
            <DisclosureGroup
              title={t('admin.tv.setup.source.more')}
              meta={t(
                atHome ? 'admin.tv.setup.source.homeOnly' : 'admin.tv.setup.source.homeAnywhere',
              )}
            >
              <div className={styles.fields}>
                <SelectField
                  label={t('admin.tv.setup.source.home')}
                  value={atHome ? 'home' : 'anywhere'}
                  options={[
                    { value: 'home', label: t('admin.tv.setup.source.homeOnly') },
                    { value: 'anywhere', label: t('admin.tv.setup.source.homeAnywhere') },
                  ]}
                  onChange={(value) => setHome(value === 'home')}
                />
                <TextField
                  name="slots"
                  label={t('admin.tv.setup.source.slots')}
                  description={t('admin.tv.setup.source.slotsHelp')}
                  value={slots}
                  onChange={changed(setSlots)}
                  inputMode="numeric"
                  autoComplete="off"
                  validate={(value) =>
                    value.trim() === '' || slotsInRange(value)
                      ? null
                      : t('admin.tv.setup.source.slotsRange', { max: SLOTS_MAX })
                  }
                />
              </div>
            </DisclosureGroup>
          )}
        </>
      )}
    </Form>
  );
}

/** What was recognised: how the channels come, how many there are, and what that means. */
function Found({ input, result }: { input: Input; result?: LiveProbe }) {
  const { t } = useTranslation();
  const card = (chips: string[], title: string, body: string) => (
    <section className={styles.found}>
      <div className={styles.foundHead}>
        {chips.map((chip) => (
          <Chip key={chip} tone="success">
            {chip}
          </Chip>
        ))}
        <h3>{title}</h3>
      </div>
      <p>{body}</p>
    </section>
  );
  const unicast = t('admin.tv.setup.source.unicast');
  const multicast = t('admin.tv.setup.source.multicast');
  if (input.kind === 'file') {
    return card(
      [],
      t('admin.tv.setup.source.fileTitle', { name: input.file.name }),
      t('admin.tv.setup.source.fileBody'),
    );
  }
  if (input.kind === 'found') {
    return card(
      [unicast],
      t('admin.tv.setup.source.xtreamTitle', { username: input.username }),
      t('admin.tv.setup.source.xtreamBody', { server: input.server }),
    );
  }
  if (!result) return null;
  if (result.localRead) {
    return card(
      [],
      t('admin.tv.setup.source.localAllowed'),
      t('admin.tv.setup.source.localAllowedBody'),
    );
  }
  if (result.kind !== 'list') {
    const isMulticast = result.kind === 'multicast';
    return card(
      [isMulticast ? multicast : unicast],
      t('admin.tv.setup.source.singleTitle'),
      t(isMulticast ? 'admin.tv.setup.source.multicastBody' : 'admin.tv.setup.source.unicastBody'),
    );
  }
  const total = result.channels ?? 0;
  const byMulticast = result.multicastChannels ?? 0;
  const mixed = byMulticast > 0 && byMulticast < total;
  return card(
    mixed
      ? [
          t('admin.tv.setup.source.multicastCount', { count: byMulticast }),
          t('admin.tv.setup.source.unicastCount', { count: total - byMulticast }),
        ]
      : [byMulticast > 0 ? multicast : unicast],
    t('admin.tv.setup.source.listTitle', { count: total }),
    t(
      mixed
        ? 'admin.tv.setup.source.mixedBody'
        : byMulticast > 0
          ? 'admin.tv.setup.source.multicastBody'
          : 'admin.tv.setup.source.unicastBody',
    ),
  );
}
