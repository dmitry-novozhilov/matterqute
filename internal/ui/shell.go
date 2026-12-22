package ui

import (
	"fmt"
	"slices"
	"strings"

	qt "github.com/mappu/miqt/qt6"
)

// ConnState — что показывает строка состояния справа.
type ConnState int

const (
	ConnNone         ConnState = iota // не подключено (окно входа)
	ConnConnecting                    // подключаемся
	ConnOnline                        // в сети
	ConnReconnecting                  // обрыв, переподключаемся
	ConnUnavailable                   // сервер недоступен
)

// Shell — единственное окно приложения: меню, строка состояния, а в центре
// вход или окно сервера.
type Shell struct {
	w        *qt.QMainWindow
	stack    *qt.QStackedWidget
	user     *qt.QLabel
	mood     *qt.QLabel // свой статус: эмодзи рядом с @user
	moodText *qt.QLabel // и его текст
	server   *qt.QLabel
	myStatus *qt.QAction
	dot      *qt.QLabel
	status   *qt.QLabel
	conn     ConnState

	logout     *qt.QAction
	themeActs  map[ThemeMode]*qt.QAction
	trayAct    *qt.QAction // «Вид → Значок в трее…»
	browseAct  *qt.QAction // «Обзор каналов…» и «Создать канал…»: есть, когда вошли
	switchAct  *qt.QAction // «Перейти к каналу…»
	newMsgAct  *qt.QAction // «Новое личное сообщение…»
	readAllAct *qt.QAction // «Отметить всё прочитанным»
	profileAct *qt.QAction // «Профиль и уведомления…»
	createAct  *qt.QAction
	typingActs [2]*qt.QAction // «Вид → «Печатает…»»: показывать, сообщать
	alertAct   *qt.QAction    // «Вид → Мигать на панели задач»
	spellAct   *qt.QAction    // «Вид → Проверка орфографии»
	help       *helpWindow    // окно справки; nil — не открывали
	shortcuts  *qt.QWidget    // окно «Сочетания клавиш»; nil — закрыто
	about      *dialog        // «О программе»
	serverMenu *qt.QMenu

	// HideOnClose — крестик прячет окно в трей, а не завершает приложение:
	// иначе уведомления перестанут приходить. Включается, когда трей есть.
	HideOnClose bool
	quitting    bool
	quitApp     func() // QCoreApplication::quit; в тестах — подделка

	OnLogout         func()
	OnClose          func()              // окно закрывается или прячется в трей: сохранить, что нужно
	OnQuit           func()              // приложение завершается («Выход»): сохранить, что нужно
	OnSelectServer   func(i int)         // выбран сервер в меню «Сервер»
	OnStatus         func(at *qt.QPoint) // открыть панель статуса (клик по @user или «Файл → Статус…»)
	OnAddServer      func()
	OnRemoveServer   func()         // «Удалить сервер…» — текущий
	OnTrayColors     func()         // «Вид → Значок в трее…»
	OnChatBackground func()         // «Вид → Фон чатов…»
	OnEmojiSize      func(size int) // «Вид → Размер эмодзи»
	OnBrowseChannels func()         // «Файл → Обзор каналов…» — на текущем сервере
	OnSwitcher       func()         // «Файл → Перейти к каналу…» — на текущем сервере
	OnNewMessage     func()         // «Файл → Новое личное сообщение…»
	OnMarkAllRead    func()         // «Файл → Отметить всё прочитанным» — на текущем сервере
	OnProfile        func()         // «Файл → Профиль и уведомления…»
	OnCreateChannel  func()         // «Файл → Создать канал…»
	// «Вид → Имена людей» — на текущем сервере: что выбрано и можно ли
	// менять (ok=false — не вошли), и выбор.
	OnNameFormatState func() (format string, locked, ok bool)
	OnNameFormat      func(format string)
}

// ServerItem — пункт меню «Сервер».
type ServerItem struct {
	Host     string
	Active   bool
	Mentions int64 // упоминания и непрочитанные лички
}

