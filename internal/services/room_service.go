package services

import (
	"database/sql"
	"errors"
	"time"

	"go-booking/internal/db"
	"go-booking/internal/models"
)

type RoomService struct {
	store *db.Store
}

func NewRoomService(s *db.Store) *RoomService {
	return &RoomService{store: s}
}

func (svc *RoomService) List(floor, minCapacity, devices int, onlyEnabled bool) ([]models.Room, error) {
	q := "SELECT id,name,floor,capacity,devices,enabled,created_at,updated_at FROM rooms WHERE 1=1"
	args := make([]interface{}, 0, 4)
	if onlyEnabled {
		q += " AND enabled=1"
	}
	if floor > 0 {
		q += " AND floor=?"
		args = append(args, floor)
	}
	if minCapacity > 0 {
		q += " AND capacity>=?"
		args = append(args, minCapacity)
	}
	if devices > 0 {
		q += " AND (devices & ?) = ?"
		args = append(args, devices, devices)
	}
	q += " ORDER BY floor, capacity DESC"
	rows, err := svc.store.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]models.Room, 0)
	for rows.Next() {
		var r models.Room
		var enabled int
		if err := rows.Scan(&r.ID, &r.Name, &r.Floor, &r.Capacity, &r.Devices, &enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = enabled == 1
		list = append(list, r)
	}
	return list, nil
}

func (svc *RoomService) Get(id int64) (*models.Room, error) {
	row := svc.store.DB.QueryRow("SELECT id,name,floor,capacity,devices,enabled,created_at,updated_at FROM rooms WHERE id=?", id)
	var r models.Room
	var enabled int
	if err := row.Scan(&r.ID, &r.Name, &r.Floor, &r.Capacity, &r.Devices, &enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("会议室不存在")
		}
		return nil, err
	}
	r.Enabled = enabled == 1
	return &r, nil
}

func (svc *RoomService) Create(r *models.Room) error {
	now := time.Now().UTC()
	r.CreatedAt = now
	r.UpdatedAt = now
	res, err := svc.store.DB.Exec(
		"INSERT INTO rooms(name,floor,capacity,devices,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
		r.Name, r.Floor, r.Capacity, r.Devices, r.Enabled, now, now,
	)
	if err != nil {
		return err
	}
	r.ID, _ = res.LastInsertId()
	return nil
}

func (svc *RoomService) Update(r *models.Room) error {
	now := time.Now().UTC()
	r.UpdatedAt = now
	_, err := svc.store.DB.Exec(
		"UPDATE rooms SET name=?,floor=?,capacity=?,devices=?,enabled=?,updated_at=? WHERE id=?",
		r.Name, r.Floor, r.Capacity, r.Devices, r.Enabled, now, r.ID,
	)
	return err
}

func (svc *RoomService) Delete(id int64) error {
	var count int
	svc.store.DB.QueryRow("SELECT COUNT(*) FROM bookings WHERE room_id=? AND status IN ('booked','ongoing')", id).Scan(&count)
	if count > 0 {
		return errors.New("该会议室有未完成的预定，无法删除")
	}
	_, err := svc.store.DB.Exec("DELETE FROM rooms WHERE id=?", id)
	return err
}
