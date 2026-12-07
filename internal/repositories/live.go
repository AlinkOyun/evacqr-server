package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"qrevac/internal/models"
)

// ---------- данные здания для маршрутизации и симуляции ----------

func (r *Repo) BuildingNodes(ctx context.Context, buildingID int64) ([]models.LevelNode, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT n.id, n.floor_id, n.name, n.x, n.y, n.type, n.created_at, f.number
		FROM navigation_nodes n JOIN floors f ON f.id = n.floor_id
		WHERE f.building_id = $1 ORDER BY n.id`, buildingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.LevelNode{}
	for rows.Next() {
		var v models.LevelNode
		if err := rows.Scan(&v.ID, &v.FloorID, &v.Name, &v.X, &v.Y, &v.Type, &v.CreatedAt, &v.Level); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) BuildingEdges(ctx context.Context, buildingID int64) ([]models.NavEdge, error) {
	rows, err := r.pool.Query(ctx, edgeSelect+` WHERE fa.building_id = $1 ORDER BY e.id`, buildingID)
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

func (r *Repo) BuildingSensors(ctx context.Context, buildingID int64) ([]models.Sensor, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+sensorCols+` FROM sensors
		WHERE floor_id IN (SELECT id FROM floors WHERE building_id = $1) ORDER BY id`, buildingID)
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

func (r *Repo) BuildingHazards(ctx context.Context, buildingID int64) ([]models.HazardZone, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+hazardCols+` FROM hazard_zones
		WHERE floor_id IN (SELECT id FROM floors WHERE building_id = $1) ORDER BY id`, buildingID)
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

// ---------- показания датчиков ----------

// RecordReading сохраняет показание, обновляет состояние датчика и возвращает прежнее состояние.
func (r *Repo) RecordReading(ctx context.Context, sensorID int64, temp, smoke, flame, primary *float64, state, source string) (string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var old string
	if err := tx.QueryRow(ctx, `SELECT state FROM sensors WHERE id = $1 FOR UPDATE`, sensorID).Scan(&old); err != nil {
		return "", mapErr(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sensors SET state = $2, last_value = $3, last_temperature = $4, last_smoke = $5,
		last_flame = $6, last_reading_at = now(), last_source = $7, updated_at = now() WHERE id = $1`,
		sensorID, state, primary, temp, smoke, flame, source); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sensor_readings (sensor_id, temperature, smoke, flame, source) VALUES ($1,$2,$3,$4,$5)`,
		sensorID, temp, smoke, flame, source); err != nil {
		return "", err
	}
	return old, tx.Commit(ctx)
}

// SetSensorFault помечает датчик неисправным либо возвращает его в норму (если он был неисправен).
func (r *Repo) SetSensorFault(ctx context.Context, sensorID int64, fault bool) (string, error) {
	var old string
	if err := r.pool.QueryRow(ctx, `SELECT state FROM sensors WHERE id = $1`, sensorID).Scan(&old); err != nil {
		return "", mapErr(err)
	}
	switch {
	case fault && old != "fault":
		_, err := r.pool.Exec(ctx, `UPDATE sensors SET state = 'fault', updated_at = now() WHERE id = $1`, sensorID)
		return old, err
	case !fault && old == "fault":
		_, err := r.pool.Exec(ctx, `UPDATE sensors SET state = 'normal', updated_at = now() WHERE id = $1`, sensorID)
		return old, err
	}
	return old, nil
}

// MarkStaleSensors переводит в «неисправность» датчики реальных устройств, давно не приславшие показаний.
// Датчики, которыми управляет симулятор, не затрагиваются.
func (r *Repo) MarkStaleSensors(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE sensors SET state = 'fault', updated_at = now()
		WHERE state <> 'fault' AND last_reading_at IS NOT NULL AND last_source IS DISTINCT FROM 'simulation'
		  AND last_reading_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	return tag.RowsAffected(), err
}

// ResetSimulatedSensors возвращает датчики здания, которыми управляла симуляция, в исходное состояние.
func (r *Repo) ResetSimulatedSensors(ctx context.Context, buildingID int64) error {
	_, err := r.pool.Exec(ctx, `UPDATE sensors SET state = 'normal', last_value = NULL, last_temperature = NULL,
		last_smoke = NULL, last_flame = NULL, last_reading_at = NULL, last_source = NULL, updated_at = now()
		WHERE last_source = 'simulation' AND floor_id IN (SELECT id FROM floors WHERE building_id = $1)`, buildingID)
	return err
}

func (r *Repo) PruneReadings(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM sensor_readings WHERE created_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	return tag.RowsAffected(), err
}

// ---------- сессии симуляции ----------

func (r *Repo) CreateSimSession(ctx context.Context, buildingID, userID int64, params any) (int64, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return 0, err
	}
	var id int64
	err = r.pool.QueryRow(ctx, `INSERT INTO simulation_sessions (building_id, params, status, created_by)
		VALUES ($1, $2::jsonb, 'running', NULLIF($3::bigint, 0)) RETURNING id`, buildingID, string(raw), userID).Scan(&id)
	return id, err
}

func (r *Repo) SetSimSessionStatus(ctx context.Context, id int64, status string) error {
	_, err := r.pool.Exec(ctx, `UPDATE simulation_sessions SET status = $2,
		ended_at = CASE WHEN $2 IN ('stopped', 'aborted') THEN now() ELSE ended_at END WHERE id = $1`, id, status)
	return err
}

// AbortActiveSessions закрывает сессии, оставшиеся «запущенными» после перезапуска сервера.
func (r *Repo) AbortActiveSessions(ctx context.Context) (int64, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE simulation_sessions SET status = 'aborted', ended_at = now()
		WHERE status IN ('running', 'paused')`)
	return tag.RowsAffected(), err
}

