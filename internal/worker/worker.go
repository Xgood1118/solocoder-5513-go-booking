package worker

import (
	"context"
	"time"

	"github.com/rs/zerolog"
	"go-booking/internal/db"
	"go-booking/internal/models"
	"go-booking/internal/services"
)

type Worker struct {
	store    *db.Store
	log      zerolog.Logger
	bookingSvc *services.BookingService
	sseBus   *services.SSEBus
}

func New(s *db.Store, log zerolog.Logger, bkSvc *services.BookingService, bus *services.SSEBus) *Worker {
	return &Worker{store: s, log: log, bookingSvc: bkSvc, sseBus: bus}
}

func (w *Worker) Run(ctx context.Context) {
	w.log.Info().Msg("worker started")

	statusTicker := time.NewTicker(30 * time.Second)
	defer statusTicker.Stop()

	timeoutTicker := time.NewTicker(1 * time.Minute)
	defer timeoutTicker.Stop()

	cmdTicker := time.NewTicker(10 * time.Second)
	defer cmdTicker.Stop()

	notifTicker := time.NewTicker(1 * time.Minute)
	defer notifTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.log.Info().Msg("worker shutting down")
			return
		case <-statusTicker.C:
			w.advanceStatus()
		case <-timeoutTicker.C:
			w.checkTimeout()
		case <-cmdTicker.C:
			w.processDeviceCommands()
		case <-notifTicker.C:
			w.sendReminders()
		}
	}
}

func (w *Worker) advanceStatus() {
	now := w.store.NowUTC()
	rows, err := w.store.DB.Query(`
		SELECT id, status, start_time, end_time, user_id, topic
		FROM bookings
		WHERE status IN ('booked','ongoing')
	`)
	if err != nil {
		w.log.Error().Err(err).Msg("advanceStatus query")
		return
	}
	defer rows.Close()
	type bk struct {
		ID        int64
		Status    string
		StartTime time.Time
		EndTime   time.Time
		UserID    int64
		Topic     string
	}
	updates := make([]bk, 0)
	for rows.Next() {
		var b bk
		rows.Scan(&b.ID, &b.Status, &b.StartTime, &b.EndTime, &b.UserID, &b.Topic)
		updates = append(updates, b)
	}
	for _, b := range updates {
		switch {
		case b.Status == models.BookingStatusBooked && now.After(b.StartTime) && now.Before(b.EndTime):
			if _, err := w.store.DB.Exec("UPDATE bookings SET status='ongoing', updated_at=? WHERE id=?", now, b.ID); err == nil {
				w.log.Info().Int64("id", b.ID).Msg("status -> ongoing")
				w.sseBus.Broadcast(services.SSEEvent{Event: "booking.status", Data: map[string]interface{}{"id": b.ID, "status": models.BookingStatusOngoing}})
				w.enqueueNotifDirect(b.UserID, b.ID, "ongoing", "会议「"+b.Topic+"」已开始")
			}
		case (b.Status == models.BookingStatusOngoing || b.Status == models.BookingStatusBooked) && now.After(b.EndTime):
			if _, err := w.store.DB.Exec("UPDATE bookings SET status='completed', updated_at=? WHERE id=?", now, b.ID); err == nil {
				w.log.Info().Int64("id", b.ID).Msg("status -> completed")
				w.sseBus.Broadcast(services.SSEEvent{Event: "booking.status", Data: map[string]interface{}{"id": b.ID, "status": models.BookingStatusCompleted}})
				w.enqueueNotifDirect(b.UserID, b.ID, "completed", "会议「"+b.Topic+"」已结束")
			}
		}
	}
}

