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
