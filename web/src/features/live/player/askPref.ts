// The question before a switch away from a shifted position (LD-10, W-11): «Nicht mehr fragen» in
// the question turns it off, the switch «Vor dem Senderwechsel mit Zeitversatz fragen» of the
// settings turns it off and on again (seventh addendum to question 37, point 5). Kept in this
// browser only, never on the server. Without storage (a private window, blocked site data) the
// choice lasts for this visit.

/** localStorage key; `0` = do not ask, absent = ask (the default). */
export const ASK_BEFORE_SWITCH_KEY = 'slouchcat.live.askBeforeSwitch';

/** The choice of this visit when the browser keeps nothing; undefined = the storage tells. */
let unstored: boolean | undefined;

export function askBeforeSwitch(): boolean {
  if (unstored !== undefined) return unstored;
  try {
    return localStorage.getItem(ASK_BEFORE_SWITCH_KEY) !== '0';
  } catch {
    return true;
  }
}

export function setAskBeforeSwitch(ask: boolean): void {
  try {
    if (ask) localStorage.removeItem(ASK_BEFORE_SWITCH_KEY);
    else localStorage.setItem(ASK_BEFORE_SWITCH_KEY, '0');
    unstored = undefined;
  } catch {
    unstored = ask;
  }
}

export function stopAskingBeforeSwitch(): void {
  setAskBeforeSwitch(false);
}
