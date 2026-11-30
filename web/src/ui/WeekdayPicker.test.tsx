import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { WeekdayPicker, weekdayName } from './WeekdayPicker';

function Picker({ days, onChange }: { days: number[]; onChange?: (days: number[]) => void }) {
  const [value, setValue] = useState(days);
  return (
    <WeekdayPicker
      label="Wochentage"
      value={value}
      onChange={(next) => {
        setValue(next);
        onChange?.(next);
      }}
      errorMessage={value.length === 0 ? 'Wähle mindestens einen Tag.' : undefined}
    />
  );
}

describe('WeekdayPicker (concept 28, 14 section 6.9)', () => {
  it('names the days Monday first, in the language of the page', () => {
    expect(weekdayName(1, 'de', 'long')).toBe('Montag');
    expect(weekdayName(7, 'de', 'long')).toBe('Sonntag');
    expect(weekdayName(1, 'en', 'short')).toBe('Mon');
  });

  it('is a named group of seven toggle buttons with the chosen ones pressed', () => {
    render(<Picker days={[1, 5]} />);
    const group = screen.getByRole('toolbar', { name: 'Wochentage' });
    expect(group).toBeInTheDocument();
    const buttons = screen.getAllByRole('button');
    expect(buttons).toHaveLength(7);
    expect(buttons[0]).toHaveAttribute('aria-pressed', 'true');
    expect(buttons[1]).toHaveAttribute('aria-pressed', 'false');
    expect(buttons[4]).toHaveAttribute('aria-pressed', 'true');
  });

  it('moves with the arrow keys and toggles with Space, the days Monday first', async () => {
    const user = userEvent.setup();
    const changes: number[][] = [];
    render(<Picker days={[3]} onChange={(days) => changes.push(days)} />);
    await user.tab();
    const buttons = screen.getAllByRole('button');
    expect(buttons[0]).toHaveFocus();
    await user.keyboard('{ArrowRight}');
    expect(buttons[1]).toHaveFocus();
    await user.keyboard(' ');
    expect(buttons[1]).toHaveAttribute('aria-pressed', 'true');
    await user.click(buttons[0]!);
    expect(changes).toEqual([
      [2, 3],
      [1, 2, 3],
    ]);
  });

  it('says why no day is not valid', async () => {
    const user = userEvent.setup();
    render(<Picker days={[2]} />);
    await user.click(screen.getAllByRole('button')[1]!);
    expect(screen.getByText('Wähle mindestens einen Tag.')).toBeInTheDocument();
    expect(screen.getByRole('toolbar')).toHaveAccessibleDescription('Wähle mindestens einen Tag.');
  });
});
