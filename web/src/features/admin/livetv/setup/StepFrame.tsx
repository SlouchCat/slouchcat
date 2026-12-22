import {
  createContext,
  use,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { AdminPage } from '@/ui/aria';
import { takeArrival } from './arrival';
import styles from './Setup.module.css';
import { Stepper, type StepEntry, type StepState } from './Stepper';

export type Step = 1 | 2 | 3 | 4 | 5;

interface Head {
  title: string;
  lead?: string;
}

interface OwnHead extends Head {
  /** What the end knows of the step «Netzwerk» when it is not done: no mark that says it is. */
  network?: Extract<StepState, 'open' | 'todo'>;
}

/** The place of «Netzwerk» in the steps. */
const NETWORK = 3;

interface FrameSlots {
  /** Where `StepFoot` puts the foot; null until the frame stands. */
  foot: HTMLElement | null;
  setHead: (head: OwnHead | null) => void;
}

/** Null outside a frame: a step shown alone (a test) keeps its title and its foot itself. */
const FrameContext = createContext<FrameSlots | null>(null);

interface StepFrameProps extends Head {
  step: Step;
  steps: readonly StepEntry[];
  actions?: ReactNode;
  /** With `StepHead` for its own title and `StepFoot` for the way on. */
  children: ReactNode;
}

/**
 * The frame of every step: the steps, the title of this one, and the foot with the way on. The
 * foot sticks to the lower edge of the screen for the whole page, so it stands in the frame and
 * not in the step, whose own box may begin below the fold.
 */
export function StepFrame({ step, steps, actions, title, lead, children }: StepFrameProps) {
  const { t } = useTranslation();
  const titleId = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const [foot, setFoot] = useState<HTMLElement | null>(null);
  const [own, setHead] = useState<OwnHead | null>(null);
  const slots = useMemo(() => ({ foot, setHead }), [foot]);
  const head = own ?? { title, lead };
  const network = own?.network;
  const marked = network
    ? steps.map((entry, index) =>
        index === NETWORK
          ? {
              ...entry,
              state: network,
              detail: network === 'open' ? t('admin.tv.setup.steps.open') : undefined,
            }
          : entry,
      )
    : steps;
  // Another step starts at its title: the button that led here is gone. A page opened from outside
  // begins at its top like every other page.
  const shown = useRef<Step | null>(null);
  useEffect(() => {
    const isFirst = shown.current === null;
    if (shown.current === step) return;
    shown.current = step;
    if (isFirst && !takeArrival()) return;
    window.scrollTo({ top: 0 });
    heading.current?.focus({ preventScroll: true });
  }, [step]);
  return (
    <AdminPage title={t('admin.tv.setup.title')} actions={actions} guided>
      <FrameContext value={slots}>
        <div className={styles.setup}>
          <Stepper steps={marked} />
          <section className={styles.body} aria-labelledby={titleId}>
            <div className={styles.title}>
              <h2 id={titleId} ref={heading} tabIndex={-1}>
                {head.title}
              </h2>
              {head.lead && <p>{head.lead}</p>}
            </div>
            {children}
          </section>
          <div ref={setFoot} className={styles.footSlot} />
        </div>
      </FrameContext>
    </AdminPage>
  );
}

/** The title of a step whose state it names («Wird eingerichtet»), in place of the frame's. */
export function StepHead({ title, lead, network }: OwnHead) {
  const setHead = use(FrameContext)?.setHead;
  useLayoutEffect(() => {
    if (!setHead) return undefined;
    setHead({ title, lead, network });
    return () => setHead(null);
  }, [lead, network, setHead, title]);
  if (setHead) return null;
  return (
    <div className={styles.title}>
      <h2>{title}</h2>
      {lead && <p>{lead}</p>}
    </div>
  );
}

interface StepFootProps {
  /** The words at its start: what is missing, what is open, what happens now. */
  info?: ReactNode;
  children: ReactNode;
}

/** The foot of the step with the buttons that lead back and on. */
export function StepFoot({ info, children }: StepFootProps) {
  const slots = use(FrameContext);
  const foot = (
    <div className={styles.foot} data-setup-foot="">
      <div className={styles.footInfo} aria-live="polite">
        {info}
      </div>
      <div className={styles.footButtons}>{children}</div>
    </div>
  );
  if (!slots) return foot;
  return slots.foot && createPortal(foot, slots.foot);
}
