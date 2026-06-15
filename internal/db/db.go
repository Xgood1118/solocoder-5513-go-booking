package db

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
	"github.com/rs/zerolog"
)

type Store struct {
	DB   *sql.DB
	log  zerolog.Logger
}

func NewStore(dbPath string, log zerolog.Logger) (*Store, error) {
	dsn := fmt.Sprintf("%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{DB: db, log: log}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	schema := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			wechat_user_id TEXT UNIQUE,
			name TEXT NOT NULL,
			email TEXT,
			is_admin INTEGER NOT NULL DEFAULT 0,
			timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS rooms (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			floor INTEGER NOT NULL,
			capacity INTEGER NOT NULL,
			devices INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS bookings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			room_id INTEGER NOT NULL,
			user_id INTEGER NOT NULL,
			user_name TEXT NOT NULL,
			start_time DATETIME NOT NULL,
			end_time DATETIME NOT NULL,
			topic TEXT NOT NULL,
			attendees INTEGER NOT NULL DEFAULT 1,
			status TEXT NOT NULL DEFAULT 'booked',
			checked_in INTEGER NOT NULL DEFAULT 0,
			check_in_time DATETIME,
			booking_code TEXT NOT NULL UNIQUE,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(room_id) REFERENCES rooms(id),
			FOREIGN KEY(user_id) REFERENCES users(id)
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_booking_conflict 
			ON bookings(room_id, start_time, end_time)
			WHERE status IN ('booked','ongoing')`,
		`CREATE INDEX IF NOT EXISTS idx_bookings_room ON bookings(room_id, start_time)`,
		`CREATE INDEX IF NOT EXISTS idx_bookings_status ON bookings(status, start_time)`,
		`CREATE INDEX IF NOT EXISTS idx_bookings_code ON bookings(booking_code)`,
		`CREATE TABLE IF NOT EXISTS device_commands (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			room_id INTEGER NOT NULL,
			booking_id INTEGER NOT NULL,
			command TEXT NOT NULL,
			device_type INTEGER NOT NULL,
			action TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			executed_at DATETIME,
			scheduled_at DATETIME NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cmds_status ON device_commands(status, scheduled_at)`,
		`CREATE TABLE IF NOT EXISTS notifications (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			booking_id INTEGER,
			type TEXT NOT NULL,
			message TEXT NOT NULL,
			sent INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
	}
	for _, stmt := range schema {
		if _, err := s.DB.Exec(stmt); err != nil {
			return fmt.Errorf("exec schema: %w: %s", err, stmt)
		}
	}
	return s.seed()
}

func (s *Store) seed() error {
	now := time.Now().UTC()
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM users").Scan(&count)
	if count == 0 {
		users := []struct {
			Name   string
			Email  string
			Admin  bool
			WxUID  string
		}{
			{"管理员", "admin@company.com", true, "wx_admin"},
			{"张三", "zhangsan@company.com", false, "wx_zhangsan"},
			{"李四", "lisi@company.com", false, "wx_lisi"},
		}
		for _, u := range users {
			s.DB.Exec(
				"INSERT INTO users(wechat_user_id,name,email,is_admin,created_at,updated_at) VALUES(?,?,?,?,?,?)",
				u.WxUID, u.Name, u.Email, u.Admin, now, now,
			)
		}
		s.log.Info().Msg("seeded default users")
	}
	var rcount int
	s.DB.QueryRow("SELECT COUNT(*) FROM rooms").Scan(&rcount)
	if rcount == 0 {
		rooms := []struct {
			Name     string
			Floor    int
			Capacity int
			Devices  int
		}{
			{"北京-大会议室", 1, 30, 0b1111},
			{"北京-中会议室A", 2, 15, 0b1101},
			{"北京-中会议室B", 2, 12, 0b1011},
			{"北京-小会议室1", 3, 6, 0b0011},
			{"北京-小会议室2", 3, 4, 0b0101},
			{"上海-大会议室", 1, 25, 0b1111},
			{"上海-培训室", 2, 50, 0b1110},
		}
		for _, r := range rooms {
			s.DB.Exec(
				"INSERT INTO rooms(name,floor,capacity,devices,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
				r.Name, r.Floor, r.Capacity, r.Devices, 1, now, now,
			)
		}
		s.log.Info().Msg("seeded default rooms")
	}
	return nil
}

func (s *Store) NowUTC() time.Time {
	return time.Now().UTC()
}