func (w *Worker) checkTimeout() {
	now := w.store.NowUTC()
	cutoff := now.Add(-15 * time.Minute)
	rows, err := w.store.DB.Query(`
		SELECT id, user_id, topic, room_id
		FROM bookings
		WHERE status='booked' AND checked_in=0 AND start_time < ? AND start_time > ?
	`, cutoff, now.Add(-24*time.Hour))
	if err != nil {
		w.log.Error().Err(err).Msg("checkTimeout query")
		return
	}
	defer rows.Close()
	ids := make([]int64, 0)
	rooms := make([]int64, 0)
	users := make([]int64, 0)
	topics := make([]string, 0)
	for rows.Next() {
		var id, uid, rid int64
		var topic string
		rows.Scan(&id, &uid, &topic, &rid)
		ids = append(ids, id)
		rooms = append(rooms, rid)
		users = append(users, uid)
		topics = append(topics, topic)
	}
	for i, id := range ids {
		tx, err := w.store.DB.Begin()
		if err != nil {
			continue
		}
		_, err = tx.Exec("UPDATE bookings SET status='timeout', updated_at=? WHERE id=?", now, id)
		if err != nil {
			tx.Rollback()
			continue
		}
		tx.Exec("UPDATE device_commands SET status='done' WHERE booking_id=? AND status='pending'", id)
		tx.Exec(`INSERT INTO notifications(user_id,booking_id,type,message,sent,created_at)
			VALUES(?,?,?,?,0,?)`, users[i], id, "timeout", "会议「"+topics[i]+"」超时未到已自动释放", now)
		if err := tx.Commit(); err == nil {
			w.log.Info().Int64("id", id).Msg("status -> timeout (no show)")
			w.sseBus.Broadcast(services.SSEEvent{Event: "booking.status", Data: map[string]interface{}{"id": id, "status": models.BookingStatusTimeout}})
			w.sseBus.SendToUser(users[i], services.SSEEvent{Event: "notification", Data: map[string]interface{}{"type": "timeout", "message": "会议「" + topics[i] + "」超时未到已自动释放", "booking_id": id}})
		} else {
			tx.Rollback()
		}
	}
}

func (w *Worker) processDeviceCommands() {
	now := w.store.NowUTC()
	rows, err := w.store.DB.Query(`
		SELECT id, command, device_type, action, room_id, booking_id
		FROM device_commands
		WHERE status='pending' AND scheduled_at <= ?
		LIMIT 20`, now)
	if err != nil {
		w.log.Error().Err(err).Msg("processDeviceCommands query")
		return
	}
	defer rows.Close()
	type cmd struct {
		ID         int64
		Command    string
		DeviceType int
		Action     string
		RoomID     int64
		BookingID  int64
	}
	cmds := make([]cmd, 0)
	for rows.Next() {
		var c cmd
		rows.Scan(&c.ID, &c.Command, &c.DeviceType, &c.Action, &c.RoomID, &c.BookingID)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		w.log.Info().
			Int64("cmd_id", c.ID).
			Int64("room", c.RoomID).
			Int("device", c.DeviceType).
			Str("action", c.Action).
			Msg("executing device command")
		time.Sleep(200 * time.Millisecond)
		status := models.CmdStatusDone
		executed := now
		_, err := w.store.DB.Exec(
			"UPDATE device_commands SET status=?, executed_at=? WHERE id=?",
			status, executed, c.ID,
		)
		if err != nil {
			w.log.Error().Err(err).Int64("cmd_id", c.ID).Msg("cmd update failed")
		}
	}
}

func (w *Worker) sendReminders() {
	now := w.store.NowUTC()
	start := now.Add(15 * time.Minute)
	end := now.Add(16 * time.Minute)
	rows, err := w.store.DB.Query(`
		SELECT id, user_id, topic, start_time
		FROM bookings
		WHERE status='booked' AND start_time >= ? AND start_time < ?
	`, start, end)
	if err != nil {
		w.log.Error().Err(err).Msg("sendReminders query")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, uid int64
		var topic string
		var st time.Time
		rows.Scan(&id, &uid, &topic, &st)
		w.enqueueNotifDirect(uid, id, "reminder", "15分钟后开始: 「"+topic+"」请准时参加")
	}
}

func (w *Worker) enqueueNotifDirect(userID, bookingID int64, typ, msg string) {
	now := w.store.NowUTC()
	w.store.DB.Exec(
		`INSERT INTO notifications(user_id,booking_id,type,message,sent,created_at) VALUES(?,?,?,?,0,?)`,
		userID, bookingID, typ, msg, now,
	)
	w.sseBus.SendToUser(userID, services.SSEEvent{Event: "notification", Data: map[string]interface{}{
		"type":       typ,
		"message":    msg,
		"booking_id": bookingID,
	}})
}
