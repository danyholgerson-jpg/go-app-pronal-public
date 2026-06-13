# PronaAL — DB Migration & Fetch Strategy: Property Type Features

## Prompt for the AI Agent Developing the App

---

## Context: How the Current System Works

Before making any changes, understand exactly how features work today:

### Storage
- The `features` table stores all 25 features globally (id, name, name_en, name_it, icon).
- `listings.feature_ids` is a `TEXT` column storing a **JSON array of integers**,
  e.g. `[1, 3, 11, 16]`. It is **not** a foreign key array — it is a raw JSON string.

### Write path (create/edit post)
1. `create_post.go`: collects `feature_ids[]` form values, converts to `[]int`,
   calls `json.Marshal(ids)` → stores as string `"[1,3,11]"` in `listings.feature_ids`.

### Read path (property detail page)
1. `listings.go` → `PropertyDetail` handler:
   - Reads `listing.FeatureIDs` (a `*string` like `"[1,3,11]"`)
   - Calls `json.Unmarshal` to get `[]int`
   - Calls `h.ListingModel.GetFeaturesByIDs(ctx, idList)` → returns `[]models.Feature{ID, Name}`
   - Passes `Features []models.Feature` to the template
2. Template (`property_detail.html`) iterates `{{range .Features}}` and renders `{{.Name}}`
   — currently always shows Albanian name regardless of user language.

### Read path (create/edit form)
1. Handler calls `h.loadFeatures(ctx)` → `ListingModel.GetFeatures(ctx)`
   → `SELECT id, name FROM features ORDER BY name` → returns all 25 features
2. Template (`new_post.html`) renders all features as toggleable chips regardless of property type.

### Current problems
1. **All 25 features shown to all property types** — "Pishinë" appears when creating a Magazinë.
2. **Feature names always Albanian** — `GetFeaturesByIDs` only selects `name`, ignores `name_en`/`name_it`.
3. **`Feature` struct only has `{ID, Name}`** — no room for multilingual names.

---

## The Change: New Table `property_type_features`

### What this table does
Maps which features are valid for each property type, with the Albanian, English,
and Italian feature names stored together for easy retrieval in a single query.

### Migration file to create and run

```sql
-- Migration: 009_property_type_features.up.sql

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

CREATE INDEX idx_ptf_property_type ON property_type_features (property_type);
CREATE INDEX idx_ptf_feature_id    ON property_type_features (feature_id);
```

### Seed data — INSERT all rows

```sql
-- Migration: 009_property_type_features.up.sql (continued — seed)
-- Run after creating the table above.
-- Columns: property_type, feature_id, name, name_en, name_it, display_order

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
```

---

## Go Code Changes Required

### 1. Update `Feature` struct in `internal/models/listing.go`

```go
// BEFORE
type Feature struct {
    ID   int
    Name string
}

// AFTER — add multilingual fields
type Feature struct {
    ID     int
    Name   string // Albanian (always populated)
    NameEN string // English
    NameIT string // Italian
}

// Add a helper to get the name for a given language code
func (f Feature) NameForLang(lang string) string {
    switch lang {
    case "en":
        if f.NameEN != "" {
            return f.NameEN
        }
    case "it":
        if f.NameIT != "" {
            return f.NameIT
        }
    }
    return f.Name // default Albanian
}
```

### 2. New method: `GetFeaturesForPropertyType`

Add this to `internal/models/listing.go`. This is the primary method for the
**create/edit post form** — returns only features valid for the selected property type.

```go
// GetFeaturesForPropertyType returns features valid for a given property type,
// ordered by display_order. Used to populate the create/edit post feature grid.
func (m *ListingModel) GetFeaturesForPropertyType(ctx context.Context, propertyType string) ([]Feature, error) {
    rows, err := m.DB.QueryContext(ctx, `
        SELECT feature_id, name, name_en, name_it
        FROM property_type_features
        WHERE property_type = $1
        ORDER BY display_order ASC, feature_id ASC
    `, propertyType)
    if err != nil {
        return nil, fmt.Errorf("get features for property type %q: %w", propertyType, err)
    }
    defer rows.Close()

    var features []Feature
    for rows.Next() {
        var f Feature
        if err := rows.Scan(&f.ID, &f.Name, &f.NameEN, &f.NameIT); err != nil {
            return nil, fmt.Errorf("scan feature: %w", err)
        }
        features = append(features, f)
    }
    if err = rows.Err(); err != nil {
        return nil, fmt.Errorf("features rows: %w", err)
    }
    if features == nil {
        features = []Feature{}
    }
    return features, nil
}
```

### 3. Update `GetFeaturesByIDs` to use `property_type_features`

Used in the **property detail page** — fetch feature names in all three languages
for the listing's stored feature_ids, filtered to the listing's property type.

