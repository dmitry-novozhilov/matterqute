package markdown

import (
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Long — сообщение длинное: в ленте его показываем свёрнутым (Clip), как
// веб-клиент Mattermost («Show more»). Длинное дорого и в разборе HTML, и в
// раскладке: 60 таких постов держали окно секунды.
func Long(s string, maxLines, maxChars int) bool {
	return strings.Count(s, "\n")+1 > maxLines || utf8.RuneCountInString(s) > maxChars
}

// Clip — начало сообщения: не больше maxLines строк и примерно maxChars
// символов, по границе строки; одна длинная строка — по слову, с «…».
// cut — граница в байтах исходного текста, без добавленных «…» и ограды кода.
func Clip(s string, maxLines, maxChars int) (preview string, cut int) {
	var out []string
	n := 0
	fence := ""
	for l := range strings.SplitSeq(s, "\n") {
		if len(out) >= maxLines {
			break
		}
		r := utf8.RuneCountInString(l)
		if n+r > maxChars {
			if len(out) == 0 {
				head := cutWords(l, maxChars)
				return head + "…", len(head)
			}
			break
		}
		out = append(out, l)
		n += r + 1
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			switch {
			case fence == "":
				fence = t[:3]
			case strings.HasPrefix(t, fence):
				fence = ""
			}
		}
	}
	preview = strings.Join(out, "\n")
	cut = len(preview)
	if fence != "" {
		preview += "\n" + fence
	}
	return preview, cut
}

// MentionsAfter — за границей Clip осталось @имя (возможно, часть имени).
// Только если там есть кандидат, разбираем исходный Markdown: код или ссылка
// могут начаться ещё в видимой части. HTML для скрытого текста не строим.
func MentionsAfter(s string, cut int, username string) bool {
	if username == "" || cut >= len(s) {
		return false
	}
	// Смотрим и чуть левее границы: она могла пройти внутри @имени.
	tail := s[max(0, cut-len(username)):]
	for {
		_, rest, ok := strings.Cut(tail, "@")
		if !ok || len(rest) < len(username) {
			return false
		}
		if strings.EqualFold(rest[:len(username)], username) {
			break
		}
		tail = rest
	}

	cut = len(mattermostWhitespace.Replace(s[:cut]))
	source := []byte(mattermostWhitespace.Replace(s))
	doc := plainRenderer.md.Parser().Parse(text.NewReader(source))
	found := false
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		t, ok := n.(*ast.Text)
		if !entering || !ok || t.Segment.Stop <= cut {
			return ast.WalkContinue, nil
		}
		if t.IsRaw() || t.Parent().Kind() == ast.KindCodeSpan || insideLink(t) {
			return ast.WalkContinue, nil
		}
		value := t.Segment.Value(source)
		base := t.Segment.Start - t.Segment.Padding
		for _, m := range entityRe.FindAllIndex(value, -1) {
			name := mentionName(value, m[0], m[1])
			if strings.EqualFold(name, username) && base+m[0]+1+len(name) > cut {
				found = true
				return ast.WalkStop, nil
			}
		}
		return ast.WalkContinue, nil
	})
	return found
}

// cutWords — начало строки не длиннее max символов, по пробелу (если он есть).
func cutWords(s string, max int) string {
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	cut := string(rs[:max])
	if i := strings.LastIndexByte(cut, ' '); i > len(cut)/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ")
}
