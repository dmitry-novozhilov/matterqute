package ui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/mm"
	"matterqute/internal/mmfake"
)

// threadLoadSession перехватывает только запросы треда; сайдбар, лента
// канала и WebSocket работают как обычно.
func threadLoadSession(t *testing.T, thread func(http.ResponseWriter, *http.Request, http.Handler)) (*mmfake.Server, *mm.Session, *slog.Logger) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := mmfake.New(log)
	fake.CollapsedThreads = model.CollapsedThreadsAlwaysOn
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/thread") {
			thread(w, r, fake)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	s, err := mm.Login(context.Background(), srv.URL, "alice", mmfake.Password, "")
	if err != nil {
		t.Fatalf("login to fake: %v", err)
	}
	return fake, s, log
}

func TestThreadLoadingReconnect(t *testing.T) {
	var attempts atomic.Int32
	var canceled atomic.Bool
	allowResponse := make(chan struct{})
	_, s, log := threadLoadSession(t, func(w http.ResponseWriter, r *http.Request, fake http.Handler) {
		if attempts.Add(1) == 1 {
			<-r.Context().Done()
			canceled.Store(true)
			return
		}
		select {
		case <-allowResponse:
			fake.ServeHTTP(w, r)
		case <-r.Context().Done():
		}
	})
	onMain(func() {
		m := NewMainWindow(s, log, "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}

		// REST молчит, а WebSocket пока считает себя живым.
		m.feed.onAnchor(threadLink + root.Id)
		p := m.panel.progress
		if !m.panel.w.IsVisible() || !p.w.IsVisible() || !m.panel.feed.Widget().IsHidden() ||
			p.text.Text() != threadLoadingMessages || m.panel.composer.Widget().IsEnabled() {
			t.Error("thread did not show its loading state immediately")
		}
		started := p.started
		frame := p.spin.frame
		if !waitFor(t, "first request and animated spinner", func() bool {
			return attempts.Load() == 1 && p.spin.frame != frame
		}) || !waitFor(t, "elapsed time", func() bool {
			return strings.HasPrefix(p.text.Text(), threadLoadingMessages+" · ")
		}) {
			return
		}
		// Повторный переход к треду не создаёт ещё один запрос, но
		// запоминает, что подсветить после загрузки.
		m.openThreadAt(root.Id, root.Id)
		if m.thread.started != started || m.thread.focus != root.Id {
			t.Error("opening the same pending thread discarded its state")
		}

		m.OnDisconnected(errors.New("test: connection reset"), 5*time.Second)
		if !waitFor(t, "reconnect status", func() bool {
			return strings.HasPrefix(p.text.Text(), threadReconnecting+" · ")
		}) {
			return
		}
		shot(t, m, "thread-reconnecting")
		m.OnConnected()
		if !waitFor(t, "new request after reconnect", func() bool {
			return canceled.Load() && attempts.Load() == 2 && strings.HasPrefix(p.text.Text(), threadLoadingMessages+" · ")
		}) {
			return
		}
		if p.started != started {
			t.Error("elapsed timer reset on reconnect")
		}
		close(allowResponse)
		if !waitFor(t, "thread loaded without another click", func() bool {
			return m.thread.tl.Loaded && m.panel.feed.highlight == root.Id
		}) {
			return
		}
		if !p.w.IsHidden() || p.spin.timer.IsActive() || p.timer.IsActive() ||
			!m.panel.feed.Widget().IsVisible() || !m.panel.composer.Widget().IsEnabled() {
			t.Error("loading state outlived the request")
		}
		loaded := m.thread
		m.openThread(root.Id)
		if m.thread != loaded || !p.w.IsHidden() {
			t.Error("clicking an already loaded thread made it load again")
		}
	})
}

func TestThreadLoadingRetryAndClose(t *testing.T) {
	var attempts atomic.Int32
	var canceled atomic.Bool
	_, s, log := threadLoadSession(t, func(w http.ResponseWriter, r *http.Request, fake http.Handler) {
		switch attempts.Add(1) {
		case 1:
			http.Error(w, "test: server unavailable", http.StatusServiceUnavailable)
		case 2:
			<-r.Context().Done()
			canceled.Store(true)
		default:
			fake.ServeHTTP(w, r)
		}
	})
	onMain(func() {
		m := NewMainWindow(s, log, "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThread(root.Id)
		p := m.panel.progress
		f := m.panel.feed
		if !waitFor(t, "REST error shown with retry link", func() bool {
			return f.OnRetry != nil && strings.Contains(f.doc.ToPlainText(), "Сервер недоступен.")
		}) {
			return
		}
		if !p.w.IsHidden() || p.spin.timer.IsActive() || p.timer.IsActive() {
			t.Error("spinner still active after the request failed")
		}
		f.onAnchor(retryLink)
		if !waitFor(t, "retry in progress", func() bool {
			return p.w.IsVisible() && attempts.Load() == 2
		}) {
			return
		}
		m.detachThread()
		if !p.w.IsVisible() || !p.spin.timer.IsActive() {
			t.Error("loading indicator did not follow the detached thread")
		}
		m.threadWin.Close()
		if !waitFor(t, "request canceled after closing the panel", canceled.Load) {
			return
		}
		if m.thread != nil || m.panel.w.IsVisible() || p.spin.timer.IsActive() || p.timer.IsActive() {
			t.Error("closing the thread left it loading")
		}
		m.openThread(root.Id)
		waitFor(t, "closed thread can be opened again", func() bool {
			return m.thread.tl.Loaded && f.Has(root.Id)
		})
	})
}

func TestThreadLoadingFromListDuringRefresh(t *testing.T) {
	var attempts atomic.Int32
	allowResponse := make(chan struct{})
	fake, s, log := threadLoadSession(t, func(w http.ResponseWriter, r *http.Request, fake http.Handler) {
		if attempts.Add(1) > 1 {
			select {
			case <-allowResponse:
			case <-r.Context().Done():
				return
			}
		}
		fake.ServeHTTP(w, r)
	})
	onMain(func() {
		m := NewMainWindow(s, log, "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThread(root.Id)
		if !waitFor(t, "previous thread loaded", func() bool {
			return m.thread.tl.Loaded && m.panel.feed.Has(root.Id)
		}) {
			return
		}

		backend := channelByName(m, "dev", "backend")
		next := fake.Post(&model.Post{ChannelId: backend.Id, UserId: s.Me.Id, Message: "Другой тред"})
		fake.Post(&model.Post{ChannelId: backend.Id, UserId: fake.UserID("bob"), RootId: next.Id, Message: "Ответ"})
		m.selectChannel(threadsID)
		m.OnDisconnected(errors.New("test: connection reset"), 5*time.Second)
		l := m.threadsList
		if !waitFor(t, "two threads while reconnecting", func() bool {
			return !m.online && l.IsVisible() && l.Count() == 2 && threadRowID(l.Item(0)) == next.Id
		}) {
			return
		}

		// Настоящий клик по экрану «Треды»: между нажатием и отпусканием
		// фоновое обновление двигает старый тред наверх.
		r := tmp(l.VisualItemRect(l.Item(0)))
		x, y := float64(r.X()+r.Width()/2), float64(r.Y()+r.Height()/2)
		mouse := func(typ qt.QEvent__Type, buttons qt.MouseButton) {
			e := qt.NewQMouseEvent(typ, tmp(qt.NewQPointF3(x, y)), qt.LeftButton, buttons, qt.NoModifier)
			defer e.Delete()
			qt.QCoreApplication_SendEvent(l.Viewport().QObject, e.QEvent)
		}
		mouse(qt.QEvent__MouseButtonPress, qt.LeftButton)
		updated := *m.st.Thread(root.Id)
		updated.LastReplyAt = m.st.Thread(next.Id).LastReplyAt + 1
		m.st.ApplyThread(&updated)
		m.refreshThreads()
		if threadRowID(l.Item(0)) != root.Id {
			t.Error("refresh did not reorder the threads")
		}
		mouse(qt.QEvent__MouseButtonRelease, qt.NoButton)

		p := m.panel.progress
		if m.thread == nil || m.thread.rootID != next.Id || !p.w.IsVisible() || p.stage != threadReconnecting ||
			!m.panel.feed.Widget().IsHidden() || m.panel.composer.Widget().IsEnabled() {
			t.Error("first click in the threads list left the previous panel instead of showing loading")
			return
		}
		if !waitFor(t, "request for the clicked thread", func() bool { return attempts.Load() == 2 }) {
			return
		}
		close(allowResponse)
		waitFor(t, "clicked thread loaded without another click", func() bool {
			return m.thread.rootID == next.Id && m.thread.tl.Loaded && m.panel.feed.Has(next.Id) && p.w.IsHidden()
		})

		// После перестановки и смены текущей строки отмечен только открытый тред.
		l.SetCurrentRow(0)
		checkThreadMarker(t, l, 0, false)
		checkThreadMarker(t, l, 1, true)
		m.panel.head.close.Click()
		checkThreadMarker(t, l, 1, false)
	})
}
