import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { DraftBar } from './DraftBar';

// The bar of an unapplied draft (concept 31, 20.3.8): quiet without a draft; with one the
// numbers, the words, «Nur Änderungen zeigen», «Verwerfen», «Übernehmen …» and «Mehr».

const actions = () => ({
  showChanges: { label: 'Nur Änderungen zeigen', onPress: vi.fn() },
  discard: { label: 'Verwerfen', onPress: vi.fn() },
  apply: { label: 'Übernehmen …', onPress: vi.fn() },
});

const texts = {
  label: 'Entwurf der Senderliste',
  emptyText: 'Kein Entwurf. Markieren und Wählen ändert das Angebot erst mit «Übernehmen».',
  moreLabel: 'Mehr',
};

describe('DraftBar', () => {
  it('stands quietly with one sentence when nothing is changed', () => {
    render(<DraftBar {...texts} draft={null} {...actions()} />);
    const bar = screen.getByRole('region', { name: 'Entwurf der Senderliste' });
    expect(bar).toHaveTextContent('Kein Entwurf.');
    expect(within(bar).queryByRole('button')).toBeNull();
    expect(document.querySelector('[data-draft-bar]')).toBeNull();
  });

  it('shows the draft in numbers and words with its actions', async () => {
    const user = userEvent.setup();
    const a = actions();
    render(
      <DraftBar
        {...texts}
        draft={{
          headline: '14 kommen dazu, 2 fallen weg',
          status: 'noch nicht übernommen',
          details: '«CH: Sport Alpin» alle ausser 1, neue kommen dazu',
        }}
        {...a}
      />,
    );
    const bar = screen.getByRole('region', { name: 'Entwurf der Senderliste' });
    expect(bar).toHaveTextContent('14 kommen dazu, 2 fallen weg');
    expect(bar).toHaveTextContent('noch nicht übernommen');
    expect(bar).toHaveTextContent('alle ausser 1');
    await user.click(within(bar).getByRole('button', { name: 'Nur Änderungen zeigen' }));
    await user.click(within(bar).getByRole('button', { name: 'Verwerfen' }));
    await user.click(within(bar).getByRole('button', { name: 'Übernehmen …' }));
    expect(a.showChanges.onPress).toHaveBeenCalledOnce();
    expect(a.discard.onPress).toHaveBeenCalledOnce();
    expect(a.apply.onPress).toHaveBeenCalledOnce();
  });

  it('opens the rest behind «Mehr» (narrow) with aria-expanded', async () => {
    const user = userEvent.setup();
    render(<DraftBar {...texts} draft={{ headline: '2 fallen weg' }} {...actions()} />);
    const more = screen.getByRole('button', { name: 'Mehr' });
    expect(more).toHaveAttribute('aria-expanded', 'false');
    const controlled = document.getElementById(more.getAttribute('aria-controls') ?? '');
    expect(controlled).toContainElement(screen.getByRole('button', { name: 'Verwerfen' }));
    await user.click(more);
    expect(more).toHaveAttribute('aria-expanded', 'true');
    expect(document.querySelector('[data-draft-bar]')).toHaveAttribute('data-more');
  });

  it('holds «Verwerfen» while the draft is applied', () => {
    const a = actions();
    render(
      <DraftBar
        {...texts}
        draft={{ headline: '2 fallen weg' }}
        {...a}
        apply={{ ...a.apply, isPending: true }}
      />,
    );
    expect(screen.getByRole('button', { name: 'Verwerfen' })).toBeDisabled();
  });

  it('writes its height for the scroll padding only while a draft is shown', () => {
    const { rerender, unmount } = render(
      <DraftBar {...texts} draft={{ headline: '1 kommt dazu' }} {...actions()} />,
    );
    expect(document.documentElement.style.getPropertyValue('--draft-bar-height')).toBe('0px');
    rerender(<DraftBar {...texts} draft={null} {...actions()} />);
    expect(document.documentElement.style.getPropertyValue('--draft-bar-height')).toBe('');
    unmount();
  });

  it('brings a focused row it covers when it comes up above it', () => {
    const table = document.createElement('table');
    const row = table.insertRow();
    const box = document.createElement('input');
    row.insertCell().append(box);
    document.body.append(table);
    box.focus();
    // The row stands where the bar comes (the bar's top at 700, the row 680 to 740).
    vi.spyOn(row, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 680, 100, 60));
    const scroll = vi.fn();
    row.scrollIntoView = scroll;
    const top = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockReturnValue(new DOMRect(0, 700, 400, 80));
    const { unmount } = render(
      <DraftBar {...texts} draft={{ headline: '2 fallen weg' }} {...actions()} />,
    );
    expect(scroll).toHaveBeenCalledWith({ block: 'nearest' });
    unmount();
    top.mockRestore();
    table.remove();
  });

  it('leaves the page alone for no focus or a focus in a dialog', () => {
    const body = vi.fn();
    document.body.scrollIntoView = body;
    const dialog = document.createElement('div');
    dialog.setAttribute('role', 'dialog');
    const field = document.createElement('input');
    dialog.append(field);
    document.body.append(dialog);
    const scroll = vi.fn();
    field.scrollIntoView = scroll;
    // Everything stands where the bar comes: only the place of the focus decides.
    const top = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockReturnValue(new DOMRect(0, 700, 400, 80));
    // No focus: the page itself (document.body) is the active element.
    (document.activeElement as HTMLElement | null)?.blur();
    expect(document.activeElement).toBe(document.body);
    const first = render(
      <DraftBar {...texts} draft={{ headline: '2 fallen weg' }} {...actions()} />,
    );
    first.unmount();
    // A field of a dialog: it stands above the bar.
    field.focus();
    const second = render(
      <DraftBar {...texts} draft={{ headline: '2 fallen weg' }} {...actions()} />,
    );
    expect(scroll).not.toHaveBeenCalled();
    expect(body).not.toHaveBeenCalled();
    second.unmount();
    top.mockRestore();
    Reflect.deleteProperty(document.body, 'scrollIntoView');
    dialog.remove();
  });
});
