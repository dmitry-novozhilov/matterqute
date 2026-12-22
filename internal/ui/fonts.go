package ui

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"

	qt "github.com/mappu/miqt/qt6"

	"matterqute/internal/config"
	"matterqute/internal/theme"
)

// Шрифты по дизайну; меняются в «Вид → Шрифты…».
var defaultFonts = config.Fonts{
	Sidebar: config.Font{Family: theme.SansFamily, Size: 14},
	Feed:    config.Font{Family: theme.SansFamily, Size: 14},
	Mono:    config.Font{Family: theme.MonoFamily, Size: 13},
}

const minFontSize, maxFontSize = 9, 32

// OnFontsChosen — шрифты выбрали в окне (сохранить в настройках).
var OnFontsChosen func(config.Fonts)

// SetFonts применяет шрифты сразу (с масштабом): всё, что подписано на смену
// темы (OnThemeChanged), перерисуется. Пустое — по дизайну.
func SetFonts(f config.Fonts) {
	fill := func(f, def config.Font) config.Font {
		if f.Family == "" {
			f.Family = def.Family
		}
		if f.Size == 0 {
			f.Size = def.Size
		}
		f.Size = max(minFontSize, min(f.Size, maxFontSize))
		return f
	}
	style.chosen = config.Fonts{
		Sidebar: fill(f.Sidebar, defaultFonts.Sidebar),
		Feed:    fill(f.Feed, defaultFonts.Feed),
		Mono:    fill(f.Mono, defaultFonts.Mono),
	}
	applyFonts()
}

// zoomSteps — масштаб, %: шаги Ctrl+= и Ctrl+−.
var zoomSteps = []int{80, 90, 100, 110, 125, 150, 175, 200}

// OnZoomChosen — масштаб сменили (сохранить в настройках).
var OnZoomChosen func(percent int)

// SetZoom — масштаб в процентах поверх выбранных шрифтов: сайдбар, лента с
// полем ввода, моноширинный разом; не из шагов (и 0) — 100.
func SetZoom(percent int) {
	if !slices.Contains(zoomSteps, percent) {
		percent = 100
	}
	style.zoom = percent
	applyFonts()
}

// zoomBy — масштаб на шаг крупнее (dir > 0), мельче (dir < 0) или обычный (0).
func zoomBy(dir int) {
	i := slices.Index(zoomSteps, style.zoom)
	switch {
	case dir == 0:
		i = slices.Index(zoomSteps, 100)
	case dir > 0:
		i = min(i+1, len(zoomSteps)-1)
	default:
		i = max(i-1, 0)
	}
	if zoomSteps[i] == style.zoom {
		return
	}
	SetZoom(zoomSteps[i])
	if OnZoomChosen != nil {
		OnZoomChosen(style.zoom)
	}
}

// applyFonts — шрифты в деле: выбранные с масштабом; всё, что подписано на
// смену темы, перерисуется.
func applyFonts() {
	scale := func(f config.Font) config.Font {
		f.Size = int(math.Round(float64(f.Size) * float64(style.zoom) / 100))
		return f
	}
	style.fonts = config.Fonts{Sidebar: scale(style.chosen.Sidebar), Feed: scale(style.chosen.Feed), Mono: scale(style.chosen.Mono)}
	for _, l := range style.listeners {
		l()
	}
}

// font — шрифт семейства f (общий, см. cachedFont: не менять).
func font(f config.Font, px int, weight qt.QFont__Weight) *qt.QFont {
	// Эмодзи — запасным цветным шрифтом, как у всего приложения.
	return cachedFont([]string{f.Family, theme.EmojiFamily}, max(minFontSize-2, px), weight)
}

// sidebarFont — шрифт сайдбара; delta — к размеру (подписи групп мельче на 2).
func sidebarFont(delta int, weight qt.QFont__Weight) *qt.QFont {
	return font(style.fonts.Sidebar, style.fonts.Sidebar.Size+delta, weight)
}

// feedFont — шрифт текста сообщений и поля ввода.
func feedFont() *qt.QFont { return font(style.fonts.Feed, style.fonts.Feed.Size, qt.QFont__Normal) }

// monoFamily — моноширинное семейство (время сообщений, код, плеер).
func monoFamily() string { return style.fonts.Mono.Family }

