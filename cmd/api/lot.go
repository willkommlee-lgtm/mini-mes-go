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

// GenealogyReader lists the materials that went into a lot.
type GenealogyReader interface {
	LotGenealogy(ctx context.Context, lotID int64) ([]domain.GenealogyEntry, error)
}

// LotCreator starts new lots for existing work orders.
type LotCreator interface {
	GetWorkOrder(ctx context.Context, id int64) (domain.WorkOrder, error)
	CreateLot(ctx context.Context, workOrderID int64) (domain.Lot, error)
}

// lotHandler holds what the lot endpoints need.
type lotHandler struct {
	genealogy GenealogyReader
	lots      LotCreator
	logger    *slog.Logger
}

// handleGenealogy handles GET /lots/{id}/genealogy.
func (h *lotHandler) handleGenealogy(w http.ResponseWriter, r *http.Request) {
	// 1. Read the lot id from the URL
	lotID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "lot id must be a number"})
		return
	}

	// 2. Load the genealogy
	entries, err := h.genealogy.LotGenealogy(r.Context(), lotID)
	if err != nil {
		h.logger.Error("load genealogy failed", "lot_id", lotID, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	// 3. Answer
	writeJSON(w, http.StatusOK, entries)
}

// createLotRequest is the body of POST /lots.
type createLotRequest struct {
	WorkOrderID int64 `json:"work_order_id"`
}

// handleCreate handles POST /lots.
func (h *lotHandler) handleCreate(w http.ResponseWriter, r *http.Request) {
	// 1. Read the JSON body
	var req createLotRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	// 2. The work order must exist
	_, err := h.lots.GetWorkOrder(r.Context(), req.WorkOrderID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "work order not found"})
		return
	}
	if err != nil {
		h.logger.Error("get work order failed", "work_order_id", req.WorkOrderID, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	// 3. Create the lot
	lot, err := h.lots.CreateLot(r.Context(), req.WorkOrderID)
	if err != nil {
		h.logger.Error("create lot failed", "work_order_id", req.WorkOrderID, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	// 4. Answer with 201 Created and the new lot
	writeJSON(w, http.StatusCreated, lot)
}
