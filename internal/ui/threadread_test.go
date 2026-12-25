package ui

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/mmfake"
)

func checkThreadRead(t *testing.T, m *MainWindow, root *model.Post, at, replies, mentions int64) {
	t.Helper()
	th, _, err := m.s.Client.GetUserThread(m.ctx, m.s.Me.Id, m.st.TeamFor(root.ChannelId), root.Id, false)
	if err != nil || th == nil {
		t.Errorf("get thread %s: %v", root.Id, err)
		return
	}
	if th.LastViewedAt != at || th.UnreadReplies != replies || th.UnreadMentions != mentions {
		t.Errorf("thread %s on server: read marker off by %d ms, %d replies, %d mentions unread; want 0 ms, %d, %d",
			root.Id, th.LastViewedAt-at, th.UnreadReplies, th.UnreadMentions, replies, mentions)
	}
}

// Часы сервера впереди. Ответ и упоминание в открытом треде не должны
// остаться непрочитанными ни на сервере, ни в списке, ни в трее.
func TestReplyInActiveThread(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		qt.QApplication_SetActiveWindow(m.w.Window())
		m.selectChannel(threadsID)
		m.openThread(root.Id)
		if !waitFor(t, "thread read on opening", func() bool {
			return m.panel.feed.Has(root.Id) && m.threadOnScreen() && len(m.threadReads) == 0
		}) {
			return
		}
		before := m.counts
		var changes []Counts
		m.OnCounts = func(c Counts) { changes = append(changes, c) }
		reply := fake.PostAt(&model.Post{ChannelId: root.ChannelId, RootId: root.Id, UserId: fake.UserID("bob"),
			Message: "@alice новый ответ"}, time.Now().Add(time.Minute))
		if !waitFor(t, "reply in panel and thread list, read request complete", func() bool {
			return m.panel.feed.Has(reply.Id) && m.st.Thread(root.Id).LastReplyAt == reply.CreateAt && len(m.threadReads) == 0
		}) {
			return
		}
		checkThreadRead(t, m, root, reply.CreateAt+1, 0, 0)

		// thread_updated с прежними счётчиками может прийти и после
		// thread_read_changed. Остальные данные из него всё равно нужны.
		update := *m.st.Thread(root.Id)
		update.UnreadReplies, update.UnreadMentions = 1, 1
		update.LastViewedAt = reply.CreateAt - 1
		update.IsUrgent = true
		raw, err := json.Marshal(update)
		if err != nil {
			t.Error(err)
			return
		}
		ev := model.NewWebSocketEvent(model.WebsocketEventThreadUpdated, "", "", s.Me.Id, nil, "")
		ev.Add("thread", string(raw))
		m.OnEvent(ev)
		if !waitFor(t, "late thread update", func() bool { return m.st.Thread(root.Id).IsUrgent }) {
			return
		}
		if n := m.st.UnreadThreads(); n != 0 || m.counts != before || len(changes) > 0 {
			t.Errorf("after visible reply: %d unread threads, tray counts %+v → %+v (changes %+v)", n, before, m.counts, changes)
		}

		// «Пометить непрочитанным» сильнее автоматической отметки.
		m.markUnread(m.panel.feed, reply)
		if !waitFor(t, "manually unread thread", func() bool {
			th := m.st.Thread(root.Id)
			return len(m.threadReads) == 0 && th.UnreadReplies == 1 && th.UnreadMentions == 1
		}) {
			return
		}
		checkThreadRead(t, m, root, reply.CreateAt-1, 1, 1)
		next := fake.PostAt(&model.Post{ChannelId: root.ChannelId, RootId: root.Id, UserId: fake.UserID("bob"),
			Message: "ещё ответ"}, time.UnixMilli(reply.CreateAt+100))
		if !waitFor(t, "reply in manually unread thread", func() bool {
			return m.panel.feed.Has(next.Id) && m.st.Thread(root.Id).LastReplyAt == next.CreateAt
		}) {
			return
		}
		// Фоновая загрузка при переподключении — не повторное открытие.
		old := m.thread
		m.OnConnected()
		if !waitFor(t, "thread and sidebar reloaded", func() bool {
			return m.thread != old && m.thread.tl.Loaded && !m.sidebarLoading && len(m.threadReads) == 0
		}) {
			return
		}
		if th := m.st.Thread(root.Id); th.UnreadReplies != 2 || th.UnreadMentions != 1 {
			t.Errorf("manual unread lost: %d replies, %d mentions", th.UnreadReplies, th.UnreadMentions)
		}
		checkThreadRead(t, m, root, reply.CreateAt-1, 2, 1)
		m.closeThread()
		m.openThread(root.Id)
		if waitFor(t, "read after reopening", func() bool {
			return m.thread.tl.Loaded && m.st.UnreadThreads() == 0 && len(m.threadReads) == 0
		}) {
			checkThreadRead(t, m, root, next.CreateAt+1, 0, 0)
		}
	})
}

