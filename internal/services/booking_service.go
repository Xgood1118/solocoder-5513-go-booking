package services

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"
	"go-booking/internal/auth"
	"go-booking/internal/db"
	"go-booking/internal/models"
)

type BookingService struct {
	store  *db.Store
	log    zerolog.Logger
	sseBus *SSEBus
}

func NewBookingService(s *db.Store, log zerolog.Logger, sseBus *SSEBus) *BookingService {
	return &BookingService{store: s, log: log, sseBus: sseBus}
}

var (
	ErrConflict   = errors.New("时间与其他预定冲突")
	ErrPast       = errors.New("不能预定过去的时间")
	ErrRange      = errors.New("结束时间必须晚于开始时间")
	ErrCapacity   = errors.New("参会人数超过会议室容量")
	ErrNotFound   = errors.New("预定不存在")
	ErrPermission = errors.New("无权限操作")
	ErrDisabled   = errors.New("会议室已下架")
	ErrWindow     = errors.New("不在签到时间范围内")
)

type CreateBookingParams struct {
	RoomID    int64
	UserID    int64
	UserName  string
	StartTime time.Time
	EndTime   time.Time
	Topic     string
	Attendees int
}

func (svc *BookingService) Create(p CreateBookingParams) (*models.Booking, error) {
	if !p.EndTime.After(p.StartTime) {
		return nil, ErrRange
	}
	now := svc.store.NowUTC()
	if p.EndTime.Before(now) {
		return nil, ErrPast
	}
	room, err := NewRoomService(svc.store).Get(p.RoomID)
	if err != nil {
		return nil, err
	}
	if !room.Enabled {
		return nil, ErrDisabled
	}
	if p.Attendees > room.Capacity {
		return nil, ErrCapacity
	}

	tx, err := svc.store.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var conflictID int64
	var conflictTopic string
	err = tx.QueryRow(`
		SELECT id, topic FROM bookings
		WHERE room_id = ? AND status IN ('booked','ongoing')
			AND start_time < ? AND end_time > ?
		LIMIT 1`, p.RoomID, p.EndTime, p.StartTime,
	).Scan(&conflictID, &conflictTopic)
	if err == nil {
		return nil, fmt.Errorf("%w: 已有预定「%s」冲突", ErrConflict, conflictTopic)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	code := auth.GenerateBookingCode()
	now2 := now
	res, err := tx.Exec(`
		INSERT INTO bookings(room_id,user_id,user_name,start_time,end_time,topic,attendees,status,booking_code,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,'booked',?,?,?)`,
		p.RoomID, p.UserID, p.UserName, p.StartTime, p.EndTime, p.Topic, p.Attendees, code, now2, now2,
	)
	if err != nil {
		return nil, fmt.Errorf("写入预定失败: %w", err)
	}
	id, _ := res.LastInsertId()

	svc.scheduleDeviceCommands(tx, room, id, p.StartTime, p.EndTime)
	svc.enqueueNotification(tx, p.UserID, id, "created", fmt.Sprintf("你创建的会议「%s」已预定成功", p.Topic))

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	b := &models.Booking{
		ID:          id,
		RoomID:      p.RoomID,
		UserID:      p.UserID,
		UserName:    p.UserName,
		StartTime:   p.StartTime,
		EndTime:     p.EndTime,
		Topic:       p.Topic,
		Attendees:   p.Attendees,
		Status:      models.BookingStatusBooked,
		BookingCode: code,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	svc.sseBus.Broadcast(buildSSEEvent("booking.created", b))
	return b, nil
}

func (svc *BookingService) scheduleDeviceCommands(tx *sql.Tx, room *models.Room, bookingID int64, start, end time.Time) {
	actions := []struct {
		device int
		action string
		at     time.Time
	}{
		{0, "start_prepare", start.Add(-10 * time.Minute)},
		{0, "end_teardown", end.Add(5 * time.Minute)},
	}
	for bit := range models.DeviceNames {
		if room.Devices&bit != 0 {
			actions = append(actions,
				struct {
					device int
					action string
					at     time.Time
				}{bit, "on", start},
				struct {
					device int
					action string
					at     time.Time
				}{bit, "off", end},
			)
		}
	}
	for _, a := range actions {
		cmd := fmt.Sprintf("room[%d] device[%d] %s", room.ID, a.device, a.action)
		tx.Exec(
			"INSERT INTO device_commands(room_id,booking_id,command,device_type,action,status,scheduled_at,created_at) VALUES(?,?,?,?,?,?,?,CURRENT_TIMESTAMP)",
			room.ID, bookingID, cmd, a.device, a.action, models.CmdStatusPending, a.at,
		)
	}
}

func (svc *BookingService) enqueueNotification(tx *sql.Tx, userID, bookingID int64, typ, msg string) {
	tx.Exec(
		"INSERT INTO notifications(user_id,booking_id,type,message,sent,created_at) VALUES(?,?,?,?,0,CURRENT_TIMESTAMP)",
		userID, bookingID, typ, msg,
	)
	if svc.sseBus != nil {
		svc.sseBus.SendToUser(userID, buildSSEEvent("notification", map[string]interface{}{
			"type":    typ,
			"message": msg,
			"booking_id": bookingID,
		}))
	}
}

func (svc *BookingService) Get(id int64) (*models.Booking, error) {
	row := svc.store.DB.QueryRow(`
		SELECT id,room_id,user_id,user_name,start_time,end_time,topic,attendees,status,checked_in,check_in_time,booking_code,created_at,updated_at
		FROM bookings WHERE id=?`, id)
	var b models.Booking
	var checkedIn int
	if err := row.Scan(&b.ID, &b.RoomID, &b.UserID, &b.UserName, &b.StartTime, &b.EndTime, &b.Topic,
		&b.Attendees, &b.Status, &checkedIn, &b.CheckInTime, &b.BookingCode, &b.CreatedAt, &b.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b.CheckedIn = checkedIn == 1
	return &b, nil
}

func (svc *BookingService) GetByCode(code string) (*models.Booking, error) {
	row := svc.store.DB.QueryRow(`
		SELECT id,room_id,user_id,user_name,start_time,end_time,topic,attendees,status,checked_in,check_in_time,booking_code,created_at,updated_at
		FROM bookings WHERE booking_code=?`, code)
	var b models.Booking
	var checkedIn int
	if err := row.Scan(&b.ID, &b.RoomID, &b.UserID, &b.UserName, &b.StartTime, &b.EndTime, &b.Topic,
		&b.Attendees, &b.Status, &checkedIn, &b.CheckInTime, &b.BookingCode, &b.CreatedAt, &b.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b.CheckedIn = checkedIn == 1
	return &b, nil
}

func (svc *BookingService) List(userID int64, roomID int64, status string, startFrom, endTo time.Time, admin bool) ([]models.Booking, error) {
	q := `SELECT id,room_id,user_id,user_name,start_time,end_time,topic,attendees,status,checked_in,check_in_time,booking_code,created_at,updated_at
		FROM bookings WHERE 1=1`
	args := make([]interface{}, 0, 8)
	if !admin && userID > 0 {
		q += " AND user_id=?"
		args = append(args, userID)
	}
	if roomID > 0 {
		q += " AND room_id=?"
		args = append(args, roomID)
	}
	if status != "" {
		q += " AND status=?"
		args = append(args, status)
	}
	if !startFrom.IsZero() {
		q += " AND end_time>=?"
		args = append(args, startFrom)
	}
	if !endTo.IsZero() {
		q += " AND start_time<=?"
		args = append(args, endTo)
	}
	q += " ORDER BY start_time DESC"
	rows, err := svc.store.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]models.Booking, 0)
	for rows.Next() {
		var b models.Booking
		var checkedIn int
		if err := rows.Scan(&b.ID, &b.RoomID, &b.UserID, &b.UserName, &b.StartTime, &b.EndTime, &b.Topic,
			&b.Attendees, &b.Status, &checkedIn, &b.CheckInTime, &b.BookingCode, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.CheckedIn = checkedIn == 1
		list = append(list, b)
	}
	return list, nil
}

func (svc *BookingService) ListRange(start, end time.Time) ([]models.Booking, error) {
	rows, err := svc.store.DB.Query(`
		SELECT id,room_id,user_id,user_name,start_time,end_time,topic,attendees,status,checked_in,check_in_time,booking_code,created_at,updated_at
		FROM bookings WHERE status IN ('booked','ongoing') AND start_time < ? AND end_time > ?
		ORDER BY start_time`, end, start)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]models.Booking, 0)
	for rows.Next() {
		var b models.Booking
		var checkedIn int
		if err := rows.Scan(&b.ID, &b.RoomID, &b.UserID, &b.UserName, &b.StartTime, &b.EndTime, &b.Topic,
			&b.Attendees, &b.Status, &checkedIn, &b.CheckInTime, &b.BookingCode, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.CheckedIn = checkedIn == 1
		list = append(list, b)
	}
	return list, nil
}

func (svc *BookingService) CheckIn(idOrCode string, userID int64, isAdmin bool) (*models.Booking, error) {
	var b *models.Booking
	var err error
	if len(idOrCode) == 8 {
		b, err = svc.GetByCode(idOrCode)
	} else {
		var id int64
		fmt.Sscanf(idOrCode, "%d", &id)
		b, err = svc.Get(id)
	}
	if err != nil {
		return nil, err
	}
	now := svc.store.NowUTC()
	if now.Before(b.StartTime.Add(-15 * time.Minute)) {
		return nil, fmt.Errorf("%w: 签到最早在开始前15分钟", ErrWindow)
	}
	if now.After(b.EndTime.Add(15 * time.Minute)) {
		return nil, fmt.Errorf("%w: 签到最晚在结束后15分钟", ErrWindow)
	}
	if b.Status != models.BookingStatusBooked && b.Status != models.BookingStatusOngoing {
		return nil, fmt.Errorf("当前状态 %s 不能签到", b.Status)
	}
	if !isAdmin && b.UserID != userID {
		return nil, ErrPermission
	}
	now2 := now
	_, err = svc.store.DB.Exec(
		"UPDATE bookings SET checked_in=1, check_in_time=?, updated_at=? WHERE id=?",
		now2, now2, b.ID,
	)
	if err != nil {
		return nil, err
	}
	b.CheckedIn = true
	b.CheckInTime = &now
	svc.sseBus.Broadcast(buildSSEEvent("booking.checkedin", map[string]interface{}{"id": b.ID, "checked_in": true}))
	return b, nil
}

func (svc *BookingService) Cancel(id int64, userID int64, isAdmin bool, reason string) (*models.Booking, error) {
	b, err := svc.Get(id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && b.UserID != userID {
		return nil, ErrPermission
	}
	if b.Status == models.BookingStatusCanceled || b.Status == models.BookingStatusCompleted || b.Status == models.BookingStatusTimeout {
		return nil, fmt.Errorf("当前状态 %s 不能取消", b.Status)
	}
	now := svc.store.NowUTC()
	tx, err := svc.store.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.Exec("UPDATE bookings SET status='canceled', updated_at=? WHERE id=?", now, b.ID)
	if err != nil {
		return nil, err
	}
	tx.Exec("UPDATE device_commands SET status='done' WHERE booking_id=? AND status='pending'", b.ID)
	svc.enqueueNotification(tx, b.UserID, b.ID, "canceled", fmt.Sprintf("会议「%s」已取消: %s", b.Topic, reason))
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	b.Status = models.BookingStatusCanceled
	svc.sseBus.Broadcast(buildSSEEvent("booking.canceled", map[string]interface{}{"id": b.ID, "status": models.BookingStatusCanceled}))
	return b, nil
}

func (svc *BookingService) Update(id int64, userID int64, isAdmin bool, topic string, startTime, endTime time.Time, attendees int) (*models.Booking, error) {
	b, err := svc.Get(id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && b.UserID != userID {
		return nil, ErrPermission
	}
	if b.Status != models.BookingStatusBooked {
		return nil, fmt.Errorf("只有已预定状态可以修改,当前:%s", b.Status)
	}
	now := svc.store.NowUTC()
	if endTime.Before(now) {
		return nil, ErrPast
	}
	if !endTime.After(startTime) {
		return nil, ErrRange
	}
	room, _ := NewRoomService(svc.store).Get(b.RoomID)
	if attendees > room.Capacity {
		return nil, ErrCapacity
	}

	tx, err := svc.store.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var conflictID int64
	err = tx.QueryRow(`
		SELECT id FROM bookings
		WHERE room_id=? AND status IN ('booked','ongoing') AND id != ?
			AND start_time < ? AND end_time > ?
		LIMIT 1`, b.RoomID, b.ID, endTime, startTime,
	).Scan(&conflictID)
	if err == nil {
		return nil, ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	_, err = tx.Exec(
		"UPDATE bookings SET topic=?, start_time=?, end_time=?, attendees=?, updated_at=? WHERE id=?",
		topic, startTime, endTime, attendees, now, b.ID,
	)
	if err != nil {
		return nil, err
	}
	tx.Exec("DELETE FROM device_commands WHERE booking_id=? AND status='pending'", b.ID)
	svc.scheduleDeviceCommands(tx, room, b.ID, startTime, endTime)
	svc.enqueueNotification(tx, b.UserID, b.ID, "updated", fmt.Sprintf("会议「%s」信息已更新", topic))
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	b.Topic = topic
	b.StartTime = startTime
	b.EndTime = endTime
	b.Attendees = attendees
	b.UpdatedAt = now
	svc.sseBus.Broadcast(buildSSEEvent("booking.updated", b))
	return b, nil
}

func (svc *BookingService) AdminDelete(id int64) error {
	_, err := svc.store.DB.Exec("DELETE FROM bookings WHERE id=?", id)
	if err == nil {
		svc.sseBus.Broadcast(buildSSEEvent("booking.deleted", map[string]interface{}{"id": id}))
	}
	return err
}

func (svc *BookingService) Stats(from, to time.Time) (map[string]interface{}, error) {
	data := make(map[string]interface{})
	rows, err := svc.store.DB.Query(`
		SELECT r.id, r.name, COUNT(b.id),
		       COALESCE(SUM(strftime('%s',b.end_time)-strftime('%s',b.start_time)),0)
		FROM rooms r LEFT JOIN bookings b ON r.id=b.room_id AND b.status NOT IN ('canceled','timeout')
			AND b.start_time >= ? AND b.start_time < ?
		GROUP BY r.id, r.name`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type roomStat struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		Count      int    `json:"count"`
		DurationS  int    `json:"duration_seconds"`
	}
	roomStats := make([]roomStat, 0)
	for rows.Next() {
		var s roomStat
		rows.Scan(&s.ID, &s.Name, &s.Count, &s.DurationS)
		roomStats = append(roomStats, s)
	}
	data["rooms"] = roomStats

	hourRows, err := svc.store.DB.Query(`
		SELECT CAST(strftime('%H',start_time) AS INTEGER), COUNT(*)
		FROM bookings WHERE status NOT IN ('canceled','timeout')
			AND start_time >= ? AND start_time < ?
		GROUP BY 1`, from, to)
	if err != nil {
		return nil, err
	}
	defer hourRows.Close()
	hours := make(map[int]int, 24)
	for hourRows.Next() {
		var h, c int
		hourRows.Scan(&h, &c)
		hours[h] = c
	}
	data["hours"] = hours

	var totalBookings, totalMinutes, timeoutCount, canceledCount int
	svc.store.DB.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM((strftime('%s',end_time)-strftime('%s',start_time))/60),0),
		       SUM(CASE WHEN status='timeout' THEN 1 ELSE 0 END),
		       SUM(CASE WHEN status='canceled' THEN 1 ELSE 0 END)
		FROM bookings WHERE start_time >= ? AND start_time < ?`, from, to,
	).Scan(&totalBookings, &totalMinutes, &timeoutCount, &canceledCount)
	data["total_bookings"] = totalBookings
	data["total_minutes"] = totalMinutes
	data["timeout_count"] = timeoutCount
	data["canceled_count"] = canceledCount

	return data, nil
}
