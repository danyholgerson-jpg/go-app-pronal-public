-- Migration: 009_property_type_features.up.sql
-- Create property_type_features table that maps which features are valid
-- for each property type, with multilingual names (sq/en/it).
--
-- Run: psql -h localhost -U pronal -d pronal -f migrations/009_property_type_features.up.sql

CREATE TABLE IF NOT EXISTS property_type_features (
    id                SERIAL PRIMARY KEY,
    property_type     VARCHAR(50) NOT NULL,
    -- values: apartment | house | villa | office | warehouse | land_plot | land_agricultural
    feature_id        INT NOT NULL REFERENCES features(id) ON DELETE CASCADE,
    name              VARCHAR(255) NOT NULL,       -- Albanian (primary)
    name_en           VARCHAR(255) NOT NULL DEFAULT '',  -- English
    name_it           VARCHAR(255) NOT NULL DEFAULT '',  -- Italian
    display_order     SMALLINT NOT NULL DEFAULT 0, -- controls render order in UI
    created_at        TIMESTAMP NOT NULL DEFAULT NOW(),

    UNIQUE (property_type, feature_id)
);

CREATE INDEX IF NOT EXISTS idx_ptf_property_type ON property_type_features (property_type);
CREATE INDEX IF NOT EXISTS idx_ptf_feature_id    ON property_type_features (feature_id);

-- ─────────────────────────────────────────────────────────────
-- SEED DATA
-- Columns: property_type, feature_id, name, name_en, name_it, display_order
-- ─────────────────────────────────────────────────────────────

INSERT INTO property_type_features
  (property_type, feature_id, name, name_en, name_it, display_order) VALUES

-- ─────────────────────────────────────────────────────────────
-- APARTAMENT (apartment)
-- ─────────────────────────────────────────────────────────────
('apartment',  1, 'Ajër i Kondicionuar',              'Air Conditioning',          'Aria Condizionata',              1),
('apartment',  2, 'Ballkon',                           'Balcony',                   'Balcone',                        2),
('apartment',  3, 'Dysheme Druri',                     'Wood Floor',                'Pavimento in Legno',             3),
('apartment',  4, 'Informatë për Qiramarrësit',        'Tenant Info',               'Info Inquilini',                 4),
('apartment',  5, 'Kabinet',                           'Cabinets',                  'Armadi',                         5),
('apartment',  6, 'Klima',                             'Climate Control',           'Climatizzazione',                6),
('apartment',  7, 'Kondominium i Mbyllur',             'Gated Condominium',         'Condominio Chiuso',              7),
('apartment',  8, 'Licencë / Dokumentacion',           'License / Documentation',   'Licenza / Documentazione',       8),
('apartment',  9, 'Më parë i Banuar',                  'Previously Occupied',       'Precedentemente Abitato',        9),
('apartment', 10, 'Mbrojtës i Tensionit',              'Surge Protector',           'Protezione da Sovratensione',   10),
('apartment', 11, 'Ngrohje Qendrore',                  'Central Heating',           'Riscaldamento Centralizzato',   11),
('apartment', 12, 'Ngrohje Vetjake (Kazan)',           'Own Heating (Boiler)',      'Riscaldamento Autonomo',        12),
('apartment', 14, 'Pamje Panoramike',                  'Panoramic View',            'Vista Panoramica',              13),
('apartment', 15, 'Pamje nga Mali',                    'Mountain View',             'Vista Montagna',                14),
('apartment', 16, 'Parkim',                            'Parking',                   'Parcheggio',                    15),
('apartment', 17, 'Parkim Nëntokësor / Garazh',       'Underground Parking',       'Parcheggio Interrato',          16),
('apartment', 19, 'Qasje për Personat me Aftësi',     'Disabled Access',           'Accesso Disabili',              17),
('apartment', 20, 'Qiradhënie e Ligjshme',            'Legal Rental',              'Affitto Legale',                18),
('apartment', 21, 'Ndërtesë e Re',                    'New Building',              'Edificio Nuovo',                19),
('apartment', 22, 'Sipërfaqe e Përbashkët',           'Common Areas',              'Aree Comuni',                   20),
('apartment', 23, 'Tarracë',                           'Terrace',                   'Terrazza',                      21),
('apartment', 25, 'Xham i Dyfishtë / Termopan',       'Double Glazing',            'Doppi Vetri',                   22),
('apartment', 27, 'Ashensor',                          'Elevator',                  'Ascensore',                     23),
('apartment', 28, 'Sistem Alarmi / Kamera Sigurie',   'Alarm / Security Camera',   'Sistema di Allarme / Telecamere',24),
('apartment', 30, 'Derë Metalike / Sigurie',          'Security Door',             'Porta Blindata',                25),
('apartment', 31, 'Ndriçim Natyror i Bollshëm',       'Ample Natural Light',       'Ampia Luce Naturale',           26),
('apartment', 34, 'Kaldajë / Bojler',                 'Boiler / Water Heater',     'Caldaia / Boiler',              27),
('apartment', 35, 'Internet / Fiber Optike',          'Internet / Fiber Optic',    'Internet / Fibra Ottica',       28),

