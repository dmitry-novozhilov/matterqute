package ui

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"
)

// У отстёгнутого треда значение имеет активация его окна, а не главного.
func TestThreadReadOnActivation(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThreadWindow(root.Id)
		qt.QApplication_SetActiveWindow(m.threadWin)
		if !waitFor(t, "thread read in its window", func() bool {
			return m.panel.feed.Has(root.Id) && m.st.UnreadThreads() == 0 && len(m.threadReads) == 0
		}) {
			return
		}
		qt.QApplication_SetActiveWindow(m.w.Window())
		before := m.counts
		p := fake.Post(&model.Post{ChannelId: root.ChannelId, RootId: root.Id, UserId: fake.UserID("bob"), Message: "@alice ответ"})
		if !waitFor(t, "unread reply in background window", func() bool {
			return m.panel.feed.Has(p.Id) && m.st.Thread(root.Id).UnreadReplies == 1
		}) {
			return
		}
		// Повторим подтверждение первой отметки, как если бы оно
		// пришло только сейчас. Тогда нового ответа ещё не было.
		at := m.thread.readThrough + 1
		m.thread.readAcks = map[int64]bool{at: true}
		m.threadReadChanged(root.Id, at, 0, 0)
		if m.st.UnreadThreads() != 1 {
			t.Error("late confirmation cleared the reply in the background window")
		}
		qt.QApplication_SetActiveWindow(m.threadWin)
		if n := m.st.UnreadThreads(); n != 0 || m.counts != before {
			t.Errorf("after activating thread window: %d unread threads, tray counts %+v, want %+v", n, m.counts, before)
		}
		if waitFor(t, "read after activation", func() bool { return len(m.threadReads) == 0 }) {
			checkThreadRead(t, m, root, p.CreateAt+1, 0, 0)
		}
	})
}

// Тред в отдельном окне: открывается там, правая колонка свободна (участники
// не закрывают тред), ответ уходит; кнопка возвращает тред на место открытым;
// закрыли окно — тред закрыт, панель снова в разделителе.
func TestThreadWindow(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThreadWindow(root.Id)
		if !waitFor(t, "thread in its window", func() bool {
			return m.threadWin != nil && m.panel.feed.Has(root.Id) && strings.Contains(m.threadWin.WindowTitle(), "Town Square")
		}) {
			return
		}
		if m.split.IndexOf(m.panel.w) >= 0 || len(m.rightPanels()) != 3 {
			t.Error("thread panel still in the splitter")
		}
		shotWidget(t, m.threadWin, "thread-window")

		// Справа — участники, тред остаётся.
		m.toggleMembers()
		if !m.membersShown() || m.thread == nil || !m.threadWin.IsVisible() {
			t.Errorf("members closed the detached thread: thread %v", m.thread != nil)
		}
		// Ответ из окна.
		m.sendReply("ответ из окна", nil, "", nil)
		if !waitFor(t, "reply in the detached thread", func() bool {
			last := fake.Last(root.ChannelId)
			return last != nil && last.Message == "ответ из окна" && m.panel.feed.Has(last.Id)
		}) {
			return
		}

		// Вернули на место — тред открыт в правой колонке.
		m.toggleDetach()
		settle()
		if m.threadWin != nil || m.split.IndexOf(m.panel.w) != 2 || !m.panel.w.IsVisible() || m.thread == nil {
			t.Errorf("attach: win %v, index %d, visible %v", m.threadWin != nil, m.split.IndexOf(m.panel.w), m.panel.w.IsVisible())
		}
		// Снова отдельно — и закрыли окно: тред закрыт.
		m.detachThread()
		w := m.threadWin
		w.Close()
		settle()
		if m.thread != nil || m.threadWin != nil || m.split.IndexOf(m.panel.w) != 2 || m.panel.w.IsVisible() {
			t.Errorf("window closed: thread %v, win %v, index %d", m.thread != nil, m.threadWin != nil, m.split.IndexOf(m.panel.w))
		}
	})
}
