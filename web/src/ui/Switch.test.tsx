import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { Switch } from './Switch';

function Locked({ initial, locked }: { initial: boolean; locked: boolean }) {
  const [on, setOn] = useState(initial);
  return (
    <>
      <Switch isSelected={on} isLocked={locked} aria-describedby="reason" onChange={setOn}>
        Timeshift
      </Switch>
      <p id="reason">Zuerst Live-TV einschalten.</p>
      <button type="button">Weiter</button>
    </>
  );
}

describe('Switch', () => {
  it('toggles with Space and a click', async () => {
    const onChange = vi.fn();
    render(<Switch onChange={onChange}>Aktiv</Switch>);
    const user = userEvent.setup();
    await user.tab();
    await user.keyboard(' ');
    expect(onChange).toHaveBeenLastCalledWith(true);
    await user.click(screen.getByText('Aktiv'));
    expect(onChange).toHaveBeenLastCalledWith(false);
  });

  it('stays in the Tab order when locked, names its reason and keeps its value (LS-21)', async () => {
    const { rerender } = render(<Locked initial={false} locked />);
    const user = userEvent.setup();
    const toggle = screen.getByRole('switch', { name: 'Timeshift' });
    await user.tab();
    expect(toggle).toHaveFocus();
    expect(toggle).toHaveAttribute('aria-disabled', 'true');
    expect(toggle).not.toBeDisabled();
    expect(toggle).toHaveAccessibleDescription('Zuerst Live-TV einschalten.');
    await user.keyboard(' ');
    await user.click(screen.getByText('Timeshift'));
    expect(toggle).not.toBeChecked();
    await user.tab();
    expect(screen.getByRole('button', { name: 'Weiter' })).toHaveFocus();

    // Unlocked it works again and says nothing of a lock.
    rerender(<Locked initial={false} locked={false} />);
    expect(toggle).not.toHaveAttribute('aria-disabled');
    await user.click(toggle);
    expect(toggle).toBeChecked();
  });

  it('leaves a disabled switch out of the Tab order', async () => {
    render(
      <>
        <Switch isDisabled>Aus</Switch>
        <button type="button">Weiter</button>
      </>,
    );
    await userEvent.setup().tab();
    expect(screen.getByRole('button', { name: 'Weiter' })).toHaveFocus();
  });
});
