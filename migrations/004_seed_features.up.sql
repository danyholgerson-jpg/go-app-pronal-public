-- Seed the features table with standard Albanian property features
-- These are the 25 features present on colleague 1's database.
-- Run on IONOS: psql -h localhost -U pronal -d pronal -f migrations/004_seed_features.up.sql

INSERT INTO features (id, name, name_en, name_it, icon) VALUES
(1,  'Ajër i Kondicionuar',   'Air Conditioning',  'Aria Condizionata', 'thermometer-sun'),
(2,  'Ballkon',               'Balcony',           'Balcone',           'balcony'),
(3,  'Dysheme Druri',         'Wood Floor',        'Pavimento in Legno','hard-drive'),
(4,  'Informatë për Qiramarrësit', 'Tenant Info',   'Info Inquilini',    'users'),
(5,  'Kabinet',               'Cabinets',          'Armadi',            'archive'),
(6,  'Klima',                 'Climate Control',   'Climatizzazione',   'thermometer'),
(7,  'Kondominium',           'Condominium',       'Condominio',        'building'),
(8,  'Licencë',               'License',           'Licenza',           'file-text'),
(9,  'Më parë i Banuar',      'Previously Lived',  'Precedentemente Abitato', 'home'),
(10, 'Mbrojtës i Tensionit',  'Surge Protector',   'Protezione da Sovratensione', 'zap'),
(11, 'Ngrohje Qendrore',      'Central Heating',   'Riscaldamento Centralizzato', 'thermometer'),
(12, 'Ngrohje Vetjake',       'Own Heating',       'Riscaldamento Autonomo', 'flame'),
(13, 'Oxhak',                 'Fireplace',         'Camino',            'flame'),
(14, 'Pamje',                 'View',              'Vista',             'eye'),
(15, 'Pamje nga Mali',        'Mountain View',     'Vista Montagna',    'mountain'),
(16, 'Parkim',                'Parking',           'Parcheggio',        'parking'),
(17, 'Parkim Nëntokësor',     'Underground Parking','Parcheggio Interrato', 'parking'),
(18, 'Pishinë',               'Swimming Pool',     'Piscina',           'pool'),
(19, 'Qasje për Personat me Aftësi të Kufizuara', 'Disabled Access', 'Accesso Disabili', 'accessibility'),
(20, 'Qiradhënie e Ligjshme', 'Legal Rent',        'Affitto Legale',    'file-text'),
(21, 'Shtëpi e Re',           'New House',         'Casa Nuova',        'home'),
(22, 'Sipërfaqe e Përbashkët','Shared Surface',    'Superficie Condivisa','layers'),
(23, 'Tarracë',               'Terrace',           'Terrazza',          'sun'),
(24, 'Tavan i Lartë',         'High Ceiling',      'Soffitto Alto',     'chevron-up'),
(25, 'Xham i Dyfishtë',       'Double Glazing',    'Doppi Vetri',       'wind')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    name_en = EXCLUDED.name_en,
    name_it = EXCLUDED.name_it,
    icon = EXCLUDED.icon;

-- Reset the sequence to max id
SELECT setval('features_id_seq', COALESCE((SELECT MAX(id) FROM features), 25), true);
