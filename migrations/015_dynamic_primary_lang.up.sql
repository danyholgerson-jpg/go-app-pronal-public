-- Migration 015: Add title_albanian/description_albanian override columns and
-- primary_lang marker to support dynamic-primary-language AI features.
--
-- title_albanian / description_albanian: store Albanian text when it is NOT
--   the primary language (i.e. user wrote the listing in English or Italian
--   and the "Shqip" tab is secondary).
-- primary_lang: records which language the user was writing in as primary
--   when they created/edited the listing (sq/en/it). Default 'sq' for all
--   existing rows.

ALTER TABLE listings ADD COLUMN IF NOT EXISTS title_albanian TEXT NULL;
ALTER TABLE listings ADD COLUMN IF NOT EXISTS description_albanian TEXT NULL;
ALTER TABLE listings ADD COLUMN IF NOT EXISTS primary_lang VARCHAR(2) NOT NULL DEFAULT 'sq';
