import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { SkipLink } from './SkipLink';

describe('SkipLink', () => {
  it('is the first stop of Tab and points at its target', async () => {
    render(
      <>
        <SkipLink href="#recordings">Zu den Aufnahmen</SkipLink>
        <button type="button">Sender</button>
      </>,
    );
    await userEvent.tab();
    const link = screen.getByRole('link', { name: 'Zu den Aufnahmen' });
    expect(link).toHaveFocus();
    expect(link).toHaveAttribute('href', '#recordings');
  });
});