-- ─────────────────────────────────────────────────────────────
-- SHTËPI (house)
-- ─────────────────────────────────────────────────────────────
('house',  1, 'Ajër i Kondicionuar',              'Air Conditioning',         'Aria Condizionata',              1),
('house',  2, 'Ballkon',                           'Balcony',                  'Balcone',                        2),
('house',  3, 'Dysheme Druri',                     'Wood Floor',               'Pavimento in Legno',             3),
('house',  4, 'Informatë për Qiramarrësit',        'Tenant Info',              'Info Inquilini',                 4),
('house',  5, 'Kabinet',                           'Cabinets',                 'Armadi',                         5),
('house',  6, 'Klima',                             'Climate Control',          'Climatizzazione',                6),
('house',  8, 'Licencë / Dokumentacion',           'License / Documentation',  'Licenza / Documentazione',       7),
('house',  9, 'Më parë i Banuar',                  'Previously Occupied',      'Precedentemente Abitato',        8),
('house', 10, 'Mbrojtës i Tensionit',              'Surge Protector',          'Protezione da Sovratensione',    9),
('house', 11, 'Ngrohje Qendrore',                  'Central Heating',          'Riscaldamento Centralizzato',   10),
('house', 12, 'Ngrohje Vetjake (Kazan)',           'Own Heating (Boiler)',     'Riscaldamento Autonomo',        11),
('house', 13, 'Oxhak / Kamin',                    'Fireplace',                'Camino',                        12),
('house', 14, 'Pamje Panoramike',                  'Panoramic View',           'Vista Panoramica',              13),
('house', 15, 'Pamje nga Mali',                    'Mountain View',            'Vista Montagna',                14),
('house', 16, 'Parkim',                            'Parking',                  'Parcheggio',                    15),
('house', 17, 'Parkim Nëntokësor / Garazh',       'Underground Parking',      'Parcheggio Interrato',          16),
('house', 18, 'Pishinë',                           'Swimming Pool',            'Piscina',                       17),
('house', 19, 'Qasje për Personat me Aftësi',     'Disabled Access',          'Accesso Disabili',              18),
('house', 20, 'Qiradhënie e Ligjshme',            'Legal Rental',             'Affitto Legale',                19),
('house', 21, 'Ndërtesë e Re',                    'New Construction',         'Nuova Costruzione',             20),
('house', 23, 'Tarracë',                           'Terrace',                  'Terrazza',                      21),
('house', 24, 'Tavan i Lartë (>3m)',              'High Ceiling (>3m)',       'Soffitto Alto (>3m)',           22),
('house', 25, 'Xham i Dyfishtë / Termopan',       'Double Glazing',           'Doppi Vetri',                   23),
('house', 26, 'Kopsht / Oborr Privat',            'Private Garden / Yard',    'Giardino / Cortile Privato',    24),
('house', 28, 'Sistem Alarmi / Kamera Sigurie',   'Alarm / Security Camera',  'Sistema di Allarme / Telecamere',25),
('house', 29, 'Panele Diellore',                   'Solar Panels',             'Pannelli Solari',               26),
('house', 30, 'Derë Metalike / Sigurie',          'Security Door',            'Porta Blindata',                27),
('house', 31, 'Ndriçim Natyror i Bollshëm',       'Ample Natural Light',      'Ampia Luce Naturale',           28),
('house', 32, 'Hyrje e Veçantë',                  'Separate Entrance',        'Ingresso Indipendente',         29),
('house', 33, 'Furnizim i Pandërprerë me Ujë',    'Continuous Water Supply',  'Fornitura Idrica Continua',     30),
('house', 34, 'Kaldajë / Bojler',                 'Boiler / Water Heater',    'Caldaia / Boiler',              31),
('house', 35, 'Internet / Fiber Optike',          'Internet / Fiber Optic',   'Internet / Fibra Ottica',       32),

