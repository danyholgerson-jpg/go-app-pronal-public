package handlers

import (
	"encoding/xml"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/seo"
)

// SitemapHandler serves robots.txt and sitemap.xml.
type SitemapHandler struct {
	ListingModel *models.ListingModel
	AgencyModel  *models.AgencyModel
	UserModel    *models.UserModel
	AppURL       string
}

type sitemapURL struct {
	Loc        string `xml:"loc"`
	LastMod    string `xml:"lastmod,omitempty"`
	ChangeFreq string `xml:"changefreq,omitempty"`
	Priority   string `xml:"priority,omitempty"`
}

type urlset struct {
	XMLName xml.Name    `xml:"urlset"`
	XMLNS   string      `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

const sitemapNS = "http://www.sitemaps.org/schemas/sitemap/0.9"

// RobotsTxt serves /robots.txt
func (h *SitemapHandler) RobotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	fmt.Fprint(w, `User-agent: *
Allow: /
Disallow: /api/
Disallow: /auth/
Disallow: /profile
Disallow: /posts
Disallow: /my-posts
Disallow: /new-post
Disallow: /edit-post/
Disallow: /balance
Disallow: /favorites
Disallow: /agency-members
Disallow: /agency-posts
Disallow: /agency-requests
Disallow: /create-agency
Disallow: /request-agency
Disallow: /sdad*
Disallow: /sudo*

Sitemap: `+h.AppURL+`/sitemap.xml
`)
}

// SitemapXML serves /sitemap.xml dynamically from DB.
func (h *SitemapHandler) SitemapXML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Cache-Control", "public, max-age=3600")

	var urls []sitemapURL

	// Static pages
	urls = append(urls, sitemapURL{
		Loc:        h.AppURL + "/",
		ChangeFreq: "daily",
		Priority:   "1.0",
	})

	// Active listings
	if h.ListingModel != nil {
		listings, _, err := h.ListingModel.Search(r.Context(), map[string][]string{}, 0, 45000)
		if err == nil {
			for _, l := range listings {
				slug := seo.GenerateSlugFromParts(l.Title, l.City, l.Type)
				urls = append(urls, sitemapURL{
					Loc:     h.AppURL + "/property/" + strconv.Itoa(l.ID) + "-" + slug,
					LastMod: l.UpdatedAt.Format("2006-01-02"),
				})
			}
		} else {
			slog.Error("sitemap: listing search error", "error", err)
		}
	}

	// Active agencies
	if h.AgencyModel != nil {
		agencies, err := h.AgencyModel.List(r.Context())
		if err == nil {
			for _, a := range agencies {
				slug := seo.Slug(a.Name)
				urls = append(urls, sitemapURL{
					Loc:     h.AppURL + "/agency/" + strconv.Itoa(a.ID) + "-" + slug,
					LastMod: a.UpdatedAt.Format("2006-01-02"),
				})
			}
		}
	}

	// Agents with active listings
	if h.UserModel != nil {
		rows, err := h.UserModel.DB.QueryContext(r.Context(),
			`SELECT DISTINCT u.id, u.first_name, u.last_name, u.updated_at
			 FROM users u
			 JOIN listings l ON l.responsable_id = u.id
			 WHERE l.active = true AND l.status = 'active'
			 AND u.active = true
			 ORDER BY u.id`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int
				var firstName, lastName string
				var updatedAt time.Time
				if err := rows.Scan(&id, &firstName, &lastName, &updatedAt); err != nil {
					continue
				}
				agentName := firstName + " " + lastName
				slug := seo.Slug(agentName)
				urls = append(urls, sitemapURL{
					Loc:     h.AppURL + "/agent/" + strconv.Itoa(id) + "-" + slug,
					LastMod: updatedAt.Format("2006-01-02"),
				})
			}
		}
	}

	us := urlset{
		XMLNS: sitemapNS,
		URLs:  urls,
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(us); err != nil {
		slog.Error("sitemap encode error", "error", err)
	}
}
