package ui

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/complete"
)

func TestThreadDraftAutocompleteKeepsEditorClickable(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThread(root.Id)
		if !waitFor(t, "thread loaded", func() bool { return m.thread.tl.Loaded }) {
			return
		}
		qt.QApplication_SetActiveWindow(m.w.Window())
		m.composer.Focus()
		c := m.panel.composer
		c.Suggest = func(_ complete.Token, show func([]Suggestion)) {
			show([]Suggestion{{Title: "@bob", Insert: "@bob "}})
		}
		settle()
		if !m.composer.edit.HasFocus() {
			t.Error("channel editor did not get focus")
			return
		}

		// Синхронизация черновика меняет текст и высоту поля треда,
		// пока пользователь работает в поле канала.
		c.SetDraft(root.Id, "первая строка\nвторая строка\nтретья строка\n@bo")
		settle()
		if c.popup != nil && c.popup.visible() {
			t.Error("suggestions opened over an unfocused thread draft")
		}
		viewport := c.edit.Viewport()
		win := viewport.Window()
		at := tmp(viewport.MapTo2(win, tmp(qt.NewQPoint2(8, viewport.Height()/2))))
		if target := win.ChildAtWithQPoint(at); target == nil || target.UnsafePointer() != viewport.UnsafePointer() {
			t.Error("the thread editor is covered at the click position")
		}

		c.Focus()
		if !c.edit.HasFocus() {
			t.Error("thread editor did not get focus")
			return
		}
		c.edit.InsertPlainText("b")
		if c.popup == nil || !c.popup.visible() {
			t.Error("autocomplete did not work after focusing and typing in the thread")
		}
	})
}

// Автодополнение в поле ввода: @ — пользователи (и те, кого знает только
// сервер), # и ~ — каналы, : — эмодзи; стрелки, Enter, Tab, Esc.
func TestAutocomplete(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		if openTown(t, m) == nil {
			return
		}
		c := m.composer
		c.edit.SetFocus()
		typed := func(text string) {
			c.edit.InsertPlainText(text)
			settle()
		}
		key := func(k qt.Key) {
			ev := qt.NewQKeyEvent(qt.QEvent__KeyPress, int(k), qt.NoModifier)
			qt.QCoreApplication_SendEvent(c.edit.QObject, ev.QEvent)
			settle()
		}
		titles := func() []string {
			if c.popup == nil || !c.popup.visible() {
				return nil
			}
			var out []string
			for _, it := range c.popup.items {
				out = append(out, it.Title)
			}
			return out
		}
		first := func(want string) bool {
			return waitFor(t, "suggestion "+want, func() bool { ts := titles(); return len(ts) > 0 && ts[0] == want })
		}
		text := func() string { return c.edit.ToPlainText() }

		typed("привет @bo")
		if !first("@bob") {
			return
		}
		key(qt.Key_Return)
		if got := text(); got != "привет @bob " {
			t.Errorf("after Enter on @bob: %q", got)
		}
		if titles() != nil {
			t.Error("list still open after a pick")
		}

		// erin клиент не знает — её приносит поиск на сервере.
		if m.st.UserByName("erin") != nil {
			t.Fatal("erin is known before the search: test is meaningless")
		}
		typed("@er")
		if !first("@erin") {
			return
		}
		shot(t, m, "autocomplete-users")
		key(qt.Key_Tab)
		if got := text(); !strings.HasSuffix(got, "@erin ") {
			t.Errorf("after Tab on @erin: %q", got)
		}

		// # — каналы своей команды, вставляется ~имя.
		typed("#tow")
		if !first("Town Square") {
			return
		}
		key(qt.Key_Return)
		if got := text(); !strings.HasSuffix(got, "~town-square ") {
			t.Errorf("after Enter on Town Square: %q", got)
		}

		// : — эмодзи с двух букв; стрелка вниз выбирает следующий.
		prev := style.emojiSize
		defer func() { style.emojiSize = prev }()
		style.emojiSize = 32
		typed(":tad")
		if !first(":tada:") {
			return
		}
		l := c.popup.list
		if pm, h := c.popup.items[0].Icon, tmp(l.VisualItemRect(l.Item(0))).Height(); pm == nil || pm.Width() != 32*resourceDPR || h <= 32 {
			t.Errorf("подсказка :tada: при размере 32: значок %v, высота строки %d", pm, h)
		}
		key(qt.Key_Return)
		if got := text(); !strings.HasSuffix(got, ":tada: ") {
			t.Errorf("after Enter on :tada: %q", got)
		}
		typed(":par") // кастомное эмодзи сервера
		if !waitFor(t, "custom emoji", func() bool {
			for _, ti := range titles() {
				if ti == ":partyparrot:" {
					return true
				}
			}
			return false
		}) {
			return
		}

		// Esc закрывает и не открывает снова для того же слова; Enter снова отправляет.
		key(qt.Key_Escape)
		if titles() != nil {
			t.Error("Esc did not close the list")
		}
		typed("r")
		settle()
		if titles() != nil {
			t.Error("list reopened for the word dismissed with Esc")
		}
		before := text()
		key(qt.Key_Down)
		if text() != before {
			t.Error("arrow key changed the text while the list was closed")
		}

		// Не подсказываем там, где это не упоминание.
		c.edit.Clear()
		typed("встреча в 10:30 и mail@example")
		settle()
		if titles() != nil {
			t.Errorf("suggestions for plain text: %v", titles())
		}
	})
}
