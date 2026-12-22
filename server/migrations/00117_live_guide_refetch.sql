-- Live TV, decision E-M24 of concept 32 (section 14.10): programme data are kept seven days ahead
-- instead of 48 hours. A programme source that answers 304 «unchanged» is not read, so an installation
-- would keep its 48 hours until the source has new data. The validators of the programme sources
-- (kind guide, also those that follow a list or a login) are emptied once; the next load reads the
-- file whole and stores them again. Lists and logins never set them.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

UPDATE live_sources SET fetch_etag = NULL, fetch_last_modified = NULL WHERE kind = 'guide';

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
