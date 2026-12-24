package commandspec

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// How a text is read as a time, a date, an age or a length of time.

// fullTime is an RFC 3339 time: its date and clock, its fraction of a second
// (as many digits as were typed) and its zone. time.Parse takes more, "9:00"
// for an hour and "," for the point, and less strictly read zones ("+05:60"),
// so it only checks that the day is one of the calendar.
var fullTime = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d+))?(Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$`)

// parseFull reads a full time to the second, and gives its fraction's digits;
// ok is false for any text that is not RFC 3339.
func parseFull(s string) (t time.Time, fraction string, ok bool) {
	m := fullTime.FindStringSubmatch(s)
	if m == nil {
		return t, "", false
	}
	t, err := time.Parse(time.RFC3339, m[1]+m[3])
	return t, m[2], err == nil
}

// timeKey is one text for every way to write a point in time: any zone, and
// a fraction with or without the zeros at its end, exact however long. A
// text that is no full time (a day) is its own.
func timeKey(s string) string {
	t, fraction, ok := parseFull(s)
	if !ok {
		return s
	}
	return t.UTC().Format(time.RFC3339) + "." + strings.TrimRight(fraction, "0")
}

// ReadTime reads a time (ArgTime) or a date (ArgDate) as the text to send.
// A time takes RFC 3339, sent as typed (its fraction and its zone may
// matter to the server), a date or, with relative (List.Flags.Time), an
// age: "24h", "7d", "2w" (or "-7d") mean that long before now, "+7d" that
// long after it. A date takes the same and sends the day (YYYY-MM-DD).
func ReadTime(s, kind string, relative bool, now time.Time) (string, bool) {
	layout := time.RFC3339
	if kind == ArgDate {
		layout = time.DateOnly
	}
	if t, _, ok := parseFull(s); ok {
		if kind == ArgTime {
			return s, true
		}
		return t.Format(layout), true
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(layout), true
	}
	if !relative {
		return "", false
	}
	t, ok := relativeTime(s, now)
	return t.Format(layout), ok
}

// ageText is an age as TimeForms names it: hours, minutes and seconds
// ("1h30m"), or a number of days or weeks alone. A Go duration takes more: a
// bare 0 (an unset counter would mean now) and units below a second.
var ageText = regexp.MustCompile(`^(?:(?:(?:\d+\.?\d*|\.\d+)[hms])+|(?:\d+\.?\d*|\.\d+)[dw])$`)

// relativeTime reads an age: no sign or "-" is that long ago, "+" that long
// ahead. A second sign is refused, so "--24h" cannot mean the future.
func relativeTime(s string, now time.Time) (time.Time, bool) {
	sign := time.Duration(-1)
	switch {
	case strings.HasPrefix(s, "+"):
		sign, s = 1, s[1:]
	case strings.HasPrefix(s, "-"):
		s = s[1:]
	}
	d, ok := ReadAge(s)
	if !ok || !ageText.MatchString(s) {
		return time.Time{}, false
	}
	return now.Add(sign * d).UTC(), true
}

// ageUnits are the suffixes of an age that time.ParseDuration does not know.
var ageUnits = map[string]time.Duration{"d": 24 * time.Hour, "w": 7 * 24 * time.Hour}

// plainNumber is a number of days or weeks as people write one: digits, and
// a point with digits on either side of it. strconv.ParseFloat takes more
// (1e1, 1_0, 0x1p4, inf), which no page names.
var plainNumber = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)$`)

// ReadAge reads a length of time: a Go duration (0 and "500ms" too) or a
// number of days ("7d") or weeks ("2w"). An age (ReadTime) takes fewer forms.
// A number of days that does not fit a time.Duration is refused: converting
// it would give an arbitrary time.
func ReadAge(s string) (time.Duration, bool) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, true
	}
	for suffix, unit := range ageUnits {
		n, ok := strings.CutSuffix(s, suffix)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(n, 64)
		if err != nil || !plainNumber.MatchString(n) || math.Abs(v*float64(unit)) >= math.MaxInt64 {
			return 0, false
		}
		return time.Duration(v * float64(unit)), true
	}
	return 0, false
}
