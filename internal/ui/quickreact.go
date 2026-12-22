package ui

import (
	"fmt"
	"math"
	"slices"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/emoji"
)

const (
	quickReactCount = 10 // максимум недавних реакций в панели у сообщения
	quickMargin     = 3  // по краям панели и по бокам разделителя
)

// quickBar — панель реакций у сообщения под курсором: до десяти недавних (как
// «Недавние» в окне выбора — настройка recent_emojis, общая с веб-клиентом) и
// кнопка окна выбора из всех. Своя реакция отмечена, клик снимает её.
// Виджеты в документ не встраиваются, поэтому это ребёнок viewport ленты над
// правым верхним углом поста (как ролики, placeVideos); пост под курсором —
// postAtY.
type quickBar struct {
	f     *Feed
	w     *qt.QFrame
	lay   *qt.QHBoxLayout
	btns  []*qt.QToolButton
	names []string
	more  *qt.QToolButton
	post  string            // id поста под курсором; пусто — цели нет
	anims map[string]func() // подписки на кадры анимированных эмодзи, пока панель видна
}

func newQuickBar(f *Feed) *quickBar {
	q := &quickBar{f: f, w: qt.NewQFrame(f.view.Viewport()), anims: map[string]func(){}}
	setName(q.w.QObject, "quickBar")
	q.w.SetCursor(tmp(qt.NewQCursor2(qt.ArrowCursor)))
	q.lay = qt.NewQHBoxLayout(q.w.QWidget)
	q.lay.SetContentsMargins(quickMargin, 2, quickMargin, 2)
	q.lay.SetSpacing(0)
	q.more = q.button("Все реакции…")
	q.more.SetCheckable(false)
	q.more.OnClicked(func() {
		if p := f.post(q.post); p != nil && f.OnPickReaction != nil {
			f.OnPickReaction(p)
		}
	})
	sep := qt.NewQFrame2()
	setName(sep.QObject, "quickSep")
	sep.SetFixedSize2(1, 18)
	q.lay.AddSpacing(quickMargin)
	q.lay.AddWidget(sep.QWidget)
	q.lay.AddSpacing(quickMargin)
	q.lay.AddWidget(q.more.QWidget)
	q.restyle()
	q.w.Hide()
	return q
}

func quickButtonSize() int { return style.emojiSize + 6 }

func (q *quickBar) button(tip string) *qt.QToolButton {
	b := qt.NewQToolButton2()
	b.SetFixedSize2(quickButtonSize(), quickButtonSize())
	b.SetIconSize(tmp(qt.NewQSize2(style.emojiSize, style.emojiSize)))
	b.SetFocusPolicy(qt.NoFocus)
	b.SetCheckable(true)
	b.SetToolTip(tip)
	return b
}

func (q *quickBar) restyle() {
	pal := Pal()
	q.w.SetStyleSheet(fmt.Sprintf(`QFrame#quickBar { background: %[1]s; border: 1px solid %[2]s; border-radius: 6px; }
QFrame#quickSep { background: %[2]s; }
QToolButton { border: none; border-radius: 4px; background: transparent; min-width: %[5]dpx; min-height: %[5]dpx; }
QToolButton:hover { background: %[3]s; }
QToolButton:checked { background: %[4]s; }`, pal.Surf, pal.Line2, pal.Hover, pal.SelBg, quickButtonSize()))
	q.more.SetFixedSize2(quickButtonSize(), quickButtonSize())
	q.more.SetIconSize(tmp(qt.NewQSize2(style.emojiSize, style.emojiSize)))
	q.more.SetIcon(icon("smile-plus", pal.Tx2, style.emojiSize))
	q.refresh()
}

// refresh — иконки заново (догрузились кастомные эмодзи, сменилась тема) и
// набор — по текущим недавним.
func (q *quickBar) refresh() {
	for i, b := range q.btns {
		q.setIcon(b, q.names[i])
	}
	if q.post != "" {
		q.place(true)
	}
}

