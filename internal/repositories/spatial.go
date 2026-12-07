package repositories

import (
	"context"
	"encoding/json"
	"fmt"

	"qrevac/internal/models"
)

// ---------- датчики ----------

const sensorCols = `id, floor_id, name, type, x, y, radius, state, device_id, last_value, last_reading_at,
	last_temperature, last_smoke, last_flame, last_source, created_at`

func scanSensor(s scanner) (models.Sensor, error) {
	var v models.Sensor
	err := s.Scan(&v.ID, &v.FloorID, &v.Name, &v.Type, &v.X, &v.Y, &v.Radius, &v.State, &v.DeviceID,
		&v.LastValue, &v.LastReadingAt, &v.LastTemp, &v.LastSmoke, &v.LastFlame, &v.LastSource, &v.CreatedAt)
	return v, err
}

func (r *Repo) ListSensors(ctx context.Context, floorID int64) ([]models.Sensor, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+sensorCols+` FROM sensors WHERE floor_id = $1 ORDER BY id`, floorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Sensor{}
	for rows.Next() {
		v, err := scanSensor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) GetSensor(ctx context.Context, id int64) (models.Sensor, error) {
	v, err := scanSensor(r.pool.QueryRow(ctx, `SELECT `+sensorCols+` FROM sensors WHERE id = $1`, id))
	return v, mapErr(err)
}

func (r *Repo) CreateSensor(ctx context.Context, in models.Sensor) (models.Sensor, error) {
	v, err := scanSensor(r.pool.QueryRow(ctx,
		`INSERT INTO sensors (floor_id, name, type, x, y, radius, state, device_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 RETURNING `+sensorCols, in.FloorID, in.Name, in.Type, in.X, in.Y, in.Radius, in.State, in.DeviceID))
	return v, mapErr(err)
}

func (r *Repo) UpdateSensor(ctx context.Context, in models.Sensor) (models.Sensor, error) {
	v, err := scanSensor(r.pool.QueryRow(ctx,
		`UPDATE sensors SET name=$2, type=$3, x=$4, y=$5, radius=$6, state=$7, device_id=$8, updated_at=now()
		 WHERE id=$1 RETURNING `+sensorCols, in.ID, in.Name, in.Type, in.X, in.Y, in.Radius, in.State, in.DeviceID))
	return v, mapErr(err)
}

// ---------- камеры ----------

const cameraCols = `id, floor_id, name, x, y, direction, fov, status, device_id, created_at`

func scanCamera(s scanner) (models.Camera, error) {
	var v models.Camera
	err := s.Scan(&v.ID, &v.FloorID, &v.Name, &v.X, &v.Y, &v.Direction, &v.FOV, &v.Status, &v.DeviceID, &v.CreatedAt)
	return v, err
}

func (r *Repo) ListCameras(ctx context.Context, floorID int64) ([]models.Camera, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+cameraCols+` FROM cameras WHERE floor_id = $1 ORDER BY id`, floorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Camera{}
	for rows.Next() {
		v, err := scanCamera(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) GetCamera(ctx context.Context, id int64) (models.Camera, error) {
	v, err := scanCamera(r.pool.QueryRow(ctx, `SELECT `+cameraCols+` FROM cameras WHERE id = $1`, id))
	return v, mapErr(err)
}

func (r *Repo) CreateCamera(ctx context.Context, in models.Camera) (models.Camera, error) {
	v, err := scanCamera(r.pool.QueryRow(ctx,
		`INSERT INTO cameras (floor_id, name, x, y, direction, fov, status, device_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 RETURNING `+cameraCols, in.FloorID, in.Name, in.X, in.Y, in.Direction, in.FOV, in.Status, in.DeviceID))
	return v, mapErr(err)
}

func (r *Repo) UpdateCamera(ctx context.Context, in models.Camera) (models.Camera, error) {
	v, err := scanCamera(r.pool.QueryRow(ctx,
		`UPDATE cameras SET name=$2, x=$3, y=$4, direction=$5, fov=$6, status=$7, device_id=$8, updated_at=now()
		 WHERE id=$1 RETURNING `+cameraCols, in.ID, in.Name, in.X, in.Y, in.Direction, in.FOV, in.Status, in.DeviceID))
	return v, mapErr(err)
}

// ---------- узлы графа ----------

const nodeCols = `id, floor_id, name, x, y, type, created_at`

func scanNode(s scanner) (models.NavNode, error) {
	var v models.NavNode
	err := s.Scan(&v.ID, &v.FloorID, &v.Name, &v.X, &v.Y, &v.Type, &v.CreatedAt)
	return v, err
}

func (r *Repo) ListNodes(ctx context.Context, floorID int64) ([]models.NavNode, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+nodeCols+` FROM navigation_nodes WHERE floor_id = $1 ORDER BY id`, floorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.NavNode{}
	for rows.Next() {
		v, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) GetNode(ctx context.Context, id int64) (models.NavNode, error) {
	v, err := scanNode(r.pool.QueryRow(ctx, `SELECT `+nodeCols+` FROM navigation_nodes WHERE id = $1`, id))
	return v, mapErr(err)
}

func (r *Repo) CreateNode(ctx context.Context, in models.NavNode) (models.NavNode, error) {
	v, err := scanNode(r.pool.QueryRow(ctx,
		`INSERT INTO navigation_nodes (floor_id, name, x, y, type) VALUES ($1,$2,$3,$4,$5) RETURNING `+nodeCols,
		in.FloorID, in.Name, in.X, in.Y, in.Type))
	return v, mapErr(err)
}

// UpdateNode обновляет узел и пересчитывает длины рёбер в пределах этажа.
// Базовый вес, который совпадал с длиной (не менялся вручную), следует за длиной.
func (r *Repo) UpdateNode(ctx context.Context, in models.NavNode) (models.NavNode, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.NavNode{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	v, err := scanNode(tx.QueryRow(ctx,
		`UPDATE navigation_nodes SET name=$2, x=$3, y=$4, type=$5, updated_at=now() WHERE id=$1 RETURNING `+nodeCols,
		in.ID, in.Name, in.X, in.Y, in.Type))
	if err != nil {
		return models.NavNode{}, mapErr(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE navigation_edges e SET
		  base_weight = CASE WHEN abs(e.base_weight - e.length) < 1e-6 THEN d.nl ELSE e.base_weight END,
		  length = d.nl, updated_at = now()
		FROM (
		  SELECT e2.id, GREATEST(sqrt(power(a.x - b.x, 2) + power(a.y - b.y, 2)), 0.01) AS nl
		  FROM navigation_edges e2
		  JOIN navigation_nodes a ON a.id = e2.from_node_id
		  JOIN navigation_nodes b ON b.id = e2.to_node_id
		  WHERE a.floor_id = b.floor_id AND (e2.from_node_id = $1 OR e2.to_node_id = $1)
		) d WHERE e.id = d.id`, in.ID); err != nil {
		return models.NavNode{}, err
	}
	return v, tx.Commit(ctx)
}

// CountTransitionEdges считает рёбра узла, ведущие на другие этажи.
func (r *Repo) CountTransitionEdges(ctx context.Context, nodeID int64) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `
		SELECT count(*) FROM navigation_edges e
		JOIN navigation_nodes a ON a.id = e.from_node_id JOIN navigation_nodes b ON b.id = e.to_node_id
		WHERE a.floor_id <> b.floor_id AND (e.from_node_id = $1 OR e.to_node_id = $1)`, nodeID).Scan(&n)
	return n, err
}

// ---------- рёбра графа ----------

const edgeSelect = `
	SELECT e.id, e.from_node_id, e.to_node_id, e.length, e.width, e.base_weight, e.state,
	       a.floor_id, b.floor_id, fa.number, fb.number, a.name, b.name, e.created_at
	FROM navigation_edges e
	JOIN navigation_nodes a ON a.id = e.from_node_id
	JOIN navigation_nodes b ON b.id = e.to_node_id
	JOIN floors fa ON fa.id = a.floor_id
	JOIN floors fb ON fb.id = b.floor_id`

func scanEdge(s scanner) (models.NavEdge, error) {
	var v models.NavEdge
	err := s.Scan(&v.ID, &v.FromNodeID, &v.ToNodeID, &v.Length, &v.Width, &v.BaseWeight, &v.State,
		&v.FromFloorID, &v.ToFloorID, &v.FromFloorNumber, &v.ToFloorNumber, &v.FromName, &v.ToName, &v.CreatedAt)
	v.IsTransition = v.FromFloorID != v.ToFloorID
	return v, err
}

// ListEdges возвращает рёбра, хотя бы один конец которых лежит на этаже.
func (r *Repo) ListEdges(ctx context.Context, floorID int64) ([]models.NavEdge, error) {
	rows, err := r.pool.Query(ctx, edgeSelect+` WHERE a.floor_id = $1 OR b.floor_id = $1 ORDER BY e.id`, floorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.NavEdge{}
	for rows.Next() {
		v, err := scanEdge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) GetEdge(ctx context.Context, id int64) (models.NavEdge, error) {
	v, err := scanEdge(r.pool.QueryRow(ctx, edgeSelect+` WHERE e.id = $1`, id))
	return v, mapErr(err)
}

func (r *Repo) CreateEdge(ctx context.Context, from, to int64, length, width, base float64, state string) (models.NavEdge, error) {
	var id int64
	err := r.pool.QueryRow(ctx,
		`INSERT INTO navigation_edges (from_node_id, to_node_id, length, width, base_weight, state)
		 VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, from, to, length, width, base, state).Scan(&id)
	if err != nil {
		return models.NavEdge{}, mapErr(err)
	}
	return r.GetEdge(ctx, id)
}

func (r *Repo) UpdateEdge(ctx context.Context, id int64, length, width, base float64, state string) (models.NavEdge, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE navigation_edges SET length=$2, width=$3, base_weight=$4, state=$5, updated_at=now() WHERE id=$1`,
		id, length, width, base, state)
	if err != nil {
		return models.NavEdge{}, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return models.NavEdge{}, ErrNotFound
	}
	return r.GetEdge(ctx, id)
}

// ---------- опасные зоны ----------

const hazardCols = `id, floor_id, geometry, hazard_type, level, source, created_at`

func scanHazard(s scanner) (models.HazardZone, error) {
	var v models.HazardZone
	var raw []byte
	var level int16
	if err := s.Scan(&v.ID, &v.FloorID, &raw, &v.HazardType, &level, &v.Source, &v.CreatedAt); err != nil {
		return v, err
	}
	v.Level = int(level)
	if err := json.Unmarshal(raw, &v.Geometry); err != nil {
		return v, fmt.Errorf("геометрия зоны %d: %w", v.ID, err)
	}
	return v, nil
}

func (r *Repo) ListHazards(ctx context.Context, floorID int64) ([]models.HazardZone, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+hazardCols+` FROM hazard_zones WHERE floor_id = $1 ORDER BY id`, floorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.HazardZone{}
	for rows.Next() {
		v, err := scanHazard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) GetHazard(ctx context.Context, id int64) (models.HazardZone, error) {
	v, err := scanHazard(r.pool.QueryRow(ctx, `SELECT `+hazardCols+` FROM hazard_zones WHERE id = $1`, id))
	return v, mapErr(err)
}

func (r *Repo) CreateHazard(ctx context.Context, in models.HazardZone) (models.HazardZone, error) {
	geo, err := json.Marshal(in.Geometry)
	if err != nil {
		return models.HazardZone{}, err
	}
	v, err := scanHazard(r.pool.QueryRow(ctx,
		`INSERT INTO hazard_zones (floor_id, geometry, hazard_type, level, source) VALUES ($1, $2::jsonb, $3, $4, $5)
		 RETURNING `+hazardCols, in.FloorID, string(geo), in.HazardType, in.Level, in.Source))
	return v, mapErr(err)
}

func (r *Repo) UpdateHazard(ctx context.Context, in models.HazardZone) (models.HazardZone, error) {
	geo, err := json.Marshal(in.Geometry)
	if err != nil {
		return models.HazardZone{}, err
	}
	v, err := scanHazard(r.pool.QueryRow(ctx,
		`UPDATE hazard_zones SET geometry=$2::jsonb, hazard_type=$3, level=$4, source=$5, updated_at=now()
		 WHERE id=$1 RETURNING `+hazardCols, in.ID, string(geo), in.HazardType, in.Level, in.Source))
	return v, mapErr(err)
}

// ---------- общее ----------

var objectTables = map[string]string{
	"sensor": "sensors", "camera": "cameras", "node": "navigation_nodes", "edge": "navigation_edges", "hazard": "hazard_zones",
}

// DeleteObject удаляет объект по виду и id. Удаление узла каскадно удаляет его рёбра.
func (r *Repo) DeleteObject(ctx context.Context, kind string, id int64) error {
	table, ok := objectTables[kind]
	if !ok {
		return ErrNotFound
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// FloorObjects собирает все объекты этажа (кроме QR-точек).
func (r *Repo) FloorObjects(ctx context.Context, floorID int64) (models.FloorObjects, error) {
	var (
		o   models.FloorObjects
		err error
	)
	if o.Sensors, err = r.ListSensors(ctx, floorID); err != nil {
		return o, err
	}
	if o.Cameras, err = r.ListCameras(ctx, floorID); err != nil {
		return o, err
	}
	if o.Nodes, err = r.ListNodes(ctx, floorID); err != nil {
		return o, err
	}
	if o.Edges, err = r.ListEdges(ctx, floorID); err != nil {
		return o, err
	}
	o.Hazards, err = r.ListHazards(ctx, floorID)
	return o, err
}
