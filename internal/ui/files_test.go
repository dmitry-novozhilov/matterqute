package ui

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/markdown"
	"matterqute/internal/mm"
	"matterqute/internal/mmfake"
)

func TestFilesAndMarkdown(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	upload := filepath.Join(t.TempDir(), "заметки.txt")
	if err := os.WriteFile(upload, []byte("тестовый файл\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	onMain(func() { testFilesAndMarkdown(t, fake, s, upload) })
}

func testFilesAndMarkdown(t *testing.T, fake *mmfake.Server, s *mm.Session, upload string) {
	m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
	defer m.Close()
	m.Show()
	if !waitFor(t, "sidebar", func() bool { return len(m.items) > 0 }) {
		return
	}
	backend := channelByName(m, "dev", "backend")
	m.selectChannel(backend.Id)
	if !waitFor(t, "backend posts", func() bool { return len(m.feed.items) >= 5 && len(m.feed.pending) == 0 }) {
		return
	}

	var img *model.FileInfo
	var md *postItem
	for _, it := range m.feed.items {
		if it.post.Metadata != nil && len(it.post.Metadata.Files) > 0 && isImage(it.post.Metadata.Files[0]) {
			img = it.post.Metadata.Files[0]
		}
		if strings.Contains(it.post.Message, ":partyparrot:") {
			md = it
		}
	}
	if img == nil || md == nil {
		t.Errorf("seeded image (%v) or markdown post (%v) not in backend", img != nil, md != nil)
		return
	}
	html := func(id string) string {
		if i := m.feed.index(id); i >= 0 {
			return m.feed.items[i].html
		}
		return ""
	}
	imgPost := ""
	for _, it := range m.feed.items {
		if it.post.Metadata != nil && len(it.post.Metadata.Files) > 0 && it.post.Metadata.Files[0] == img {
			imgPost = it.post.Id
		}
	}
	waitFor(t, "image preview in feed", func() bool { return strings.Contains(html(imgPost), "mm-img:"+img.Id) })
	waitFor(t, "custom emoji rendered", func() bool { return strings.Contains(html(md.post.Id), `<img src="emoji:partyparrot"`) })
	body := html(md.post.Id)
	for _, want := range []string{"font-size:15px;font-weight:600", "☑", `<table cellspacing="1"`, "white-space:pre-wrap", "mm-channel:town-square", "👍"} {
		if !strings.Contains(body, want) {
			t.Errorf("markdown post lacks %q:\n%s", want, body)
		}
	}

	m.feed.ScrollToPost(md.post.Id)
	shot(t, m, "markdown-post")

	// GIF на экране крутится: QMovie запущен, кадры идут в ресурс превью.
	var gifID, gifPost string
	for _, it := range m.feed.items {
		if it.post.Metadata != nil && len(it.post.Metadata.Files) > 0 && it.post.Metadata.Files[0].MimeType == "image/gif" {
			gifID, gifPost = it.post.Metadata.Files[0].Id, it.post.Id
		}
	}
	if gifID == "" {
		t.Error("seeded GIF not in backend")
	} else {
		m.feed.ScrollToPost(gifPost)
		var frames []int
		waitFor(t, "GIF animating", func() bool {
			mv := m.feed.movies[gifID]
			if mv == nil || !mv.IsValid() || mv.State() != qt.QMovie__Running {
				return false
			}
			if n := mv.CurrentFrameNumber(); len(frames) == 0 || frames[len(frames)-1] != n {
				frames = append(frames, n)
			}
			return len(frames) >= 3 && mv.FrameCount() == 8
		})
	}

	// Черновик остаётся в своём канале.
	m.composer.edit.SetPlainText("черновик backend")
	town := channelByName(m, "dev", "town-square")
	m.handleLink(markdown.ChannelLinkScheme + "town-square")
	if m.current != town.Id {
		t.Errorf("~town-square link opened %s, want %s", m.current, town.Id)
	}
	if got := m.composer.edit.ToPlainText(); got != "" {
		t.Errorf("draft leaked into town-square: %q", got)
	}
	m.selectChannel(backend.Id)
	if got := m.composer.edit.ToPlainText(); got != "черновик backend" {
		t.Errorf("backend draft = %q after coming back", got)
	}
	m.composer.edit.Clear()
	waitFor(t, "backend posts again", func() bool { return len(m.feed.items) >= 5 && len(m.feed.pending) == 0 })
	shot(t, m, "markdown-files")

	// Загрузка и отправка файла.
	m.composer.AddFiles([]string{upload})
	if !waitFor(t, "upload", func() bool { return len(m.composer.files) == 1 && m.composer.files[0].fileID != "" }) {
		return
	}
	m.composer.edit.SetPlainText("Заметки со встречи")
	shot(t, m, "composer-attachment")
	m.composer.send()
	waitFor(t, "post with file", func() bool {
		for _, it := range m.feed.items {
			if it.post.Metadata != nil && len(it.post.Metadata.Files) == 1 && it.post.Metadata.Files[0].Name == "заметки.txt" {
				id := it.post.Metadata.Files[0].Id
				return strings.Contains(it.html, saveLink+id) && strings.Contains(it.html, openLink+id) && !strings.Contains(it.html, textLink+id)
			}
		}
		return false
	})
	if len(m.composer.files) != 0 {
		t.Errorf("attachments left in composer after send: %v", len(m.composer.files))
	}

	// Вложение бота в alerts.
	alerts := channelByName(m, "ops", "alerts")
	m.selectChannel(alerts.Id)
	waitFor(t, "bot attachment", func() bool {
		for _, it := range m.feed.items {
			if strings.Contains(it.html, "DiskSpaceLow") && strings.Contains(it.html, `bgcolor="`+Pal().Dang+`"`) {
				return true
			}
		}
		return false
	})
	shot(t, m, "bot-attachment")

	// Пост вебхука Grafana записан от bob, создателя вебхука: имя, аватар и
	// карточка — интеграции, а bob — только ссылкой из её карточки.
	var alert *postItem
	for _, it := range m.feed.items {
		if it.post.GetProp(model.PostPropsFromWebhook) == "true" {
			alert = it
		}
	}
	bob := m.st.UserByName("bob")
	if alert == nil || bob == nil || alert.post.UserId != bob.Id {
		t.Errorf("seeded Grafana webhook post from bob not found (post %v, bob %v)", alert != nil, bob != nil)
		return
	}
	// Соседний обычный пост bob — не продолжение поста Grafana: у него свой заголовок.
	if i := m.feed.index(alert.post.Id); i+1 < len(m.feed.items) && m.feed.items[i+1].post.UserId == bob.Id && !m.feed.startsGroup(i+1) {
		t.Error("bob's own post is grouped under the Grafana header")
	}
	if strings.Contains(alert.html, markdown.UserLinkScheme+"bob") || strings.Contains(alert.avatar, bob.Id) {
		t.Errorf("Grafana post links to its creator (avatar %s):\n%s", alert.avatar, alert.html)
	}
	if !strings.Contains(alert.html, hookLink+alert.post.Id) || !strings.HasPrefix(alert.avatar, "avatar-hook:") || alert.link != hookLink+alert.post.Id || !strings.Contains(alert.html, ">Grafana</a>") {
		t.Errorf("Grafana post lacks integration name, avatar (%s) or link (%s):\n%s", alert.avatar, alert.link, alert.html)
	}
	m.feed.onAnchor(hookLink + alert.post.Id)
	var card *qt.QWidget
	if !waitFor(t, "integration card", func() bool { card = qt.QApplication_ActivePopupWidget(); return card != nil }) {
		return
	}
	shotWidget(t, card, "integration-card")
	var name string
	var from *qt.QLabel
	for _, o := range descendants(card.QObject) {
		switch {
		case o.ObjectName() == "userName":
			name = qt.UnsafeNewQLabel(o.UnsafePointer()).Text()
		case o.ObjectName() == "userRole":
			from = qt.UnsafeNewQLabel(o.UnsafePointer())
		case o.Inherits("QPushButton"):
			t.Errorf("integration card has a button %q: there is nobody to write to", qt.UnsafeNewQPushButton(o.UnsafePointer()).Text())
		}
	}
	if name != "Grafana" || from == nil || !strings.Contains(from.Text(), "@bob") {
		t.Errorf("integration card: name %q, creator line %v", name, from != nil)
		return
	}
	from.LinkActivated("creator")
	waitFor(t, "creator card", func() bool {
		card = qt.QApplication_ActivePopupWidget()
		if card == nil {
			return false
		}
		for _, o := range descendants(card.QObject) {
			if o.ObjectName() == "userName" && qt.UnsafeNewQLabel(o.UnsafePointer()).Text() == displayName(bob) {
				return true
			}
		}
		return false
	})
	card.Close()

	// Иконка интеграции качается со стороннего адреса и встаёт вместо инициалов.
	iconURL := s.ServerURL + "/static/integration.png"
	hook := &model.Post{ChannelId: alerts.Id, UserId: bob.Id, Message: "[RESOLVED] DiskSpaceLow"}
	hook.AddProp(model.PostPropsFromWebhook, "true")
	hook.AddProp(model.PostPropsOverrideUsername, "Grafana")
	hook.AddProp(model.PostPropsOverrideIconURL, iconURL)
	fake.Post(hook)
	waitFor(t, "integration icon on disk", func() bool { return m.assets.Icon(iconURL) != "" })
	shot(t, m, "integration-icon")
}

// Путь от ссылки ленты и щелчка в списке файлов до редактора. Вместо
// настоящего рабочего стола — две команды, которые проверяют аргументы.
func TestOpenAsText(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("EDITOR_ARGS", filepath.Join(dir, "args"))
	for name, script := range map[string]string{
		"xdg-mime":   `[ "$*" = "query default text/plain" ] && echo editor.desktop`,
		"gtk-launch": `[ "$#" = 2 ] && [ "$1" = editor.desktop ] && printf '%s' "$2" > "$EDITOR_ARGS"`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", dir)
		defer m.Close()
		if openTown(t, m) == nil {
			return
		}
		const sql = "select 1;\n"
		up, _, err := s.Client.UploadFile(t.Context(), []byte(sql), m.current, "запрос 1 & 2.sql")
		if err != nil {
			t.Error(err)
			return
		}
		fi := up.FileInfos[0]
		p := fake.Post(&model.Post{ChannelId: m.current, UserId: s.Me.Id, FileIds: []string{fi.Id}})
		if !waitFor(t, "SQL attachment", func() bool { return m.feed.index(p.Id) >= 0 }) {
			return
		}
		html := m.feed.items[m.feed.index(p.Id)].html
		if !strings.Contains(html, textLink+fi.Id) || !strings.Contains(html, "Открыть как текст") ||
			!strings.Contains(html, saveLink+fi.Id) || strings.Contains(html, openLink+fi.Id) {
			t.Errorf("SQL attachment actions: %s", html)
		}
		shot(t, m, "open-as-text")
		check := func() {
			args := os.Getenv("EDITOR_ARGS")
			want := m.assets.c.FilePath(fi) + ".txt"
			if !waitFor(t, "editor with "+want, func() bool {
				path, err := os.ReadFile(args)
				return err == nil && string(path) == want
			}) {
				return
			}
			if b, err := os.ReadFile(want); err != nil || string(b) != sql {
				t.Errorf("editor file %q: %q, %v", want, b, err)
			}
			os.Remove(args)
		}
		m.feed.view.AnchorClicked(tmp(qt.NewQUrl3(textLink + fi.Id)))
		check()
		m.files.fl.fill([]*model.FileInfo{fi})
		m.files.list.ItemClicked(m.files.list.Item(0))
		check()
	})
}

func TestFitSizeAndCanOpen(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{640, 360, 360, 202}, {100, 50, 100, 50}, {300, 1200, 60, 240}, {0, 0, 360, 160},
	} {
		if w, h := fitSize(c.w, c.h, 360, 240); w != c.ww || h != c.wh {
			t.Errorf("fitSize(%d, %d) = %d×%d, want %d×%d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
	for name, want := range map[string]bool{"a.PDF": true, "x.png": true, "run.sh": false, "app.desktop": false, "page.html": false, "pic.svg": false, "noext": false} {
		if got := canOpen(&model.FileInfo{Name: name}); got != want {
			t.Errorf("canOpen(%q) = %v, want %v", name, got, want)
		}
	}
}
