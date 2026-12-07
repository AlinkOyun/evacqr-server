// Package repositories инкапсулирует SQL-запросы к PostgreSQL.
package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"qrevac/internal/models"
)

var (
	ErrNotFound   = errors.New("не найдено")
	ErrDuplicate  = errors.New("нарушена уникальность")
	ErrReferenced = errors.New("есть связанные записи")
)

type Repo struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23505":
			return fmt.Errorf("%w (%s)", ErrDuplicate, pe.ConstraintName)
		case "23503":
			return fmt.Errorf("%w (%s)", ErrReferenced, pe.ConstraintName)
		}
	}
	return err
}

type scanner interface{ Scan(dest ...any) error }

// ---------- здания ----------

const buildingCols = `id, name, address, description, created_at`

func scanBuilding(s scanner) (models.Building, error) {
	var b models.Building
	err := s.Scan(&b.ID, &b.Name, &b.Address, &b.Description, &b.CreatedAt)
	return b, err
}

func (r *Repo) ListBuildings(ctx context.Context) ([]models.Building, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+buildingCols+` FROM buildings ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Building{}
	for rows.Next() {
		b, err := scanBuilding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *Repo) GetBuilding(ctx context.Context, id int64) (models.Building, error) {
	b, err := scanBuilding(r.pool.QueryRow(ctx, `SELECT `+buildingCols+` FROM buildings WHERE id = $1`, id))
	return b, mapErr(err)
}

func (r *Repo) CreateBuilding(ctx context.Context, name, address, description string) (models.Building, error) {
	b, err := scanBuilding(r.pool.QueryRow(ctx,
		`INSERT INTO buildings (name, address, description) VALUES ($1, $2, $3) RETURNING `+buildingCols,
		name, address, description))
	return b, mapErr(err)
}

func (r *Repo) UpdateBuilding(ctx context.Context, id int64, name, address, description string) (models.Building, error) {
	b, err := scanBuilding(r.pool.QueryRow(ctx,
		`UPDATE buildings SET name = $2, address = $3, description = $4 WHERE id = $1 RETURNING `+buildingCols,
		id, name, address, description))
	return b, mapErr(err)
}

// DeleteBuilding вернёт ErrReferenced, если у здания есть этажи.
func (r *Repo) DeleteBuilding(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM buildings WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- этажи ----------

const floorCols = `f.id, f.building_id, f.number, f.name, f.plan_width, f.plan_height,
	(p.id IS NOT NULL), COALESCE(p.version, 0), p.uploaded_at, f.created_at`
const floorFrom = ` FROM floors f LEFT JOIN floor_plans p ON p.floor_id = f.id`

func scanFloor(s scanner) (models.Floor, error) {
	var f models.Floor
	err := s.Scan(&f.ID, &f.BuildingID, &f.Number, &f.Name, &f.PlanWidth, &f.PlanHeight,
		&f.HasPlan, &f.PlanVersion, &f.PlanUpdatedAt, &f.CreatedAt)
	return f, err
}

func (r *Repo) ListFloors(ctx context.Context, buildingID int64) ([]models.Floor, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+floorCols+floorFrom+` WHERE f.building_id = $1 ORDER BY f.number, f.id`, buildingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Floor{}
	for rows.Next() {
		f, err := scanFloor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *Repo) GetFloor(ctx context.Context, id int64) (models.Floor, error) {
	f, err := scanFloor(r.pool.QueryRow(ctx, `SELECT `+floorCols+floorFrom+` WHERE f.id = $1`, id))
	return f, mapErr(err)
}

func (r *Repo) CreateFloor(ctx context.Context, buildingID int64, number int, name string, w, h float64) (models.Floor, error) {
	var id int64
	err := r.pool.QueryRow(ctx,
		`INSERT INTO floors (building_id, number, name, plan_width, plan_height) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		buildingID, number, name, w, h).Scan(&id)
	if err != nil {
		return models.Floor{}, mapErr(err)
	}
	return r.GetFloor(ctx, id)
}

func (r *Repo) UpdateFloor(ctx context.Context, id int64, number int, name string, w, h float64) (models.Floor, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE floors SET number = $2, name = $3, plan_width = $4, plan_height = $5 WHERE id = $1`,
		id, number, name, w, h)
	if err != nil {
		return models.Floor{}, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return models.Floor{}, ErrNotFound
	}
	return r.GetFloor(ctx, id)
}

// DeleteFloor вернёт ErrReferenced, если на этаже есть QR-точки.
func (r *Repo) DeleteFloor(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM floors WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CountPointsOutside считает объекты этажа (QR-точки, датчики, камеры, узлы),
// выходящие за границы w×h.
func (r *Repo) CountPointsOutside(ctx context.Context, floorID int64, w, h float64) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM qr_points        WHERE floor_id = $1 AND (x > $2 OR y > $3)) +
		(SELECT count(*) FROM sensors          WHERE floor_id = $1 AND (x > $2 OR y > $3)) +
		(SELECT count(*) FROM cameras          WHERE floor_id = $1 AND (x > $2 OR y > $3)) +
		(SELECT count(*) FROM navigation_nodes WHERE floor_id = $1 AND (x > $2 OR y > $3))`, floorID, w, h).Scan(&n)
	return n, err
}

// ---------- планы ----------

// PlanWriter записывает файл плана для указанной версии и возвращает путь,
// относительный к каталогу данных.
type PlanWriter func(version int) (string, error)

