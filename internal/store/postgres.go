// Package store reads and writes MES data in PostgreSQL.
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/willkommlee-lgtm/mini-mes-go/internal/domain"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// Postgres is the PostgreSQL-backed store.
type Postgres struct {
	db *pgxpool.Pool
}

// NewPostgres creates a store that uses the given connection pool.
func NewPostgres(db *pgxpool.Pool) *Postgres {
	return &Postgres{db: db}
}

// FindMaterial looks up a material by its barcode.
func (p *Postgres) FindMaterial(ctx context.Context, barcode string) (domain.Material, error) {
	var m domain.Material
	err := p.db.QueryRow(ctx,
		"SELECT barcode, code, name FROM materials WHERE barcode = $1",
		barcode,
	).Scan(&m.Barcode, &m.Code, &m.Name)

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Material{}, ErrNotFound
	}
	if err != nil {
		return domain.Material{}, err
	}
	return m, nil
}

// FindRecipeForLot returns the recipe of the work order that a lot belongs to.
func (p *Postgres) FindRecipeForLot(ctx context.Context, lotID int64) (domain.Recipe, error) {
	rows, err := p.db.Query(ctx, `
		SELECT r.id, r.name, rm.material_code
		FROM lots l
		JOIN work_orders wo      ON wo.id = l.work_order_id
		JOIN recipes r           ON r.id = wo.recipe_id
		JOIN recipe_materials rm ON rm.recipe_id = r.id
		WHERE l.id = $1`,
		lotID,
	)
	if err != nil {
		return domain.Recipe{}, err
	}
	defer rows.Close()

	var recipe domain.Recipe
	for rows.Next() {
		var code string
		if err := rows.Scan(&recipe.ID, &recipe.Name, &code); err != nil {
			return domain.Recipe{}, err
		}

		recipe.MaterialCodes = append(recipe.MaterialCodes, code)
	}
	if err := rows.Err(); err != nil {
		return domain.Recipe{}, err
	}

	if len(recipe.MaterialCodes) == 0 {
		return domain.Recipe{}, ErrNotFound
	}
	return recipe, nil
}

// SaveScan records a scan and the decision that was made.
// It returns the event with the id and time the database assigned.
func (p *Postgres) SaveScan(ctx context.Context, e domain.ScanEvent) (domain.ScanEvent, error) {
	err := p.db.QueryRow(ctx,
		"INSERT INTO scan_events (lot_id, barcode, result, reason) VALUES ($1, $2, $3, $4) RETURNING id, scanned_at",
		e.LotID, e.Barcode, string(e.Result), e.Reason,
	).Scan(&e.ID, &e.ScannedAt)
	return e, err
}

// LotGenealogy lists the materials that were allowed into a lot, oldest first.
func (p *Postgres) LotGenealogy(ctx context.Context, lotID int64) ([]domain.GenealogyEntry, error) {
	rows, err := p.db.Query(ctx, `
		SELECT s.barcode, m.code, m.name, s.scanned_at
		FROM scan_events s
		JOIN materials m ON s.barcode = m.barcode
		WHERE s.lot_id = $1 AND s.result = 'ALLOW'
		ORDER BY s.scanned_at
	`, lotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := []domain.GenealogyEntry{}
	for rows.Next() {
		var e domain.GenealogyEntry
		if err := rows.Scan(&e.Barcode, &e.MaterialCode, &e.MaterialName, &e.ScannedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// RecordUsage counts one allowed material for a lot.
// It is idempotent: if the same scan event arrives again, nothing changes.
// It returns false when the event was already processed.
func (p *Postgres) RecordUsage(ctx context.Context, e domain.ScanEvent) (bool, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) // does nothing after a successful Commit

	// 1. Remember this scan id. If it is already there, this is a duplicate.
	tag, err := tx.Exec(ctx,
		"INSERT INTO processed_scans (scan_id) VALUES ($1) ON CONFLICT DO NOTHING",
		e.ID,
	)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil // duplicate: already counted
	}

	// 2. Add 1 to the usage of this material in this lot.
	_, err = tx.Exec(ctx, `
		INSERT INTO material_usage (lot_id, material_code, scan_count)
		SELECT $1, code, 1 FROM materials WHERE barcode = $2
		ON CONFLICT (lot_id, material_code)
		DO UPDATE SET scan_count = material_usage.scan_count + 1`,
		e.LotID, e.Barcode,
	)
	if err != nil {
		return false, err
	}

	// 3. Both changes are saved together, or not at all.
	return true, tx.Commit(ctx)
}

// CreateWorkOrder inserts a new work order and returns it with the
// id, status and creation time the database assigned.
func (p *Postgres) CreateWorkOrder(ctx context.Context, wo domain.WorkOrder) (domain.WorkOrder, error) {
	err := p.db.QueryRow(ctx,
		"INSERT INTO work_orders (product, recipe_id, quantity) VALUES ($1, $2, $3) RETURNING id, status, created_at",
		wo.Product, wo.RecipeID, wo.Quantity,
	).Scan(&wo.ID, &wo.Status, &wo.CreatedAt)
	return wo, err
}

// GetWorkOrder returns one work order by id.
func (p *Postgres) GetWorkOrder(ctx context.Context, id int64) (domain.WorkOrder, error) {
	var wo domain.WorkOrder
	err := p.db.QueryRow(ctx,
		"SELECT id, product, recipe_id, quantity, status, created_at FROM work_orders WHERE id = $1",
		id,
	).Scan(&wo.ID, &wo.Product, &wo.RecipeID, &wo.Quantity, &wo.Status, &wo.CreatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorkOrder{}, ErrNotFound
	}
	if err != nil {
		return domain.WorkOrder{}, err
	}
	return wo, nil
}

// CreateLot starts a new production lot for a work order.
func (p *Postgres) CreateLot(ctx context.Context, workOrderID int64) (domain.Lot, error) {
	lot := domain.Lot{WorkOrderID: workOrderID}
	err := p.db.QueryRow(ctx,
		"INSERT INTO lots (work_order_id) VALUES ($1) RETURNING id, created_at",
		workOrderID,
	).Scan(&lot.ID, &lot.CreatedAt)
	return lot, err
}
