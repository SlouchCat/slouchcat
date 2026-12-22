import { base64UrlToBytes, bytesToBase64Url } from './base64url';

// The server code (concept 35, section 3): the text in the QR code the phone app scans on its
// first page, `SLOUCHCAT-SERVER.1.<address, base64url>.<server key, base64url>`. The address is
// encoded so that a phone's own camera offers no link. The app reads the same form; both are held
// to testdata/crypto/server-code.json.

const PREFIX = 'SLOUCHCAT-SERVER.1';
/** The longest text the app's scanner accepts (`ScannedCode.MAX_LENGTH`). */
const MAX_LENGTH = 512;
/** An Ed25519 public key. */
const KEY_BYTES = 32;
/** Addresses that only work on the machine itself. */
const LOOPBACK = new Set(['localhost', '127.0.0.1', '[::1]']);

/**
 * The address in its one form: `http` or `https` with a host, in lower case and Punycode, without
 * the default port and without a slash at the end; a path stays. Null for anything else, and for
 * an address with a user, a query or a fragment.
 */
export function normaliseAddress(address: string): string | null {
  const text = address.trim();
  if (!/^https?:\/\/[^/\\]/i.test(text) || /[\s?#]/.test(text) || !URL.canParse(text)) return null;
  const url = new URL(text);
  if (url.username || url.password) return null;
  const path = url.pathname.split('/').filter(Boolean);
  return [url.origin, ...path].join('/');
}

/** Whether an address only works on the computer it was opened on (concept 35, 3.2). */
export const isLoopback = (address: string): boolean =>
  URL.canParse(address) && LOOPBACK.has(new URL(address).hostname);

function isServerKey(key: string): boolean {
  try {
    // Only the canonical text counts: no padding, no spare bits set in the last character.
    const bytes = base64UrlToBytes(key);
    return bytes.length === KEY_BYTES && bytesToBase64Url(bytes) === key;
  } catch {
    return false;
  }
}

/** Why there is no code: the key is missing or broken, or the address does not fit in. */
export type ServerCodeProblem = 'noKey' | 'tooLong';

/** The code of a normalised address, or why there is none. */
export function serverCodeOf(
  address: string,
  serverKey: string,
): { code: string } | { problem: ServerCodeProblem } {
  if (!isServerKey(serverKey)) return { problem: 'noKey' };
  const code = `${PREFIX}.${bytesToBase64Url(new TextEncoder().encode(address))}.${serverKey}`;
  return code.length > MAX_LENGTH ? { problem: 'tooLong' } : { code };
}

/** The text of the QR code; null for an invalid address or key, or when it gets too long. */
export function buildServerCode(address: string, serverKey: string): string | null {
  const normalised = normaliseAddress(address);
  if (normalised === null) return null;
  const result = serverCodeOf(normalised, serverKey);
  return 'code' in result ? result.code : null;
}

/**
 * The addresses a code can carry (concept 35, 3.2), normalised: the server's public one and the
 * one this browser is connected through. A loopback address does not count as either: no phone
 * reaches it.
 */
export function shareAddresses(
  publicUrl: string | undefined,
  ownAddress: string,
): { everywhere: string | null; local: string | null } {
  const reachable = (address: string) => (isLoopback(address) ? null : normaliseAddress(address));
  return { everywhere: publicUrl ? reachable(publicUrl) : null, local: reachable(ownAddress) };
}
