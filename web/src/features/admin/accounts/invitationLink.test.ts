import { describe, expect, it } from 'vitest';
import { invitationAddress, invitationLink } from './invitationLink';

const HOME = 'http://192.168.1.20:8096';

describe('address of the invitation link (concept 35, section 6)', () => {
  it('takes the public address, with its path and without a slash at the end', () => {
    const address = invitationAddress(
      { publicUrl: 'https://example.org/media/', serverKey: 'k' },
      HOME,
    );
    expect(address.source).toBe('public');
    expect(invitationLink(address, '/invite/abc')).toBe('https://example.org/media/invite/abc');
  });

  it('takes the own address when no public one is set', () => {
    expect(invitationAddress({ serverKey: 'k' }, HOME)).toEqual({ base: HOME, source: 'own' });
  });

  it('takes the own address when the public one only works on the server itself', () => {
    expect(invitationAddress({ publicUrl: 'http://localhost:8096', serverKey: 'k' }, HOME)).toEqual(
      { base: HOME, source: 'own' },
    );
  });

  it('takes the own address, marked as failed, without an answer', () => {
    expect(invitationAddress(null, HOME)).toEqual({ base: HOME, source: 'failed' });
  });
});
