package ui

import (
	"fmt"
	"path/filepath"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/config"
	"matterqute/resources/bg"
)

func showChatBackgroundDialog(parent *qt.QWidget, current *chatBackground, save func(config.ChatBackground, *qt.QPixmap)) *dialog {
	d := newDialog(parent, "Фон чатов")
	d.w.SetMinimumWidth(520)
	draft := &chatBackground{settings: current.settings}
	var loadErr error
	if current.tile != nil {
		draft.tile = qt.NewQPixmap5(current.tile) // Qt делит данные до первой правки
	} else {
		draft.tile, loadErr = loadChatTexture(draft.settings)
	}
	d.w.OnDestroyed(func() { free(draft.tile) })

	enabled := qt.NewQCheckBox3("Цветные поля авторов")
	setName(enabled.QObject, "chatBackgroundEnabled")
	enabled.SetChecked(!draft.settings.Disabled)
	d.lay.AddWidget(enabled.QWidget)
	hint := qt.NewQLabel3("В каналах, личках, тредах и списке «Треды», только в светлой теме.")
	hint.SetProperty("role", tmp(qt.NewQVariant11("hint")))
	hint.SetWordWrap(true)
	d.lay.AddWidget(hint.QWidget)

	options := qt.NewQWidget2()
	grid := qt.NewQGridLayout(options)
	grid.SetContentsMargins(0, 4, 0, 0)
	grid.SetColumnStretch(1, 1)
	chooser := qt.NewQComboBox2()
	setName(chooser.QObject, "chatBackgroundTexture")
	chooser.AddItem("Без текстуры")
	presets := bg.Textures()
	for _, t := range presets {
		chooser.AddItem(t.Label)
	}
	fileIndex := len(presets) + 1
	chooser.AddItem("Из файла…")
	selectCurrent := func() {
		index := 0
		id := chatTextureID(draft.settings)
		if id == "file" {
			index = fileIndex
			fm := tmp(qt.NewQFontMetrics(chooser.Font()))
			name := fm.ElidedText(filepath.Base(draft.settings.File), qt.ElideMiddle, 270)
			chooser.SetItemText(fileIndex, "Файл: "+name+"…")
			chooser.SetToolTip(draft.settings.File)
		} else {
			chooser.SetItemText(fileIndex, "Из файла…")
			chooser.SetToolTip("")
			for i, t := range presets {
				if t.ID == id {
					index = i + 1
					break
				}
			}
		}
		chooser.SetCurrentIndex(index)
	}
	selectCurrent()
	grid.AddWidget2(fieldLabel("Текстура").QWidget, 0, 0)
	grid.AddWidget3(chooser.QWidget, 0, 1, 1, 2)

	addLevel := func(row int, label, name, tip string, lo, hi, value int) (*qt.QSlider, *qt.QLabel) {
		slider := qt.NewQSlider3(qt.Horizontal)
		setName(slider.QObject, name)
		slider.SetRange(lo, hi)
		slider.SetValue(value)
		slider.SetToolTip(tip)
		percent := qt.NewQLabel2()
		percent.SetMinimumWidth(44)
		grid.AddWidget2(fieldLabel(label).QWidget, row, 0)
		grid.AddWidget2(slider.QWidget, row, 1)
		grid.AddWidget2(percent.QWidget, row, 2)
		return slider, percent
	}
	saturation, saturationPercent := addLevel(1, "Насыщенность", "chatBackgroundBrightness",
		"0 % — оттенки серого; 100 % — самые насыщенные цвета", 0, 100, chatBrightness(draft.settings))
	lightnessDefault := chatDefaultLightness()
	lightnessValue := lightnessDefault
	if draft.settings.Lightness != nil {
		lightnessValue = *draft.settings.Lightness
	}
	lightness, lightnessPercent := addLevel(2, "Светлость", "chatBackgroundLightness",
		"Чем выше значение, тем светлее фон", chatMinLightness, chatMaxLightness,
		min(chatMaxLightness, max(chatMinLightness, lightnessValue)))
	d.lay.AddWidget(options)

	message := qt.NewQLabel2()
	message.SetTextFormat(qt.PlainText)
	message.SetWordWrap(true)
	message.SetStyleSheet("color:" + Pal().Dang)
	showError := func(err error) {
		if err != nil {
			message.SetText(err.Error())
		}
		message.SetVisible(err != nil)
	}
	d.lay.AddWidget(message.QWidget)
	showError(loadErr)

	preview := newChatBackgroundPreview(draft)
	d.lay.AddWidget(preview.Widget())
	refresh := func() {
		options.SetEnabled(!draft.settings.Disabled)
		saturationPercent.SetText(fmt.Sprintf("%d %%", saturation.Value()))
		lightnessPercent.SetText(fmt.Sprintf("%d %%", lightness.Value()))
		preview.syncBackdrop()
	}
	enabled.OnToggled(func(on bool) {
		draft.settings.Disabled = !on
		refresh()
	})
	saturation.OnValueChanged(func(v int) {
		draft.settings.Brightness = nil
		if v != chatDefaultBrightness {
			draft.settings.Brightness = &v
		}
		refresh()
	})
	lightness.OnValueChanged(func(v int) {
		draft.settings.Lightness = nil
		if v != lightnessDefault {
			draft.settings.Lightness = &v
		}
		refresh()
	})
	chooser.OnActivated(func(i int) {
		candidate := draft.settings
		candidate.File = ""
		switch {
		case i == fileIndex:
			path := qt.QFileDialog_GetOpenFileName4(d.w.QWidget, "Картинка для фона чатов", draft.settings.File,
				"Картинки (*.png *.jpg *.jpeg *.webp *.bmp *.gif)")
			if d.closed {
				return
			}
			if path == "" {
				selectCurrent()
				return
			}
			candidate.Texture, candidate.File = "file", path
		case i > 0 && i < fileIndex:
			candidate.Texture = presets[i-1].ID
		default:
			candidate.Texture = "none"
		}
		tile, err := loadChatTexture(candidate)
		showError(err)
		if err == nil {
			free(draft.tile)
			draft.settings, draft.tile = candidate, tile
			refresh()
		}
		selectCurrent()
	})
	d.buttons("Сохранить", func() {
		tile := draft.tile
		draft.tile = nil // передаём владение приложению
		save(draft.settings, tile)
	})
	refresh()
	d.w.Show()
	return d
}

