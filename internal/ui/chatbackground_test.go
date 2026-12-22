package ui

import (
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/config"
	"matterqute/internal/mm"
	"matterqute/resources/bg"
)

func TestChatBackgroundSettings(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	onMain(func() {
		previous := ThemeModeNow()
		SetThemeMode(ThemeLight)
		defer SetThemeMode(previous)
		a := NewApp(cfg, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		a.Start()
		defer a.shell.w.Close()
		if a.chatBackground.tile == nil {
			t.Error("default texture didn't load")
			return
		}
		d := showChatBackgroundDialog(a.shell.w.QWidget, &a.chatBackground, a.setChatBackground)
		defer func() {
			if !d.closed {
				d.w.Close()
			}
		}()
		shotWidget(t, d.w.QWidget, "chat-background")
		var chooser *qt.QComboBox
		var level, lightness *qt.QSlider
		var enabled *qt.QCheckBox
		var preview *qt.QTextBrowser
		for _, o := range descendants(d.w.QObject) {
			switch o.ObjectName() {
			case "chatBackgroundTexture":
				chooser = qt.UnsafeNewQComboBox(o.UnsafePointer())
			case "chatBackgroundBrightness":
				level = qt.UnsafeNewQSlider(o.UnsafePointer())
			case "chatBackgroundLightness":
				lightness = qt.UnsafeNewQSlider(o.UnsafePointer())
			case "chatBackgroundEnabled":
				enabled = qt.UnsafeNewQCheckBox(o.UnsafePointer())
			case "feed":
				preview = qt.UnsafeNewQTextBrowser(o.UnsafePointer())
			}
		}
		save := labelled(d.w.QObject, "Сохранить")
		if chooser == nil || level == nil || lightness == nil || enabled == nil || preview == nil || save == nil {
			t.Error("missing chat background controls")
			return
		}
		if !enabled.IsChecked() || chooser.CurrentIndex() != 1 || level.Value() != chatDefaultBrightness ||
			lightness.Value() != chatDefaultLightness() {
			t.Error("dialog doesn't reflect default settings")
		}
		chooser.Activated(0) // без текстуры
		hasPreviewColor := func(hslLightness int) bool {
			settle()
			pm := preview.Viewport().Grab()
			defer free(pm)
			img := pm.ToImage()
			defer free(img)
			pal := Pal().ChatBackground
			want := tmp(qt.QColor_FromHsl(pal.Hue("demo-oleg-56"), pal.Saturation*chatDefaultBrightness/100, hslLightness)).Rgb()
			for y := 0; y < img.Height(); y++ {
				if img.Pixel(int(2*img.DevicePixelRatio()), y) == want {
					return true
				}
			}
			return false
		}
		if !hasPreviewColor(Pal().ChatBackground.Lightness) {
			t.Error("preview did not use the default lightness")
		}
		const lighter = 96
		lightness.SetValue(lighter)
		if level.Value() != chatDefaultBrightness || !hasPreviewColor((lighter*255+50)/100) {
			t.Error("lightness did not update the preview independently of saturation")
		}
		level.SetValue(0) // не путать 0 % с умолчанием
		enabled.SetChecked(false)
		if a.chatBackground.settings.Disabled || a.chatBackground.settings.Lightness != nil || a.chatBackground.tile == nil {
			t.Error("draft settings leaked into app before saving")
		}
		save.Click()
		settle()
		reloaded, err := config.Load(dir)
		if err != nil {
			t.Error(err)
			return
		}
		if got := reloaded.ChatBackground; !got.Disabled || got.Texture != "none" ||
			chatBrightness(got) != 0 || got.Lightness == nil || *got.Lightness != lighter {
			t.Errorf("background settings not saved: %+v", got)
		}
		if a.chatBackground.tile != nil {
			t.Error("old texture still loaded in no-texture mode")
		}
	})
}

func TestChatBackgroundTextures(t *testing.T) {
	onMain(func() {
		for _, preset := range bg.Textures() {
			tile, err := loadChatTexture(config.ChatBackground{Texture: preset.ID})
			if err != nil {
				t.Errorf("%s: %v", preset.ID, err)
				continue
			}
			if tile == nil || tile.IsNull() || max(tile.Width(), tile.Height()) > chatTileMax {
				t.Errorf("%s: no usable texture tile", preset.ID)
			}
			free(tile)
		}
	})
}

func TestChatBackgroundCustomTexture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Своя текстура.png")
	source := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	source.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	source.SetNRGBA(1, 0, color.NRGBA{G: 255, A: 255})
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(file, source)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("write texture: %v / %v", err, closeErr)
	}
	onMain(func() {
		tile, err := loadChatTexture(config.ChatBackground{Texture: "file", File: path})
		if err != nil || tile == nil || tile.IsNull() {
			t.Errorf("load custom texture: %v", err)
			return
		}
		defer free(tile)
		img := tile.ToImage()
		defer free(img)
		dark, light := tmp(img.PixelColor(0, 0)), tmp(img.PixelColor(1, 0))
		if dark.Rgb() != 0xff000000 || light.Rgb() != 0xffffffff || dark.Alpha() == 0 || light.Alpha() == 0 {
			t.Error("custom texture must provide dark and light grain without its original colors")
		}
	})
}

