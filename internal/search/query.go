package search

import (
	"strings"
	"unicode"
)

type Query struct{ Text, Ext string }

func Parse(raw string) Query {
	var q Query
	var words []string
	for _, w := range strings.Fields(strings.ToLower(raw)) {
		if strings.HasPrefix(w, "ext:") || strings.HasPrefix(w, "*.") {
			ext := strings.TrimPrefix(strings.TrimPrefix(w, "ext:"), "*.")
			ext = strings.TrimPrefix(ext, ".")
			if ext != "" && strings.IndexFunc(ext, func(r rune) bool { return !unicode.IsNumber(r) && !unicode.IsLetter(r) }) < 0 {
				q.Ext = ext
				continue
			}
		}
		words = append(words, w)
	}
	q.Text = strings.ReplaceAll(strings.Join(words, " "), "/", "\\")
	return q
}
func Phonetic(name string) string { a := keys(name); return strings.Join(a[1:], " ") }
