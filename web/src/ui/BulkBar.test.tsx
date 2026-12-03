import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { AriaButton } from './AriaButton';
import { BulkBar } from './BulkBar';
import buttonStyles from './Button.module.css';

const props = {
  label: 'Massenbearbeitung',
  actions: [
    { id: 'enable', label: 'Aktivieren' },
    { id: 'merge', label: 'Zusammenführen …', disabled: true },
  ],
  menuLabel: 'Aktionen …',
  clearLabel: 'Auswahl aufheben',
};

describe('BulkBar (concept 28, LA-05)', () => {
  it('names the choice, holds the actions and clears the choice', async () => {
    const user = userEvent.setup();
    const onClear = vi.fn();
    const onAction = vi.fn();
    render(
      <BulkBar
        {...props}
        count="23 ausgewählt"
        scope={<AriaButton size="sm">Alle 412 Treffer auswählen</AriaButton>}
        onAction={onAction}
        onClear={onClear}
      />,
    );
    const bar = screen.getByRole('region', { name: 'Massenbearbeitung' });
    expect(bar).toHaveTextContent('23 ausgewählt');
    expect(screen.getByRole('button', { name: 'Alle 412 Treffer auswählen' })).toBeVisible();
    // jsdom knows no container queries: buttons and menu are both in the document.
    await user.click(screen.getByRole('button', { name: 'Aktivieren' }));
    expect(onAction).toHaveBeenCalledWith('enable');
    expect(screen.getByRole('button', { name: 'Zusammenführen …' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Aktionen …' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Auswahl aufheben' }));
    expect(onClear).toHaveBeenCalledOnce();
  });

  it('keeps its live region while nothing is chosen, so the first choice is announced', () => {
    const { container, rerender } = render(
      <BulkBar {...props} onAction={vi.fn()} onClear={vi.fn()} />,
    );
    expect(screen.queryByRole('region')).toBeNull();
    const live = container.querySelector('[aria-live="polite"]');
    expect(live).toBeEmptyDOMElement();
    rerender(<BulkBar {...props} count="1 ausgewählt" onAction={vi.fn()} onClear={vi.fn()} />);
    // The same element, now with the count: screen readers announce the change.
    expect(container.querySelector('[aria-live="polite"]')).toBe(live);
    expect(live).toHaveTextContent('1 ausgewählt');
  });

  it('shows a dangerous action in the danger colour and in the menu under «Gefahr»', async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    render(
      <BulkBar
        {...props}
        actions={[...props.actions, { id: 'delete', label: 'Löschen …', danger: true }]}
        count="250 ausgewählt"
        onAction={onAction}
        onClear={vi.fn()}
      />,
    );
    const button = screen.getByRole('button', { name: 'Löschen …' });
    expect(button).toHaveClass(buttonStyles.dangerQuiet!);
    expect(screen.getByRole('button', { name: 'Aktivieren' })).not.toHaveClass(
      buttonStyles.dangerQuiet!,
    );
    await user.click(screen.getByRole('button', { name: 'Aktionen …' }));
    const menu = await screen.findByRole('menu');
    expect(within(menu).getByRole('group', { name: 'Gefahr' })).toContainElement(
      within(menu).getByRole('menuitem', { name: 'Löschen …' }),
    );
  });
});