func TestChatBackdropFeed(t *testing.T) {
	onMain(func() {
		const a, b, c = "demo-oleg-56", "demo-kostya-0", "demo-masha-6"
		f := NewFeed(FeedDeps{Me: &model.User{Id: "me"}, Names: func(id string) string { return id }})
		background := &chatBackground{}
		f.backdrop, f.backdropOn = background, background.enabled()
		defer func() {
			f.dispose()
			f.view.Delete()
			free(background.tile)
		}()
		f.view.Resize(544, 300)
		f.view.Show()
		posts := makePosts(100, 12)
		for i, p := range posts {
			p.ChannelId = "group-chat"
			p.UserId = []string{a, a, b, c, b}[i%5]
		}
		textPost := posts[len(posts)-2] // начало последней пары одного автора
		textPost.Message = "Одна и та же реплика"
		f.SetPosts(posts, true)
		drained(f)
		if f.bar.Value() != f.bar.Maximum() {
			t.Error("adding room for the bottom contour broke sticking to the bottom")
		}
		i := f.index(textPost.Id)
		if i < 1 || i+1 >= len(f.items) {
			t.Error("expected posts missing from feed")
			return
		}
		upper, first, next := f.items[i-1], f.items[i], f.items[i+1]
		if !first.backdropGap || next.backdropGap {
			t.Error("extra spacing must occur on author change, not between same-author posts")
			return
		}
		readPixel := func(img *qt.QImage, x, y int) uint {
			dpr := img.DevicePixelRatio()
			return img.Pixel(int(float64(x)*dpr), int(float64(y)*dpr))
		}
		grab := func() *qt.QImage {
			pm := f.view.Viewport().Grab()
			defer free(pm)
			return pm.ToImage()
		}
		// В средней строке реплики — цвет её автора от левого края до правого.
		still := grab()
		for _, it := range []*postItem{upper, first, next} {
			r := f.contentRect(it)
			y := r.Y() + (r.Height()+int(tmp(it.content.FrameFormat()).TopMargin()))/2
			want := background.color(chatAuthor(it.post)).Rgb()
			for _, x := range []int{2, f.view.Viewport().Width() - 3} {
				if got := readPixel(still, x, y); got != want {
					t.Errorf("post %s pixel (%d,%d): %08x, want %08x", it.post.Id, x, y, got, want)
				}
			}
		}
		free(still)

		// Слой фактуры сдвигается с документом, а не с viewport.
		var err error
		background.tile, err = loadChatTexture(config.ChatBackground{})
		if err != nil || background.tile == nil {
			t.Errorf("texture: %v", err)
			return
		}
		f.syncBackdrop()
		f.bar.SetValue(f.bar.Maximum() - 20)
		settle()
		before := grab()
		defer free(before)
		const dy = 29
		f.bar.SetValue(f.bar.Value() - dy)
		settle()
		after := grab()
		defer free(after)
		for y := 1; y < f.view.Viewport().Height()-dy-1; y += 3 {
			for x := 200; x < f.view.Viewport().Width()-4; x += 3 {
				if readPixel(before, x, y) != readPixel(after, x, y+dy) {
					t.Errorf("seam or grain moved relative to the scrolled document at (%d,%d)", x, y)
					return
				}
			}
		}

		// История добавляется сверху, не сдвигая шов и зерно у уже видимых реплик.
		older := makePosts(80, 20)
		for _, p := range older {
			p.ChannelId = textPost.ChannelId
		}
		oldTop := f.postTop(f.index(textPost.Id))
		oldPhase := f.backdropPhase()
		f.PrependOlder(older, false)
		drained(f)
		if len(f.items) != len(posts)+len(older) ||
			f.postTop(f.index(textPost.Id)) != oldTop || f.backdropPhase() != oldPhase {
			t.Error("prepending history changed the position of a visible post or the texture")
		}

		// Отключение фона меняет поля, но не HTML и не выделение.
		cursor := qt.NewQTextCursor2(f.doc)
		defer free(cursor)
		cursor.SetPosition(first.content.FirstPosition())
		cursor.SetPosition2(next.content.LastPosition(), qt.QTextCursor__KeepAnchor)
		f.view.SetTextCursor(cursor)
		wantSelection := cursor.SelectedText()
		wantHTML := first.html
		pad := func() float64 { return tmp(first.frame.FrameFormat()).TopMargin() }
		beforePad := pad()
		background.settings.Disabled = true
		f.syncBackdrop()
		selection := tmp(f.view.TextCursor()).SelectedText()
		if f.backdropOn || beforePad-pad() != chatSeamSpace || first.html != wantHTML || selection != wantSelection || wantSelection == "" {
			t.Errorf("toggle: background=%v, removed padding=%g, HTML unchanged=%v, selection preserved=%v",
				f.backdropOn, beforePad-pad(), first.html == wantHTML, selection == wantSelection && wantSelection != "")
		}
		background.settings.Disabled = false
		f.syncBackdrop()

		// Текст переносится при сужении, таблица вложения расширяет область
		// защиты на всю ширину, а само вложение остаётся в документе.
		edited := *textPost
		edited.Message = strings.Repeat("Перенос строки ", 12)
		f.Upsert(&edited)
		settle()
		row := func() float64 {
			r := f.chatRow(f.doc.DocumentLayout(), first, f.view.Viewport().Width(), 0)
			return r.Bottom - r.Top
		}
		wide := row()
		f.view.Resize(315, 300)
		settle()
		if row() <= wide {
			t.Error("protected area didn't grow with wrapped text")
		}
		model.ParseMessageAttachment(&edited, []*model.MessageAttachment{{Text: "Данные из интеграции", Color: "#4050a0"}})
		f.Upsert(&edited)
		settle()
		w := f.view.Viewport().Width()
		if got := f.chatRow(f.doc.DocumentLayout(), first, w, 0).Right; got != float64(w) || !strings.Contains(first.html, "Данные из интеграции") {
			t.Errorf("attachment lost or not protected: right edge %g, viewport %d", got, w)
		}
	})
}