func NewShell() *Shell {
	s := &Shell{w: qt.NewQMainWindow2(), stack: qt.NewQStackedWidget2(), themeActs: map[ThemeMode]*qt.QAction{},
		quitApp: qt.QCoreApplication_Quit}
	s.w.SetWindowTitle(AppTitle)
	s.w.SetWindowIcon(appIcon())
	s.w.Resize(1280, 800)
	s.w.SetMinimumSize2(900, 600)
	s.w.SetCentralWidget(s.stack.QWidget)

	file := s.w.MenuBar().AddMenuWithTitle("&Файл")
	s.logout = file.QWidget.AddActionWithText("Выйти из аккаунта")
	s.logout.OnTriggered(func() {
		if s.OnLogout != nil {
			s.OnLogout()
		}
	})
	// Сочетание — только подписью: Ctrl+K ловит окно сервера (два владельца —
	// и Qt не сработает ни один).
	s.switchAct = file.QWidget.AddActionWithText("Перейти к каналу…\tCtrl+K")
	s.switchAct.OnTriggered(func() {
		if s.OnSwitcher != nil {
			s.OnSwitcher()
		}
	})
	// Сочетание у действия окна сервера: в меню — только подпись (см. Ctrl+K).
	s.newMsgAct = file.QWidget.AddActionWithText("Новое личное сообщение…\tCtrl+Shift+K")
	s.newMsgAct.OnTriggered(func() {
		if s.OnNewMessage != nil {
			s.OnNewMessage()
		}
	})
	s.readAllAct = file.QWidget.AddActionWithText("Отметить всё прочитанным")
	s.readAllAct.OnTriggered(func() {
		if s.OnMarkAllRead != nil {
			s.OnMarkAllRead()
		}
	})
	s.browseAct = file.QWidget.AddActionWithText("Обзор каналов…")
	s.browseAct.OnTriggered(func() {
		if s.OnBrowseChannels != nil {
			s.OnBrowseChannels()
		}
	})
	s.createAct = file.QWidget.AddActionWithText("Создать канал…")
	s.createAct.OnTriggered(func() {
		if s.OnCreateChannel != nil {
			s.OnCreateChannel()
		}
	})
	file.AddSeparator()
	s.profileAct = file.QWidget.AddActionWithText("Профиль и уведомления…")
	s.profileAct.OnTriggered(func() {
		if s.OnProfile != nil {
			s.OnProfile()
		}
	})
	s.myStatus = file.QWidget.AddActionWithText("Статус…")
	// Панель статуса — всегда над своим именем в строке состояния, и из меню тоже.
	s.myStatus.OnTriggered(func() {
		if s.OnStatus != nil {
			s.OnStatus(s.user.MapToGlobalWithQPoint(tmp(qt.NewQPoint2(0, 0))))
		}
	})
	file.AddSeparator()
	quit := file.QWidget.AddActionWithText("Выход")
	quit.SetShortcut(tmp(qt.NewQKeySequence2("Ctrl+Q")))
	quit.OnTriggered(s.Quit)
	s.w.OnCloseEvent(func(super func(*qt.QCloseEvent), e *qt.QCloseEvent) {
		if s.OnClose != nil {
			s.OnClose()
		}
		if s.HideOnClose && !s.quitting {
			e.Ignore()
			s.w.Hide()
			return
		}
		super(e)
	})

	view := s.w.MenuBar().AddMenuWithTitle("&Вид")
	themes := view.AddMenuWithTitle("Тема")
	fontsAct := view.QWidget.AddActionWithText("Шрифты…")
	fontsAct.OnTriggered(func() { showFontsDialog(s.w.QWidget) })
	s.buildZoomMenu(view.AddMenuWithTitle("Масштаб"))
	s.buildEmojiSizeMenu(view.AddMenuWithTitle("Размер эмодзи"))
	view.QWidget.AddActionWithText("Фон чатов…").OnTriggered(func() {
		if s.OnChatBackground != nil {
			s.OnChatBackground()
		}
	})
	typing := view.AddMenuWithTitle("«Печатает…»")
	showTyping := typing.QWidget.AddActionWithText("Показывать, кто печатает")
	sendTyping := typing.QWidget.AddActionWithText("Сообщать, что печатаю я")
	for _, a := range []*qt.QAction{showTyping, sendTyping} {
		a.SetCheckable(true)
	}
	showTyping.SetChecked(style.typingShow)
	sendTyping.SetChecked(style.typingSend)
	chosen := func() {
		SetTyping(showTyping.IsChecked(), sendTyping.IsChecked())
		if OnTypingChosen != nil {
			OnTypingChosen(style.typingShow, style.typingSend)
		}
	}
	showTyping.OnTriggered(chosen)
	sendTyping.OnTriggered(chosen)
	s.typingActs = [2]*qt.QAction{showTyping, sendTyping}
	s.spellAct = view.QWidget.AddActionWithText("Проверка орфографии")
	s.spellAct.SetCheckable(true)
	s.spellAct.OnTriggered(func() {
		SetSpellcheck(s.spellAct.IsChecked())
		if OnSpellcheckChosen != nil {
			OnSpellcheckChosen(spellState.on)
		}
	})
	syncSpell := func() {
		s.spellAct.SetChecked(spellState.on && spellState.failed == "")
		s.spellAct.SetEnabled(spellState.failed == "")
		if spellState.failed != "" {
			s.spellAct.SetText("Проверка орфографии (" + spellState.failed + ")")
		}
	}
	syncSpell()
	s.w.OnDestroyed(onSpell(syncSpell)) // окно удалено — пункта меню больше нет
	s.buildNamesMenu(view.AddMenuWithTitle("Имена людей"))
	s.alertAct = view.QWidget.AddActionWithText("Мигать на панели задач при уведомлении")
	s.alertAct.SetCheckable(true)
	s.alertAct.SetChecked(style.alert)
	s.alertAct.OnTriggered(func() {
		SetTaskbarAlert(s.alertAct.IsChecked())
		if OnTaskbarAlertChosen != nil {
			OnTaskbarAlertChosen(style.alert)
		}
	})
	s.trayAct = view.QWidget.AddActionWithText("Значок в трее…")
	s.trayAct.SetVisible(false) // только если трей есть
	s.trayAct.OnTriggered(func() {
		if s.OnTrayColors != nil {
			s.OnTrayColors()
		}
	})
	group := qt.NewQActionGroup(s.w.QObject)
	for _, t := range []struct {
		mode  ThemeMode
		title string
	}{{ThemeSystem, "Системная"}, {ThemeLight, "Светлая"}, {ThemeDark, "Тёмная"}} {
		a := themes.QWidget.AddActionWithText(t.title)
		a.SetCheckable(true)
		group.AddAction(a)
		mode := t.mode
		a.OnTriggered(func() {
			SetThemeMode(mode)
			if OnThemeModeChosen != nil {
				OnThemeModeChosen(mode)
			}
		})
		s.themeActs[t.mode] = a
	}
	s.themeActs[ThemeModeNow()].SetChecked(true)

	s.serverMenu = s.w.MenuBar().AddMenuWithTitle("&Сервер")
	s.SetServers(nil)
	s.buildHelpMenu()

	s.user = qt.NewQLabel2()
	s.mood = qt.NewQLabel2()
	s.moodText = qt.NewQLabel2()
	s.server = qt.NewQLabel2()
	// Клик по своему имени или статусу — панель статуса, как аватар в веб-клиенте.
	for _, l := range []*qt.QLabel{s.user, s.mood, s.moodText} {
		l.SetCursor(tmp(qt.NewQCursor2(qt.PointingHandCursor)))
		l.SetToolTip("Статус")
		l.OnMousePressEvent(func(_ func(*qt.QMouseEvent), e *qt.QMouseEvent) {
			if e.Button() == qt.LeftButton && s.OnStatus != nil {
				s.OnStatus(s.user.MapToGlobalWithQPoint(tmp(qt.NewQPoint2(0, 0))))
			}
		})
	}
	s.dot = qt.NewQLabel2()
	s.status = qt.NewQLabel2()
	left := qt.NewQWidget2()
	ll := qt.NewQHBoxLayout(left)
	ll.SetContentsMargins(10, 0, 0, 0)
	ll.SetSpacing(8)
	ll.AddWidget(s.user.QWidget)
	mood := qt.NewQHBoxLayout2() // эмодзи и текст — вплотную
	mood.SetSpacing(4)
	mood.AddWidget(s.mood.QWidget)
	mood.AddWidget(s.moodText.QWidget)
	ll.AddLayout(mood.QLayout)
	ll.AddSpacing(4)
	ll.AddWidget(s.server.QWidget)
	right := qt.NewQWidget2()
	rl := qt.NewQHBoxLayout(right)
	rl.SetContentsMargins(0, 0, 10, 0)
	rl.SetSpacing(6)
	rl.AddWidget(s.dot.QWidget)
	rl.AddWidget(s.status.QWidget)
	s.w.StatusBar().AddWidget(left)
	s.w.StatusBar().AddPermanentWidget(right)
	s.w.StatusBar().SetSizeGripEnabled(false)
	s.SetUser("", "")
	s.SetConnection(ConnNone)
	OnThemeChanged(s.restyle)
	s.restyle()
	return s
}