// setNames — кнопки под эмодзи names (если они сменились).
func (q *quickBar) setNames(names []string) {
	if slices.Equal(names, q.names) {
		return
	}
	q.stopAnims()
	q.names = slices.Clone(names)
	for _, b := range q.btns {
		q.lay.RemoveWidget(b.QWidget)
		b.Hide()
		b.DeleteLater()
	}
	q.btns = q.btns[:0]
	for i, name := range names {
		b := q.button(":" + name + ":")
		q.setIcon(b, name)
		b.OnClicked(func() {
			if p := q.f.post(q.post); p != nil && q.f.OnToggleReaction != nil {
				q.f.OnToggleReaction(p, name)
			}
		})
		q.lay.InsertWidget(i, b.QWidget)
		// В видимой панели Qt показал бы кнопку только после событий — и размер
		// панели посчитался бы без неё.
		b.Show()
		q.btns = append(q.btns, b)
	}
	q.w.AdjustSize()
}

func (q *quickBar) setIcon(b *qt.QToolButton, name string) {
	if q.f.d.EmojiImage == nil {
		return
	}
	b.SetIcon(tmp(qt.NewQIcon2(q.f.d.EmojiImage(name, style.emojiSize, func() {
		if !q.f.disposed && slices.Contains(q.names, name) {
			q.refresh() // кастомное догрузилось
		}
	}))))
}

// wants — панель у поста: не системного, уже отправленного и не в архиве.
func (q *quickBar) wants(p *model.Post) bool {
	return p.Id != "" && !p.IsSystemMessage() && !q.f.ReadOnly && !isQueued(p)
}

// hover — курсор в точке pos viewport: панель у поста под ним или прочь.
// После прокрутки или правки (follow) место нужно проверить даже у того же поста.
func (q *quickBar) hover(pos *qt.QPoint, reposition bool) {
	it := q.f.postAtY(pos.Y())
	if it == nil || !q.wants(it.post) {
		q.hide()
		return
	}
	reposition = reposition || q.post != it.post.Id
	q.post = it.post.Id
	q.place(reposition)
}

// follow — лента прокрутилась или изменилась: панель — у поста, который
// теперь под курсором; курсор ушёл из ленты — прочь.
func (q *quickBar) follow() {
	if q.post == "" || q.f.editing {
		return
	}
	vp := q.f.view.Viewport()
	pos := tmp(vp.MapFromGlobalWithQPoint(tmp(qt.QCursor_Pos())))
	if !tmp(vp.Rect()).ContainsWithQPoint(pos) {
		q.hide()
		return
	}
	q.hover(pos, true)
}

// place — у правого верхнего угла поста, в пределах ленты и не поверх ссылок.
// Своя реакция — отмечена.
func (q *quickBar) place(reposition bool) {
	i := q.f.index(q.post)
	if i < 0 || !q.wants(q.f.items[i].post) {
		q.hide()
		return
	}
	p := q.f.items[i].post
	var names []string
	if q.f.d.QuickReactions != nil {
		names = q.f.d.QuickReactions()
	}
	// В узком треде оставляем «Все реакции» и столько недавних, сколько
	// помещается. Кроме кнопок — поля, разделитель и рамка.
	vp := q.f.view.Viewport()
	room := vp.Width() - 4*quickMargin - 1 - 2*q.w.FrameWidth()
	names = names[:min(len(names), max(0, room/quickButtonSize()-1))]
	resized := len(names) != len(q.names)
	q.setNames(names)
	for j, b := range q.btns {
		b.SetChecked(HasReaction(p, q.f.d.Me.Id, q.names[j]))
	}
	if !reposition && !resized {
		if q.w.IsVisible() {
			q.animate()
		}
		return
	}
	size := tmp(q.w.SizeHint())
	x, h := max(0, vp.Width()-size.Width()-feedPadRight), size.Height()
	ymax := vp.Height() - h
	if ymax < 0 || size.Width() > vp.Width() {
		q.conceal()
		return
	}
	y := min(max(0, q.f.postTop(i)-h/2), ymax)
	y, ok := q.f.quickBarY(x, y, size.Width(), h, ymax)
	if !ok {
		// Тесно — реакции остаются в контекстном меню. Цель помним: после
		// прокрутки или изменения размера может появиться свободное место.
		q.conceal()
		return
	}
	q.w.Move(x, y)
	q.w.Raise()
	q.w.Show()
	q.animate()
}

// quickBarY — ближайшее место в пределах высоты панели от обычной позиции.
// При пересечении пробуем края строки со ссылкой, не двигаясь по пикселю.
func (f *Feed) quickBarY(x, y, w, h, ymax int) (int, bool) {
	top, bottom, hit := f.coveredLink(x, y, w, h)
	if !hit {
		return y, true
	}
	lo, hi := max(0, y-h), min(ymax, y+h)
	up, down := top-h, bottom
	for up >= lo || down <= hi {
		if down > hi || up >= lo && y-up < down-y {
			top, _, hit := f.coveredLink(x, up, w, h)
			if !hit {
				return up, true
			}
			up = top - h
		} else {
			_, bottom, hit := f.coveredLink(x, down, w, h)
			if !hit {
				return down, true
			}
			down = bottom
		}
	}
	return 0, false
}

