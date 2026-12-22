package markdown

import (
	"strings"
	"testing"
)

func TestClip(t *testing.T) {
	lines := func(n int) string {
		var b strings.Builder
		for i := range n {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("- строка")
		}
		return b.String()
	}
	for _, c := range []struct {
		name, in string
		long     bool
		want     string
	}{
		{"short", "привет\nмир", false, "привет\nмир"},
		{"many lines", lines(30), true, lines(12)},
		{"code fence closed", "текст\n```go\n" + lines(30), true, "текст\n```go\n" + lines(10) + "\n```"},
		{"closed fence stays", "```\nкод\n```\n" + lines(30), true, "```\nкод\n```\n" + lines(9)},
		{"one long line by words", strings.Repeat("слово ", 600), true, strings.TrimRight(strings.Repeat("слово ", 200), " ") + "…"},
	} {
		if got := Long(c.in, 20, 2000); got != c.long {
			t.Errorf("%s: Long = %v, want %v", c.name, got, c.long)
		}
		if got, _ := Clip(c.in, 12, 1200); got != c.want {
			t.Errorf("%s: Clip =\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
}

func TestHiddenMention(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     bool
	}{
		{"visible only", "@alice\nпривет", false},
		{"visible and hidden", "@alice\n@ALICE.", true},
		{"normalized whitespace", "я\u00a0тут\r\n**@alice**", true},
		{"other names", "текст\n@alice.b @alice-b @alice_b @alice2 bob@alice", false},
		{"broadcast", "текст\n@channel @all @here", false},
		{"inline code and link", "текст\n`@alice` [@alice](https://example.org)", false},
		{"inside fence", "```\n@alice\n```", false},
		{"after fence", "```\nкод\n```\n@alice", true},
		{"word boundary", "привет мир @alice ещё текст", true},
		{"split name", "123456789/@alice", true},
		{"visible name before punctuation", "12345/@alice.ещё", false},
	} {
		head, cut := Clip(c.in, 1, 12)
		if got := MentionsAfter(c.in, cut, "alice"); got != c.want {
			t.Errorf("%s: MentionsAfter(%q, %d, alice) = %v, want %v (preview %q)", c.name, c.in, cut, got, c.want, head)
		}
	}
}
