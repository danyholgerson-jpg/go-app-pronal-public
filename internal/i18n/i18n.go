package i18n

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Data structure matches languages.json: [category][key][language] = text
type Data map[string]map[string]map[string]string

var translations Data

// Load reads and parses the languages.json file.
func Load(path string) error {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("i18n: cannot read %s: %w", path, err)
	}
	return json.Unmarshal(bytes, &translations)
}

// Get returns a translation for category.key in the specified language.
// Falls back: requested language → English → technical key.
func Get(category, key, lang string) string {
	if cat, ok := translations[category]; ok {
		if k, ok := cat[key]; ok {
			if val, ok := k[lang]; ok && val != "" {
				return val
			}
			// Fallback to English
			if val, ok := k["en"]; ok && val != "" {
				return val
			}
		}
	}
	return category + "." + key
}

// GetAllForLanguage returns a flattened map of [category][key] for JS.
func GetAllForLanguage(lang string) map[string]map[string]string {
	result := make(map[string]map[string]string)
	for cat, keys := range translations {
		result[cat] = make(map[string]string)
		for key, langs := range keys {
			if val, ok := langs[lang]; ok && val != "" {
				result[cat][key] = val
			} else if val, ok := langs["en"]; ok && val != "" {
				result[cat][key] = val
			}
		}
	}
	return result
}

// Supported returns all available language codes.
func Supported() []string {
	seen := map[string]bool{}
	for _, keys := range translations {
		for _, langs := range keys {
			for code := range langs {
				seen[code] = true
			}
		}
	}
	result := make([]string, 0, len(seen))
	for code := range seen {
		result = append(result, code)
	}
	return result
}

// Sprintf is a helper to format a translation with variadic args.
func Sprintf(category, key, lang string, args ...interface{}) string {
	tpl := Get(category, key, lang)
	if args == nil {
		return tpl
	}
	return fmt.Sprintf(tpl, args...)
}

// NormalizeLang maps variants to standard codes (al/sq→al, etc.)
func NormalizeLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "sq", "alb", "albanian", "shqip":
		return "al"
	case "it", "ita", "italian", "italiano":
		return "it"
	case "en", "eng", "english":
		return "en"
	default:
		return "en"
	}
}