func (r *Repo) AddSimEvent(ctx context.Context, sessionID int64, simTime float64, kind string, detail any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO simulation_events (session_id, sim_time, kind, detail) VALUES ($1, $2, $3, $4::jsonb)`,
		sessionID, simTime, kind, string(raw))
	return err
}

// ListSimEvents возвращает последние события сессии (от старых к новым).
func (r *Repo) ListSimEvents(ctx context.Context, sessionID int64, limit int) ([]models.SimEvent, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, session_id, sim_time, kind, detail, created_at FROM (
		SELECT * FROM simulation_events WHERE session_id = $1 ORDER BY id DESC LIMIT $2) t ORDER BY id`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SimEvent{}
	for rows.Next() {
		var v models.SimEvent
		if err := rows.Scan(&v.ID, &v.SessionID, &v.SimTime, &v.Kind, &v.Detail, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) LogRouteCalculation(ctx context.Context, sessionID int64, qrPointID int64, found bool, cost float64, path any) error {
	raw, err := json.Marshal(path)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO route_calculations (session_id, qr_point_id, found, cost, path)
		VALUES (NULLIF($1::bigint, 0), $2, $3, $4, $5::jsonb)`, sessionID, qrPointID, found, cost, string(raw))
	return err
}

// ---------- устройства ----------

const deviceSelect = `
	SELECT d.id, d.device_id, d.kind, d.sensor_id, s.name, d.is_active, d.allowed_ops, d.created_at,
	  (SELECT max(c.last_used_at) FROM device_credentials c WHERE c.device_pk = d.id),
	  EXISTS (SELECT 1 FROM device_credentials c WHERE c.device_pk = d.id AND c.revoked_at IS NULL)
	FROM devices d JOIN sensors s ON s.id = d.sensor_id`

func scanDevice(s scanner) (models.Device, error) {
	var v models.Device
	err := s.Scan(&v.ID, &v.DeviceID, &v.Kind, &v.SensorID, &v.SensorName, &v.IsActive, &v.AllowedOps,
		&v.CreatedAt, &v.LastUsedAt, &v.HasActiveToken)
	return v, err
}

func (r *Repo) ListDevices(ctx context.Context) ([]models.Device, error) {
	rows, err := r.pool.Query(ctx, deviceSelect+` ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Device{}
	for rows.Next() {
		v, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repo) GetDevice(ctx context.Context, id int64) (models.Device, error) {
	v, err := scanDevice(r.pool.QueryRow(ctx, deviceSelect+` WHERE d.id = $1`, id))
	return v, mapErr(err)
}

// IssueDevice создаёт устройство датчика (если его нет), отзывает прежние токены и записывает новый.
func (r *Repo) IssueDevice(ctx context.Context, sensorID int64, tokenHash string) (models.Device, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.Device{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var deviceID *string
	if err := tx.QueryRow(ctx, `SELECT device_id FROM sensors WHERE id = $1 FOR UPDATE`, sensorID).Scan(&deviceID); err != nil {
		return models.Device{}, mapErr(err)
	}
	id := fmt.Sprintf("SENS-%d", sensorID)
	if deviceID != nil && *deviceID != "" {
		id = *deviceID
	} else if _, err := tx.Exec(ctx, `UPDATE sensors SET device_id = $2 WHERE id = $1`, sensorID, id); err != nil {
		return models.Device{}, mapErr(err)
	}
	var pk int64
	if err := tx.QueryRow(ctx, `INSERT INTO devices (device_id, sensor_id) VALUES ($1, $2)
		ON CONFLICT (sensor_id) DO UPDATE SET device_id = EXCLUDED.device_id, is_active = TRUE RETURNING id`, id, sensorID).Scan(&pk); err != nil {
		return models.Device{}, mapErr(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE device_credentials SET revoked_at = now() WHERE device_pk = $1 AND revoked_at IS NULL`, pk); err != nil {
		return models.Device{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO device_credentials (device_pk, token_hash) VALUES ($1, $2)`, pk, tokenHash); err != nil {
		return models.Device{}, mapErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return models.Device{}, err
	}
	return r.GetDevice(ctx, pk)
}

// RevokeDevice отключает устройство и отзывает все его токены.
func (r *Repo) RevokeDevice(ctx context.Context, id int64) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, `UPDATE devices SET is_active = FALSE WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `UPDATE device_credentials SET revoked_at = now() WHERE device_pk = $1 AND revoked_at IS NULL`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeviceByTokenHash находит действующий (не отозванный) токен.
func (r *Repo) DeviceByTokenHash(ctx context.Context, hash string) (models.DeviceAuth, error) {
	var a models.DeviceAuth
	err := r.pool.QueryRow(ctx, `
		SELECT d.id, d.device_id, d.sensor_id, d.is_active, d.allowed_ops, c.id
		FROM device_credentials c JOIN devices d ON d.id = c.device_pk
		WHERE c.token_hash = $1 AND c.revoked_at IS NULL`, hash).
		Scan(&a.ID, &a.DeviceID, &a.SensorID, &a.IsActive, &a.AllowedOps, &a.CredentialID)
	return a, mapErr(err)
}

func (r *Repo) TouchCredential(ctx context.Context, credentialID int64) {
	_, _ = r.pool.Exec(ctx, `UPDATE device_credentials SET last_used_at = now() WHERE id = $1`, credentialID)
}
