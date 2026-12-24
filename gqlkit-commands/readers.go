package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// How a typed text is read as a value of each kind. An error follows the
// flag's name: "--first is not a whole number".

var (
	errBelowOne  = errors.New("must be 1 or more")
	errEmptyItem = errors.New("has an empty item")
	errJSONList  = errors.New("takes one item at a time, not a JSON list of them; give each on its own")
)

func readID(text string) (ID, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("is empty, and an id is not")
	}
	return ID(text), nil
}

func readInt(text string) (int, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
	if errors.Is(err, strconv.ErrRange) {
		return 0, errors.New("is past the 32 bits of an Int")
	}
	if err != nil {
		return 0, errors.New("is not a whole number")
	}
	return int(n), nil
}

func readWhole(text string) (json.Number, error) {
	n, ok := new(big.Int).SetString(strings.TrimSpace(text), 10)
	if !ok {
		return "", errors.New("is not a whole number")
	}
	return json.Number(n.String()), nil
}

// decimalText is a number as people write one, .5 and +1.5 and 007 too.
var decimalText = regexp.MustCompile(`^([+-]?)0*(\d*)(?:\.(\d*))?((?:[eE][+-]?\d+)?)$`)

// readFloat is the number as JSON writes it, with the digits typed.
func readFloat(text string) (json.Number, error) {
	text = strings.TrimSpace(text)
	m := decimalText.FindStringSubmatch(text)
	if m == nil || !strings.ContainsAny(strings.TrimSuffix(text, m[4]), "0123456789") {
		return "", errors.New("is not a number")
	}
	out := strings.TrimPrefix(m[1], "+") + m[2]
	if m[2] == "" {
		out += "0"
	}
	if m[3] != "" {
		out += "." + m[3]
	}
	return json.Number(out + m[4]), nil
}

func readBool(text string) (bool, error) {
	switch strings.ToLower(text) { // what other programs take too
	case "true", "t", "1":
		return true, nil
	case "false", "f", "0":
		return false, nil
	}
	return false, errors.New("is true or false")
}

// readEnum is the choice a text names: the one written so, else the only one
// that differs in case alone.
func readEnum[E ~string](text string, choices []E) (E, error) {
	var near, all []string
	for _, c := range choices {
		if string(c) == text {
			return c, nil
		}
		if strings.EqualFold(string(c), text) {
			near = append(near, string(c))
		}
		all = append(all, string(c))
	}
	switch len(near) {
	case 1:
		return E(near[0]), nil
	case 0:
		return "", fmt.Errorf("is not one of %s", strings.Join(all, "|"))
	}
	return "", fmt.Errorf("fits %s; write the one you mean in its own case", strings.Join(near, " and "))
}

// fullTime is an RFC 3339 time. time.Parse takes more ("9:00" for an hour, a
// zone of +05:60), so it only checks that the day is one of the calendar.
var fullTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$`)

// readTime is a time or a day (by layout) as the text to send. A full time is
// sent as typed: its fraction and zone may matter to the server.
func readTime(text, layout string, now time.Time) (string, error) {
	if out, ok := absoluteTime(text, layout); ok {
		return out, nil
	}
	sign, age := time.Duration(-1), text
	switch {
	case strings.HasPrefix(age, "+"):
		sign, age = 1, age[1:]
	case strings.HasPrefix(age, "-"):
		age = age[1:]
	}
	d, err := readDuration(age)
	if err != nil || !ageText.MatchString(age) {
		return "", errors.New("is not a time: use 2026-01-31T12:00:00Z, 2026-01-31, or an age like 7d (a week ago) or +2h (in two hours)")
	}
	if layout == time.RFC3339 {
		now = now.UTC()
	} else if strings.ContainsAny(age, "dw") { // a day by the calendar, which a change of the clocks makes no shorter
		_, offset := now.Zone()
		now = now.UTC().Add(time.Duration(offset) * time.Second)
	}
	return now.Add(sign * d).Format(layout), nil
}

func absoluteTime(text, layout string) (string, bool) {
	if fullTime.MatchString(text) {
		t, err := time.Parse(time.RFC3339, text)
		if layout == time.RFC3339 {
			return text, err == nil
		}
		return t.Format(layout), err == nil
	}
	t, err := time.Parse(time.DateOnly, text)
	return t.Format(layout), err == nil
}

// ageText is an age as the message above names it. A Go duration takes more: a
// bare 0 (an unset counter would mean now) and units below a second.
var ageText = regexp.MustCompile(`^(?:(?:(?:\d+\.?\d*|\.\d+)[hms])+|(?:\d+\.?\d*|\.\d+)[dw])$`)

var daysText = regexp.MustCompile(`^([+-]?(?:\d+\.?\d*|\.\d+))([dw])$`)

// readDuration is a Go duration, or a number of days (7d) or weeks (2w).
func readDuration(text string) (time.Duration, error) {
	if d, err := time.ParseDuration(text); err == nil {
		return d, nil
	}
	wrong := errors.New("is not a length of time: use one like 90m, 7d or 2w")
	m := daysText.FindStringSubmatch(text)
	if m == nil {
		return 0, wrong
	}
	unit := 24 * time.Hour
	if m[2] == "w" {
		unit *= 7
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil || math.Abs(n*float64(unit)) >= math.MaxInt64 {
		return 0, wrong
	}
	return time.Duration(n * float64(unit)), nil
}
