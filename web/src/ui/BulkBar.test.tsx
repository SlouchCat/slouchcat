import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { AriaButton } from './AriaButton';
import { BulkBar } from './BulkBar';

describe('BulkBar (concept 28, LA-05)', () => {
  it('names the choice, holds the actions and clears the choice', async () => {
    const user = userEvent.setup();
    const onClear = vi.fn();
    const onAction = vi.fn();
    render(
      <BulkBar
        label="Massenbearbeitung"
        count="23 ausgewählt"
        scope={<AriaButton size="sm">Alle 412 Treffer auswählen</AriaButton>}
        clearLabel="Auswahl aufheben"
        onClear={onClear}
      >
        <AriaButton size="sm" onPress={onAction}>
          Aktivieren
        </AriaButton>
      </BulkBar>,
    );
    const bar = screen.getByRole('region', { name: 'Massenbearbeitung' });
    expect(bar).toHaveTextContent('23 ausgewählt');
    // The count is announced when the choice changes.
    expect(screen.getByText('23 ausgewählt')).toHaveAttribute('aria-live', 'polite');
    expect(screen.getByRole('button', { name: 'Alle 412 Treffer auswählen' })).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Aktivieren' }));
    expect(onAction).toHaveBeenCalledOnce();
    // «Auswahl aufheben» comes last, after the actions.
    await user.tab();
    expect(screen.getByRole('button', { name: 'Auswahl aufheben' })).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(onClear).toHaveBeenCalledOnce();
  });
});
