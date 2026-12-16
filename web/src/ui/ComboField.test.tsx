import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { ComboField, type ComboFieldItem } from './ComboField';
import { FormDialog } from './Dialog';

// The group picker of the dialogs (concept 31, 20.3.8): typing filters, fixed entries on top
// from the typed text, arrows and Enter pick, Escape closes only the list and restores the name.

const groups: ComboFieldItem[] = Array.from({ length: 300 }, (_, i) => ({
  id: `g${i}`,
  label: `Gruppe ${String(i).padStart(3, '0')}`,
}));
groups.push({ id: 'sport', label: 'Sport Alpin', detail: '(ausgeblendet)' });

const fixed = (typed: string): ComboFieldItem[] =>
  typed
    ? groups.some((g) => g.label.toLowerCase() === typed.toLowerCase())
      ? []
      : [{ id: `new:${typed}`, label: `Neue Gruppe «${typed}»` }]
    : [
        { id: 'newask', label: 'Neue Gruppe …' },
        { id: 'none', label: 'Keine Gruppe (nur in «Alle»)' },
      ];

function Picker({
  initial = null,
  onChange = () => undefined,
  onPrompt,
}: {
  initial?: string | null;
  onChange?: (id: string | null) => void;
  onPrompt?: () => void;
}) {
  const [value, setValue] = useState<string | null>(initial);
  return (
    <>
      <ComboField
        label="Gruppe"
        items={groups}
        fixedItems={fixed}
        value={value}
        onChange={(id) => {
          setValue(id);
          onChange(id);
        }}
        promptIds={['newask']}
        onPrompt={onPrompt}
        openLabel="Alle Gruppen zeigen"
        emptyLabel="Keine Gruppe passt."
        moreLabel={(n) => `${n} weitere; tippe weiter.`}
        limit={8}
      />
      <p data-testid="value">{value ?? '–'}</p>
    </>
  );
}

const field = () => screen.getByRole('combobox', { name: 'Gruppe' });
const options = () =>
  within(screen.getByRole('listbox'))
    .getAllByRole('option')
    .map((o) => o.textContent);

describe('ComboField', () => {
  it('opens with the arrow: fixed entries on top, a cut list with the count of the rest', async () => {
    const user = userEvent.setup();
    render(<Picker />);
    await user.click(field());
    await user.keyboard('{ArrowDown}');
    expect(options()).toEqual([
      'Neue Gruppe …',
      'Keine Gruppe (nur in «Alle»)',
      ...groups.slice(0, 8).map((g) => g.label),
    ]);
    // 301 groups, 8 drawn.
    expect(screen.getByText('293 weitere; tippe weiter.')).toBeVisible();
    expect(field()).toHaveAttribute('aria-expanded', 'true');
  });

  it('filters by typing and offers a new group with the typed name first', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Picker onChange={onChange} />);
    await user.click(field());
    await user.keyboard('alpin');
    expect(options()).toEqual(['Neue Gruppe «alpin»', 'Sport Alpin(ausgeblendet)']);
    // The arrows move, Enter picks.
    await user.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    expect(onChange).toHaveBeenLastCalledWith('sport');
    expect(field()).toHaveValue('Sport Alpin');
    expect(screen.queryByRole('listbox')).toBeNull();

    // A new name: the first entry is the new group, and the field keeps its name.
    await user.clear(field());
    await user.keyboard('Kino{ArrowDown}{Enter}');
    expect(onChange).toHaveBeenLastCalledWith('new:Kino');
    expect(field()).toHaveValue('Neue Gruppe «Kino»');
  });

  it('says when nothing matches', async () => {
    const user = userEvent.setup();
    render(<Picker />);
    await user.click(field());
    await user.keyboard('gruppe 0');
    expect(options()).toHaveLength(9);
    await user.keyboard('xyz');
    // Only the new group is left.
    expect(options()).toEqual(['Neue Gruppe «gruppe 0xyz»']);
  });

  it('keeps a prompt entry open for typing instead of choosing it', async () => {
    const user = userEvent.setup();
    const onPrompt = vi.fn();
    const onChange = vi.fn();
    render(<Picker onPrompt={onPrompt} onChange={onChange} />);
    await user.click(field());
    await user.keyboard('{ArrowDown}{Enter}');
    expect(onPrompt).toHaveBeenCalledOnce();
    expect(onChange).not.toHaveBeenCalled();
    expect(field()).toHaveValue('');
  });

  it('Escape closes only the list and restores the chosen name; the dialog stays open', async () => {
    const user = userEvent.setup();
    function InDialog() {
      const [open, setOpen] = useState(true);
      return (
        <FormDialog isOpen={open} onOpenChange={setOpen} title="Zu Gruppe">
          <Picker initial="sport" />
        </FormDialog>
      );
    }
    render(<InDialog />);
    const dialog = screen.getByRole('dialog', { name: 'Zu Gruppe' });
    await waitFor(() => expect(field()).toHaveFocus());
    expect(field()).toHaveValue('Sport Alpin');
    await user.keyboard('Gru');
    expect(screen.getByRole('listbox')).toBeVisible();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(field()).toHaveValue('Sport Alpin');
    expect(screen.getByTestId('value')).toHaveTextContent('sport');
    expect(dialog).toBeInTheDocument();
    // Closed list: the next Escape is the dialog's.
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('shows a value set from outside', () => {
    render(<Picker initial="g5" />);
    expect(field()).toHaveValue('Gruppe 005');
  });
});
