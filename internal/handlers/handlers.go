package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go-booking/internal/auth"
	"go-booking/internal/config"
	"go-booking/internal/middleware"
	"go-booking/internal/models"
	"go-booking/internal/services"
)

type API struct {
	Cfg         *config.Config
	AuthSvc     *auth.Service
	UserSvc     *services.UserService
	RoomSvc     *services.RoomService
	BookingSvc  *services.BookingService
	SSEBus      *services.SSEBus
}

func (h *API) LoginPage(c *gin.Context) {
	c.HTML(http.StatusOK, "login.html", gin.H{
		"users": []map[string]interface{}{
			{"uid": "wx_admin", "name": "管理员 (admin@company.com)", "role": "管理员"},
			{"uid": "wx_zhangsan", "name": "张三 (zhangsan@company.com)", "role": "员工"},
			{"uid": "wx_lisi", "name": "李四 (lisi@company.com)", "role": "员工"},
		},
	})
}

func (h *API) MockLogin(c *gin.Context) {
	var req struct {
		WechatUserID string `json:"wechat_user_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	names := map[string]string{
		"wx_admin":    "管理员",
		"wx_zhangsan": "张三",
		"wx_lisi":     "李四",
	}
	emails := map[string]string{
		"wx_admin":    "admin@company.com",
		"wx_zhangsan": "zhangsan@company.com",
		"wx_lisi":     "lisi@company.com",
	}
	name := names[req.WechatUserID]
	if name == "" {
		name = "用户-" + req.WechatUserID
	}
	email := emails[req.WechatUserID]
	if email == "" {
		email = req.WechatUserID + "@company.com"
	}
	u, err := h.UserSvc.UpsertByWechat(req.WechatUserID, name, email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "登录失败: " + err.Error()})
		return
	}
	tok, exp, err := h.AuthSvc.GenerateToken(u)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Token失败"})
		return
	}
	c.SetCookie("jwt", tok, int(time.Until(exp).Seconds()), "/", "", false, true)
	c.JSON(http.StatusOK, gin.H{
		"token":      tok,
		"expires_at": exp,
		"user":       u,
	})
}

func (h *API) Logout(c *gin.Context) {
	c.SetCookie("jwt", "", -1, "/", "", false, true)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *API) Me(c *gin.Context) {
	cl := middleware.MustClaims(c)
	u, err := h.UserSvc.Get(cl.UserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *API) UpdateTimezone(c *gin.Context) {
	var req struct {
		Timezone string `json:"timezone" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	cl := middleware.MustClaims(c)
	if err := h.UserSvc.UpdateTimezone(cl.UserID, req.Timezone); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *API) HomePage(c *gin.Context) {
	cl := middleware.MustClaims(c)
	c.HTML(http.StatusOK, "index.html", gin.H{
		"user": map[string]interface{}{
			"id":       cl.UserID,
			"name":     cl.Name,
			"is_admin": cl.IsAdmin,
		},
	})
}

func (h *API) CalendarPage(c *gin.Context) {
	cl := middleware.MustClaims(c)
	c.HTML(http.StatusOK, "calendar.html", gin.H{
		"user": map[string]interface{}{
			"id":       cl.UserID,
			"name":     cl.Name,
			"is_admin": cl.IsAdmin,
		},
	})
}

func (h *API) BookingDetailPage(c *gin.Context) {
	cl := middleware.MustClaims(c)
	c.HTML(http.StatusOK, "booking.html", gin.H{
		"user": map[string]interface{}{
			"id":       cl.UserID,
			"name":     cl.Name,
			"is_admin": cl.IsAdmin,
		},
		"booking_id": c.Param("id"),
	})
}

func (h *API) CheckinPage(c *gin.Context) {
	c.HTML(http.StatusOK, "checkin.html", gin.H{})
}

func (h *API) AdminPage(c *gin.Context) {
	cl := middleware.MustClaims(c)
	c.HTML(http.StatusOK, "admin.html", gin.H{
		"user": map[string]interface{}{
			"id":       cl.UserID,
			"name":     cl.Name,
			"is_admin": cl.IsAdmin,
		},
	})
}

func (h *API) ListRooms(c *gin.Context) {
	floor, _ := strconv.Atoi(c.Query("floor"))
	capacity, _ := strconv.Atoi(c.Query("capacity"))
	devices, _ := strconv.Atoi(c.Query("devices"))
	onlyEnabled := c.Query("disabled") != "1"
	list, err := h.RoomSvc.List(floor, capacity, devices, onlyEnabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *API) GetRoom(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	r, err := h.RoomSvc.Get(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, r)
}

func (h *API) CreateRoom(c *gin.Context) {
	var r models.Room
	if err := c.ShouldBindJSON(&r); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误: " + err.Error()})
		return
	}
	if err := h.RoomSvc.Create(&r); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, r)
}

func (h *API) UpdateRoom(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var r models.Room
	if err := c.ShouldBindJSON(&r); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误: " + err.Error()})
		return
	}
	r.ID = id
	if err := h.RoomSvc.Update(&r); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, r)
}

func (h *API) DeleteRoom(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.RoomSvc.Delete(id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t, nil
		}
	}
	if t, err := time.ParseInLocation(time.RFC3339, s, time.UTC); err == nil {
		return t, nil
	}
	return time.Time{}, errors.New("无法解析时间: " + s)
}

