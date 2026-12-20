import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Choices } from './Choices';

const choices = [
  { value: 'once', label: 'Nur diese Sendung', help: 'Aufnahme startet sofort' },
  { value: 'series', label: 'Serie aufnehmen' },
];

describe('Choices', () => {
  it('names each choice with its sentence and reports a change', async () => {
    const onChange = vi.fn();
    render(<Choices legend="Was aufnehmen?" choices={choices} value="once" onChange={onChange} />);
    const group = screen.getByRole('radiogroup', { name: 'Was aufnehmen?' });
    expect(group).toBeVisible();
    expect(screen.getByRole('radio', { name: /Nur diese Sendung/ })).toBeChecked();
    expect(screen.getByText('Aufnahme startet sofort')).toBeVisible();
    await userEvent.click(screen.getByRole('radio', { name: 'Serie aufnehmen' }));
    expect(onChange).toHaveBeenCalledWith('series');
  });

  it('holds the choice while it waits, with the sentence that says why', async () => {
    const onChange = vi.fn();
    render(
      <Choices
        legend="Modus"
        choices={choices}
        value="once"
        onChange={onChange}
        busy="Die Ausnahmen werden gelesen …"
      />,
    );
    expect(screen.getByText('Die Ausnahmen werden gelesen …')).toBeVisible();
    await userEvent.click(screen.getByRole('radio', { name: 'Serie aufnehmen' }));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('names a missing required choice', () => {
    render(
      <Choices
        legend="Modus"
        choices={choices}
        value={null}
        onChange={() => undefined}
        isRequired
        errorMessage="Wähle einen Modus."
      />,
    );
    expect(screen.getByText('Wähle einen Modus.')).toBeVisible();
    expect(screen.getByRole('radiogroup', { name: 'Modus' })).toHaveAttribute(
      'aria-invalid',
      'true',
    );
  });
});
