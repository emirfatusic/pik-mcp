package domain

import (
	"html"
	"regexp"
	"strings"
)

var (
	reBlockBreak = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/li|/tr|/h[1-6])\s*/?\s*>`)
	reListItem   = regexp.MustCompile(`(?i)<\s*li[^>]*>`)
	reTag        = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces     = regexp.MustCompile(`[ \t\f\v]+`)
	reBlankLines = regexp.MustCompile(`\n{3,}`)
)

// StripHTML turns an HTML fragment into plain text, keeping line breaks.
func StripHTML(s string) string {
	if s == "" {
		return ""
	}
	s = reBlockBreak.ReplaceAllString(s, "\n")
	s = reListItem.ReplaceAllString(s, "\n• ")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	// Normalise CRLF and non-breaking spaces.
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(reSpaces.ReplaceAllString(line, " "))
	}
	s = strings.Join(lines, "\n")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var diacriticReplacer = strings.NewReplacer(
	"č", "c", "ć", "c", "ž", "z", "š", "s", "đ", "d",
	"Č", "C", "Ć", "C", "Ž", "Z", "Š", "S", "Đ", "D",
)

func foldDiacritics(s string) string {
	return diacriticReplacer.Replace(s)
}

// normaliseProse lowercases s, folds Bosnian diacritics, emits space-padded
// comma tokens at clause punctuation (.,;:!?) so negations do not cross clause
// boundaries, and collapses all other non-alphanumeric separators to spaces.
func normaliseProse(s string) string {
	s = foldDiacritics(strings.ToLower(strings.TrimSpace(s)))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	prevSpace := true
	prevComma := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevSpace = false
			prevComma = false
		case r == '.' || r == ',' || r == ';' || r == ':' || r == '!' || r == '?':
			if !prevComma {
				if !prevSpace {
					b.WriteByte(' ')
				}
				b.WriteByte(',')
				b.WriteByte(' ')
				prevSpace = true
				prevComma = true
			}
		default:
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}
