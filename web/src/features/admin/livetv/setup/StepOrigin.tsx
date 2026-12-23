import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { formErrors } from '@/api/errors';
import { pagedListQuery } from '@/lib/pagedList';
import { Chip, Notice } from '@/ui';
import { AriaButton, Form, TextField } from '@/ui/aria';
import { invalidateLiveTv, updateLiveSource, type LiveSource } from '../queries';
import { tilesSource } from './queries';
import styles from './Setup.module.css';
import { StepFoot } from './StepFrame';

interface StepOriginProps {
  source: LiveSource;
  /** «Andere Quelle nehmen»: the page asks, discards the draft and starts over. */
  onOther: () => void;
  onNext: () => void;
  /**
   * The new name was refused after this step was left, where nobody would see it any more; null
   * once another one is on its way.
   */
  onRenameFailed: (error: unknown) => void;
  /** A new name is on its way; resolves to whether it was stored. */
  onRename: (done: Promise<boolean>) => void;
}

/**
 * Step 1 once the source is stored: what it is, with its name to change. Its address may carry a
 * login, so it is not shown; another address is another source, and this one goes first.
 */
export function StepOrigin({ source, onOther, onNext, onRenameFailed, onRename }: StepOriginProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const formId = useId();
  const [name, setName] = useState(source.name);
  const [error, setError] = useState<unknown>(null);
  const [isPending, setIsPending] = useState(false);
  /** The name on its way or stored last: leaving the field and «Weiter» ask only once. */
  const stored = useRef({ name: source.name, done: Promise.resolve(true) });
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const { data: tiles } = useQuery(pagedListQuery(tilesSource(source.id, {}), 0));
  const channels = tiles?.total;
  const entries = source.offer?.total ?? source.channelCount;

  const store = (): Promise<boolean> => {
    const wanted = name.trim();
    if (wanted === '') return Promise.resolve(false);
    if (stored.current.name === wanted) return stored.current.done;
    const before = stored.current;
    setError(null);
    onRenameFailed(null);
    const done = updateLiveSource(source.id, { name: wanted }).then(
      async () => {
        await invalidateLiveTv(queryClient);
        return true;
      },
      (reason: unknown) => {
        stored.current = before;
        if (mounted.current) setError(reason);
        else onRenameFailed(reason);
        return false;
      },
    );
    stored.current = { name: wanted, done };
    onRename(done);
    return done;
  };
  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (isPending) return;
    setIsPending(true);
    void store().then((isStored) => {
      setIsPending(false);
      if (isStored) onNext();
    });
  };
  const errors = error ? formErrors(t, error) : null;

  return (
    <>
      <section className={styles.found}>
        <div className={styles.foundHead}>
          <Chip tone="success">{t(`admin.tv.kinds.${source.kind}`)}</Chip>
          <h3>{source.name}</h3>
        </div>
        <p>
          {channels !== undefined && channels < entries
            ? t('admin.tv.setup.entriesMerged', {
                entries: t('admin.tv.setup.entryCount', { count: entries }),
                channels: t('admin.tv.setup.channelCount', { count: channels }),
              })
            : t('admin.tv.setup.channelCount', { count: channels ?? entries })}
        </p>
        <div>
          <AriaButton variant="secondary" size="sm" onPress={onOther}>
            {t('admin.tv.setup.origin.other')}
          </AriaButton>
        </div>
      </section>
      <Form id={formId} onSubmit={onSubmit} validationErrors={errors?.fields}>
        {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
        <div className={styles.name}>
          <TextField
            name="name"
            label={t('admin.tv.setup.source.name')}
            description={t('admin.tv.setup.source.nameHelp')}
            value={name}
            onChange={(value) => {
              setError(null);
              setName(value);
            }}
            onBlur={() => void store()}
            maxLength={100}
            autoComplete="off"
            isRequired
            validate={(value) => (value.trim() ? null : t('errors.field.required'))}
          />
        </div>
      </Form>
      <StepFoot>
        <AriaButton type="submit" form={formId} variant="primary" isPending={isPending}>
          {t('admin.tv.setup.toLists')}
        </AriaButton>
      </StepFoot>
    </>
  );
}
