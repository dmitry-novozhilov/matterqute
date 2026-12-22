// Package emoji — имена эмодзи Mattermost ("+1", "tada") ↔ символы.
package emoji

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/mattermost/mattermost/server/public/model"
)

// Quick — эмодзи для быстрого выбора реакции.
var Quick = []string{"+1", "heart", "joy", "tada", "eyes", "white_check_mark", "pray", "fire", "rocket", "thinking_face", "100", "-1"}

// Char — символ системного эмодзи по имени; для кастомных эмодзи сервера false.
func Char(name string) (string, bool) {
	code, ok := model.SystemEmojis[name]
	if !ok {
		return "", false
	}
	// В составных эмодзи (через ZWJ) селектор fe0f Qt 6.8 с Noto Color Emoji
	// не переваривает: 🏳️‍🌈 рисуется флагом и радугой рядом. Без него символ
	// собирается; у одиночных fe0f оставляем — он просит цветное начертание.
	if strings.Contains(code, "200d") {
		code = normCode(code)
	}
	var b strings.Builder
	for _, part := range strings.Split(code, "-") {
		r, err := strconv.ParseUint(part, 16, 32)
		if err != nil {
			return "", false
		}
		b.WriteRune(rune(r))
	}
	return b.String(), true
}

// Display — символ, а для кастомных эмодзи :имя:.
func Display(name string) string {
	if s, ok := Char(name); ok {
		return s
	}
	return ":" + name + ":"
}

// По тем же данным Unicode, что у окна выбора. Например, «©» само по себе
// остаётся текстом, а «©️» с селектором U+FE0F — эмодзи.
var emojiBases = sync.OnceValue(func() map[rune]bool {
	bases := make(map[rune]bool)
	for _, group := range unicodeGroups {
		for _, code := range group.codes {
			for part := range strings.SplitSeq(code, "-200d-") {
				first, _, _ := strings.Cut(part, "-")
				n, _ := strconv.ParseInt(first, 16, 32)
				bases[rune(n)] = code == first || bases[rune(n)]
			}
		}
	}
	return bases
})

// Find — байтовые границы первой группы эмодзи в тексте или (-1, -1).
// Не отделяем модификаторы, части флагов и составных эмодзи друг от друга.
func Find(text []byte) (int, int) {
	start := -1
	joined := false
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRune(text[i:])
		if emojiPart(r, text[i+n:], start >= 0, joined) {
			if start < 0 {
				start = i
			}
			joined = r == 0x200d
		} else if start >= 0 {
			return start, i
		}
		i += n
	}
	if start < 0 {
		return -1, -1
	}
	return start, len(text)
}

func skinTone(r rune) bool { return r >= 0x1f3fb && r <= 0x1f3ff }

func emojiPart(r rune, rest []byte, inEmoji, joined bool) bool {
	switch {
	case r == '#' || r == '*' || r >= '0' && r <= '9':
		return bytes.HasPrefix(rest, []byte("\ufe0f\u20e3")) || bytes.HasPrefix(rest, []byte("\u20e3"))
	case r < 0x2000 && r != '©' && r != '®':
		return false // обычный текст — без поиска в таблице
	case r == 0x200d || r == 0xfe0f || r == 0x20e3 || skinTone(r) || r >= 0xe0020 && r <= 0xe007f:
		return inEmoji
	case r >= 0x1f1e6 && r <= 0x1f1ff:
		return true // флаг
	}
	plain, ok := emojiBases()[r]
	if !ok {
		return false
	}
	// В составных эмодзи селектор может быть опущен (в том числе в Char).
	next, _ := utf8.DecodeRune(rest)
	return next != 0xfe0e && (plain || joined || next == 0xfe0f || next == 0x200d || skinTone(next))
}

// Names — имена всех системных эмодзи по алфавиту (для автодополнения :).
var Names = sync.OnceValue(func() []string {
	out := make([]string, 0, len(model.SystemEmojis))
	for name := range model.SystemEmojis {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
})