-- ─────────────────────────────────────────────────────────────
-- VILË (villa)
-- ─────────────────────────────────────────────────────────────
('villa',  1, 'Ajër i Kondicionuar',              'Air Conditioning',         'Aria Condizionata',              1),
('villa',  2, 'Ballkon',                           'Balcony',                  'Balcone',                        2),
('villa',  3, 'Dysheme Druri',                     'Wood Floor',               'Pavimento in Legno',             3),
('villa',  4, 'Informatë për Qiramarrësit',        'Tenant Info',              'Info Inquilini',                 4),
('villa',  5, 'Kabinet',                           'Cabinets',                 'Armadi',                         5),
('villa',  6, 'Klima',                             'Climate Control',          'Climatizzazione',                6),
('villa',  7, 'Kondominium i Mbyllur',             'Gated Community',          'Complesso Residenziale Chiuso',  7),
('villa',  8, 'Licencë / Dokumentacion',           'License / Documentation',  'Licenza / Documentazione',       8),
('villa',  9, 'Më parë e Banuar',                  'Previously Occupied',      'Precedentemente Abitato',        9),
('villa', 10, 'Mbrojtës i Tensionit',              'Surge Protector',          'Protezione da Sovratensione',   10),
('villa', 11, 'Ngrohje Qendrore',                  'Central Heating',          'Riscaldamento Centralizzato',   11),
('villa', 12, 'Ngrohje Vetjake (Kazan)',           'Own Heating (Boiler)',     'Riscaldamento Autonomo',        12),
('villa', 13, 'Oxhak / Kamin',                    'Fireplace',                'Camino',                        13),
('villa', 14, 'Pamje Panoramike',                  'Panoramic View',           'Vista Panoramica',              14),
('villa', 15, 'Pamje nga Mali',                    'Mountain View',            'Vista Montagna',                15),
('villa', 16, 'Parkim',                            'Parking',                  'Parcheggio',                    16),
('villa', 17, 'Parkim Nëntokësor / Garazh',       'Underground Parking',      'Parcheggio Interrato',          17),
('villa', 18, 'Pishinë',                           'Swimming Pool',            'Piscina',                       18),
('villa', 19, 'Qasje për Personat me Aftësi',     'Disabled Access',          'Accesso Disabili',              19),
('villa', 20, 'Qiradhënie e Ligjshme',            'Legal Rental',             'Affitto Legale',                20),
('villa', 21, 'Vilë e Re',                         'New Villa',                'Villa Nuova',                   21),
('villa', 22, 'Sipërfaqe e Përbashkët',           'Common Areas',             'Aree Comuni',                   22),
('villa', 23, 'Tarracë',                           'Terrace',                  'Terrazza',                      23),
('villa', 24, 'Tavan i Lartë (>3m)',              'High Ceiling (>3m)',       'Soffitto Alto (>3m)',           24),
('villa', 25, 'Xham i Dyfishtë / Termopan',       'Double Glazing',           'Doppi Vetri',                   25),
('villa', 26, 'Kopsht / Oborr Privat',            'Private Garden / Yard',    'Giardino / Cortile Privato',    26),
('villa', 28, 'Sistem Alarmi / Kamera Sigurie',   'Alarm / Security Camera',  'Sistema di Allarme / Telecamere',27),
('villa', 29, 'Panele Diellore',                   'Solar Panels',             'Pannelli Solari',               28),
('villa', 30, 'Derë Metalike / Sigurie',          'Security Door',            'Porta Blindata',                29),
('villa', 31, 'Ndriçim Natyror i Bollshëm',       'Ample Natural Light',      'Ampia Luce Naturale',           30),
('villa', 32, 'Hyrje e Veçantë',                  'Separate Entrance',        'Ingresso Indipendente',         31),
('villa', 33, 'Furnizim i Pandërprerë me Ujë',    'Continuous Water Supply',  'Fornitura Idrica Continua',     32),
('villa', 34, 'Kaldajë / Bojler',                 'Boiler / Water Heater',    'Caldaia / Boiler',              33),
('villa', 35, 'Internet / Fiber Optike',          'Internet / Fiber Optic',   'Internet / Fibra Ottica',       34),