func TestChatBackdropScopeAndTheme(t *testing.T) {
	cacheDir := t.TempDir()
	onMain(func() {
		previous := ThemeModeNow()
		SetThemeMode(ThemeLight)
		defer SetThemeMode(previous)
		s := mm.Offline("https://chat.example.com", "", &model.User{Id: "me"})
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", cacheDir)
		defer func() {
			m.Close()
			m.w.Delete()
		}()
		m.chatBackground = &chatBackground{}
		var group *Feed
		for _, kind := range []model.ChannelType{
			model.ChannelTypeOpen, model.ChannelTypePrivate, model.ChannelTypeGroup, model.ChannelTypeDirect,
		} {
			id := string(kind)
			m.st.AddChannel(&model.Channel{Id: id, Type: kind}, nil)
			f := m.feedFor(id)
			if f.backdrop != m.chatBackground || !f.backdropOn {
				t.Errorf("missing background in channel type %s", kind)
			}
			if kind == model.ChannelTypeGroup {
				group = f
			}
		}
		for _, f := range []*Feed{m.blank, m.panel.feed, m.search.feed} {
			if f.backdrop != nil || f.backdropOn {
				t.Error("background applied without an eligible channel")
			}
		}
		m.w.Show() // без Start: для этой проверки сервер не нужен
		m.showFeed(group)
		group.SetPosts(makePosts(100, 2), false)
		drained(group)
		margin := func() float64 { return tmp(group.items[1].frame.FrameFormat()).TopMargin() }
		light := margin()
		SetThemeMode(ThemeDark)
		drained(group)
		if group.backdropOn || light-margin() != chatSeamSpace {
			t.Error("dark theme retained the background or its padding")
		}
		m.showFeed(m.blank)
		SetThemeMode(ThemeLight)
		m.showFeed(group)
		drained(group)
		if !group.backdropOn || margin() != light {
			t.Error("light theme did not restore the background on reopening the group DM")
		}
	})
}

