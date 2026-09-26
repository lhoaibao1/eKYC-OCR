package usage

import "time"

func Day(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func Minute(t time.Time) time.Time {
	return t.UTC().Truncate(time.Minute)
}
