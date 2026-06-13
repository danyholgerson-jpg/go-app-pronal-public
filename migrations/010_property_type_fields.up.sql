-- Migration: 010_property_type_fields.up.sql
-- Controls which property detail fields are shown/hidden per property type.
-- Similar to property_type_features but for form fields instead of feature chips.
--
-- Run: psql -h localhost -U pronal -d pronal -f migrations/010_property_type_fields.up.sql

CREATE TABLE IF NOT EXISTS property_type_fields (
    id                SERIAL PRIMARY KEY,
    property_type     VARCHAR(50) NOT NULL,
    -- values: apartment | house | villa | office | warehouse | land_plot | land_agricultural
    field_name        VARCHAR(50) NOT NULL,
    -- values: bedrooms | bathrooms | kati | year_built
    required          BOOLEAN NOT NULL DEFAULT false,
    label             VARCHAR(255) NOT NULL DEFAULT '',
    label_en          VARCHAR(255) NOT NULL DEFAULT '',
    label_it          VARCHAR(255) NOT NULL DEFAULT '',
    placeholder       VARCHAR(255) NOT NULL DEFAULT '',
    placeholder_en    VARCHAR(255) NOT NULL DEFAULT '',
    placeholder_it    VARCHAR(255) NOT NULL DEFAULT '',
    hint              VARCHAR(255) NOT NULL DEFAULT '',
    hint_en           VARCHAR(255) NOT NULL DEFAULT '',
    hint_it           VARCHAR(255) NOT NULL DEFAULT '',
    display_order     SMALLINT NOT NULL DEFAULT 0,

    UNIQUE (property_type, field_name)
);

CREATE INDEX IF NOT EXISTS idx_ptfld_property_type ON property_type_fields (property_type);

-- Seed: which fields to show per property type
INSERT INTO property_type_fields
  (property_type, field_name, required, label, label_en, label_it,
   placeholder, placeholder_en, placeholder_it,
   hint, hint_en, hint_it, display_order) VALUES

-- ─────────────────────────────────────────────────────────────
-- APARTAMENT
-- ─────────────────────────────────────────────────────────────
('apartment', 'bedrooms',    true,  'Dhoma gjumi',     'Bedrooms',         'Camere da letto',   '0','0','0', '',       '',       '',       1),
('apartment', 'bathrooms',   true,  'Banjo',           'Bathrooms',        'Bagni',             '0','0','0', '',       '',       '',       2),
('apartment', 'kati',        false, 'Kati',            'Floor',            'Piano',             '2','2','2', 'Vetëm për apartamente','Apartments only','Solo appartamenti', 3),
('apartment', 'year_built',  true,  'Viti i ndërtimit','Year built',       'Anno di costruzione','2024','2024','2024', '', '', '', 4),

-- ─────────────────────────────────────────────────────────────
-- SHTËPI (house)
-- ─────────────────────────────────────────────────────────────
('house', 'bedrooms',    true,  'Dhoma gjumi',     'Bedrooms',         'Camere da letto',   '0','0','0', '',       '',       '',       1),
('house', 'bathrooms',   true,  'Banjo',           'Bathrooms',        'Bagni',             '0','0','0', '',       '',       '',       2),
('house', 'year_built',  true,  'Viti i ndërtimit','Year built',       'Anno di costruzione','2024','2024','2024', '', '', '', 3),

-- ─────────────────────────────────────────────────────────────
-- VILË (villa)
-- ─────────────────────────────────────────────────────────────
('villa', 'bedrooms',    true,  'Dhoma gjumi',     'Bedrooms',         'Camere da letto',   '0','0','0', '',       '',       '',       1),
('villa', 'bathrooms',   true,  'Banjo',           'Bathrooms',        'Bagni',             '0','0','0', '',       '',       '',       2),
('villa', 'year_built',  true,  'Viti i ndërtimit','Year built',       'Anno di costruzione','2024','2024','2024', '', '', '', 3),

-- ─────────────────────────────────────────────────────────────
-- ZYRË (office)
-- ─────────────────────────────────────────────────────────────
('office', 'year_built',  true,  'Viti i ndërtimit','Year built',       'Anno di costruzione','2024','2024','2024', '', '', '', 1),

-- ─────────────────────────────────────────────────────────────
-- MAGAZINË (warehouse)
-- ─────────────────────────────────────────────────────────────
('warehouse', 'year_built', true, 'Viti i ndërtimit','Year built',       'Anno di costruzione','2024','2024','2024', '', '', '', 1),

-- ─────────────────────────────────────────────────────────────
-- TRUALL (land_plot) — no bedrooms/bathrooms/kati/year_built
-- ─────────────────────────────────────────────────────────────
('land_plot', 'year_built', false, 'Viti i ndërtimit','Year built',      'Anno di costruzione','2024','2024','2024', '', '', '', 1),

-- ─────────────────────────────────────────────────────────────
-- TOKË BUJQËSORE (land_agricultural) — no bedrooms/bathrooms/kati/year_built
-- ─────────────────────────────────────────────────────────────
('land_agricultural', 'year_built', false, 'Viti i ndërtimit','Year built','Anno di costruzione','2024','2024','2024', '', '', '', 1)

ON CONFLICT (property_type, field_name) DO UPDATE SET
    required       = EXCLUDED.required,
    label          = EXCLUDED.label,
    label_en       = EXCLUDED.label_en,
    label_it       = EXCLUDED.label_it,
    placeholder    = EXCLUDED.placeholder,
    placeholder_en = EXCLUDED.placeholder_en,
    placeholder_it = EXCLUDED.placeholder_it,
    hint           = EXCLUDED.hint,
    hint_en        = EXCLUDED.hint_en,
    hint_it        = EXCLUDED.hint_it,
    display_order  = EXCLUDED.display_order;
