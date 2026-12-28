package ui

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"
)

func clickAt(w *qt.QWidget, x, y int) {
	// Нажатие может открыть меню с вложенным циклом событий.
	p := qt.NewQPointF3(float64(x), float64(y))
	defer free(p)
	send := func(typ qt.QEvent__Type, buttons qt.MouseButton) {
		e := qt.NewQMouseEvent(typ, p, qt.LeftButton, buttons, qt.NoModifier)
		qt.QCoreApplication_SendEvent(w.QObject, e.QEvent)
		free(e)
	}
	send(qt.QEvent__MouseButtonPress, qt.LeftButton)
	send(qt.QEvent__MouseButtonRelease, qt.NoButton)
}

func checkUserCard(t *testing.T, want string) {
	t.Helper()
	if !waitFor(t, "card of "+want, func() bool { return qt.QApplication_ActivePopupWidget() != nil }) {
		return
	}
	card := qt.QApplication_ActivePopupWidget()
	if labelText(card.QObject, want) == nil {
		t.Errorf("wrong user card: want %s", want)
	}
	card.Close()
}

// Псевдоним автора совпадает с чужим логином. И имя, и аватар должны
// открывать профиль автора, даже если его ещё нет в хранилище.
func TestUserCardFromFeed(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		m.w.Show()
		f := m.feedFor("channel")
		m.showFeed(f)
		bob := &model.User{Id: fake.UserID("bob"), Username: "bob", FirstName: "Борис", LastName: "Иванов", Nickname: "alice"}
		m.st.AddUsers([]*model.User{bob})
		post := &model.Post{Id: "post", UserId: bob.Id, ChannelId: "channel", Message: "Привет"}
		for _, format := range []string{model.ShowFullName, model.ShowNicknameFullName} {
			m.st.SetNameFormat(format)
			f.SetPosts([]*model.Post{post}, false)
			settle()
			cur := tmp(f.doc.Find(m.st.Name(bob.Id)))
			if cur.IsNull() {
				t.Errorf("author %q not found in %q", m.st.Name(bob.Id), f.doc.ToPlainText())
				return
			}
			cur.SetPosition(cur.SelectionStart() + 2)
			pos := tmp(tmp(f.cursorRect(cur)).Center())
			clickAt(f.view.Viewport(), pos.X(), pos.Y())
			checkUserCard(t, "@bob")
		}

		post = &model.Post{Id: "other", UserId: fake.UserID("erin"), ChannelId: "channel", Message: "Привет"}
		f.SetPosts([]*model.Post{post}, false)
		settle()
		it := f.items[0]
		top := f.contentRect(it).Y() + int(tmp(it.content.FrameFormat()).TopMargin())
		clickAt(f.view.Viewport(), 30, top+16)
		checkUserCard(t, "@erin")
	})
}

func TestUserCardFromDirectChat(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		if openTown(t, m) == nil {
			return
		}
		town := m.current
		var dm string
		bob := fake.UserID("bob")
		for _, ch := range m.st.DirectChannels() {
			if ch.Type == model.ChannelTypeDirect && m.st.DMPeer(ch) == bob {
				dm = ch.Id
				break
			}
		}
		if m.items[dm] == nil || !m.rowUnread(dm) {
			t.Errorf("expected unread DM with bob in sidebar, got %q", dm)
			return
		}

		// Аватар открывает карточку, не меняя канал. Имя открывает переписку.
		m.sidebar.ScrollToItem(m.items[dm])
		x, y := sidebarAvatarPos(tmp(m.sidebar.VisualItemRect(m.items[dm])))
		clickAt(m.sidebar.Viewport(), x+sidebarAvatarSize/2, y+sidebarAvatarSize/2)
		checkUserCard(t, "@bob")
		if m.current != town || !m.rowUnread(dm) {
			t.Errorf("after avatar click: channel %q (want %q), DM unread %v", m.current, town, m.rowUnread(dm))
		}
		clickAt(m.sidebar.Viewport(), x+sidebarAvatarSize+12, y+sidebarAvatarSize/2)
		if m.current != dm {
			t.Errorf("after name click: channel %q, want DM %q", m.current, dm)
			return
		}

		press := func(l *qt.QLabel, want string) {
			t.Helper()
			if !l.IsVisible() {
				t.Errorf("header label for %s is hidden", want)
				return
			}
			// Меню запускает вложенный цикл событий: закрываем его уже в нём.
			m.ui(func() {
				w := qt.QApplication_ActivePopupWidget()
				if w == nil {
					t.Errorf("no popup, want %s", want)
					return
				}
				if w.Inherits("QMenu") != (want == "menu") || want != "menu" && labelText(w.QObject, want) == nil {
					t.Errorf("wrong popup for %q, want %s", l.Text(), want)
				}
				w.Close()
			})
			clickAt(l.QWidget, 2, 2)
			settle()
		}
		press(m.head.title, "@bob")
		press(m.head.icon, "@bob")
		press(m.head.chev, "menu")
		m.selectChannel(town)
		press(m.head.title, "menu")
	})
}

