package emoji

import "testing"

func TestFind(t *testing.T) {
	for _, s := range []string{"", "текст 123 #* © ® ↔", "☀\ufe0e", "👍\ufe0e"} {
		if lo, hi := Find([]byte(s)); lo != -1 || hi != -1 {
			t.Errorf("Find(%q) = %d, %d, ожидался обычный текст", s, lo, hi)
		}
	}
	const prefix = "текст: "
	for _, s := range []string{
		"👍🏽🎉", "©️", "🇷🇺", "1️⃣#⃣", "☝🏽", "🧑🏽‍🦰", "🏳️‍🌈",
		Display("rainbow_flag"), Display("woman-running"), "👩‍❤️‍👨",
	} {
		text := prefix + s + "! 👍"
		if lo, hi := Find([]byte(text)); lo != len(prefix) || hi != len(prefix)+len(s) {
			t.Errorf("Find(%q) = %d, %d, нужны границы %q", text, lo, hi, s)
		}
	}
}

func TestDisplay(t *testing.T) {
	for name, want := range map[string]string{
		"+1":           "👍",
		"rainbow_flag": "\U0001F3F3\u200D\U0001F308", // без fe0f внутри: иначе Qt рисует по частям
		"flag-ru":      "🇷🇺",
		"partyparrot":  ":partyparrot:", // кастомный
	} {
		if got := Display(name); got != want {
			t.Errorf("Display(%q) = %q, want %q", name, got, want)
		}
	}
	for _, name := range Quick {
		if _, ok := Char(name); !ok {
			t.Errorf("quick emoji %q is not a system emoji", name)
		}
	}
}
