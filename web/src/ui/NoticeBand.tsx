import type { ReactNode } from 'react';
import { Notice } from './Notice';

interface NoticeBandProps {
  /** The lead in bold, as the administration's other notices carry one («Testbetrieb»). */
  title?: string;
  children: ReactNode;
  tone?: 'info' | 'warning';
}

/**
 * A standing note across the page's width, above its content (concept 29, 8.3: «Testbetrieb» on
 * every page of the administration). The look is the `Notice`'s; unlike a notice it is not a live
 * region, so it is not announced again on every page it stands on (`role="note"`), and it cannot
 * be dismissed. Nothing in it takes the focus.
 */
export function NoticeBand({ title, children, tone = 'warning' }: NoticeBandProps) {
  return (
    <div role="note">
      <Notice title={title} tone={tone} live={false}>
        {children}
      </Notice>
    </div>
  );
}
