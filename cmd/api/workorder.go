package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/willkommlee-lgtm/mini-mes-go/internal/domain"
	"github.com/willkommlee-lgtm/mini-mes-go/internal/store"
)

// WorkOrderStore creates and reads work orders.
type WorkOrderStore interface {
	CreateWorkOrder(ctx context.Context, wo domain.WorkOrder) (domain.WorkOrder, error)
	GetWorkOrder(ctx context.Context, id int64) (domain.WorkOrder, error)
}

// workOrderHandler holds what the work order endpoints need.
type workOrderHandler struct {
	workOrders WorkOrderStore
	logger     *slog.Logger
}

// createWorkOrderRequest is the body of POST /work-orders.
type createWorkOrderRequest struct {
	Product  string `json:"product"`
	RecipeID int64  `json:"recipe_id"`
	Quantity int    `json:"quantity"`
}

// handleCreate handles POST /work-orders.
func (h *workOrderHandler) handleCreate(w http.ResponseWriter, r *http.Request) {
	// 1. Read the JSON body
	var req createWorkOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	// 2. Check the input before touching the database
	if req.Product == "" || req.RecipeID <= 0 || req.Quantity <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "product, recipe_id and quantity (> 0) are required"})
		return
	}

	// 3. Save it
	wo, err := h.workOrders.CreateWorkOrder(r.Context(), domain.WorkOrder{
		Product:  req.Product,
		RecipeID: req.RecipeID,
		Quantity: req.Quantity,
	})
	if err != nil {
		h.logger.Error("create work order failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	// 4. Answer with 201 Created and the new work order
	writeJSON(w, http.StatusCreated, wo)
}

// handleGet handles GET /work-orders/{id}.
func (h *workOrderHandler) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "work order id must be a number"})
		return
	}

	wo, err := h.workOrders.GetWorkOrder(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "work order not found"})
		return
	}
	if err != nil {
		h.logger.Error("get work order failed", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusOK, wo)
}
