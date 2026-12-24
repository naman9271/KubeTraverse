package evidence

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxTextRunes = 512

func SafeText(s string) string {
	return safeText(s, MaxTextRunes)
}

func plain(s string, limit int) bool {
	count := 0
	for i := 0; i < len(s); {
		r, size := rune(s[i]), 1
		if r >= utf8.RuneSelf {
			r, size = utf8.DecodeRuneInString(s[i:])
		}
		if r == utf8.RuneError && size == 1 || (r < ' ' || r > '~') && !SafeRune(r) {
			return false
		}
		count++
		i += size
	}
	return count <= limit
}

func safeText(s string, limit int) string {
	if plain(s, limit) {
		return s
	}
	var b strings.Builder
	count := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if count >= limit {
			b.WriteString("...")
			break
		}
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, "\\x%02x", s[i])
		case !SafeRune(r):
			fmt.Fprintf(&b, "\\u{%x}", r)
		default:
			b.WriteRune(r)
		}
		count++
		i += size
	}
	return b.String()
}

func SafeRune(r rune) bool {
	if r == ' ' {
		return true
	}
	if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r) || unicode.Is(unicode.Cs, r) {
		return false
	}
	return unicode.IsPrint(r)
}

func SafeAll(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = SafeText(s)
	}
	return out
}