func TestChatBackdropThread(t *testing.T) {
	fake, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ChatBackground.Texture = "none" // проверяем точный цвет под текстом
	onMain(func() {
		previous := ThemeModeNow()
		SetThemeMode(ThemeLight)
		defer SetThemeMode(previous)
		a := NewApp(cfg, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		sv := &server{url: s.ServerURL}
		a.servers = []*server{sv}
		a.shell.w.Resize(1200, 720)
		a.shell.Show()
		a.openMain(sv, s, true, nil)
		defer func() {
			a.closeMain(sv)
			a.shell.w.Close()
		}()
		m, settings := sv.main, a.chatBackground.settings
		if !waitFor(t, "threads in sidebar", func() bool {
			return m.connectedOnce && m.items[threadsID] != nil && len(m.st.Threads()) > 0
		}) {
			return
		}
		// Открываем из списка тредов, а не из ленты родительского канала.
		m.sidebar.SetCurrentItem(m.items[threadsID])
		f := m.panel.feed
		open := func(id string, count int) bool {
			m.openThread(id)
			return waitFor(t, "thread messages", func() bool {
				return m.thread != nil && m.thread.rootID == id && m.thread.tl.Loaded && len(f.items) == count
			})
		}
		if !open(m.st.Threads()[0].PostId, 4) {
			return
		}
		checkThreadMarker(t, m.threadsList, 0, true)
		shotWidget(t, m.w, "chat-background-thread-open")
		reply := f.items[1] // ответ другого автора без подсветки упоминания
		if m.current != threadsID || f.backdrop != &a.chatBackground || !f.backdropOn || !reply.backdropGap {
			t.Error("thread from the list did not inherit its channel's background")
			return
		}
		checkColor := func(want uint) {
			settle()
			r := f.contentRect(reply)
			y := r.Y() + (r.Height()+int(tmp(reply.content.FrameFormat()).TopMargin()))/2
			pm := f.view.Viewport().Grab()
			defer free(pm)
			img := pm.ToImage()
			defer free(img)
			dpr := img.DevicePixelRatio()
			if y < 0 || int(float64(y)*dpr) >= img.Height() {
				t.Errorf("reply outside viewport at y=%d", y)
				return
			}
			if got := img.Pixel(int(2*dpr), int(float64(y)*dpr)); got != want {
				t.Errorf("thread background color %08x, want %08x", got, want)
			}
		}
		want := a.chatBackground.color(chatAuthor(reply.post)).Rgb()
		checkColor(want)
		m.detachThread()
		checkColor(want)

		// Настройка применяется сразу и в отдельном окне.
		margin := func() float64 { return tmp(reply.frame.FrameFormat()).TopMargin() }
		withGap := margin()
		settings.Disabled = true
		a.setChatBackground(settings, nil)
		if f.backdropOn || withGap-margin() != chatSeamSpace {
			t.Error("disabling the backdrop left extra space in the detached thread")
		}
		checkColor(qcolor(Pal().Surf).Rgb())
		settings.Disabled = false
		a.setChatBackground(settings, nil)
		checkColor(want)

		// У одного автора с упоминаниями и двумя ответами видно оба края
		// поля. Счётчик и все сообщения лежат на одном цвете и в канале,
		// и в треде лички один на один.
		m.toggleDetach()
		bob := fake.UserID("bob")
		var dm string
		for _, ch := range m.st.DirectChannels() {
			if ch.Type == model.ChannelTypeDirect && m.st.DMPeer(ch) == bob {
				dm = ch.Id
				break
			}
		}
		if dm == "" {
			t.Error("no direct channel with bob")
			return
		}
		for _, tc := range []struct{ channel, shot, name string }{
			{m.thread.channelID, "chat-background-thread", "channel"},
			{dm, "chat-background-thread-dm", "one-to-one DM"},
		} {
			root := fake.PostMissed(&model.Post{ChannelId: tc.channel, UserId: bob, Message: "Сборка для @alice"})
			for _, message := range []string{"Первый отчёт для @alice", "И второй для @alice"} {
				fake.PostMissed(&model.Post{ChannelId: tc.channel, RootId: root.Id, UserId: bob, Message: message})
			}
			if tc.channel == dm {
				m.sidebar.SetCurrentItem(m.items[dm])
				if m.current != dm || m.feed != m.feeds[dm] || m.feed.backdrop != &a.chatBackground || !m.feed.backdropOn {
					t.Error("the main one-to-one DM feed did not get its background")
					return
				}
			}
			if !open(root.Id, 3) {
				return
			}
			checkThreadField(t, f, tc.name+" docked")
			shotWidget(t, m.panel.w, tc.shot)
			m.detachThread()
			checkThreadField(t, f, tc.name+" detached")
			shotWidget(t, m.threadWin, tc.shot+"-detached")
			m.toggleDetach()
		}
	})
}

func TestChatBackdropThreadList(t *testing.T) {
	cacheDir := t.TempDir()
	onMain(func() {
		previous := ThemeModeNow()
		SetThemeMode(ThemeLight)
		defer SetThemeMode(previous)
		s := mm.Offline("https://chat.example.com", "", &model.User{Id: "me"})
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", cacheDir)
		defer func() {
			m.Close()
			m.w.Delete()
		}()
		b := &chatBackground{}
		m.chatBackground = b
		const alice, bob = "demo-oleg-56", "demo-kostya-0"
		m.st.AddChannel(&model.Channel{Id: "dm", Type: model.ChannelTypeDirect, Name: "me__" + alice}, nil)
		m.st.AddChannel(&model.Channel{Id: "town", Type: model.ChannelTypeOpen, DisplayName: "Town Square"}, nil)
		for i, post := range makePosts(100, 12) {
			post.ChannelId, post.UserId, post.Message = "town", bob, "Короткое превью треда"
			if i < 2 {
				post.ChannelId, post.UserId = "dm", alice
			}
			m.st.ApplyThread(&model.ThreadResponse{
				PostId: post.Id, Post: post, LastReplyAt: 100 - int64(i), ReplyCount: 2, UnreadMentions: int64(i % 2),
			})
		}
		m.w.Resize(1000, 540)
		m.w.Show()
		m.showThreads()
		l := m.threadsList
		l.SetCurrentRow(1) // текущая строка Qt, но тред не открыт
		l.SetVerticalScrollMode(qt.QAbstractItemView__ScrollPerPixel)
		l.VerticalScrollBar().SetValue(0)
		settle()
		vp := l.Viewport()
		grab := func() *qt.QImage {
			pm := vp.Grab()
			defer free(pm)
			return pm.ToImage()
		}
		pixel := func(img *qt.QImage, x, y int) uint {
			dpr := img.DevicePixelRatio()
			return img.Pixel(int(float64(x)*dpr), int(float64(y)*dpr))
		}
		y1 := tmp(l.VisualItemRect(l.Item(1))).Y()
		y2 := tmp(l.VisualItemRect(l.Item(2))).Y()
		if y1 != m.threadRow.height() || y2+32 >= vp.Height() {
			t.Errorf("test rows not visible in viewport: %d, %d, height %d", y1, y2, vp.Height())
			return
		}
		img := grab()
		defer free(img)
		ac, bc := b.color(alice).Rgb(), b.color(bob).Rgb()
		if ac == bc || pixel(img, 2, y1+32) != ac || pixel(img, 2, y2+32) != bc {
			t.Error("thread previews did not use their root authors' colors")
		}
		if pixel(img, 7, y1+32) != ac || pixel(img, vp.Width()-4, y1+40) != ac {
			t.Error("current row marked without an open thread")
		}
		lo, hi := y2+8, y2-8
		for x := 2; x < vp.Width()-2; x++ {
			if pixel(img, x, y1-1) != ac || pixel(img, x, y1) != ac {
				t.Error("a divider interrupts rows by the same author")
				break
			}
			y := y2 - 8
			for y < y2+8 && pixel(img, x, y) != bc {
				y++
			}
			lo, hi = min(lo, y), max(hi, y)
		}
		if hi-lo < 4 {
			t.Errorf("boundary between authors is flat: %d..%d", lo, hi)
		}

		var err error
		b.tile, err = loadChatTexture(config.ChatBackground{})
		if err != nil || b.tile == nil {
			t.Errorf("load thread list texture: %v", err)
			return
		}
		defer free(b.tile)
		before := grab()
		defer free(before)
		const dy = 17
		l.VerticalScrollBar().SetValue(dy)
		settle()
		after := grab()
		defer free(after)
		textured := false
		for y := y1 - 12; y < y2+20; y++ {
			textured = textured || pixel(before, 2, y) != pixel(img, 2, y)
			if pixel(before, 2, y) != pixel(after, 2, y-dy) {
				t.Errorf("thread list contour or texture shifted relative to the rows at y=%d", y)
				return
			}
		}
		if !textured {
			t.Error("thread list texture not drawn")
		}
		shotWidget(t, m.w, "chat-background-thread-list")

		checkPlain := func() {
			settle()
			plain := grab()
			defer free(plain)
			if pixel(plain, 2, y1+32-dy) != qcolor(Pal().Surf).Rgb() {
				t.Error("current row highlighted without an open thread")
			}
		}
		b.settings.Disabled = true
		checkPlain()
		b.settings.Disabled = false
		SetThemeMode(ThemeDark)
		checkPlain()
	})
}

func checkThreadField(t *testing.T, f *Feed, where string) {
	t.Helper()
	settle()
	root := f.items[0]
	if !f.backdropOn || f.backdrop == nil || !strings.Contains(root.html, "2 ответа") || root.bg != Pal().MenRow {
		t.Errorf("%s: expected a backdrop, reply count and a mentioned root", where)
		return
	}
	vp := f.view.Viewport()
	pm := vp.Grab()
	defer free(pm)
	img := pm.ToImage()
	defer free(img)
	dpr := img.DevicePixelRatio()
	pixel := func(x, y int) uint { return img.Pixel(int(float64(x)*dpr), int(float64(y)*dpr)) }
	want := f.backdrop.color(chatAuthor(root.post)).Rgb()
	w, h := vp.Width(), vp.Height()

	// Под строкой «2 ответа» не должно быть полосы другого цвета, даже
	// если корень и ответы помечены упоминанием. Слева от текста цвет
	// неизменен от середины корня до середины последнего ответа.
	r, last := f.contentRect(root), f.contentRect(f.items[2])
	y0, y1 := r.Y()+r.Height()/2, last.Y()+last.Height()/2
	if y0 < 0 || y1 <= y0 || y1 >= h {
		t.Errorf("%s: short thread doesn't fit in its viewport (%d..%d in %d)", where, y0, y1, h)
		return
	}
	for y := y0; y <= y1; y++ {
		if got := pixel(2, y); got != want {
			t.Errorf("%s: same-author field interrupted at y=%d: %08x, want %08x", where, y, got, want)
			return
		}
	}
	if got := pixel(9, y0); got != want {
		t.Errorf("%s: stripe beside the mention: %08x, want background %08x", where, got, want)
	}

	// Измеряем первую и последнюю закрашенную точку в каждом столбце:
	// у обоих краёв есть изгибы, а поле не обрезано самим viewport.
	topMin, topMax, bottomMin, bottomMax := h, 0, h, 0
	for x := 2; x < w-2; x++ {
		top, bottom := 0, h-1
		for top < h && pixel(x, top) != want {
			top++
		}
		for bottom > top && pixel(x, bottom) != want {
			bottom--
		}
		topMin, topMax = min(topMin, top), max(topMax, top)
		bottomMin, bottomMax = min(bottomMin, bottom), max(bottomMax, bottom)
	}
	if topMin == 0 || bottomMax >= h-1 || topMax-topMin < 4 || bottomMax-bottomMin < 4 {
		t.Errorf("%s: straight or clipped edges: top %d..%d, bottom %d..%d in %d px",
			where, topMin, topMax, bottomMin, bottomMax, h)
	}
}