// coveredLink — верх и низ строки со ссылкой под панелью. Проверяем и
// соседние посты: панель частично лежит над предыдущим, а у верхнего края
// ленты сдвигается вниз. Заголовки поиска — тоже блоки документа, в таблице.
func (f *Feed) coveredLink(x, y, w, h int) (top, bottom int, hit bool) {
	scroll := f.bar.Value()
	area := tmp(qt.NewQRectF4(float64(x), float64(y+scroll), float64(w), float64(h)))
	lay := f.doc.DocumentLayout()
	for i := f.firstPostBelow(area.Top()); i < len(f.items); i++ {
		fr := f.items[i].frame
		if tmp(lay.FrameBoundingRect(fr)).Top() >= area.Bottom() {
			break
		}
		end := fr.LastPosition()
		for b := tmp(f.doc.FindBlock(fr.FirstPosition())); b.IsValid() && b.Position() <= end; b = tmp(b.Next()) {
			r := tmp(lay.BlockBoundingRect(b))
			if r.Bottom() <= area.Top() || r.Top() >= area.Bottom() {
				continue
			}
			if line := linkLineIntersects(b, r, area); line != nil {
				return int(math.Floor(line.Top())) - scroll, int(math.Ceil(line.Bottom())) - scroll, true
			}
		}
	}
	return 0, 0, false
}

// linkLineIntersects — ищем символ по x так же, как Qt ищет ссылку под мышью.
// По концам ссылки диапазон x не вычислить надёжно: двунаправленный текст
// может разнести части одной ссылки по разным местам строки.
func linkLineIntersects(b *qt.QTextBlock, bounds, area *qt.QRectF) *qt.QRectF {
	layout, pos := b.Layout(), b.Position()
	for it := tmp(b.Begin()); !it.AtEnd(); it.OperatorPlusPlus() {
		fragment := tmp(it.Fragment())
		if tmp(fragment.CharFormat()).AnchorHref() == "" {
			continue
		}
		start := fragment.Position() - pos
		end := start + fragment.Length()
		for line := tmp(layout.LineForTextPosition(start)); line.IsValid() && line.TextStart() < end; line = tmp(layout.LineAt(line.LineNumber() + 1)) {
			text := tmp(line.NaturalTextRect())
			text.Translate(bounds.X(), bounds.Y())
			if text.Top() >= area.Bottom() {
				break
			}
			if !text.Intersects(area) {
				continue
			}
			if area.Left() <= text.Left() && area.Right() >= text.Right() {
				return text
			}
			for x := math.Ceil(max(area.Left(), text.Left())); x < area.Right() && x <= text.Right(); x++ {
				at := line.XToCursor2(x-bounds.X(), qt.QTextLine__CursorOnCharacter)
				if at >= start && at < end {
					return text
				}
			}
		}
	}
	return nil
}

func (q *quickBar) hide() {
	q.post = ""
	q.conceal()
}

func (q *quickBar) conceal() {
	q.w.Hide()
	q.stopAnims()
}

// animate — анимированные эмодзи сервера в видимой панели крутятся: кадр —
// новый значок кнопки. Ещё не скачанное подпишется в refresh → place, когда
// догрузится.
func (q *quickBar) animate() {
	a := q.f.d.Assets
	if a == nil || q.f.disposed {
		return
	}
	for i, name := range q.names {
		if _, ok := q.anims[name]; ok || a.EmojiMovie(name) == nil {
			continue
		}
		b := q.btns[i]
		q.anims[name] = a.OnEmojiFrame(name, func() { q.setIcon(b, name) })
	}
}

func (q *quickBar) stopAnims() {
	for name, cancel := range q.anims {
		cancel()
		delete(q.anims, name)
	}
}

// quickReactions — эмодзи для панели у сообщения: недавние (самые частые
// первыми), не хватает — из быстрых по умолчанию.
func quickReactions(recent emoji.Recent) []string {
	names := recent.Names()
	for _, n := range emoji.Quick {
		if len(names) >= quickReactCount {
			break
		}
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names[:min(quickReactCount, len(names))]
}
