package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Addr      string
	DBPath    string
	TickEvery time.Duration
}

func Load() Config {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":18080"
	}
	db := os.Getenv("DB_PATH")
	if db == "" {
		db = "./tasks.db"
	}
	ms := 10000
	if v, err := strconv.Atoi(os.Getenv("TICK_INTERVAL_MS")); err == nil && v > 0 {
		ms = v
	}
	return Config{Addr: addr, DBPath: db, TickEvery: time.Duration(ms) * time.Millisecond}
}
