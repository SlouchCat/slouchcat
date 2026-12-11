-- Live TV («Fernsehen»), package 8 of concept 31 (sections 5.9 and 11.5, K31-F-52): the favourite
-- channels of a profile. Both sides go with their row; the group «Favoriten» comes first in the
-- group choice when the profile has one.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_favorites (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES live_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (profile_id, channel_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX live_favorites_channel ON live_favorites (channel_id);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