func (h *API) CreateBooking(c *gin.Context) {
	cl := middleware.MustClaims(c)
	var req struct {
		RoomID    int64  `json:"room_id" binding:"required"`
		StartTime string `json:"start_time" binding:"required"`
		EndTime   string `json:"end_time" binding:"required"`
		Topic     string `json:"topic" binding:"required"`
		Attendees int    `json:"attendees"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误: " + err.Error()})
		return
	}
	st, err := parseTime(req.StartTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "start_time错误: " + err.Error()})
		return
	}
	et, err := parseTime(req.EndTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "end_time错误: " + err.Error()})
		return
	}
	if req.Attendees <= 0 {
		req.Attendees = 1
	}
	b, err := h.BookingSvc.Create(services.CreateBookingParams{
		RoomID:    req.RoomID,
		UserID:    cl.UserID,
		UserName:  cl.Name,
		StartTime: st,
		EndTime:   et,
		Topic:     req.Topic,
		Attendees: req.Attendees,
	})
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, services.ErrConflict) {
			code = http.StatusConflict
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *API) GetBooking(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	b, err := h.BookingSvc.Get(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *API) ListBookings(c *gin.Context) {
	cl := middleware.MustClaims(c)
	roomID, _ := strconv.ParseInt(c.Query("room_id"), 10, 64)
	status := c.Query("status")
	from, _ := parseTime(c.Query("from"))
	to, _ := parseTime(c.Query("to"))
	list, err := h.BookingSvc.List(cl.UserID, roomID, status, from, to, cl.IsAdmin)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *API) ListBookingsRange(c *gin.Context) {
	from, _ := parseTime(c.Query("from"))
	to, _ := parseTime(c.Query("to"))
	if from.IsZero() {
		from = time.Now().UTC().Add(-24 * time.Hour)
	}
	if to.IsZero() {
		to = time.Now().UTC().Add(7 * 24 * time.Hour)
	}
	list, err := h.BookingSvc.ListRange(from, to)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *API) UpdateBooking(c *gin.Context) {
	cl := middleware.MustClaims(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Topic     string `json:"topic" binding:"required"`
		StartTime string `json:"start_time" binding:"required"`
		EndTime   string `json:"end_time" binding:"required"`
		Attendees int    `json:"attendees"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误: " + err.Error()})
		return
	}
	st, err := parseTime(req.StartTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	et, err := parseTime(req.EndTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	b, err := h.BookingSvc.Update(id, cl.UserID, cl.IsAdmin, req.Topic, st, et, req.Attendees)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, services.ErrConflict) {
			code = http.StatusConflict
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *API) CancelBooking(c *gin.Context) {
	cl := middleware.MustClaims(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Reason string `json:"reason"`
	}
	c.ShouldBindJSON(&req)
	if req.Reason == "" {
		req.Reason = "用户取消"
	}
	b, err := h.BookingSvc.Cancel(id, cl.UserID, cl.IsAdmin, req.Reason)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *API) AdminDeleteBooking(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.BookingSvc.AdminDelete(id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *API) CheckIn(c *gin.Context) {
	cl := middleware.MustClaims(c)
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	b, err := h.BookingSvc.CheckIn(req.Code, cl.UserID, cl.IsAdmin)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *API) QuickCheckIn(c *gin.Context) {
	code := c.Param("code")
	b, err := h.BookingSvc.GetByCode(code)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	now := time.Now().UTC()
	if now.Before(b.StartTime.Add(-15 * time.Minute)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("签到时间未到(最早 %s)", b.StartTime.Add(-15*time.Minute).Format("01-02 15:04"))})
		return
	}
	if now.After(b.EndTime.Add(15 * time.Minute)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "签到时间已过"})
		return
	}
	b2, err := h.BookingSvc.CheckIn(code, b.UserID, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b2)
}

func (h *API) Stats(c *gin.Context) {
	from, err := parseTime(c.Query("from"))
	if err != nil || from.IsZero() {
		from = time.Now().UTC().AddDate(0, 0, -30)
	}
	to, err := parseTime(c.Query("to"))
	if err != nil || to.IsZero() {
		to = time.Now().UTC().AddDate(0, 0, 1)
	}
	data, err := h.BookingSvc.Stats(from, to)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

func (h *API) ListUsers(c *gin.Context) {
	list, err := h.UserSvc.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *API) SetUserAdmin(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		IsAdmin bool `json:"is_admin"`
	}
	c.ShouldBindJSON(&req)
	if err := h.UserSvc.SetAdmin(id, req.IsAdmin); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *API) SSEStream(c *gin.Context) {
	cl := middleware.MustClaims(c)
	client := h.SSEBus.Subscribe(cl.UserID)
	defer h.SSEBus.Unsubscribe(cl.UserID, client)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "streaming not supported"})
		return
	}

	fmt.Fprintf(c.Writer, "event: connected\ndata: {\"user_id\":%d}\n\n", cl.UserID)
	flusher.Flush()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case msg, open := <-client.Send:
			if !open {
				return
			}
			fmt.Fprint(c.Writer, msg)
			flusher.Flush()
		}
	}
}