// feedPx — размер из макета (там лента 14 px) при выбранном размере ленты.
func feedPx(n int) int {
	return int(math.Round(float64(n) * float64(style.fonts.Feed.Size) / float64(defaultFonts.Feed.Size)))
}

// Размеры в HTML ленты: код и время — моноширинным, эмодзи — без масштаба.
var fontSizeRe = regexp.MustCompile(`(font-family:'(?:PT Mono|` + theme.EmojiFamily + `)';)?font-size:(\d+)px`)

// scaleFonts — HTML ленты пишется в пикселях макета (лента 14 px, моно 13 px):
// перед вставкой в документ размеры пересчитываются под выбранные шрифты, а
// моноширинное семейство подменяется выбранным. Одно место вместо правки
// каждой строки разметки.
func scaleFonts(html string) string {
	f := style.fonts
	if f == defaultFonts {
		return html
	}
	return fontSizeRe.ReplaceAllStringFunc(html, func(m string) string {
		sub := fontSizeRe.FindStringSubmatch(m)
		if sub[1] == "font-family:'"+theme.EmojiFamily+"';" {
			return m
		}
		n, _ := strconv.Atoi(sub[2])
		if sub[1] != "" {
			return fmt.Sprintf("font-family:'%s';font-size:%dpx", f.Mono.Family, max(minFontSize-2, n-defaultFonts.Mono.Size+f.Mono.Size))
		}
		return fmt.Sprintf("font-size:%dpx", feedPx(n))
	})
}

// showFontsDialog — «Вид → Шрифты…»: семейство и размер для сайдбара, ленты и
// моноширинного; меняются сразу, «Сбросить» — по дизайну.
func showFontsDialog(parent *qt.QWidget) {
	d := newDialog(parent, "Шрифты")
	type row struct {
		family *qt.QFontComboBox
		size   *qt.QSpinBox
	}
	var rows []row
	current := func() config.Fonts {
		get := func(r row) config.Font {
			return config.Font{Family: r.family.CurrentFont().Family(), Size: r.size.Value()}
		}
		return config.Fonts{Sidebar: get(rows[0]), Feed: get(rows[1]), Mono: get(rows[2])}
	}
	applying := false
	apply := func() {
		if applying {
			return
		}
		f := current()
		SetFonts(f)
		if OnFontsChosen != nil {
			OnFontsChosen(f)
		}
	}
	set := func(f config.Fonts) {
		applying = true
		for i, v := range []config.Font{f.Sidebar, f.Feed, f.Mono} {
			qf := tmp(qt.NewQFont())
			qf.SetFamily(v.Family)
			rows[i].family.SetCurrentFont(qf)
			rows[i].size.SetValue(v.Size)
		}
		applying = false
	}
	grid := qt.NewQGridLayout2()
	grid.SetHorizontalSpacing(8)
	grid.SetVerticalSpacing(8)
	for i, title := range []string{"Сайдбар", "Лента и поле ввода", "Моноширинный: код, время"} {
		fam := qt.NewQFontComboBox2()
		if i == 2 {
			fam.SetFontFilters(qt.QFontComboBox__MonospacedFonts)
		}
		size := qt.NewQSpinBox2()
		size.SetRange(minFontSize, maxFontSize)
		size.SetSuffix(" px")
		fam.OnCurrentFontChanged(func(*qt.QFont) { apply() })
		size.OnValueChanged(func(int) { apply() })
		grid.AddWidget2(fieldLabel(title).QWidget, i, 0)
		grid.AddWidget2(fam.QWidget, i, 1)
		grid.AddWidget2(size.QWidget, i, 2)
		rows = append(rows, row{fam, size})
	}
	grid.SetColumnStretch(1, 1)
	d.lay.AddLayout(grid.QLayout)
	set(style.chosen) // без масштаба: он поверх

	reset := qt.NewQPushButton3("Сбросить")
	reset.OnClicked(func() {
		set(defaultFonts)
		SetFonts(config.Fonts{})
		if OnFontsChosen != nil {
			OnFontsChosen(config.Fonts{})
		}
	})
	d.bottom.AddWidget(reset.QWidget)
	d.bottom.AddStretch()
	done := qt.NewQPushButton3("Готово")
	done.SetProperty("primary", tmp(qt.NewQVariant11("true")))
	done.SetDefault(true)
	done.OnClicked(func() { d.w.Close() })
	d.bottom.AddWidget(done.QWidget)
	d.w.SetMinimumWidth(520)
	d.w.Show()
}