// OnThemeModeChosen — пользователь выбрал тему в меню (сохранить в настройках).
var OnThemeModeChosen func(ThemeMode)

func (s *Shell) Show() { s.w.Show() }

// SetPage показывает страницу (вход или окно сервера) в центре окна.
func (s *Shell) SetPage(w *qt.QWidget) {
	if s.stack.IndexOf(w) < 0 {
		s.stack.AddWidget(w)
	}
	s.stack.SetCurrentWidget(w)
}

// RemovePage убирает страницу и удаляет её виджеты.
func (s *Shell) RemovePage(w *qt.QWidget) {
	s.stack.RemoveWidget(w)
	w.DeleteLater()
}

// SetUser — «@alice  mm.example.com» слева в строке состояния; пусто — окно входа.
func (s *Shell) SetUser(username, serverURL string) {
	s.logout.SetEnabled(username != "")
	s.myStatus.SetEnabled(username != "")
	if username == "" {
		s.user.SetText("")
		s.server.SetText("")
		s.SetMood(nil, "", "")
		return
	}
	s.user.SetText("@" + username)
	s.server.SetText(hostOf(serverURL))
}

// moodWidth — дальше текст своего статуса в строке состояния обрезается «…».
const moodWidth = 280

// SetMood — свой статус рядом с @user: эмодзи, текст (длинный — обрезан,
// целиком — в подсказке) и подсказка с текстом и сроком; nil — статуса нет.
func (s *Shell) SetMood(pm *qt.QPixmap, text, tip string) {
	if pm == nil {
		s.mood.Clear()
		s.mood.SetVisible(false)
		s.moodText.Clear()
		s.moodText.SetVisible(false)
		return
	}
	s.mood.SetPixmap(pm)
	s.mood.SetToolTip(tip)
	s.mood.SetVisible(true)
	s.moodText.SetText(s.moodText.FontMetrics().ElidedText(text, qt.ElideRight, moodWidth))
	s.moodText.SetToolTip(tip)
	s.moodText.SetVisible(text != "")
}