```go
// GetFeaturesByIDsAndType returns features matching the given IDs for a property type,
// with multilingual names. Used on the property detail page.
func (m *ListingModel) GetFeaturesByIDsAndType(
    ctx context.Context,
    ids []int,
    propertyType string,
) ([]Feature, error) {
    if len(ids) == 0 {
        return []Feature{}, nil
    }

    placeholders := make([]string, len(ids))
    args := make([]interface{}, len(ids)+1)
    args[0] = propertyType
    for i, id := range ids {
        placeholders[i] = fmt.Sprintf("$%d", i+2)
        args[i+1] = id
    }

    query := fmt.Sprintf(`
        SELECT feature_id, name, name_en, name_it
        FROM property_type_features
        WHERE property_type = $1
          AND feature_id IN (%s)
        ORDER BY display_order ASC
    `, strings.Join(placeholders, ","))

    rows, err := m.DB.QueryContext(ctx, query, args...)
    if err != nil {
        return nil, fmt.Errorf("get features by ids and type: %w", err)
    }
    defer rows.Close()

    var features []Feature
    for rows.Next() {
        var f Feature
        if err := rows.Scan(&f.ID, &f.Name, &f.NameEN, &f.NameIT); err != nil {
            return nil, fmt.Errorf("scan feature: %w", err)
        }
        features = append(features, f)
    }
    if err = rows.Err(); err != nil {
        return nil, fmt.Errorf("features rows: %w", err)
    }
    if features == nil {
        features = []Feature{}
    }
    return features, nil
}
```

> **Keep the old `GetFeaturesByIDs` and `GetFeatures` methods** — they are used in
> other places and removing them may break existing functionality. Add the new methods
> alongside them.

### 4. Update `PropertyDetail` handler in `internal/handlers/listings.go`

```go
// BEFORE
feats, fErr := h.ListingModel.GetFeaturesByIDs(r.Context(), idList)
if fErr == nil {
    features = feats
}

// AFTER — pass property type and use new method
feats, fErr := h.ListingModel.GetFeaturesByIDsAndType(
    r.Context(),
    idList,
    listing.Type, // e.g. "apartment", "house", etc.
)
if fErr == nil {
    features = feats
}
```

### 5. Update `loadFeatures` in `internal/handlers/create_post.go`

The current `loadFeatures()` returns all 25 features regardless of property type.
Change it to accept the property type and use the new method.

```go
// BEFORE
func (h *DashboardHandler) loadFeatures(ctx context.Context) []models.Feature {
    features, err := h.ListingModel.GetFeatures(ctx)
    if err != nil {
        slog.Error("dashboard: load features error", "error", err)
        return []models.Feature{}
    }
    return features
}

// AFTER
func (h *DashboardHandler) loadFeaturesForType(ctx context.Context, propertyType string) []models.Feature {
    if propertyType == "" {
        propertyType = "apartment" // safe default
    }
    features, err := h.ListingModel.GetFeaturesForPropertyType(ctx, propertyType)
    if err != nil {
        slog.Error("dashboard: load features for type error", "property_type", propertyType, "error", err)
        return []models.Feature{}
    }
    return features
}
```

In the handler that renders the create/edit post page, change the call from:
```go
"Features": h.loadFeatures(r.Context()),
```
to:
```go
"Features": h.loadFeaturesForType(r.Context(), propType),
// where propType comes from r.FormValue("type") or listing.Type for edit
```

### 6. Update the property detail template to use the correct language name

In `internal/templates/pages/property_detail.html`, the feature is currently rendered as:
```html
{{range .Features}}<span class="feature-chip">...{{.Name}}</span>{{end}}
```

Add a template helper or update the template to use lang-aware name:
```html
{{range .Features}}
<span class="feature-chip">
    <svg ...></svg>
    {{if eq $.Lang "en"}}{{.NameEN}}{{else if eq $.Lang "it"}}{{.NameIT}}{{else}}{{.Name}}{{end}}
</span>
{{end}}
```

Or preferably, pre-resolve the name in Go before sending to template:
```go
// In PropertyDetail handler, after fetching features:
lang := middleware.GetLang(r)
for i := range features {
    features[i].Name = features[i].NameForLang(lang)
}
// Now template just uses {{.Name}} — no logic in template
```

---

## Recommended Fetch Strategy: Which Option to Use Where

### Option A — Dynamic JS fetch (RECOMMENDED for create/edit form)

When the user changes the property type dropdown, fetch the relevant features
via a new API endpoint and update the feature grid without a page reload.

**New API endpoint** to add in `cmd/web/main.go` router:
```
GET /api/features?type=apartment
```

**Handler** (add to `create_post.go` or a new `api_handler.go`):
```go
func (h *DashboardHandler) GetFeaturesForType(w http.ResponseWriter, r *http.Request) {
    propType := r.URL.Query().Get("type")
    allowed := map[string]bool{
        "apartment": true, "house": true, "villa": true,
        "office": true, "warehouse": true,
        "land_plot": true, "land_agricultural": true,
    }
    if !allowed[propType] {
        propType = "apartment"
    }
    features, err := h.ListingModel.GetFeaturesForPropertyType(r.Context(), propType)
    if err != nil {
        w.WriteHeader(http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(features)
}
```

