package handlers

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

// FavoritesHandler handles favorite listing operations.
type FavoritesHandler struct {
	FavoriteModel *models.FavoriteModel
}

// ToggleFavorite adds or removes a favorite listing for the logged-in user.
func (h *FavoritesHandler) ToggleFavorite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	userID := middleware.GetUserID(r)
	if userID == 0 {
		json.NewEncoder(w).Encode(map[string]string{"error": "Duhet të jeni të kyçur"})
		return
	}

	listingIDStr := r.FormValue("listing_id")
	listingID, err := strconv.Atoi(listingIDStr)
	if err != nil || listingID <= 0 {
		json.NewEncoder(w).Encode(map[string]string{"error": "ID e pavlefshme"})
		return
	}

	isFav, err := h.FavoriteModel.IsFavorited(userID, listingID)
	if err != nil {
		log.Printf("toggle favorite: check error: %v", err)
		json.NewEncoder(w).Encode(map[string]string{"error": "Gabim i brendshëm"})
		return
	}

	if isFav {
		if err := h.FavoriteModel.Remove(userID, listingID); err != nil {
			log.Printf("toggle favorite: remove error: %v", err)
			json.NewEncoder(w).Encode(map[string]string{"error": "Gabim gjatë heqjes"})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"favorited": false})
	} else {
		if err := h.FavoriteModel.Add(userID, listingID); err != nil {
			log.Printf("toggle favorite: add error: %v", err)
			json.NewEncoder(w).Encode(map[string]string{"error": "Gabim gjatë shtimit"})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"favorited": true})
	}
}

// ListFavoriteIDs returns all favorited listing IDs for the logged-in user.
func (h *FavoritesHandler) ListFavoriteIDs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	userID := middleware.GetUserID(r)
	if userID == 0 {
		json.NewEncoder(w).Encode(map[string]interface{}{"ids": []int{}})
		return
	}

	ids, err := h.FavoriteModel.GetIDs(userID)
	if err != nil {
		log.Printf("list favorites: %v", err)
		json.NewEncoder(w).Encode(map[string]interface{}{"ids": []int{}})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{"ids": ids})
}

// ListFavoriteListings returns full listing data for all favorites.
func (h *FavoritesHandler) ListFavoriteListings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	userID := middleware.GetUserID(r)
	if userID == 0 {
		json.NewEncoder(w).Encode(map[string]interface{}{"listings": []models.Listing{}, "total": 0})
		return
	}

	listings, err := h.FavoriteModel.GetByUser(userID)
	if err != nil {
		log.Printf("list favorite listings: %v", err)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Gabim i brendshëm"})
		return
	}

	if listings == nil {
		listings = []models.Listing{}
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"listings": listings,
		"total":    len(listings),
	})
}