-- ─────────────────────────────────────────────────────────────
-- ZYRË (office)
-- ─────────────────────────────────────────────────────────────
('office',  1, 'Ajër i Kondicionuar',              'Air Conditioning',         'Aria Condizionata',              1),
('office',  3, 'Dysheme Druri / Parket',           'Wood / Parquet Floor',     'Pavimento in Legno / Parquet',   2),
('office',  4, 'Informatë për Qiramarrësit',       'Tenant Info',              'Info Inquilini',                 3),
('office',  5, 'Kabinet / Depo',                   'Storage / Cabinets',       'Ripostiglio / Armadi',           4),
('office',  6, 'Klima',                            'Climate Control',          'Climatizzazione',                5),
('office',  8, 'Licencë / Dokumentacion',          'License / Documentation',  'Licenza / Documentazione',       6),
('office', 10, 'Mbrojtës i Tensionit',             'Surge Protector',          'Protezione da Sovratensione',    7),
('office', 11, 'Ngrohje Qendrore',                 'Central Heating',          'Riscaldamento Centralizzato',    8),
('office', 14, 'Pamje Panoramike',                 'Panoramic View',           'Vista Panoramica',               9),
('office', 16, 'Parkim',                           'Parking',                  'Parcheggio',                    10),
('office', 17, 'Parkim Nëntokësor / Garazh',      'Underground Parking',      'Parcheggio Interrato',          11),
('office', 19, 'Qasje për Personat me Aftësi',    'Disabled Access',          'Accesso Disabili',              12),
('office', 20, 'Qiradhënie e Ligjshme',           'Legal Rental',             'Affitto Legale',                13),
('office', 21, 'Ndërtesë e Re',                   'New Building',             'Edificio Nuovo',                14),
('office', 22, 'Sipërfaqe e Përbashkët (Lobi)',   'Common Areas (Lobby)',     'Aree Comuni (Lobby)',           15),
('office', 23, 'Tarracë',                          'Terrace',                  'Terrazza',                      16),
('office', 24, 'Tavan i Lartë (>3m)',             'High Ceiling (>3m)',       'Soffitto Alto (>3m)',           17),
('office', 25, 'Xham i Dyfishtë / Termopan',      'Double Glazing',           'Doppi Vetri',                   18),
('office', 27, 'Ashensor',                         'Elevator',                 'Ascensore',                     19),
('office', 28, 'Sistem Alarmi / Kamera Sigurie',  'Alarm / Security Camera',  'Sistema di Allarme / Telecamere',20),
('office', 30, 'Derë Metalike / Sigurie',         'Security Door',            'Porta Blindata',                21),
('office', 31, 'Ndriçim Natyror i Bollshëm',      'Ample Natural Light',      'Ampia Luce Naturale',           22),
('office', 32, 'Hyrje e Veçantë',                 'Separate Entrance',        'Ingresso Indipendente',         23),
('office', 35, 'Internet / Fiber Optike',         'Internet / Fiber Optic',   'Internet / Fibra Ottica',       24),
('office', 37, 'Dysheme Betoni i Forcuar',        'Reinforced Concrete Floor','Pavimento in Cemento Armato',   25),

-- ─────────────────────────────────────────────────────────────
-- MAGAZINË (warehouse)
-- ─────────────────────────────────────────────────────────────
('warehouse',  1, 'Ajër i Kondicionuar',           'Air Conditioning',         'Aria Condizionata',              1),
('warehouse',  4, 'Informatë për Qiramarrësit',    'Tenant Info',              'Info Inquilini',                 2),
('warehouse',  5, 'Kabinet / Zyrë e Brendshme',   'Internal Office/Storage',  'Ufficio / Magazzino Interno',    3),
('warehouse',  6, 'Klima',                         'Climate Control',          'Climatizzazione',                4),
('warehouse',  8, 'Licencë / Dokumentacion',       'License / Documentation',  'Licenza / Documentazione',       5),
('warehouse', 10, 'Mbrojtës i Tensionit',          'Surge Protector',          'Protezione da Sovratensione',    6),
('warehouse', 16, 'Parkim',                        'Parking',                  'Parcheggio',                     7),
('warehouse', 17, 'Parkim Nëntokësor',             'Underground Parking',      'Parcheggio Interrato',           8),
('warehouse', 19, 'Qasje për Personat me Aftësi', 'Disabled Access',          'Accesso Disabili',               9),
('warehouse', 20, 'Qiradhënie e Ligjshme',        'Legal Rental',             'Affitto Legale',                10),
('warehouse', 21, 'Ndërtesë e Re',                'New Building',             'Edificio Nuovo',                11),
('warehouse', 22, 'Sipërfaqe e Përbashkët',       'Common Areas',             'Aree Comuni',                   12),
('warehouse', 24, 'Tavan i Lartë (>5m)',          'High Ceiling (>5m)',       'Soffitto Alto (>5m)',           13),
('warehouse', 25, 'Xham i Dyfishtë / Termopan',   'Double Glazing',           'Doppi Vetri',                   14),
('warehouse', 27, 'Ashensor / Ngarkues',           'Elevator / Freight Lift',  'Ascensore / Montacarichi',      15),
('warehouse', 28, 'Sistem Alarmi / Kamera Sigurie','Alarm / Security Camera', 'Sistema di Allarme / Telecamere',16),
('warehouse', 29, 'Panele Diellore',               'Solar Panels',             'Pannelli Solari',               17),
('warehouse', 30, 'Derë Metalike / Sigurie',      'Security Door',            'Porta Blindata',                18),
('warehouse', 35, 'Internet / Fiber Optike',      'Internet / Fiber Optic',   'Internet / Fibra Ottica',       19),
('warehouse', 36, 'Ngarkues / Loading Dock',      'Loading Dock',             'Banchina di Carico',            20),
('warehouse', 37, 'Dysheme Betoni i Forcuar',     'Reinforced Concrete Floor','Pavimento in Cemento Armato',   21),
('warehouse', 38, 'Akses Kamionësh',              'Truck Access',             'Accesso Camion',                22),