// SavePlan атомарно регистрирует новую версию плана. Файл пишется внутри
// транзакции; при ошибке возвращается путь записанного файла, чтобы вызывающий
// мог его удалить.
func (r *Repo) SavePlan(ctx context.Context, floorID, userID int64, origName string, size int64, sha string,
	w, h float64, write PlanWriter) (version int, path string, err error) {

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var lock int64
	if err = tx.QueryRow(ctx, `SELECT id FROM floors WHERE id = $1 FOR UPDATE`, floorID).Scan(&lock); err != nil {
		return 0, "", mapErr(err)
	}
	if err = tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM floor_plan_versions WHERE floor_id = $1`, floorID).Scan(&version); err != nil {
		return 0, "", err
	}
	if path, err = write(version); err != nil {
		return 0, "", err
	}
	if _, err = tx.Exec(ctx,
		`INSERT INTO floor_plan_versions (floor_id, version, storage_path, original_name, size_bytes, sha256, uploaded_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`, floorID, version, path, origName, size, sha, userID); err != nil {
		return 0, path, mapErr(err)
	}
	if _, err = tx.Exec(ctx,
		`INSERT INTO floor_plans (floor_id, version, storage_path, original_name, size_bytes, sha256, uploaded_by, uploaded_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		 ON CONFLICT (floor_id) DO UPDATE SET version = EXCLUDED.version, storage_path = EXCLUDED.storage_path,
		   original_name = EXCLUDED.original_name, size_bytes = EXCLUDED.size_bytes, sha256 = EXCLUDED.sha256,
		   uploaded_by = EXCLUDED.uploaded_by, uploaded_at = now()`,
		floorID, version, path, origName, size, sha, userID); err != nil {
		return 0, path, mapErr(err)
	}
	if w > 0 && h > 0 {
		if _, err = tx.Exec(ctx, `UPDATE floors SET plan_width = $2, plan_height = $3 WHERE id = $1`, floorID, w, h); err != nil {
			return 0, path, mapErr(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, path, err
	}
	return version, path, nil
}

// PlanFile возвращает путь (относительно каталога данных) и sha256 текущего плана.
func (r *Repo) PlanFile(ctx context.Context, floorID int64) (path, sha string, err error) {
	err = r.pool.QueryRow(ctx, `SELECT storage_path, sha256 FROM floor_plans WHERE floor_id = $1`, floorID).Scan(&path, &sha)
	return path, sha, mapErr(err)
}

func (r *Repo) DeletePlan(ctx context.Context, floorID int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM floor_plans WHERE floor_id = $1`, floorID)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- QR-точки ----------

const qrCols = `q.id, q.floor_id, f.building_id, q.token, q.name, q.description, q.x, q.y, q.is_active, q.created_at, q.updated_at`
const qrFrom = ` FROM qr_points q JOIN floors f ON f.id = q.floor_id`

func scanQR(s scanner) (models.QRPoint, error) {
	var p models.QRPoint
	err := s.Scan(&p.ID, &p.FloorID, &p.BuildingID, &p.Token, &p.Name, &p.Description, &p.X, &p.Y,
		&p.IsActive, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (r *Repo) ListQRPoints(ctx context.Context, floorID int64) ([]models.QRPoint, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+qrCols+qrFrom+` WHERE q.floor_id = $1 ORDER BY q.id`, floorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.QRPoint{}
	for rows.Next() {
		p, err := scanQR(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) GetQRPoint(ctx context.Context, id int64) (models.QRPoint, error) {
	p, err := scanQR(r.pool.QueryRow(ctx, `SELECT `+qrCols+qrFrom+` WHERE q.id = $1`, id))
	return p, mapErr(err)
}

func (r *Repo) GetQRPointByToken(ctx context.Context, token string) (models.QRPoint, error) {
	p, err := scanQR(r.pool.QueryRow(ctx, `SELECT `+qrCols+qrFrom+` WHERE q.token = $1`, token))
	return p, mapErr(err)
}

// CreateQRPoint вернёт ErrDuplicate при коллизии токена.
func (r *Repo) CreateQRPoint(ctx context.Context, floorID int64, token, name, description string, x, y float64, active bool) (models.QRPoint, error) {
	var id int64
	err := r.pool.QueryRow(ctx,
		`INSERT INTO qr_points (floor_id, token, name, description, x, y, is_active) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		floorID, token, name, description, x, y, active).Scan(&id)
	if err != nil {
		return models.QRPoint{}, mapErr(err)
	}
	return r.GetQRPoint(ctx, id)
}

func (r *Repo) UpdateQRPoint(ctx context.Context, id int64, name, description string, x, y float64, active bool) (models.QRPoint, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE qr_points SET name = $2, description = $3, x = $4, y = $5, is_active = $6, updated_at = now() WHERE id = $1`,
		id, name, description, x, y, active)
	if err != nil {
		return models.QRPoint{}, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return models.QRPoint{}, ErrNotFound
	}
	return r.GetQRPoint(ctx, id)
}

func (r *Repo) DeleteQRPoint(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM qr_points WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- статистика ----------

func (r *Repo) Stats(ctx context.Context) (models.Stats, error) {
	var s models.Stats
	err := r.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM buildings), (SELECT count(*) FROM floors),
		(SELECT count(*) FROM floor_plans), (SELECT count(*) FROM qr_points),
		(SELECT count(*) FROM sensors), (SELECT count(*) FROM cameras),
		(SELECT count(*) FROM navigation_nodes), (SELECT count(*) FROM navigation_edges)`).
		Scan(&s.Buildings, &s.Floors, &s.Plans, &s.QRPoints, &s.Sensors, &s.Cameras, &s.Nodes, &s.Edges)
	return s, err
}
