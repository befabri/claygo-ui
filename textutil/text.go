// Package textutil normalizes text for display.
package textutil

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const errorLimit = 160

// SingleLine removes control characters and folds line separators into spaces
// for committed single-line input.
func SingleLine(value string) string {
	return SingleLineBounded(value, int(^uint(0)>>1))
}

// SingleLineBounded applies SingleLine while retaining at most maximumRunes and
// stops scanning once full.
func SingleLineBounded(value string, maximumRunes int) string {
	if maximumRunes <= 0 {
		return ""
	}
	var result strings.Builder
	result.Grow(min(len(value), maximumRunes))
	separator := false
	written := 0
	for _, current := range value {
		if written == maximumRunes {
			break
		}
		switch current {
		case '\r', '\n', '\t', '\u2028', '\u2029':
			if !separator {
				result.WriteByte(' ')
				written++
				separator = true
			}
		default:
			if unicode.IsControl(current) {
				continue
			}
			result.WriteRune(current)
			written++
			separator = false
		}
	}
	return result.String()
}

// ConciseError returns a trimmed, valid UTF-8 error message truncated on rune boundaries.
func ConciseError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(SingleLineBounded(err.Error(), errorLimit+1))
	runeCount := 0
	for index := range message {
		if runeCount == errorLimit {
			return message[:index] + "…"
		}
		runeCount++
	}
	return message
}

// LongestFit returns the length in bytes of the longest beginning of text,
// ending on a character boundary, whose width measures at most width, and
// that width. It measures beginnings one character longer at a time, so it
// is for a measure without a fit of its own, or with an estimate.
func LongestFit(text string, width float32, measure func(string) float32) (length int, fitted float32) {
	for index, character := range text {
		next := index + utf8.RuneLen(character)
		size := measure(text[:next])
		if size > width {
			break
		}
		length, fitted = next, size
	}
	return length, fitted
}

// PastedLine is text pasted into a single-line field: the line breaks it
// ends with go, the others fold into spaces, and at most maximumRunes stay.
func PastedLine(text string, maximumRunes int) string {
	return SingleLineBounded(strings.TrimRight(text, "\r\n\u2028\u2029"), maximumRunes)
}
