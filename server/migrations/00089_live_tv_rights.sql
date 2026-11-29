-- The right «Live-TV» (concept 28, 07-datenmodell.md sections 3.11 and 4; stage 1a): a switch on the
-- account (set by the administrator), on the profile (set by the primary profile) and on the
-- invitation (passed on to the new account). Effective is account AND profile (07 4.2); the age
-- limit is no part of that formula (LTV-015.01, A-5). Each switch is stored on its own.
--
-- Factory setting at introduction (E-28-09 (a) with (i), decided 28 November 2026, RD-05):
--   * accounts with the role admin on, every other account off;
--   * a profile on only when it has no age limit, that is when neither it nor its account has one
--     (the one definition «Profil mit Altersgrenze» = min(profile, account) < 18, 07 4.4);
--   * invitations off.
--
-- No trigger ties these columns to max_rating (unlike 00086 for the request right): a new profile
-- gets its value from the service with the same function as this factory setting.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE accounts    ADD COLUMN can_live_tv INTEGER NOT NULL DEFAULT 0 CHECK (can_live_tv IN (0, 1));
ALTER TABLE profiles    ADD COLUMN can_live_tv INTEGER NOT NULL DEFAULT 0 CHECK (can_live_tv IN (0, 1));
ALTER TABLE invitations ADD COLUMN can_live_tv INTEGER NOT NULL DEFAULT 0 CHECK (can_live_tv IN (0, 1));

UPDATE accounts SET can_live_tv = 1 WHERE role = 'admin';

UPDATE profiles SET can_live_tv = 1
WHERE (SELECT min(profiles.max_rating, a.max_rating) FROM accounts AS a WHERE a.id = profiles.account_id) >= 18;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
