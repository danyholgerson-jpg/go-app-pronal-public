package handlers

import (
	"io"
	"log/slog"
	"net/http"
	"net/url"
)

type GeocodeHandler struct{}

// Geocode proxies requests to OpenStreetMap Nominatim API (like PHP location_search.php).
func (h *GeocodeHandler) Geocode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	reverse := r.URL.Query().Get("reverse")
	lat := r.URL.Query().Get("lat")
	lon := r.URL.Query().Get("lon")
	limit := r.URL.Query().Get("limit")
	if limit == "" {
		limit = "5"
	}

	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json")

	var apiURL string
	if reverse == "1" && lat != "" && lon != "" {
		apiURL = "https://nominatim.openstreetmap.org/reverse?format=json&lat=" + url.QueryEscape(lat) + "&lon=" + url.QueryEscape(lon) + "&zoom=18"
	} else if q != "" && len(q) >= 2 {
		apiURL = "https://nominatim.openstreetmap.org/search?format=json&q=" + url.QueryEscape(q) + "&limit=" + limit + "&addressdetails=1&countrycodes=al"
	} else {
		w.Write([]byte("[]"))
		return
	}

	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		slog.Error("geocode: request error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"` + TE(r, "networkError") + `"}`))
		return
	}
	req.Header.Set("User-Agent", "PronaAL-Property-Search/1.0")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		slog.Error("geocode: api error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"` + TE(r, "networkError") + `"}`))
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		slog.Error("geocode: read error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"` + TE(r, "networkError") + `"}`))
		return
	}

	w.Write(body)
}