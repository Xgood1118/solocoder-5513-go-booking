package main

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"go-booking/internal/auth"
	"go-booking/internal/config"
	"go-booking/internal/db"
	"go-booking/internal/handlers"
	"go-booking/internal/middleware"
	"go-booking/internal/services"
	"go-booking/internal/worker"
)

func main() {
	cfg := config.Load()

	logger, logCloser, err := config.InitLogger(cfg.LogDir)
	if err != nil {
		panic("init logger: " + err.Error())
	}
	defer logCloser.Close()
	zerolog.DefaultContextLogger = &logger

	logger.Info().Str("db_path", cfg.DBPath).Msg("starting booking system")

	store, err := db.NewStore(cfg.DBPath, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("init db")
	}
	defer store.Close()

	authSvc := auth.NewService(cfg.JWTSecret)
	sseBus := services.NewSSEBus()
	userSvc := services.NewUserService(store)
	roomSvc := services.NewRoomService(store)
	bookingSvc := services.NewBookingService(store, logger, sseBus)

	api := &handlers.API{
		Cfg:        cfg,
		AuthSvc:    authSvc,
		UserSvc:    userSvc,
		RoomSvc:    roomSvc,
		BookingSvc: bookingSvc,
		SSEBus:     sseBus,
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(ginLogger(&logger), gin.Recovery())

	r.Static("/static", "./static")

	tpl := template.New("").Funcs(template.FuncMap{
		"json": func(v interface{}) template.JS {
			b, _ := json.Marshal(v)
			return template.JS(b)
		},
	})
	tpl, err = loadTemplates(tpl, "./templates")
	if err != nil {
		logger.Fatal().Err(err).Msg("load templates")
	}
	r.SetHTMLTemplate(tpl)

	authMw := middleware.JWTAuth(authSvc)
	adminMw := middleware.AdminRequired()

	r.GET("/login", api.LoginPage)
	r.POST("/api/login/mock", api.MockLogin)
	r.GET("/checkin", api.CheckinPage)
	r.POST("/api/checkin/quick/:code", api.QuickCheckIn)

	appGrp := r.Group("/", authMw)
	{
		appGrp.GET("/", api.HomePage)
		appGrp.GET("/calendar", api.CalendarPage)
		appGrp.GET("/bookings/:id", api.BookingDetailPage)
		appGrp.GET("/admin", adminMw, api.AdminPage)
		appGrp.POST("/logout", api.Logout)
	}

	apiGrp := r.Group("/api", authMw)
	{
		apiGrp.GET("/me", api.Me)
		apiGrp.PUT("/me/timezone", api.UpdateTimezone)
		apiGrp.GET("/sse", api.SSEStream)

		apiGrp.GET("/rooms", api.ListRooms)
		apiGrp.GET("/rooms/:id", api.GetRoom)

		apiGrp.GET("/bookings", api.ListBookings)
		apiGrp.GET("/bookings/range", api.ListBookingsRange)
		apiGrp.GET("/bookings/:id", api.GetBooking)
		apiGrp.POST("/bookings", api.CreateBooking)
		apiGrp.PUT("/bookings/:id", api.UpdateBooking)
		apiGrp.POST("/bookings/:id/cancel", api.CancelBooking)

		apiGrp.POST("/checkin", api.CheckIn)

		admGrp := apiGrp.Group("/admin", adminMw)
		{
			admGrp.POST("/rooms", api.CreateRoom)
			admGrp.PUT("/rooms/:id", api.UpdateRoom)
			admGrp.DELETE("/rooms/:id", api.DeleteRoom)

			admGrp.DELETE("/bookings/:id", api.AdminDeleteBooking)

			admGrp.GET("/stats", api.Stats)
			admGrp.GET("/users", api.ListUsers)
			admGrp.PUT("/users/:id/admin", api.SetUserAdmin)
		}
	}

	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.Redirect(http.StatusFound, "/")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := worker.New(store, logger, bookingSvc, sseBus)
	go w.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.ServerAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info().Str("addr", cfg.ServerAddr).Msg("http server listening")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal().Err(err).Msg("server error")
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logger.Info().Str("signal", sig.String()).Msg("shutdown signal received")

	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error().Err(err).Msg("server shutdown error")
	}

	logger.Info().Msg("booking system stopped cleanly")
}

func loadTemplates(tpl *template.Template, dir string) (*template.Template, error) {
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(info.Name(), ".html") {
			if _, err := tpl.ParseFiles(path); err != nil {
				return err
			}
		}
		return nil
	})
	return tpl, err
}

func ginLogger(logger *zerolog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery
		c.Next()
		if len(c.Errors) > 0 {
			for _, e := range c.Errors.Errors() {
				logger.Error().Str("err", e).Msg("gin error")
			}
		}
		dur := time.Since(start)
		status := c.Writer.Status()
		l := logger.Info()
		if status >= 500 {
			l = logger.Error()
		} else if status >= 400 {
			l = logger.Warn()
		}
		l.Str("method", c.Request.Method).
			Str("path", path).
			Str("query", query).
			Int("status", status).
			Dur("latency", dur).
			Str("client", c.ClientIP()).
			Msg("http")
	}
}
