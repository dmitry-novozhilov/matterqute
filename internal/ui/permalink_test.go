package ui

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/config"
	"matterqute/internal/mmfake"
)

// Ссылки на свой сервер открываются здесь: сообщение (ответ в треде — в
// панели треда; старое — с догрузкой истории), канал, личка.
func TestPermalinks(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		ctx := context.Background()
		town := root.ChannelId
		thread, _, err := s.Client.GetPostThread(ctx, root.Id, "", false)
		if err != nil {
			t.Error(err)
			return
		}
		var reply string
		for _, id := range thread.Order {
			if id != root.Id {
				reply = id
			}
		}
		link := func(path string) string { return s.ServerURL + path }

		// Ответ в треде из другого канала: канал корня, корень подсвечен, тред
		// открыт и прокручен к ответу, он подсвечен.
		m.selectChannel(channelByName(m, "dev", "backend").Id)
		m.handleLink(link("/dev/pl/" + reply))
		if !waitFor(t, "reply in the thread panel", func() bool {
			return m.current == town && m.thread != nil && m.thread.rootID == root.Id &&
				m.panel.feed.highlight == reply && m.feed.highlight == root.Id
		}) {
			return
		}
		shot(t, m, "permalink-reply")

		// Старое сообщение — за первой страницей ленты: догружается и видно.
		page, _, err := s.Client.GetPostsForChannel(ctx, town, 2, pageSize, "", true, false)
		if err != nil || len(page.Order) == 0 {
			t.Errorf("third page of town-square: %v", err)
			return
		}
		old := page.Order[len(page.Order)/2]
		if m.feed.Has(old) {
			t.Errorf("post %s is already loaded", old)
			return
		}
		m.handleLink(link("/dev/pl/" + old))
		if !waitFor(t, "old post loaded and highlighted", func() bool { return m.feed.Has(old) && m.feed.highlight == old }) {
			return
		}
		if y := m.feed.postTop(m.feed.index(old)); y < 0 || y > m.feed.view.Viewport().Height() {
			t.Errorf("old post at %d px, viewport %d px high", y, m.feed.view.Viewport().Height())
		}

		// Канал и личка.
		m.handleLink(link("/ops/channels/alerts"))
		waitFor(t, "alerts", func() bool { ch := m.st.Channel(m.current); return ch != nil && ch.Name == "alerts" })
		m.handleLink(link("/dev/messages/@carol"))
		waitFor(t, "DM with carol", func() bool {
			ch := m.st.Channel(m.current)
			return ch != nil && ch.Type == model.ChannelTypeDirect && m.st.DMPeer(ch) == m.st.UserByName("carol").Id
		})

		// «Копировать ссылку на сообщение» — ссылка как у веб-клиента, и она ведёт сюда же.
		var inDM *model.Post // открыта личка с carol: у её постов команды нет
		if ch := m.st.Channel(m.current); ch != nil {
			inDM = &model.Post{Id: model.NewId(), ChannelId: ch.Id}
		}
		m.copyPostLink(&model.Post{Id: reply, ChannelId: town})
		if got, want := qt.QGuiApplication_Clipboard().Text(), link("/dev/pl/"+reply); got != want {
			t.Errorf("copied %q, want %q", got, want)
		}
		if inDM != nil {
			if got := m.postLink(inDM); got != link("/"+m.st.Teams()[0].Name+"/pl/"+inDM.Id) {
				t.Errorf("DM post link %q", got)
			}
		}
		m.handleLink(qt.QGuiApplication_Clipboard().Text())
		waitFor(t, "copied link opens the reply", func() bool { return m.current == town && m.panel.feed.highlight == reply })

		// Путь своего сервера, который приложение не открывает, — не его дело.
		if path, ok := m.ownPath(link("/admin_console")); !ok || m.openServerPath(path) {
			t.Errorf("admin console: own %v", ok)
		}
		if _, ok := m.ownPath("https://example.com/dev/pl/" + reply); ok {
			t.Error("foreign server link taken as own")
		}
	})
}

// Ссылка снаружи (mattermost:// из браузера): сервер на экран, сообщение в нём;
// незнакомый сервер — страница добавления с его адресом.
func TestOpenLinkFromBrowser(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	f := mmfake.New(log)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	tokens := config.FileTokens(filepath.Join(dir, "tokens.json"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	host := func(raw string) string { u, _ := url.Parse(raw); return u.Host }
	onMain(func() {
		cfg, _ := config.Load(dir)
		a := NewApp(cfg, tokens, log)
		a.Start()
		defer func() {
			for _, sv := range a.servers {
				if sv.main != nil {
					sv.main.Close()
				}
			}
			a.shell.w.Close()
		}()
		a.submitLogin(a.adding, LoginForm{Server: srv.URL, LoginID: "alice", Password: mmfake.Password})
		if !waitFor(t, "signed in", func() bool { return a.active != nil && a.active.main != nil && a.active.main.connectedOnce }) {
			return
		}
		m := a.active.main
		if !waitFor(t, "sidebar", func() bool { return len(m.items) > 0 }) {
			return
		}
		alerts := channelByName(m, "ops", "alerts")
		p := f.Post(&model.Post{ChannelId: alerts.Id, UserId: f.UserID("bob"), Message: "по ссылке из браузера"})

		a.OpenLink("mattermost://"+host(srv.URL)+"/ops/pl/"+p.Id, "token-123")
		if !waitFor(t, "post from the browser link", func() bool { return m.current == alerts.Id && m.feed.highlight == p.Id }) {
			return
		}
		hasLabel := func(f *Feed, id string) bool {
			i := f.index(id)
			return i >= 0 && strings.Contains(f.items[i].html, "Сообщение по ссылке")
		}
		channelFeed := m.feed
		channelFeed.unhighlight.Start(1)
		if !waitFor(t, "flash expired", func() bool { return channelFeed.highlight == "" }) {
			return
		}
		if !hasLabel(channelFeed, p.Id) {
			t.Errorf("link label disappeared from post %s after the flash", p.Id)
		}

		reply := f.Post(&model.Post{ChannelId: alerts.Id, RootId: p.Id, UserId: f.UserID("bob"), Message: "ответ в треде"})
		base := "mattermost://" + host(srv.URL)
		a.OpenLink(base+"/login?redirect_to="+url.QueryEscape("/ops/pl/"+reply.Id), "")
		if !waitFor(t, "reply behind the web login redirect", func() bool {
			return m.thread != nil && m.thread.rootID == p.Id && m.panel.feed.highlight == reply.Id
		}) {
			return
		}
		if !hasLabel(m.panel.feed, reply.Id) || hasLabel(m.panel.feed, p.Id) || hasLabel(channelFeed, p.Id) {
			t.Errorf("only reply %s, not root %s, should have the link label", reply.Id, p.Id)
		}

		m.selectChannel(channelByName(m, "dev", "backend").Id)
		if hasLabel(m.panel.feed, reply.Id) {
			t.Errorf("link label for %s remained after changing channels", reply.Id)
		}
		m.closeThread()
		a.OpenLink(base+"/ops/threads/"+p.Id, "")
		if !waitFor(t, "explicit thread link opens the root in the thread panel", func() bool {
			return m.current == alerts.Id && m.thread != nil && m.thread.rootID == p.Id &&
				m.panel.feed.highlight == p.Id
		}) {
			return
		}

		a.OpenLink("mattermost://mm.example.org/dev/channels/town-square", "")
		waitFor(t, "«add server» page with the unknown server", func() bool {
			return a.adding != nil && a.adding.server.Text() == "mm.example.org"
		})
	})
}
