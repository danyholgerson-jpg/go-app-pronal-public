package seo

import (
	"html/template"
	"strings"
	"unicode"
)

// SEO holds page-specific SEO metadata passed to every template.
type SEO struct {
	Title       string
	Description string
	Canonical   string
	OGImage     string
	OGType      string
	NoIndex     bool
}

// BuildSEO creates a default SEO struct for a page.
func BuildSEO(title, description, canonical, ogImage, ogType string, noIndex bool) SEO {
	if title == "" {
		title = "PronaAL"
	}
	if description == "" {
		description = "Gjej apartamente, vila dhe troje per shitje e me qira ne Tirane, Durres dhe gjithe Shqiperine."
	}
	if ogType == "" {
		ogType = "website"
	}
	if ogImage == "" {
		ogImage = "https://pronaal.com/static/og-default.jpg"
	}
	return SEO{
		Title:       truncateTitle(title),
		Description: truncateDesc(description),
		Canonical:   canonical,
		OGImage:     ogImage,
		OGType:      ogType,
		NoIndex:     noIndex,
	}
}

// Slug generates a URL-friendly slug from a string.
func Slug(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	prevHyphen := true
	for _, r := range strings.TrimSpace(strings.ToLower(s)) {
		switch r {
		case 'e':
			r = 'e'
		case 'c':
			r = 'c'
		case ' ':
			r = '-'
		}
		if r == '-' {
			if prevHyphen {
				continue
			}
			b.WriteRune(r)
			prevHyphen = true
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
			prevHyphen = false
		}
	}
	result := strings.Trim(b.String(), "-")
	if result == "" {
		return "property"
	}
	return result
}

func truncateTitle(s string) string {
	return truncateAtWord(s, 60)
}

func truncateDesc(s string) string {
	return truncateAtWord(s, 160)
}

func truncateAtWord(s string, max int) string {
	if len(s) <= max {
		return s
	}
	end := strings.LastIndex(s[:max], " ")
	if end < 1 {
		end = max - 3
	}
	return strings.TrimRight(s[:end], " ,.!;") + "..."
}

// StripHTML removes HTML tags from a string.
func StripHTML(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// TemplateFuncs returns template.FuncMap with SEO helpers.
func TemplateFuncs() template.FuncMap {
	return template.FuncMap{
		"slug":      Slug,
		"stripHTML": StripHTML,
		"truncate":  truncateAtWord,
	}
}

// GenerateSlugFromParts creates a slug from title + city + type.
func GenerateSlugFromParts(title, city, propType string) string {
	words := strings.Fields(title)
	slugWords := make([]string, 0, 6)
	for _, w := range words {
		if len(slugWords) >= 4 {
			break
		}
		cleaned := strings.Map(func(r rune) rune {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r):
				return r
			case r == '-' || r == ' ':
				return r
			default:
				return -1
			}
		}, w)
		if cleaned != "" {
			slugWords = append(slugWords, strings.ToLower(cleaned))
		}
	}
	if len(slugWords) == 0 {
		slugWords = append(slugWords, "property")
	}
	slugParts := slugWords
	if city != "" {
		slugParts = append(slugParts, strings.ToLower(city))
	}
	if propType != "" {
		slugParts = append(slugParts, strings.ToLower(propType))
	}
	return Slug(strings.Join(slugParts, " "))
}
