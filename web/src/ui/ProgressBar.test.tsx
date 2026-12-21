import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ProgressBar } from './ProgressBar';

describe('ProgressBar', () => {
  it('says its value in percent and keeps it within 0 to 100', () => {
    render(<ProgressBar value={140} label="Gesehen" />);
    const bar = screen.getByRole('progressbar', { name: 'Gesehen' });
    expect(bar).toHaveAttribute('aria-valuenow', '100');
    expect(bar).toHaveAttribute('aria-valuetext', expect.stringMatching(/^100\s?%$/));
  });

  it('says a value text of its own where the bar shows less than the truth (N-5)', () => {
    render(<ProgressBar value={100} label="Auslastung" valueText="122 % · überschritten" />);
    const bar = screen.getByRole('progressbar', { name: 'Auslastung' });
    expect(bar).toHaveAttribute('aria-valuenow', '100');
    expect(bar).toHaveAttribute('aria-valuetext', '122 % · überschritten');
  });
});
