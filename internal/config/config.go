package config

import (
	"os"
	"strconv"
)

type Config struct {
	DBPath        string
	JWTSecret     string
	ServerPort    int
	ServerAddr    string
	LogDir        string
	CORSDomain   string
	WechatCorpID string
	WechatSecret string
}

func Load() *Config {
	return &Config{
		DBPath:        getEnv("DB_PATH", "./booking.db"),
		JWTSecret:     getEnv("JWT_SECRET", "booking-secret-key-change-in-production"),
		ServerPort:    getEnvInt("PORT", 8080),
		ServerAddr:    getEnv("SERVER_ADDR", ":8080"),
		LogDir:        getEnv("LOG_DIR", "./logs"),
		CORSDomain:   getEnv("CORS_DOMAIN", "*"),
		WechatCorpID: getEnv("WECHAT_CORP_ID", ""),
		WechatSecret: getEnv("WECHAT_SECRET", ""),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v, ok := os.LookupEnv(key); ok {
		if iv, err := strconv.Atoi(v); err == nil {
			return iv
		}
	}
	return fallback
}
