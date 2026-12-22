import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { encode } from 'uqr';
import { describe, expect, it, vi } from 'vitest';
import { buildServerCode } from '@/lib/serverCode';
import { ServerCode } from './ServerCode';

const KEY = 'mQ5YKpcxgnLxrP3PcQ48kjQEuGa521-PYab4aQTP1H4';
const PUBLIC = 'https://medien.example.org';
const HOME = 'http://192.168.1.20:8096';

const code = () => screen.getByRole('img', { name: /^QR-Code/ });
const field = () => screen.getByLabelText('Adresse des Servers');

/** The dark modules the drawing shows, read back from its path. */
function drawnModules(svg: Element): boolean[][] {
  const size = Number(svg.getAttribute('viewBox')!.split(' ')[2]);
  const rows = Array.from({ length: size }, () => new Array<boolean>(size).fill(false));
  const path = svg.querySelector('path')!.getAttribute('d')!;
  for (const [, x, y, width] of path.matchAll(/M(\d+) (\d+)h(\d+)v1H\d+z/g)) {
    for (let step = 0; step < Number(width); step += 1) rows[Number(y)]![Number(x) + step] = true;
  }
  return rows;
}

describe('ServerCode (concept 35, 3.2)', () => {
  it('draws the code of the public address with four light modules around it', () => {
    render(<ServerCode publicUrl={PUBLIC} ownAddress={PUBLIC} serverKey={KEY} />);
    expect(code()).toHaveAccessibleName(`QR-Code mit der Adresse ${PUBLIC}`);
    const drawn = drawnModules(code());
    expect(drawn).toEqual(encode(buildServerCode(PUBLIC, KEY)!, { ecc: 'M', border: 4 }).data);
    expect(drawn.slice(0, 4).flat()).not.toContain(true);
    expect(drawn[4]!.slice(0, 5)).toEqual([false, false, false, false, true]);
    expect(field()).toHaveValue(PUBLIC);
    expect(screen.queryByRole('radiogroup')).toBeNull();
    expect(screen.queryByText(/gerade verbunden/)).toBeNull();
  });

  it('offers no choice when the two addresses only differ in spelling', () => {
    render(
      <ServerCode
        publicUrl="https://Medien.example.org:443/"
        ownAddress={PUBLIC}
        serverKey={KEY}
      />,
    );
    expect(screen.queryByRole('radiogroup')).toBeNull();
    expect(field()).toHaveValue(PUBLIC);
  });

  it('«Nur hier im Netz» puts the own address into code and field and says what it costs', async () => {
    render(<ServerCode publicUrl={PUBLIC} ownAddress={HOME} serverKey={KEY} />);
    const user = userEvent.setup();
    expect(screen.getByRole('radio', { name: 'Überall' })).toBeChecked();
    expect(field()).toHaveValue(PUBLIC);
    await user.click(screen.getByRole('radio', { name: 'Nur hier im Netz' }));
    expect(field()).toHaveValue(HOME);
    expect(code()).toHaveAccessibleName(`QR-Code mit der Adresse ${HOME}`);
    expect(screen.getByText(/meldet sich neu an/)).toBeVisible();
  });

  it('takes the own address without a public one; the settings link only where it is passed', () => {
    const view = render(<ServerCode ownAddress={HOME} serverKey={KEY} />);
    expect(field()).toHaveValue(HOME);
    expect(screen.getByText(/über die du gerade verbunden bist/)).toBeVisible();
    expect(screen.queryByRole('link')).toBeNull();
    view.rerender(<ServerCode ownAddress={HOME} serverKey={KEY} settingsHref="/x" />);
    expect(screen.getByRole('link', { name: 'Öffentliche Adresse eintragen' })).toHaveAttribute(
      'href',
      '/x',
    );
  });

  it('shows neither code nor address when only a loopback address is known', () => {
    render(
      <ServerCode ownAddress="http://localhost:8096" serverKey={KEY}>
        Schritte
      </ServerCode>,
    );
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.queryByLabelText('Adresse des Servers')).toBeNull();
    expect(screen.queryByText('Schritte')).toBeNull();
    expect(screen.getByText(/braucht der Server eine öffentliche Adresse/)).toBeVisible();
  });

  it('a loopback address beside a public one is no choice', () => {
    render(<ServerCode publicUrl={PUBLIC} ownAddress="http://[::1]:8096" serverKey={KEY} />);
    expect(screen.queryByRole('radiogroup')).toBeNull();
    expect(field()).toHaveValue(PUBLIC);
  });

  it('a too long address and a missing key leave the address alone', () => {
    const long = `${PUBLIC}/${'a'.repeat(400)}`;
    const texts = (hasCode: boolean) => (hasCode ? 'scannen' : 'eintippen');
    const view = render(
      <ServerCode publicUrl={long} ownAddress={long} serverKey={KEY}>
        {texts}
      </ServerCode>,
    );
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.getByText(/zu lang für einen QR-Code/)).toBeVisible();
    expect(screen.getByText('eintippen')).toBeVisible();
    expect(field()).toHaveValue(long);
    view.rerender(<ServerCode publicUrl={PUBLIC} ownAddress={PUBLIC} serverKey="" />);
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent(/keinen gültigen Schlüssel/);
  });

  it('copies the address, and selects it where the browser has no clipboard', async () => {
    render(<ServerCode publicUrl={PUBLIC} ownAddress={PUBLIC} serverKey={KEY} />);
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, 'writeText');
    await user.click(screen.getByRole('button', { name: 'Kopieren' }));
    expect(writeText).toHaveBeenCalledWith(PUBLIC);
    expect(await screen.findByText('Adresse kopiert.')).toBeVisible();
    writeText.mockRejectedValueOnce(new Error('not allowed'));
    await user.click(screen.getByRole('button', { name: 'Kopieren' }));
    expect(await screen.findByText(/Die Adresse ist markiert/)).toBeVisible();
    const input = field() as HTMLInputElement;
    expect(input).toHaveFocus();
    expect(input.selectionEnd).toBe(PUBLIC.length);
  });

  it('a public address that is a loopback one counts as not set', () => {
    render(<ServerCode publicUrl="http://localhost:8096" ownAddress={HOME} serverKey={KEY} />);
    expect(screen.queryByRole('radiogroup')).toBeNull();
    expect(code()).toHaveAccessibleName(`QR-Code mit der Adresse ${HOME}`);
    expect(screen.getByText(/gerade verbunden/)).toBeVisible();
  });

  it('on a phone the address comes with its choice, only the code is folded away', async () => {
    render(<ServerCode variant="address" publicUrl={PUBLIC} ownAddress={HOME} serverKey={KEY} />);
    const user = userEvent.setup();
    const toggle = screen.getByRole('button', { name: 'QR-Code trotzdem zeigen' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('img')).toBeNull();
    const choice = screen.getByRole('radiogroup', { name: 'Wo gilt die Adresse?' });
    expect(choice.compareDocumentPosition(field())).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    await user.click(screen.getByRole('radio', { name: 'Nur hier im Netz' }));
    expect(field()).toHaveValue(HOME);
    expect(screen.getByText(/^Diese Adresse gilt nur in diesem Netz/)).toBeVisible();
    expect(screen.queryByText(/^Dieser Code gilt/)).toBeNull();
    await user.click(toggle);
    expect(code()).toHaveAccessibleName(`QR-Code mit der Adresse ${HOME}`);
  });

  it('on a phone without a code: the choice stays, a missing key is said, a long address not', () => {
    const view = render(
      <ServerCode variant="address" publicUrl={PUBLIC} ownAddress={HOME} serverKey="" />,
    );
    expect(screen.getByRole('radiogroup')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'QR-Code trotzdem zeigen' })).toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent(/keinen gültigen Schlüssel/);
    const long = `${PUBLIC}/${'a'.repeat(400)}`;
    view.rerender(
      <ServerCode variant="address" publicUrl={long} ownAddress={long} serverKey={KEY} />,
    );
    expect(field()).toHaveValue(long);
    expect(screen.queryByText(/zu lang/)).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
