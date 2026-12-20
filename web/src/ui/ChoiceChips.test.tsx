import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ChoiceChips } from './ChoiceChips';
import { SpatialPage } from './spatial';

const parts = [
  { value: '', label: 'Fertig', count: '12' },
  { value: 'running', label: 'Läuft gerade', count: '1' },
  { value: 'rules', label: 'Serienregeln' },
];

describe('ChoiceChips', () => {
  it('names each part with its number and marks the chosen one', () => {
    render(
      <SpatialPage defaultFocusKey="part-">
        <ChoiceChips label="Bereich" options={parts} value="running" onChange={vi.fn()} />
      </SpatialPage>,
    );
    expect(screen.getByRole('group', { name: 'Bereich' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Fertig 12' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
    expect(screen.getByRole('button', { name: 'Läuft gerade 1' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Serienregeln' })).toBeInTheDocument();
  });

  it('behaves the same in the look of tabs: a press picks the part', async () => {
    const onChange = vi.fn();
    render(
      <SpatialPage defaultFocusKey="part-">
        <ChoiceChips label="Bereich" options={parts} value="" onChange={onChange} variant="tabs" />
      </SpatialPage>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Serienregeln' }));
    expect(onChange).toHaveBeenCalledWith('rules');
  });
});
