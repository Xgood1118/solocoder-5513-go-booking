package config

import (
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

type DailyWriter struct {
	mu       sync.Mutex
	dir      string
	file     *os.File
	curDate  string
	writers  zerolog.LevelWriter
}

func NewDailyWriter(logDir string) (*DailyWriter, error) {
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	dw := &DailyWriter{dir: logDir}
	if err := dw.rotate(); err != nil {
		return nil, err
	}
	go dw.rotateLoop()
	return dw, nil
}

func (d *DailyWriter) rotate() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	date := time.Now().Format("2006-01-02")
	if date == d.curDate && d.file != nil {
		return nil
	}
	path := filepath.Join(d.dir, date+".log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if d.file != nil {
		d.file.Close()
	}
	d.file = f
	d.curDate = date
	multi := zerolog.MultiLevelWriter(zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: time.RFC3339}, f)
	d.writers = zerolog.LevelWriterAdapter{Writer: multi}
	return nil
}

func (d *DailyWriter) Write(p []byte) (int, error) {
	_ = d.rotate()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.writers.Write(p)
}

func (d *DailyWriter) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	_ = d.rotate()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.writers.WriteLevel(level, p)
}

func (d *DailyWriter) rotateLoop() {
	t := time.NewTicker(1 * time.Minute)
	defer t.Stop()
	for range t.C {
		_ = d.rotate()
	}
}

func (d *DailyWriter) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file != nil {
		return d.file.Close()
	}
	return nil
}

func InitLogger(logDir string) (zerolog.Logger, io.Closer, error) {
	dw, err := NewDailyWriter(logDir)
	if err != nil {
		return zerolog.Logger{}, nil, err
	}
	logger := zerolog.New(dw).With().Timestamp().Caller().Logger()
	return logger, dw, nil
}