// Пока сервер отвечает на первую отметку, приходят два ответа. На сервер
// следом должна уйти только последняя команда, в том числе ручная.
func TestThreadReadOrder(t *testing.T) {
	t.Run("read", func(t *testing.T) { testThreadReadOrder(t, false) })
	t.Run("mark unread", func(t *testing.T) { testThreadReadOrder(t, true) })
}

func testThreadReadOrder(t *testing.T, manual bool) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := mmfake.New(log)
	fake.CollapsedThreads = model.CollapsedThreadsAlwaysOn
	var puts atomic.Int32
	allow := make(chan struct{})
	s := loginFake(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/read/") && puts.Add(1) == 1 {
			select {
			case <-allow:
				// Событие этой отметки доставим сами, после второго запроса.
				io.WriteString(w, "{}")
			case <-r.Context().Done():
			}
			return
		}
		fake.ServeHTTP(w, r)
	}))
	onMain(func() {
		m := NewMainWindow(s, log, "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		qt.QApplication_SetActiveWindow(m.w.Window())
		m.openThread(root.Id)
		if !waitFor(t, "first read request", func() bool { return puts.Load() == 1 }) {
			return
		}
		first := m.st.Thread(root.Id).LastReplyAt + 1
		at := time.Now().Add(time.Minute)
		bob := fake.UserID("bob")
		fake.PostAt(&model.Post{ChannelId: root.ChannelId, RootId: root.Id, UserId: bob, Message: "@alice первый"}, at)
		last := fake.PostAt(&model.Post{ChannelId: root.ChannelId, RootId: root.Id, UserId: bob, Message: "второй"}, at.Add(time.Second))
		if !waitFor(t, "both replies while the first request is pending", func() bool {
			return m.panel.feed.Has(last.Id) && m.st.Thread(root.Id).LastReplyAt == last.CreateAt
		}) {
			return
		}
		if manual {
			m.markUnread(m.panel.feed, last)
		}
		close(allow)
		if !waitFor(t, "last read request complete", func() bool { return len(m.threadReads) == 0 }) {
			return
		}
		wantPuts, replies, marker := int32(2), int64(0), last.CreateAt+1
		if manual {
			wantPuts, replies, marker = 1, 1, last.CreateAt-1
		}
		if n := puts.Load(); n != wantPuts {
			t.Errorf("got %d read requests, want %d", n, wantPuts)
		}
		checkThreadRead(t, m, root, marker, replies, 0)
		m.threadReadChanged(root.Id, first, 2, 1)
		if th := m.st.Thread(root.Id); th.UnreadReplies != replies || th.UnreadMentions != 0 {
			t.Errorf("late read confirmation: %d replies, %d mentions unread, want %d, 0", th.UnreadReplies, th.UnreadMentions, replies)
		}
		if manual {
			return
		}

		// Ручная отметка из другого клиента тоже старше нашей, но это
		// не подтверждение. Принять её и при следующем клике прочитать.
		if _, _, err := s.Client.SetThreadUnreadByPostId(m.ctx, s.Me.Id, m.st.TeamFor(root.ChannelId), root.Id, last.Id); err != nil {
			t.Errorf("mark thread %s unread from post %s: %v", root.Id, last.Id, err)
			return
		}
		if !waitFor(t, "marked unread elsewhere", func() bool { return m.st.UnreadThreads() == 1 }) {
			return
		}
		m.openThread(root.Id)
		if waitFor(t, "read on second click", func() bool {
			return m.st.UnreadThreads() == 0 && len(m.threadReads) == 0
		}) {
			checkThreadRead(t, m, root, last.CreateAt+1, 0, 0)
		}
	})
}
