package jobs

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronExpr parses standard 5-field cron expressions: minute hour dom month dow.
type CronExpr struct {
	min   [60]bool
	hour  [24]bool
	dom   [32]bool
	month [13]bool
	dow   [7]bool
}

func ParseCron(expr string) (*CronExpr, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron %q: expected 5 fields", expr)
	}
	var c CronExpr
	if err := parseField(fields[0], 0, 59, c.min[:]); err != nil {
		return nil, fmt.Errorf("cron minute: %w", err)
	}
	if err := parseField(fields[1], 0, 23, c.hour[:]); err != nil {
		return nil, fmt.Errorf("cron hour: %w", err)
	}
	if err := parseField(fields[2], 1, 31, c.dom[:]); err != nil {
		return nil, fmt.Errorf("cron dom: %w", err)
	}
	if err := parseField(fields[3], 1, 12, c.month[:]); err != nil {
		return nil, fmt.Errorf("cron month: %w", err)
	}
	if err := parseField(fields[4], 0, 6, c.dow[:]); err != nil {
		return nil, fmt.Errorf("cron dow: %w", err)
	}
	return &c, nil
}

func parseField(spec string, minV, maxV int, dst []bool) error {
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty segment")
		}
		step := 1
		rangePart := part
		if base, stepStr, ok := strings.Cut(part, "/"); ok {
			s, err := strconv.Atoi(stepStr)
			if err != nil || s <= 0 {
				return fmt.Errorf("invalid step %q", stepStr)
			}
			step = s
			rangePart = base
		}
		var lo, hi int
		switch {
		case rangePart == "*":
			lo, hi = minV, maxV
		case strings.Contains(rangePart, "-"):
			a, b, _ := strings.Cut(rangePart, "-")
			v1, err1 := strconv.Atoi(a)
			v2, err2 := strconv.Atoi(b)
			if err1 != nil || err2 != nil || v1 < minV || v2 > maxV || v1 > v2 {
				return fmt.Errorf("invalid range %q", rangePart)
			}
			lo, hi = v1, v2
		default:
			v, err := strconv.Atoi(rangePart)
			if err != nil || v < minV || v > maxV {
				return fmt.Errorf("invalid value %q", rangePart)
			}
			lo, hi = v, v
			if strings.Contains(part, "/") {
				hi = maxV
			}
		}
		for i := lo; i <= hi; i += step {
			dst[i] = true
		}
	}
	return nil
}

// Next returns the next UTC time strictly after from that matches the cron expression.
func (c *CronExpr) Next(from time.Time) time.Time {
	t := from.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		if !c.month[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.dom[t.Day()] || !c.dow[int(t.Weekday())] {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.hour[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, time.UTC)
			continue
		}
		if !c.min[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}
