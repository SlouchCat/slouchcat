// «Nicht mehr fragen» of the question before a switch away from a shifted position (LD-10, W-11):
// kept in this browser only, never on the server. Without storage (a private window, blocked site
// data) it lasts for this visit.

/** localStorage key; `0` = do not ask. */
export const ASK_BEFORE_SWITCH_KEY = 'slouchcat.live.askBeforeSwitch';

let unstored = true;

export function askBeforeSwitch(): boolean {
  if (!unstored) return false;
  try {
    return localStorage.getItem(ASK_BEFORE_SWITCH_KEY) !== '0';
  } catch {
    return true;
  }
}

export function stopAskingBeforeSwitch(): void {
  try {
    localStorage.setItem(ASK_BEFORE_SWITCH_KEY, '0');
  } catch {
    unstored = false;
  }
}