// SetServers — меню «Сервер» (решение 6d): текущий сервер с галочкой, у
// остальных — счётчик упоминаний и непрочитанных личек, Ctrl+1…9. Пока меню
// закрыто, о новом на другом сервере говорит точка у заголовка «Сервер».
func (s *Shell) SetServers(items []ServerItem) {
	s.serverMenu.Clear()
	news := false
	for i, it := range items {
		text := it.Host
		if !it.Active && it.Mentions > 0 {
			text += "   " + fmt.Sprint(it.Mentions)
			news = true
		}
		a := s.serverMenu.QWidget.AddActionWithText(text)
		a.SetCheckable(true)
		a.SetChecked(it.Active)
		if i < 9 {
			a.SetShortcut(tmp(qt.NewQKeySequence2(fmt.Sprintf("Ctrl+%d", i+1))))
		}
		a.OnTriggered(func() {
			if s.OnSelectServer != nil {
				s.OnSelectServer(i)
			}
		})
	}
	if len(items) > 0 {
		s.serverMenu.AddSeparator()
	}
	add := s.serverMenu.QWidget.AddActionWithText("Добавить сервер…")
	add.SetIcon(icon("plus", Pal().Tx2, 16))
	add.OnTriggered(func() {
		if s.OnAddServer != nil {
			s.OnAddServer()
		}
	})
	if slices.ContainsFunc(items, func(it ServerItem) bool { return it.Active }) {
		remove := s.serverMenu.QWidget.AddActionWithText("Удалить сервер…")
		remove.OnTriggered(func() {
			if s.OnRemoveServer != nil {
				s.OnRemoveServer()
			}
		})
	}
	// Цветную точку в заголовок пункта строки меню Qt не нарисует — ставим «•».
	title := "&Сервер"
	if news {
		title += " •"
	}
	s.serverMenu.SetTitle(title)
}

// ShowMessage — короткое сообщение слева в строке состояния (на 10 с); "" — убрать.
func (s *Shell) ShowMessage(text string) {
	if text == "" {
		s.w.StatusBar().ClearMessage()
		return
	}
	s.w.StatusBar().ShowMessage2(text, 10000)
}

func (s *Shell) SetConnection(c ConnState) {
	s.conn = c
	s.restyle()
}

func (s *Shell) restyle() {
	p := Pal()
	text, color := "не подключено", p.Tx3
	switch s.conn {
	case ConnConnecting:
		text, color = "подключаемся…", p.Warn
	case ConnOnline:
		text, color = "в сети", p.Good
	case ConnReconnecting:
		text, color = "нет соединения, переподключаемся…", p.Warn
	case ConnUnavailable:
		text, color = "сервер недоступен", p.Dang
	}
	s.status.SetText(text)
	s.dot.SetPixmap(dotPixmap(color, 8))
	s.user.SetStyleSheet(fmt.Sprintf("font-weight:600;color:%s", p.Tx))
	s.server.SetStyleSheet("color:" + p.Tx2)
	s.moodText.SetStyleSheet("color:" + p.Tx) // свой текст, а не служебное: темнее адреса сервера
	s.status.SetStyleSheet("color:" + p.Tx2)
}

