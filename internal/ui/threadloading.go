package ui

import (
	"fmt"
	"time"

	qt "github.com/mappu/miqt/qt6"
)

const (
	threadLoadingMessages = "Загружаем сообщения треда…"
	threadLoadingProfiles = "Загружаем профили авторов…"
	threadConnecting      = "Подключаемся к серверу…"
	threadReconnecting    = "Переподключаемся к серверу…"
)

// threadProgress — заглушка вместо ленты треда. Меняем строку раз в
// секунду, не пересобирая документ ленты и не перезапуская анимацию.
type threadProgress struct {
	w       *qt.QFrame
	text    *qt.QLabel
	spin    *spinner
	timer   *qt.QTimer
	stage   string
	started time.Time
}

func newThreadProgress() *threadProgress {
	p := &threadProgress{w: qt.NewQFrame2(), text: qt.NewQLabel2()}
	setName(p.w.QObject, "threadProgress")
	p.text.SetAlignment(qt.AlignCenter)
	p.text.SetTextFormat(qt.PlainText)
	p.text.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)
	p.text.SetWordWrap(true)
	img := qt.NewQLabel2()
	img.SetAlignment(qt.AlignCenter)

	lay := qt.NewQVBoxLayout(p.w.QWidget)
	lay.SetContentsMargins(12, 0, 12, 0)
	lay.SetSpacing(8)
	lay.AddStretch()
	lay.AddWidget(img.QWidget)
	lay.AddWidget(p.text.QWidget)
	lay.AddStretch()

	p.spin = newSpinner(p.w.QObject, img.SetPixmap)
	p.timer = qt.NewQTimer2(p.w.QObject)
	p.timer.SetInterval(1000)
	p.timer.OnTimeout(p.tick)
	p.w.OnShowEvent(func(super func(*qt.QShowEvent), e *qt.QShowEvent) {
		super(e)
		p.tick()
		p.spin.start(Pal().Tx3, 24)
		p.timer.Start2()
	})
	p.w.OnHideEvent(func(super func(*qt.QHideEvent), e *qt.QHideEvent) {
		super(e)
		p.stop()
	})
	p.w.Hide()
	return p
}

func (p *threadProgress) show(stage string, started time.Time) {
	p.stage, p.started = stage, started
	p.tick()
	p.w.Show()
}

func (p *threadProgress) tick() {
	s := p.stage
	if seconds := int(time.Since(p.started) / time.Second); seconds > 0 {
		s += fmt.Sprintf(" · %d с", seconds)
	}
	p.text.SetText(s)
}

func (p *threadProgress) stop() {
	p.spin.stop()
	p.timer.Stop()
}

func (p *threadProgress) restyle() {
	p.w.SetStyleSheet("QFrame#threadProgress { background: " + Pal().Surf + "; }")
	p.text.SetStyleSheet("color: " + Pal().Tx2)
	p.text.SetFont(feedFont())
	if p.spin.timer.IsActive() {
		p.spin.start(Pal().Tx3, 24)
	}
}
