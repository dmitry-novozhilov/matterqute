package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/config"
	"matterqute/internal/emoji"
	"matterqute/internal/theme"
)

func TestEmojiSize(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		prev := style.emojiSize
		defer func() { style.emojiSize = prev }()
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		a := NewApp(cfg, nil, log)
		defer a.shell.w.Close()
		var acts []*qt.QAction
		for _, o := range descendants(a.shell.w.QObject) {
			if o.Inherits("QMenu") {
				if menu := qt.UnsafeNewQMenu(o.UnsafePointer()); menu.Title() == "Размер эмодзи" {
					acts = menu.Actions()
				}
			}
		}
		if len(acts) != 3 || !acts[1].IsChecked() || style.emojiSize != 24 {
			t.Errorf("пунктов размера эмодзи: %d, выбран размер %d", len(acts), style.emojiSize)
			return
		}
		m := NewMainWindow(s, log, "", t.TempDir())
		defer m.Close()
		a.servers = []*server{{main: m}}
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThread(root.Id)
		if !waitFor(t, "тред и эмодзи сервера", func() bool {
			return len(m.panel.feed.items) == 4 && m.assets.Emoji("partyparrot") != ""
		}) {
			return
		}
		m.SetColumns(240, threadMin)
		m.recent = m.recent.Add("tada").Add("joy").Add("+1").Add("heart")
		m.feed.Upsert(&model.Post{Id: "inline", UserId: root.UserId, ChannelId: root.ChannelId, CreateAt: root.CreateAt + 1,
			Message: "Привет 👍 :tada: :partyparrot:"})
		for i, size := range []int{16, 24, 32} {
			acts[i].Trigger()
			settle()
			if !acts[i].IsChecked() || acts[i].Text() != fmt.Sprintf("%d×%d", size, size) || style.emojiSize != size {
				t.Errorf("выбор %d: пункт %q, текущий размер %d", size, acts[i].Text(), style.emojiSize)
			}
			checkTextSize(t, m.feed.doc, "Привет", style.fonts.Feed.Size)
			checkTextSize(t, m.feed.doc, "👍", theme.EmojiFontSize(size))
			checkTextSize(t, m.feed.doc, "🎉", theme.EmojiFontSize(size))
			if got := m.feed.resources["emoji:partyparrot"]; got != [2]int{size, size} {
				t.Errorf("эмодзи в тексте: %v, нужно %d", got, size)
			}
			for _, f := range []*Feed{m.feed, m.panel.feed} {
				for _, name := range []string{"tada", "partyparrot"} {
					src := "reaction:" + root.Id + ":" + name
					if h := f.resources[src][1]; h != size+8 {
						t.Errorf("%s: высота %d, нужно %d", src, h, size+8)
					}
				}
			}
			f := m.panel.feed
			hoverPost(f, 2)
			q := f.quick
			if !q.more.IsVisible() || q.w.X()+q.w.Width() > f.view.Viewport().Width() || len(q.btns) == 0 || tmp(q.btns[0].IconSize()).Width() != size {
				t.Errorf("эмодзи %d: панель шириной %d в треде %d, кнопок %d, «Все реакции» видна: %v", size, q.w.Width(), f.view.Viewport().Width(), len(q.btns), q.more.IsVisible())
			} else {
				checkEmojiWidth(t, "быстрые реакции", tmp(q.btns[0].Grab()), size)
			}
			shotWidget(t, m.w, fmt.Sprintf("emoji-%d", size))
			if !waitFor(t, "список эмодзи сервера", func() bool { return len(m.customEmoji) > 0 }) {
				return
			}
			m.pickReaction(root)
			p := m.picker
			checkEmojiTabs(t, p, size)
			checkEmojiWidth(t, "Недавние", firstEmoji(p, 0), size)
			smileys := p.sections[1]
			x, y := p.cell(smileys, pickerCols*2-1)
			if p.iconSize != size || p.at(x+size/2, y+size/2) != smileys.names[pickerCols*2-1] || x+p.cellSize > p.scroll.Viewport().Width() {
				t.Errorf("сетка %d: значок %d, край ячейки %d, ширина %d", size, p.iconSize, x+p.cellSize, p.scroll.Viewport().Width())
			}
			shotWidget(t, p.w.QWidget, fmt.Sprintf("emoji-picker-%d", size))
			p.w.Close()
		}
		saved, err := config.Load(dir)
		if err != nil || saved.EmojiSize != 32 {
			t.Errorf("сохранение размера 32: %+v, %v", saved, err)
			return
		}
		style.emojiSize = 24
		next := NewApp(saved, nil, log)
		defer next.shell.w.Close()
		if style.emojiSize != 32 {
			t.Errorf("после перезапуска размер %d вместо 32", style.emojiSize)
		}
	})
}

