package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/sandbox/backend/internal/models"
)

var errNotFound = errors.New("not found")

// Store is the data the handlers read and write. Every creative call runs inside one
// organization; the database's row-level security enforces it.
type Store interface {
	OrgLookup
	ListCreatives(ctx context.Context, orgID string) ([]models.Creative, error)
	CreateCreative(ctx context.Context, orgID, name string, testUser bool) (models.Creative, error)
	GetCreative(ctx context.Context, orgID, id string) (models.Creative, error)
}

// PGStore is the Postgres store. It connects as the application role, which row-level
// security applies to, and sets app.organization_id for each transaction only.
type PGStore struct {
	Pool *pgxpool.Pool
}

func (s *PGStore) OrgIDByExternalID(ctx context.Context, externalOrgID string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx,
		`SELECT id::text FROM organizations WHERE external_org_id = $1`, externalOrgID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNotFound
	}
	return id, err
}

const creativeColumns = `id::text, name, status, tag, error, created_at, tagged_at`

func (s *PGStore) ListCreatives(ctx context.Context, orgID string) ([]models.Creative, error) {
	var out []models.Creative
	err := s.inOrg(ctx, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT `+creativeColumns+` FROM creatives ORDER BY created_at DESC, id LIMIT 200`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, scanCreative)
		return err
	})
	return out, err
}

func (s *PGStore) CreateCreative(ctx context.Context, orgID, name string, testUser bool) (models.Creative, error) {
	var c models.Creative
	err := s.inOrg(ctx, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`INSERT INTO creatives (organization_id, name, is_test_user) VALUES ($1::uuid, $2, $3)
			 RETURNING `+creativeColumns, orgID, name, testUser)
		if err != nil {
			return err
		}
		c, err = pgx.CollectExactlyOneRow(rows, scanCreative)
		return err
	})
	return c, err
}

func (s *PGStore) GetCreative(ctx context.Context, orgID, id string) (models.Creative, error) {
	var c models.Creative
	err := s.inOrg(ctx, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+creativeColumns+` FROM creatives WHERE id = $1::uuid`, id)
		if err != nil {
			return err
		}
		c, err = pgx.CollectExactlyOneRow(rows, scanCreative)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, errNotFound
	}
	return c, err
}

// inOrg runs fn in a transaction whose app.organization_id is orgID. The setting is
// transaction-local, so a pooled connection never carries one request's organization into
// the next.
func (s *PGStore) inOrg(ctx context.Context, orgID string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.organization_id', $1, true)`, orgID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func scanCreative(row pgx.CollectableRow) (models.Creative, error) {
	var (
		id, name, status string
		tag, errText     *string
		createdAt        time.Time
		taggedAt         *time.Time
	)
	if err := row.Scan(&id, &name, &status, &tag, &errText, &createdAt, &taggedAt); err != nil {
		return models.Creative{}, err
	}
	c := models.NewCreative(id, name, status, createdAt.UTC())
	c.Tag = tag
	c.Error = errText
	// NULL until the worker tags the creative, and for one it tagged before tagged_at existed.
	if taggedAt != nil {
		c.SetTaggedAt(taggedAt.UTC())
	}
	return *c, nil
}