// Миниатюра — обычная лента: те же контуры, размеры текста и фактура, что
// в канале. У демонстрационных ID — мятный, персиковый и сиреневый оттенки.
func newChatBackgroundPreview(background *chatBackground) *Feed {
	const oleg, kostya, masha = "demo-oleg-56", "demo-kostya-0", "demo-masha-6"
	names := map[string]string{oleg: "Олег", kostya: "Костя", masha: "Маша"}
	f := NewFeed(FeedDeps{Me: &model.User{Id: "demo-self"}, Names: func(id string) string { return names[id] }})
	f.ReadOnly = true
	f.backdrop, f.backdropOn = background, background.enabled()
	f.view.SetMinimumHeight(290)
	// Нет ресурсов и анимаций, которые нужно останавливать в dispose.
	f.view.OnDestroyed(func() {
		f.disposed = true
		f.unsubscribe()
	})
	now := time.Now()
	at := time.Date(now.Year(), now.Month(), now.Day(), 10, 15, 0, 0, now.Location()).UnixMilli()
	f.SetPosts([]*model.Post{
		{ChannelId: "chat-preview", Id: "preview-1", UserId: oleg, CreateAt: at, Message: "Стенд уже поднялся?"},
		{ChannelId: "chat-preview", Id: "preview-2", UserId: kostya, CreateAt: at + 60_000, Message: "Да, сейчас пришлю ссылку"},
		{ChannelId: "chat-preview", Id: "preview-3", UserId: masha, CreateAt: at + 120_000, Message: "Отлично, проверю"},
		{ChannelId: "chat-preview", Id: "preview-4", UserId: oleg, CreateAt: at + 180_000, Message: "Вижу, всё работает"},
	}, false)
	return f
}
