-- Live TV stage 2 "Programmzeitschrift" (concept 28, 09 2.1, stage 2 interpretation Z-6): the
-- XMLTV address a channel list names in its header (url-tvg or x-tvg-url) is only offered as
-- "EPG-Quelle anlegen", never fetched on its own.
--
--   live_sources   epg_offer_site: scheme, host and port of that address (T-28), written by every
--                  applied import of the list (NULL when the list names none). It is no secret, like
--                  site. The whole address may carry a token: it is not stored here but read again
--                  from the kept list when the administrator takes the offer, so a backup without
--                  secrets holds nothing of it (RD-08).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE live_sources ADD COLUMN epg_offer_site TEXT
    CHECK (epg_offer_site IS NULL OR (epg_offer_site GLOB 'http*://*' AND length(epg_offer_site) <= 300));

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
