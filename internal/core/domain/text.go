package domain

import (
	"html"
	"regexp"
	"strings"
)

var (
	reBlockBreak     = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/li|/tr|/h[1-6])\s*/?\s*>`)
	reListItem       = regexp.MustCompile(`(?i)<\s*li[^>]*>`)
	reTag            = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces         = regexp.MustCompile(`[ \t\f\v]+`)
	reBlankLines     = regexp.MustCompile(`\n{3,}`)
	reDecorativeLine = regexp.MustCompile(`^[\s=*\-_~#•+]{4,}$`)
)

// StripHTML turns an HTML fragment into plain text, keeping line breaks and
// removing decorative separator lines commonly inserted by shop templates.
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
	rawLines := strings.Split(s, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(reSpaces.ReplaceAllString(line, " "))
		if trimmed != "" && reDecorativeLine.MatchString(trimmed) {
			continue
		}
		lines = append(lines, trimmed)
	}
	s = strings.Join(lines, "\n")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// DescriptionSnippet collapses a cleaned description into a compact single-line
// excerpt of at most maxRunes characters (default 280), breaking on a word
// boundary when truncated.
func DescriptionSnippet(s string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 280
	}
	clean := StripHTML(s)
	if clean == "" {
		return ""
	}
	clean = strings.Join(strings.Fields(clean), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	cut := maxRunes
	if cut > 3 {
		cut -= 3
	}
	// Prefer breaking on the last space within the second half of the budget.
	for i := cut; i > cut/2; i-- {
		if runes[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimRight(string(runes[:cut]), " ,;:-") + "..."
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
