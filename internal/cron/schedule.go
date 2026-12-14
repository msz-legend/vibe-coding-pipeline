package cron

import (
	"time"

	"github.com/robfig/cron/v3"
)

// Parse parses a standard 5-field cron expression (minute hour dom month dow).
func Parse(expr string) (cron.Schedule, error) {
	return cron.ParseStandard(expr)
}

// Next returns the first occurrence strictly after t (expected UTC).
func Next(expr string, t time.Time) (time.Time, error) {
	sched, err := Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	return sched.Next(t).UTC(), nil
}
