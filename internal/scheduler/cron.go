package scheduler

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSchedule represents a parsed standard 5-field cron expression:
//
//	minute (0-59)  hour (0-23)  day-of-month (1-31)  month (1-12)  day-of-week (0-6, 0/7=Sun)
type CronSchedule struct {
	Raw      string
	minMask  uint64 // bits 0..59
	hourMask uint32 // bits 0..23
	domMask  uint32 // bits 1..31
	monMask  uint16 // bits 1..12
	dowMask  uint8  // bits 0..6
	domWild  bool
	dowWild  bool
}

var monthNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

var dowNames = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

// ParseCron parses and validates a 5-field cron expression (or @hourly/@daily/@midnight/@weekly/@monthly).
// Supports wildcards (*), steps (*/n, a-b/n, v/n), ranges (a-b), and comma-separated lists (1,5,10-15).
func ParseCron(expr string) (CronSchedule, error) {
	raw := strings.TrimSpace(expr)
	if raw == "" {
		return CronSchedule{}, errors.New("cron expression is empty")
	}

	expanded := raw
	switch strings.ToLower(raw) {
	case "@hourly":
		expanded = "0 * * * *"
	case "@daily", "@midnight":
		expanded = "0 0 * * *"
	case "@weekly":
		expanded = "0 0 * * 0"
	case "@monthly":
		expanded = "0 0 1 * *"
	}

	fields := strings.Fields(expanded)
	if len(fields) != 5 {
		return CronSchedule{}, fmt.Errorf("cron expression must have exactly 5 fields (min hour dom mon dow), got %d", len(fields))
	}

	minMask, _, err := parseCronField(fields[0], 0, 59, nil, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("invalid minute field %q: %w", fields[0], err)
	}
	hourMask, _, err := parseCronField(fields[1], 0, 23, nil, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("invalid hour field %q: %w", fields[1], err)
	}
	domMask, domWild, err := parseCronField(fields[2], 1, 31, nil, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("invalid day-of-month field %q: %w", fields[2], err)
	}
	monMask, _, err := parseCronField(fields[3], 1, 12, monthNames, false)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("invalid month field %q: %w", fields[3], err)
	}
	dowMask, dowWild, err := parseCronField(fields[4], 0, 6, dowNames, true)
	if err != nil {
		return CronSchedule{}, fmt.Errorf("invalid day-of-week field %q: %w", fields[4], err)
	}

	sched := CronSchedule{
		Raw:      raw,
		minMask:  minMask,
		hourMask: uint32(hourMask),
		domMask:  uint32(domMask),
		monMask:  uint16(monMask),
		dowMask:  uint8(dowMask),
		domWild:  domWild,
		dowWild:  dowWild,
	}

	// Verify at least one reachable calendar occurrence exists (catches impossible dates like 0 0 31 2 *).
	if _, err := sched.Next(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		return CronSchedule{}, err
	}
	return sched, nil
}

// Matches reports whether t (evaluated in UTC at minute resolution) matches the cron schedule.
func (c CronSchedule) Matches(t time.Time) bool {
	u := t.UTC()
	if (c.minMask & (1 << uint(u.Minute()))) == 0 {
		return false
	}
	if (c.hourMask & (1 << uint(u.Hour()))) == 0 {
		return false
	}
	if (c.monMask & (1 << uint(u.Month()))) == 0 {
		return false
	}
	return c.matchesDay(u)
}

func (c CronSchedule) matchesDay(u time.Time) bool {
	domMatch := (c.domMask & (1 << uint(u.Day()))) != 0
	dowMatch := (c.dowMask & (1 << uint(u.Weekday()))) != 0
	if !c.domWild && !c.dowWild {
		// Standard Vixie cron: if both DOM and DOW are restricted, either match fires.
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

// Next returns the earliest UTC timestamp strictly after `after` (rounded up to the next minute)
// that matches the cron schedule.
func (c CronSchedule) Next(after time.Time) (time.Time, error) {
	t := after.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)

	for !t.After(limit) {
		if (c.monMask & (1 << uint(t.Month()))) == 0 {
			// Advance to 1st of next month at 00:00 UTC.
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.matchesDay(t) {
			// Advance to next day at 00:00 UTC.
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if (c.hourMask & (1 << uint(t.Hour()))) == 0 {
			// Advance to next hour at :00.
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, time.UTC)
			continue
		}
		if (c.minMask & (1 << uint(t.Minute()))) == 0 {
			t = t.Add(time.Minute)
			continue
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("cron expression %q has no matching time within 5 years", c.Raw)
}

func parseCronField(field string, minVal, maxVal int, names map[string]int, isDOW bool) (uint64, bool, error) {
	field = strings.TrimSpace(field)
	if field == "" {
		return 0, false, errors.New("empty field")
	}

	isWild := field == "*"
	var mask uint64

	parts := strings.Split(field, ",")
	for _, rawPart := range parts {
		part := strings.TrimSpace(rawPart)
		if part == "" {
			return 0, false, errors.New("empty list item")
		}

		step := 1
		rangeSpec := part
		if strings.Contains(part, "/") {
			halves := strings.Split(part, "/")
			if len(halves) != 2 || halves[0] == "" || halves[1] == "" {
				return 0, false, fmt.Errorf("invalid step syntax %q", part)
			}
			n, err := strconv.Atoi(halves[1])
			if err != nil || n <= 0 {
				return 0, false, fmt.Errorf("step must be a positive integer in %q", part)
			}
			step = n
			rangeSpec = halves[0]
		}

		var start, end int
		switch {
		case rangeSpec == "*":
			start = minVal
			end = maxVal
		case strings.Contains(rangeSpec, "-"):
			bounds := strings.Split(rangeSpec, "-")
			if len(bounds) != 2 || bounds[0] == "" || bounds[1] == "" {
				return 0, false, fmt.Errorf("invalid range %q", rangeSpec)
			}
			var err error
			start, err = parseCronAtom(bounds[0], minVal, maxVal, names, isDOW, false)
			if err != nil {
				return 0, false, err
			}
			end, err = parseCronAtom(bounds[1], minVal, maxVal, names, isDOW, true)
			if err != nil {
				return 0, false, err
			}
			if start > end {
				return 0, false, fmt.Errorf("range start %d > end %d in %q", start, end, part)
			}
		default:
			v, err := parseCronAtom(rangeSpec, minVal, maxVal, names, isDOW, false)
			if err != nil {
				return 0, false, err
			}
			start = v
			if strings.Contains(part, "/") {
				end = maxVal
			} else {
				end = v
			}
		}

		for v := start; v <= end; v += step {
			bit := v
			if isDOW && bit == 7 {
				bit = 0
			}
			mask |= 1 << uint(bit)
		}
	}

	if mask == 0 {
		return 0, false, errors.New("field matched no values")
	}
	return mask, isWild, nil
}

func parseCronAtom(tok string, minVal, maxVal int, names map[string]int, isDOW, allowSevenUpper bool) (int, error) {
	lower := strings.ToLower(strings.TrimSpace(tok))
	if names != nil {
		if v, ok := names[lower]; ok {
			return v, nil
		}
	}
	v, err := strconv.Atoi(lower)
	if err != nil {
		return 0, fmt.Errorf("invalid value %q", tok)
	}
	if isDOW && v == 7 {
		if allowSevenUpper {
			return 7, nil
		}
		return 0, nil
	}
	if v < minVal || v > maxVal {
		return 0, fmt.Errorf("value %d out of range [%d..%d]", v, minVal, maxVal)
	}
	return v, nil
}