func TestUserCardEmail(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		m.w.Show()
		settle()
		for _, email := range []string{"", "boris.ivanov+notifications@engineering.example.com"} {
			u := &model.User{Id: fake.UserID("bob"), Username: "bob", Email: email}
			m.st.AddUsers([]*model.User{u})
			m.showUserCardByID(u.Id)
			settle()
			card := qt.QApplication_ActivePopupWidget()
			if card == nil {
				t.Errorf("no card for @bob with email %q", email)
				return
			}
			var addr *qt.QLabel
			var copyEmail *qt.QToolButton
			for _, o := range descendants(card.QObject) {
				if o.ObjectName() == "userEmail" {
					addr = qt.UnsafeNewQLabel(o.UnsafePointer())
				}
				if o.Inherits("QToolButton") && qt.UnsafeNewQToolButton(o.UnsafePointer()).ToolTip() == "Копировать адрес электронной почты" {
					copyEmail = qt.UnsafeNewQToolButton(o.UnsafePointer())
				}
			}
			if email == "" {
				if addr != nil || copyEmail != nil {
					t.Error("email row present without a server-provided address")
				}
			} else if addr == nil || copyEmail == nil {
				t.Errorf("missing email or copy button for %q", email)
			} else {
				if !strings.Contains(addr.Text(), "…") || addr.ToolTip() != email {
					t.Errorf("long email: label %q, tooltip %q, want full %q in tooltip", addr.Text(), addr.ToolTip(), email)
				}
				shotWidget(t, card, "user-card-long-email")
				copyEmail.Click()
				if got := qt.QGuiApplication_Clipboard().Text(); got != email {
					t.Errorf("copied %q, want %q", got, email)
				}
			}
			card.Close()
		}
	})
}

func TestUserCardOfflineDark(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		if openTown(t, m) == nil {
			return
		}

		// Карточка по клику на @carol: имя, статус с сервера, «Написать» открывает личку.
		m.handleLink("mm-user:carol")
		var card *qt.QWidget
		if !waitFor(t, "user card", func() bool { card = qt.QApplication_ActivePopupWidget(); return card != nil }) {
			return
		}
		label := func(name string) string {
			for _, o := range descendants(card.QObject) {
				if o.ObjectName() == name {
					return qt.UnsafeNewQLabel(o.UnsafePointer()).Text()
				}
			}
			return ""
		}
		if got := label("userName"); got != "Карина Орлова" {
			t.Errorf("card name %q, want Карина Орлова", got)
		}
		if got := label("userRole"); got != "Тимлид" {
			t.Errorf("card position %q, want Тимлид", got)
		}
		if got := label("userEmail"); got != "carol@example.com" {
			t.Errorf("card email %q, want carol@example.com", got)
		}
		shotWidget(t, card, "user-card")
		var write *qt.QPushButton
		for _, o := range descendants(card.QObject) {
			if pb := qt.UnsafeNewQPushButton(o.UnsafePointer()); o.Inherits("QPushButton") && pb.Text() == "Написать" {
				write = pb
			}
		}
		if write == nil {
			t.Error("no «Написать» in user card")
			return
		}
		write.Click()
		waitFor(t, "DM with carol opened", func() bool {
			ch := m.st.Channel(m.current)
			return ch != nil && ch.Type == model.ChannelTypeDirect && m.st.Username(m.st.DMPeer(ch)) == "carol"
		})

		// Обрыв WebSocket: баннер с отсчётом; писать можно — уйдёт, когда
		// связь появится (очередь отправки), подсказка поля говорит об этом.
		m.OnDisconnected(errors.New("test: connection reset"), 9*time.Second)
		waitFor(t, "connection banner", func() bool { return m.banner.f.IsVisible() })
		if !m.composer.frame.IsEnabled() || !strings.Contains(m.composer.edit.PlaceholderText(), "Нет связи") {
			t.Errorf("offline composer: enabled %v, placeholder %q", m.composer.frame.IsEnabled(), m.composer.edit.PlaceholderText())
		}
		shot(t, m, "offline")
		m.OnConnected()
		waitFor(t, "banner hidden", func() bool { return !m.banner.f.IsVisible() })

		SetThemeMode(ThemeDark)
		defer SetThemeMode(ThemeLight)
		town := channelByName(m, "dev", "town-square")
		m.sidebar.SetCurrentItem(m.items[town.Id])
		waitFor(t, "town-square posts", func() bool { return len(m.feed.items) == pageSize })
		shot(t, m, "dark-channel")
	})
}

func descendants(o *qt.QObject) []*qt.QObject {
	var out []*qt.QObject
	for _, c := range o.Children() {
		out = append(out, c)
		out = append(out, descendants(c)...)
	}
	return out
}

func shotWidget(t *testing.T, w *qt.QWidget, name string) {
	dir := os.Getenv("MATTERQUTE_TEST_SHOTS")
	if dir == "" {
		return
	}
	settleFor(300 * time.Millisecond)
	path := filepath.Join(dir, name+".png")
	if !w.Grab().Save(path) {
		t.Errorf("save screenshot %s", path)
	}
}