func checkEmojiTabs(t *testing.T, p *emojiPicker, size int) {
	t.Helper()
	if n := len(p.all); n != len(emoji.Categories())+2 || p.tabs.Count() < n {
		t.Errorf("разделов с «Недавними» и «Эмодзи сервера»: %d, элементов в панели: %d", n, p.tabs.Count())
		return
	}
	right := 0
	for i, s := range p.all {
		tab := p.tabs.ItemAt(i).Widget()
		if tab == nil || !tab.IsVisible() {
			t.Errorf("не видна кнопка раздела %q", s.title)
			continue
		}
		if w := s.tab.Width() / resourceDPR; w != size {
			t.Errorf("раздел %q: ширина значка %d px, выбрано %d px", s.title, w, size)
		}
		if tab.X() < right || tab.X()+tab.Width() > tab.ParentWidget().Width() || tab.Width() < size || tab.Height() < size {
			t.Errorf("раздел %q при %d px: кнопка %d×%d на x=%d, свободно от %d до %d", s.title, size, tab.Width(), tab.Height(), tab.X(), right, tab.ParentWidget().Width())
		}
		right = tab.X() + tab.Width()
		if i == 1 {
			checkEmojiWidth(t, "кнопка «Смайлы и эмоции»", tmp(tab.Grab()), size)
		}
	}
}

func firstEmoji(p *emojiPicker, section int) *qt.QPixmap {
	x, y := p.cell(p.sections[section], 0)
	return tmp(p.grid.GrabWithRectangle(tmp(qt.NewQRect4(x, y, p.cellSize, p.cellSize))))
}

// По насыщенным цветам меряем сам рисунок (красное сердце или жёлтый
// смайлик), а не значок с прозрачными полями шрифта.
func checkEmojiWidth(t *testing.T, where string, pm *qt.QPixmap, size int) {
	t.Helper()
	img := tmp(pm.ToImage())
	w, h := img.Width(), img.Height()
	left, right := w, -1
	for y := range h {
		for x := range w {
			pixel := img.Pixel(x, y)
			r, g, b := pixel>>16&255, pixel>>8&255, pixel&255
			if max(r, g, b)-min(r, g, b) >= 80 {
				left, right = min(left, x), max(right, x)
			}
		}
	}
	width := float64(max(0, right-left+1)) / img.DevicePixelRatio()
	if width < float64(size-1) || width > float64(size+1) {
		t.Errorf("%s: ширина цветного эмодзи %.1f px, выбрано %d px", where, width, size)
	}
}

