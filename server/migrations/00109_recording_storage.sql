-- TV recordings («Aufnahmen»), package 2 of concept 32 (sections 6.2, 8.1 and 12): the two columns of
-- an account for its recordings.
--
-- accounts.recording_key: the random key of the account's folder in the recording folder (K32-S-03,
-- 26 characters of Crockford base32); empty until the server needs it, unique when set. It is never
-- the account id and holds neither e-mail address nor name.
-- accounts.recording_quota_gb: an own quota in whole GB (K32-T-36, 1 to 100 000); empty means the
-- default (setting recording.quota_default_gb).
--
-- The settings recording.root, recording.store and recording.quota_default_gb live in the table
-- settings like every other setting; their defaults are in the code, so nothing is inserted here.
-- Existing rows keep every value: both columns start empty.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE accounts ADD COLUMN recording_key TEXT
    CHECK (recording_key IS NULL OR length(recording_key) = 26);

ALTER TABLE accounts ADD COLUMN recording_quota_gb INTEGER
    CHECK (recording_quota_gb IS NULL OR recording_quota_gb BETWEEN 1 AND 100000);

CREATE UNIQUE INDEX accounts_recording_key ON accounts (recording_key) WHERE recording_key IS NOT NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
