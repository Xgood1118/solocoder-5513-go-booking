package models

import "time"

const (
	BookingStatusBooked   = "booked"
	BookingStatusOngoing  = "ongoing"
	BookingStatusCompleted = "completed"
	BookingStatusCanceled  = "canceled"
	BookingStatusTimeout  = "timeout"
)

const (
	DeviceProjector  = 1 << 0
	DeviceTV         = 1 << 1
	DeviceVideoConf = 1 << 2
	DeviceWhiteboard   = 1 << 3
)

var DeviceNames = map[int]string{
	DeviceProjector:  "投影",
	DeviceTV:         "电视",
	DeviceVideoConf: "视频会议",
	DeviceWhiteboard:   "白板",
}

type Room struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Floor      int       `json:"floor"`
	Capacity   int       `json:"capacity"`
	Devices    int       `json:"devices"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (r *Room) DeviceList() []string {
	list := make([]string, 0, 4)
	for bit, name := range DeviceNames {
		if r.Devices&bit != 0 {
			list = append(list, name)
		}
	}
	return list
}

type Booking struct {
	ID           int64     `json:"id"`
	RoomID       int64     `json:"room_id"`
	UserID       int64     `json:"user_id"`
	UserName     string    `json:"user_name"`
	StartTime    time.Time `json:"start_time"`
	EndTime      time.Time `json:"end_time"`
	Topic        string    `json:"topic"`
	Attendees    int       `json:"attendees"`
	Status       string    `json:"status"`
	CheckedIn    bool      `json:"checked_in"`
	CheckInTime  *time.Time `json:"check_in_time,omitempty"`
	BookingCode  string    `json:"booking_code"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type User struct {
	ID           int64     `json:"id"`
	WechatUserID string    `json:"wechat_user_id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	IsAdmin      bool      `json:"is_admin"`
	Timezone     string    `json:"timezone"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type DeviceCommand struct {
	ID         int64     `json:"id"`
	RoomID     int64     `json:"room_id"`
	BookingID  int64     `json:"booking_id"`
	Command    string    `json:"command"`
	DeviceType int       `json:"device_type"`
	Action     string    `json:"action"`
	Status     string    `json:"status"`
	ExecutedAt *time.Time `json:"executed_at,omitempty"`
	ScheduledAt time.Time `json:"scheduled_at"`
	CreatedAt  time.Time `json:"created_at"`
}

const (
	CmdStatusPending  = "pending"
	CmdStatusDone     = "done"
	CmdStatusFailed = "failed"
)

type Notification struct {
	ID        int64
	UserID    int64
	BookingID int64
	Type      string
	Message   string
	Sent      bool
	CreatedAt time.Time
}
