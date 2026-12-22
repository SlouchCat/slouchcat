import { describe, expect, it } from 'vitest';
import vectors from '../../../testdata/crypto/server-code.json';
import { buildServerCode, isLoopback, normaliseAddress, shareAddresses } from './serverCode';

const KEY = 'mQ5YKpcxgnLxrP3PcQ48kjQEuGa521-PYab4aQTP1H4';

// The app only writes codes; reading them is the phone app's part of the vectors.
const encode = vectors.cases.flatMap(({ name, input, expected }) =>
  'address' in input && 'serverKey' in input && 'code' in expected
    ? [{ name, input: input as { address: string; serverKey: string }, expected }]
    : [],
);

describe('server code (concept 35, section 3)', () => {
  it('has the encode vectors', () => {
    expect(encode.length).toBeGreaterThanOrEqual(14);
  });

  it.each(encode)('$name', ({ input, expected }) => {
    expect(buildServerCode(input.address, input.serverKey)).toBe(expected.code);
    if (expected.address) expect(normaliseAddress(input.address)).toBe(expected.address);
  });

  it.each([
    'https://user:secret@example.org',
    'https://example.org/?a=1',
    'https://example.org/?',
    'https://example.org/#a',
    'https://exa mple.org',
    'https:///example.org',
    'https://',
    '',
  ])('refuses the address %j', (address) => {
    expect(normaliseAddress(address)).toBeNull();
    expect(buildServerCode(address, KEY)).toBeNull();
  });

  it.each([`${KEY}=`, `${KEY}AA`, `${KEY.slice(0, -1)}*`])('refuses the key %j', (key) => {
    expect(buildServerCode('https://example.org', key)).toBeNull();
  });

  it('knows the three loopback addresses and nothing else', () => {
    for (const address of ['http://localhost:8096', 'http://127.0.0.1:8096', 'http://[::1]:8096']) {
      expect(isLoopback(address)).toBe(true);
    }
    for (const address of ['http://192.168.1.20:8096', 'https://localhost.example.org']) {
      expect(isLoopback(address)).toBe(false);
    }
  });

  it('names the public and the own address, without a loopback one', () => {
    expect(shareAddresses('https://Media.example.org/', 'http://192.168.1.20:8096')).toEqual({
      everywhere: 'https://media.example.org',
      local: 'http://192.168.1.20:8096',
    });
    expect(shareAddresses(undefined, 'http://localhost:8096')).toEqual({
      everywhere: null,
      local: null,
    });
    expect(shareAddresses('http://localhost:8096', 'http://192.168.1.20:8096')).toEqual({
      everywhere: null,
      local: 'http://192.168.1.20:8096',
    });
  });
});
