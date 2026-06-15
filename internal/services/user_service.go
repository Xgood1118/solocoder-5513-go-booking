package services

import (
	"database/sql"
	"errors"
	"time"

	"go-booking/internal/db"
	"go-booking/internal/models"
)

type UserService struct {
	store *db.Store
}

func NewUserService(s *db.Store) *UserService {
	return &UserService{store: s}
}

func (svc *UserService) GetByWechatUID(uid string) (*models.User, error) {
	row := svc.store.DB.QueryRow(`
		SELECT id,wechat_user_id,name,email,is_admin,timezone,created_at,updated_at
		FROM users WHERE wechat_user_id=?`, uid)
	var u models.User
	var isAdmin int
	if err := row.Scan(&u.ID, &u.WechatUserID, &u.Name, &u.Email, &isAdmin, &u.Timezone, &u.CreatedAt, &u.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("用户不存在")
		}
		return nil, err
	}
	u.IsAdmin = isAdmin == 1
	return &u, nil
}

func (svc *UserService) Get(id int64) (*models.User, error) {
	row := svc.store.DB.QueryRow(`
		SELECT id,wechat_user_id,name,email,is_admin,timezone,created_at,updated_at
		FROM users WHERE id=?`, id)
	var u models.User
	var isAdmin int
	if err := row.Scan(&u.ID, &u.WechatUserID, &u.Name, &u.Email, &isAdmin, &u.Timezone, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	u.IsAdmin = isAdmin == 1
	return &u, nil
}

func (svc *UserService) UpsertByWechat(uid, name, email string) (*models.User, error) {
	u, err := svc.GetByWechatUID(uid)
	if err == nil {
		return u, nil
	}
	now := time.Now().UTC()
	res, err := svc.store.DB.Exec(
		"INSERT INTO users(wechat_user_id,name,email,is_admin,timezone,created_at,updated_at) VALUES(?,?,?,0,'Asia/Shanghai',?,?)",
		uid, name, email, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return svc.Get(id)
}

func (svc *UserService) UpdateTimezone(id int64, tz string) error {
	now := time.Now().UTC()
	_, err := svc.store.DB.Exec("UPDATE users SET timezone=?, updated_at=? WHERE id=?", tz, now, id)
	return err
}

func (svc *UserService) List() ([]models.User, error) {
	rows, err := svc.store.DB.Query(`
		SELECT id,wechat_user_id,name,email,is_admin,timezone,created_at,updated_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]models.User, 0)
	for rows.Next() {
		var u models.User
		var isAdmin int
		if err := rows.Scan(&u.ID, &u.WechatUserID, &u.Name, &u.Email, &isAdmin, &u.Timezone, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.IsAdmin = isAdmin == 1
		list = append(list, u)
	}
	return list, nil
}

func (svc *UserService) SetAdmin(id int64, isAdmin bool) error {
	now := time.Now().UTC()
	_, err := svc.store.DB.Exec("UPDATE users SET is_admin=?, updated_at=? WHERE id=?", isAdmin, now, id)
	return err
}