// Окно выбора реакции: разделы, эмодзи сервера, цветные картинки, поиск,
// реакция, недавние — на сервере, как у веб-клиента.
func TestReactionPicker(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.pickReaction(root)
		pk := m.picker
		if pk == nil || !pk.w.IsVisible() {
			t.Fatal("picker not shown")
		}
		if pk.sections[0].title != "Недавние" || !slices.Equal(pk.sections[0].names, emoji.Quick) {
			t.Errorf("first section %q %v, want «Недавние» with quick reactions (no recent yet)", pk.sections[0].title, pk.sections[0].names)
		}
		if !waitFor(t, "custom emoji section", func() bool {
			last := pk.sections[len(pk.sections)-1]
			return last.title == "Эмодзи сервера" && slices.Contains(last.names, "partyparrot")
		}) {
			return
		}

		// Кнопка раздела прокручивает к нему.
		flags := pk.sections[len(pk.sections)-2]
		if flags.title != "Флаги" {
			t.Fatalf("section before custom is %q", flags.title)
		}
		pk.scroll.VerticalScrollBar().SetValue(flags.top)
		settle()
		shotWidget(t, pk.w.QWidget, "emoji-picker-flags")
		pk.scroll.VerticalScrollBar().SetValue(0)
		settle()
		shotWidget(t, pk.w.QWidget, "emoji-picker")

		// 😀 — первый в «Смайлах» — нарисован цветным.
		checkEmojiWidth(t, "Смайлы", firstEmoji(pk, 1), pk.iconSize)

		// Поиск и Enter — реакция; окно закрывается.
		pk.search.SetText("tada")
		if got := pk.sections[0].names; len(got) == 0 || got[0] != "tada" {
			t.Errorf("search tada: %v", got)
		}
		qt.QCoreApplication_SendEvent(pk.search.QObject, qt.NewQKeyEvent(qt.QEvent__KeyPress, int(qt.Key_Return), qt.NoModifier).QEvent)
		if !waitFor(t, "tada reaction", func() bool { return HasReaction(feedPost(m.feed, root.Id), m.s.Me.Id, "tada") }) {
			return
		}
		waitFor(t, "picker closed", func() bool { return pk.closed })

		// Недавние — на сервере в формате веб-клиента, и следующее окно начинается с них.
		var saved emoji.Recent
		waitFor(t, "recent emoji saved", func() bool {
			prefs, _, err := m.s.Client.GetPreferencesByCategory(context.Background(), m.s.Me.Id, emoji.RecentCategory)
			if err != nil || len(prefs) != 1 || prefs[0].Name != m.s.Me.Id {
				return false
			}
			return json.Unmarshal([]byte(prefs[0].Value), &saved) == nil && len(saved) == 1
		})
		if len(saved) != 1 || saved[0] != (emoji.RecentEmoji{Name: "tada", UsageCount: 1}) {
			t.Errorf("saved recent %+v", saved)
		}
		m.pickReaction(root)
		if got := m.picker.sections[0].names; len(got) == 0 || got[0] != "tada" {
			t.Errorf("recent section after a reaction: %v", got)
		}
		m.picker.w.Close()
	})
}

// Кнопка эмодзи в поле ввода: окно над кнопкой, системное — символом в
// тексте, эмодзи сервера — «:имя: », оба — в недавние.
func TestComposerEmoji(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		m := NewMainWindow(s, slog.New(slog.NewTextHandler(io.Discard, nil)), "", t.TempDir())
		defer m.Close()
		if openTown(t, m) == nil {
			return
		}
		c := m.composer
		c.edit.SetPlainText("привет ")
		cur := c.edit.TextCursor()
		cur.MovePosition(qt.QTextCursor__End)
		c.edit.SetTextCursor(cur)
		c.emojiBtn.Click()
		pk := m.picker
		if pk == nil || pk.closed {
			t.Error("picker not shown")
			return
		}
		if btn := c.emojiBtn.MapToGlobalWithQPoint(qt.NewQPoint2(0, 0)); pk.w.Y()+pk.w.Height() > btn.Y() {
			t.Errorf("picker at y %d+%d, button at %d: not above the field", pk.w.Y(), pk.w.Height(), btn.Y())
		}
		pk.pick("tada")
		c.emojiBtn.Click()
		m.picker.pick("partyparrot")
		if got := c.edit.ToPlainText(); got != "привет 🎉:partyparrot: " {
			t.Errorf("composer text %q", got)
		}
		if got := m.recent.Names(); !slices.Contains(got, "partyparrot") || !slices.Contains(got, "tada") {
			t.Errorf("recent %v", got)
		}
	})
}
