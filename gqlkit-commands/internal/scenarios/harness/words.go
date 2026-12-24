package harness

import (
	"errors"
	"strconv"
	"strings"
)

// shellWords splits a command line as a POSIX shell does for quotes and
// backslashes, plus bash's $'...' (\n, \t, \e, \xHH).
func shellWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	open := false // a word has begun, which may be empty ('')
	for i := 0; i < len(s); {
		if s[i] == ' ' || s[i] == '\t' {
			if open {
				words = append(words, cur.String())
				cur.Reset()
				open = false
			}
			i++
			continue
		}
		open = true
		n, err := shellPart(s[i:], &cur)
		if err != nil {
			return nil, err
		}
		i += n
	}
	if open {
		words = append(words, cur.String())
	}
	return words, nil
}

// shellPart writes the quoted text or the single character s begins with
// and gives how many bytes of s that took.
func shellPart(s string, out *strings.Builder) (int, error) {
	switch {
	case s[0] == '\'':
		end := strings.IndexByte(s[1:], '\'')
		if end < 0 {
			return 0, errors.New("unclosed '")
		}
		out.WriteString(s[1 : 1+end])
		return end + 2, nil
	case strings.HasPrefix(s, "$'"):
		n, err := shellEscaped(s[2:], out)
		return n + 2, err
	case s[0] == '"':
		n, err := shellDoubleQuoted(s[1:], out)
		return n + 1, err
	case s[0] == '\\' && len(s) > 1:
		out.WriteByte(s[1])
		return 2, nil
	}
	out.WriteByte(s[0])
	return 1, nil
}

// shellDoubleQuoted reads up to the closing double quote.
func shellDoubleQuoted(s string, out *strings.Builder) (int, error) {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			return i + 1, nil
		case s[i] == '\\' && i+1 < len(s) && strings.IndexByte(`"\$`+"`", s[i+1]) >= 0:
			i++
		}
		out.WriteByte(s[i])
	}
	return 0, errors.New(`unclosed "`)
}

// shellEscaped reads the rest of $'...' up to its closing quote.
func shellEscaped(s string, out *strings.Builder) (int, error) {
	named := map[byte]byte{'n': '\n', 't': '\t', 'e': 0x1b}
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			return i + 1, nil
		}
		if s[i] != '\\' || i+1 >= len(s) {
			out.WriteByte(s[i])
			continue
		}
		i++
		if s[i] == 'x' && i+2 < len(s) {
			b, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
			if err != nil {
				return 0, err
			}
			out.WriteByte(byte(b))
			i += 2
			continue
		}
		if c, ok := named[s[i]]; ok {
			out.WriteByte(c)
			continue
		}
		out.WriteByte(s[i])
	}
	return 0, errors.New("unclosed $'")
}