func hostOf(serverURL string) string {
	return strings.TrimPrefix(strings.TrimPrefix(serverURL, "https://"), "http://")
}

// Geometry — место и размер окна (и развёрнуто ли) для следующего запуска.
func (s *Shell) Geometry() []byte { return s.w.SaveGeometry() }

// RestoreGeometry возвращает окно туда, где его оставили; звать до Show. Если
// того экрана больше нет, Qt сам вернёт окно на видимый. Пустое — как по умолчанию.
func (s *Shell) RestoreGeometry(g []byte) {
	if len(g) > 0 {
		s.w.RestoreGeometry(g)
	}
}

// Quit завершает приложение. Видимое окно сначала закрывается — так
// срабатывает closeEvent и сохраняется его положение; спрятанное в трей уже
// сохранено, когда пряталось.
func (s *Shell) Quit() {
	s.quitting = true
	if s.w.IsVisible() {
		s.w.Close()
	}
	if s.OnQuit != nil {
		s.OnQuit()
	}
	s.quitApp()
}

// Raise — окно поверх остальных и в фокусе, даже если было свёрнуто или в трее.
func (s *Shell) Raise() {
	s.w.SetWindowState(s.w.WindowState()&^qt.WindowMinimized | qt.WindowActive)
	s.w.Show()
	s.w.Raise()
	s.w.ActivateWindow()
}

// buildZoomMenu — «Вид → Масштаб»: крупнее, мельче, обычный; сочетания
// работают и в окне треда (ApplicationShortcut), в заголовке — текущий.
func (s *Shell) buildZoomMenu(menu *qt.QMenu) {
	for _, z := range []struct {
		title string
		keys  []string
		dir   int
	}{{"Крупнее", []string{"Ctrl+=", "Ctrl++"}, 1}, {"Мельче", []string{"Ctrl+-"}, -1}, {"Обычный размер", []string{"Ctrl+0"}, 0}} {
		a := menu.QWidget.AddActionWithText(z.title)
		var keys []qt.QKeySequence
		for _, k := range z.keys {
			keys = append(keys, *tmp(qt.NewQKeySequence2(k)))
		}
		a.SetShortcuts(keys)
		a.SetShortcutContext(qt.ApplicationShortcut)
		dir := z.dir
		a.OnTriggered(func() { zoomBy(dir) })
	}
	title := func() { menu.SetTitle(fmt.Sprintf("Масштаб: %d%%", style.zoom)) }
	title()
	s.w.OnDestroyed(OnThemeChanged(title)) // масштаб — через подписчиков темы
}

func (s *Shell) buildEmojiSizeMenu(menu *qt.QMenu) {
	group := qt.NewQActionGroup(menu.QObject)
	for _, size := range emojiSizes {
		a := menu.QWidget.AddActionWithText(fmt.Sprintf("%d×%d", size, size))
		a.SetCheckable(true)
		group.AddAction(a)
		a.SetChecked(size == style.emojiSize)
		a.OnTriggered(func() {
			if size != style.emojiSize && s.OnEmojiSize != nil {
				s.OnEmojiSize(size)
			}
		})
	}
}

// buildNamesMenu — «Вид → Имена людей»: отметки — по текущему серверу при
// каждом открытии (у каждого сервера своя настройка); запретил сервер
// менять — пункты серые.
func (s *Shell) buildNamesMenu(menu *qt.QMenu) {
	group := qt.NewQActionGroup(s.w.QObject)
	acts := map[string]*qt.QAction{}
	for _, f := range nameFormats {
		a := menu.QWidget.AddActionWithText(f.title)
		a.SetCheckable(true)
		group.AddAction(a)
		format := f.format
		a.OnTriggered(func() {
			if s.OnNameFormat != nil {
				s.OnNameFormat(format)
			}
		})
		acts[format] = a
	}
	menu.OnAboutToShow(func() {
		format, locked, ok := "", false, false
		if s.OnNameFormatState != nil {
			format, locked, ok = s.OnNameFormatState()
		}
		for f, a := range acts {
			a.SetChecked(ok && f == format)
			a.SetEnabled(ok && !locked)
		}
	})
}
