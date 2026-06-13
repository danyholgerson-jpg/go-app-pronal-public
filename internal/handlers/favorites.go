package handlers

import (
	"encoding/json"
	"log/slog"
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
		json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "pleaseLogin")})
		return
	}

	listingIDStr := r.FormValue("listing_id")
	listingID, err := strconv.Atoi(listingIDStr)
	if err != nil || listingID <= 0 {
		json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "invalidId")})
		return
	}

	isFav, err := h.FavoriteModel.IsFavorited(r.Context(), userID, listingID)
	if err != nil {
		slog.Error("toggle favorite: check error", "error", err)
		json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "internalError")})
		return
	}

	if isFav {
		if err := h.FavoriteModel.Remove(r.Context(), userID, listingID); err != nil {
			slog.Error("toggle favorite: remove error", "error", err)
			json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "failedToDelete")})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"favorited": false})
	} else {
		if err := h.FavoriteModel.Add(r.Context(), userID, listingID); err != nil {
			slog.Error("toggle favorite: add error", "error", err)
			json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "genericError")})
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

	ids, err := h.FavoriteModel.GetIDs(r.Context(), userID)
	if err != nil {
		slog.Error("list favorites", "error", err)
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

	listings, err := h.FavoriteModel.GetByUser(r.Context(), userID)
	if err != nil {
		slog.Error("list favorite listings", "error", err)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "internalError")})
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