**JS in `new_post.html`** — add to the `onchange` of the type dropdown:
```javascript
function cpUpdateFeaturesForType(type) {
    fetch('/api/features?type=' + encodeURIComponent(type))
        .then(r => r.json())
        .then(features => {
            var grid = document.querySelector('.cp-char-grid');
            // clear existing chips
            grid.innerHTML = '';
            features.forEach(function(f) {
                var div = document.createElement('div');
                div.className = 'cp-char';
                div.setAttribute('data-fid', f.ID);
                div.onclick = function() { cpToggleChar(this); };
                div.innerHTML = '<svg ...></svg>' + f.Name +
                    '<span class="cp-char-check"><svg ...></svg></span>';
                grid.appendChild(div);
            });
            cpUpdateSummary();
        });
}

// Wire to the type dropdown:
document.getElementById('cp-type').addEventListener('change', function() {
    cpUpdateFeaturesForType(this.value);
    cpUpdateSummary();
});
```

### Option B — Server-side pre-load (simpler, good for edit page)

Pass the property type from the URL/form to `loadFeaturesForType` at page load.
The feature grid is populated on the server and rendered in HTML.
No AJAX needed. Best for the edit form where property type is already known.

---

---

## Build Plan — Step by Step

---

### Overview

This build adds a new `property_type_features` table that maps which features are valid for each property type (apartment, house, villa, office, warehouse, land_plot, land_agricultural), with multilingual names (sq/en/it). The create/edit post form will only show relevant features, and the property detail page will display feature names in the user's selected language.

---

### Step 1: Migration file — Create `property_type_features` table + seed data

**File:** `migrations/009_property_type_features.up.sql`

- Create the table with `property_type`, `feature_id` (FK to `features.id`), `name`, `name_en`, `name_it`, `display_order`
- Add unique constraint on `(property_type, feature_id)`
- Insert all seed data (~180 rows across 7 property types)
- Use `ON CONFLICT DO UPDATE` for idempotent re-runs

### Step 2: Update `Feature` struct in `internal/models/listing.go`

- Add `NameEN string` and `NameIT string` fields
- Add `NameForLang(lang string) string` helper method

### Step 3: New DB query methods in `internal/models/listing.go`

- `GetFeaturesForPropertyType(ctx, propertyType)` — for create/edit form
- `GetFeaturesByIDsAndType(ctx, ids, propertyType)` — for property detail page
- Keep existing `GetFeatures()` and `GetFeaturesByIDs()` methods unchanged

### Step 4: Update `internal/handlers/listings.go` — PropertyDetail handler

- Change `GetFeaturesByIDs` call to `GetFeaturesByIDsAndType(ctx, idList, listing.Type)`
- Pre-resolve feature names to user's language using `NameForLang()`

### Step 5: Update `internal/handlers/create_post.go` — loadFeatures

- Rename `loadFeatures()` → `loadFeaturesForType(ctx, propertyType)`
- Accept property type parameter, use `GetFeaturesForPropertyType`
- Default to `"apartment"` if empty
- Update all callers to pass the property type

### Step 6: New API endpoint `GET /api/features?type=apartment`

- Add handler `GetFeaturesForType` in `create_post.go` (or new handler file)
- Validate property type against allowed values
- Return JSON array of features for that type
- Register route `GET /api/features` in `cmd/web/main.go`

### Step 7: Update `internal/templates/pages/new_post.html` — dynamic feature grid

- Add JS function `cpUpdateFeaturesForType(type)` that fetches from `/api/features?type=...`
- Wire to the property type dropdown's `onchange` event
- Rebuild feature chip grid on type change without page reload
- On initial page load, render features for the selected/default property type

### Step 8: Run migration, build, test

- Run `009_property_type_features.up.sql` against the database
- `go build -o web ./cmd/web/` — verify no compilation errors
- Restart server and verify:
  - Creating a post shows only relevant features by type
  - Switching type updates the feature grid dynamically
  - Property detail page shows feature names in correct language
  - All existing functionality still works

---

### Files Modified

| File | What |
|------|------|
| `migrations/009_property_type_features.up.sql` | **NEW** — table + seed data |
| `internal/models/listing.go` | Feature struct + 2 new query methods |
| `internal/handlers/listings.go` | Update PropertyDetail to use type-aware fetch |
| `internal/handlers/create_post.go` | loadFeaturesForType + GetFeaturesForType API handler |
| `internal/templates/pages/new_post.html` | JS for dynamic feature grid on type change |
| `cmd/web/main.go` | Register `GET /api/features` route |

### What NOT to Change

- Do **not** remove the `features` table or any existing data in it.
- Do **not** change `listings.feature_ids` column — it still stores `[1,3,11]` JSON arrays.
- Do **not** remove `GetFeatures()` or `GetFeaturesByIDs()` — they may be used elsewhere.
- The `features` table is still the source of truth for feature metadata;
  `property_type_features` is the **mapping layer** on top of it.