-- ─────────────────────────────────────────────────────────────
-- TRUALL (land_plot)
-- ─────────────────────────────────────────────────────────────
('land_plot',  8, 'Licencë / Dokumentacion',       'License / Documentation',  'Licenza / Documentazione',       1),
('land_plot', 14, 'Pamje Panoramike',              'Panoramic View',           'Vista Panoramica',               2),
('land_plot', 15, 'Pamje nga Mali',                'Mountain View',            'Vista Montagna',                 3),
('land_plot', 20, 'Qiradhënie e Ligjshme',        'Legal Rental',             'Affitto Legale',                 4),
('land_plot', 29, 'Potencial për Panele Diellore', 'Solar Panel Potential',    'Potenziale Pannelli Solari',     5),
('land_plot', 33, 'Lidhje me Ujësjellës',         'Water Supply Connection',  'Allacciamento Acquedotto',       6),
('land_plot', 38, 'Akses Kamionësh',              'Truck Access',             'Accesso Camion',                 7),
('land_plot', 39, 'Akses Rrugor (Asfalt)',        'Road Access (Paved)',      'Accesso Stradale (Asfaltato)',   8),
('land_plot', 40, 'Lidhje me Rrjet Elektrik',     'Electricity Connection',   'Allacciamento Elettrico',        9),
('land_plot', 41, 'Lidhje me Kanalizim',          'Sewage Connection',        'Allacciamento Fognario',        10),
('land_plot', 43, 'Tokë e Rrafshët / Ndërtimore', 'Flat / Buildable Land',   'Terreno Piano / Edificabile',   11),

-- ─────────────────────────────────────────────────────────────
-- TOKË BUJQËSORE (land_agricultural)
-- ─────────────────────────────────────────────────────────────
('land_agricultural',  8, 'Licencë / Dokumentacion',   'License / Documentation',  'Licenza / Documentazione',     1),
('land_agricultural', 14, 'Pamje Panoramike',           'Panoramic View',           'Vista Panoramica',             2),
('land_agricultural', 15, 'Pamje nga Mali',             'Mountain View',            'Vista Montagna',               3),
('land_agricultural', 20, 'Qiradhënie e Ligjshme',     'Legal Rental',             'Affitto Legale',               4),
('land_agricultural', 29, 'Potencial për Panele Diellore','Solar Panel Potential',  'Potenziale Pannelli Solari',   5),
('land_agricultural', 33, 'Furnizim me Ujë',           'Water Supply',             'Fornitura Idrica',             6),
('land_agricultural', 39, 'Akses Rrugor (Asfalt)',     'Road Access (Paved)',      'Accesso Stradale (Asfaltato)', 7),
('land_agricultural', 40, 'Lidhje me Rrjet Elektrik',  'Electricity Connection',   'Allacciamento Elettrico',      8),
('land_agricultural', 43, 'Tokë e Rrafshët',           'Flat Land',                'Terreno Piano',                9),
('land_agricultural', 44, 'Sistem Ujitjeje',            'Irrigation System',        'Sistema di Irrigazione',      10)

ON CONFLICT (property_type, feature_id) DO UPDATE SET
    name          = EXCLUDED.name,
    name_en       = EXCLUDED.name_en,
    name_it       = EXCLUDED.name_it,
    display_order = EXCLUDED.display_order;
