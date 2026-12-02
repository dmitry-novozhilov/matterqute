package ui

import (
	"math"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/chatbg"
)

const (
	chatSeamSpace    = 24                // дополнительный воздух над репликой другого автора
	chatEdgeSpace    = chatSeamSpace + 4 // поля документа для стыков с пустым фоном
	chatMinLightness = 80
	chatMaxLightness = 98
)

func chatDefaultLightness() int {
	return int(math.Round(float64(Pal().ChatBackground.Lightness) * 100 / 255))
}

func chatAuthor(p *model.Post) string {
	if p == nil || p.IsSystemMessage() {
		return ""
	}
	return p.UserId
}

func (b *chatBackground) color(author string) *qt.QColor {
	if author == "" {
		return qcolor(Pal().Surf)
	}
	pal := Pal().ChatBackground
	lightness := pal.Lightness
	if v := b.settings.Lightness; v != nil {
		percent := min(chatMaxLightness, max(chatMinLightness, *v))
		lightness = (percent*255 + 50) / 100
	}
	return tmp(qt.QColor_FromHsl(pal.Hue(author), pal.Saturation*chatBrightness(b.settings)/100, lightness))
}

// syncBackdrop применяет оформление без повторного разбора HTML и без
// потери выделения. Скрытые ленты меняют поля только при показе.
func (f *Feed) syncBackdrop() {
	if !f.shown || (f.backdrop == nil && !f.backdropOn) {
		return
	}
	if on := f.backdrop.enabled(); f.backdropOn != on {
		f.edit(func() {
			f.backdropOn = on
			delta := float64(-chatSeamSpace)
			if on {
				delta = -delta
			}
			c := tmp(qt.NewQTextCursor2(f.doc))
			c.BeginEditBlock()
			for _, it := range f.items {
				if it.backdropGap {
					ff := tmp(it.frame.FrameFormat())
					ff.SetTopMargin(ff.TopMargin() + delta)
					it.frame.SetFrameFormat(ff)
				}
			}
			c.EndEditBlock()
		})
	}
	f.view.Viewport().Update()
}

// backdropPhase привязывает тайл к одному посту в координатах документа.
// При подгрузке сверху пост и положение прокрутки сдвинутся одинаково.
func (f *Feed) backdropPhase() int {
	if f.backdropAnchor == nil {
		// Опираемся на пост в конце: при подгрузке сверху у первого
		// может измениться высота (пропал разделитель, продолжилась группа).
		f.backdropAnchor = f.items[len(f.items)-1]
		if i := f.index(f.backdropAnchorID); i >= 0 {
			f.backdropAnchor = f.items[i]
		}
		f.backdropAnchorID = f.backdropAnchor.post.Id
	}
	return f.bar.Value() + f.backdropShift - f.backdropAnchorTop(f.backdropAnchor)
}

func (f *Feed) backdropAnchorTop(it *postItem) int {
	return int(tmp(f.doc.DocumentLayout().FrameBoundingRect(it.frame)).Top())
}

// После пересборки ленту могут показать до дорисовки опорного поста.
// Переносим опору на последний: он отрисуется первым, а фаза останется той же.
func (f *Feed) backdropBeforeRebuild() (id string, shift int) {
	anchor, shift := f.backdropAnchor, f.backdropShift
	if anchor == nil {
		return f.backdropAnchorID, shift
	}
	last := f.items[len(f.items)-1]
	if last != anchor {
		shift += f.backdropAnchorTop(last) - f.backdropAnchorTop(anchor)
	}
	return last.post.Id, shift
}

// moveBackdropAnchor — опорный пост удаляется: привязываемся к соседу,
// сохранив фазу в его координатах.
func (f *Feed) moveBackdropAnchor(i int) {
	removed := f.items[i]
	if f.backdropAnchor != removed {
		if f.backdropAnchorID == removed.post.Id {
			f.backdropAnchorID = ""
		}
		return
	}
	j := i - 1
	if j < 0 {
		j = 1
	}
	if j >= len(f.items) {
		f.backdropAnchor, f.backdropAnchorID, f.backdropShift = nil, "", 0
		return
	}
	neighbor := f.items[j]
	f.backdropShift += f.backdropAnchorTop(neighbor) - f.backdropAnchorTop(removed)
	f.backdropAnchor, f.backdropAnchorID = neighbor, neighbor.post.Id
}

type backdropPatch struct {
	seam         chatbg.Seam
	upper, lower *qt.QColor
}

func (f *Feed) paintBackdrop(p *qt.QPainter, w, h, lo, hi int) {
	surface := qcolor(Pal().Surf)
	p.FillRect5(0, 0, w, h, surface)
	// Стык может зайти в видимую полосу от соседа за краем viewport.
	lo, hi = max(0, lo-1), min(len(f.items)-1, hi+1)
	lay := f.doc.DocumentLayout()
	scroll := float64(f.bar.Value())
	first, last := f.items[lo], f.items[hi]
	y := int(math.Floor(tmp(lay.FrameBoundingRect(first.frame)).Top() - scroll))
	end := int(math.Ceil(tmp(lay.FrameBoundingRect(last.frame)).Bottom()-scroll)) + 1
	author := chatAuthor(first.post)
	color := f.backdrop.color(author)
	patches := make([]backdropPatch, 0, hi-lo+2)
	addSeam := func(seam chatbg.Seam, upper, lower *qt.QColor) int {
		if seam.Max >= 0 && seam.Min < float64(h) {
			patches = append(patches, backdropPatch{seam, upper, lower})
		}
		return int(math.Round(seam.Center))
	}
	// У коротких лент виден край цветного поля. Рисуем границу с
	// пустым фоном тем же способом, что и между двумя авторами.
	if lo == 0 && author != "" && f.history == nil {
		row := f.chatRow(lay, first, w, scroll)
		y = addSeam(chatbg.NewSeam(first.post.ChannelId, "", first.post.Id, float64(w),
			blankChatRow(row.Top-chatSeamSpace, w), row), surface, color)
	}
	for i := lo + 1; i <= hi; i++ {
		lower := f.items[i]
		next := chatAuthor(lower.post)
		if next == author {
			continue
		}
		upper := f.items[i-1]
		seam := chatbg.NewSeam(lower.post.ChannelId, upper.post.Id, lower.post.Id, float64(w),
			f.chatRow(lay, upper, w, scroll), f.chatRow(lay, lower, w, scroll))
		lowerColor := f.backdrop.color(next)
		cut := addSeam(seam, color, lowerColor)
		p.FillRect5(0, y, w, cut-y, color)
		y, author, color = cut, next, lowerColor
	}
	if hi == len(f.items)-1 && author != "" {
		row := f.chatRow(lay, last, w, scroll)
		end = addSeam(chatbg.NewSeam(last.post.ChannelId, last.post.Id, "", float64(w),
			row, blankChatRow(row.Bottom+chatSeamSpace, w)), color, surface)
	}
	p.FillRect5(0, y, w, end-y, color)
	p.SetRenderHint(qt.QPainter__Antialiasing)
	for _, patch := range patches {
		patch.paint(p, w)
	}
	p.SetRenderHint2(qt.QPainter__Antialiasing, false)
	if f.backdrop.tile != nil {
		f.backdrop.paintTexture(p, 0, 0, w, h, f.backdropPhase())
	}
}

func (b *chatBackground) paintTexture(p *qt.QPainter, x, y, w, h, phase int) {
	if tile := b.tile; tile != nil {
		th := tile.Height()
		p.DrawTiledPixmap6(x, y, w, h, tile, 0, (phase%th+th)%th)
	}
}

// paintThreadBackdrop рисует стыки в просветах между превью. Делегат
// обрезает каждый стык по своей строке: сосед рисует вторую часть того же
// контура, даже если при прокрутке одна из строк видна не целиком.
func (m *MainWindow) paintThreadBackdrop(p *qt.QPainter, opt *qt.QStyleOptionViewItem, row int, root *model.Post) {
	r := tmp(opt.Rect())
	w, h := r.Width(), r.Height()
	b := m.chatBackground
	author := chatAuthor(root)
	p.Save()
	defer p.Restore()
	p.SetClipRect4(r, qt.IntersectClip)
	p.Translate2(float64(r.X()), float64(r.Y()))
	p.FillRect5(0, 0, w, h, b.color(author))
	p.SetRenderHint(qt.QPainter__Antialiasing)

	l := m.threadsList
	at := func(i int) *model.Post {
		if i >= 0 && i < l.Count() {
			if t := m.st.Thread(threadRowID(l.Item(i))); t != nil {
				return t.Post
			}
		}
		return nil
	}
	// Текст и плашка упоминаний лежат в пределах y+10…y+67.
	protected := func(y int) chatbg.Row {
		return chatbg.Row{Top: float64(y + 8), Bottom: float64(y + h - 8), Right: float64(w)}
	}
	edge := func(upper, lower *model.Post, a, z chatbg.Row, top bool) {
		u, v := chatAuthor(upper), chatAuthor(lower)
		if u == v {
			return
		}
		var ch, uid, lid string
		if upper != nil {
			ch, uid = upper.ChannelId, upper.Id
		}
		if lower != nil {
			ch, lid = lower.ChannelId, lower.Id
		}
		seam := chatbg.NewSeam(ch, uid, lid, float64(w), a, z)
		patch := backdropPatch{seam, b.color(u), b.color(v)}
		cut := min(h, max(0, int(math.Round(seam.Center))))
		if top {
			p.FillRect5(0, 0, w, cut, patch.upper)
		} else {
			p.FillRect5(0, cut, w, h-cut, patch.lower)
		}
		patch.paint(p, w)
	}
	upper, lower := protected(-h), protected(h)
	if row == 0 {
		upper = blankChatRow(1, w)
	}
	if row == l.Count()-1 {
		lower = blankChatRow(float64(h-1), w)
	}
	edge(at(row-1), root, upper, protected(0), true)
	edge(root, at(row+1), protected(0), lower, false)
	b.paintTexture(p, 0, 0, w, h, row*threadRowHeight)

	if opt.State()&qt.QStyle__State_Selected != 0 {
		// Не закрашиваем цвет автора и фигурные стыки фоном выбора.
		p.FillRect5(6, 10, 3, h-22, qcolor(Pal().Acc))
	}
}

func blankChatRow(y float64, w int) chatbg.Row {
	return chatbg.Row{Top: y, Bottom: y, Right: float64(w)}
}

// paint заменяет плоский срез только возле стыка. Нижний цвет уже заполняет
// фон под сглаженным краем верхнего: никакого просвета с третьим цветом.
func (b backdropPatch) paint(p *qt.QPainter, w int) {
	top, bottom := int(math.Floor(b.seam.Min)), int(math.Ceil(b.seam.Max))
	if bottom <= top {
		return
	}
	p.FillRect5(0, top, w, bottom-top, b.lower)
	path := tmp(qt.NewQPainterPath())
	path.MoveTo2(0, float64(top))
	for _, at := range b.seam.Edge {
		path.LineTo2(at.X, at.Y)
	}
	// Закрываем путь за последним изгибом, а обрезает его сам viewport.
	path.LineTo2(b.seam.Edge[len(b.seam.Edge)-1].X, float64(top))
	path.CloseSubpath()
	p.FillPath(path, tmp(qt.NewQBrush3(b.upper)))
	if island := b.seam.Island; island != nil {
		path = tmp(qt.NewQPainterPath())
		path.MoveTo2(island.Edge[0].X, island.Edge[0].Y)
		for _, at := range island.Edge[1:] {
			path.LineTo2(at.X, at.Y)
		}
		path.CloseSubpath()
		c := b.lower
		if island.Below {
			c = b.upper
		}
		p.FillPath(path, tmp(qt.NewQBrush3(c)))
	}
}

func (f *Feed) chatRow(lay *qt.QAbstractTextDocumentLayout, it *postItem, w int, scroll float64) chatbg.Row {
	const guard = 2.
	outer := tmp(lay.FrameBoundingRect(it.frame))
	ff := tmp(it.frame.FrameFormat())
	top := outer.Top() + ff.TopMargin() - guard - scroll
	bottom := outer.Bottom() - ff.BottomMargin() + guard - scroll
	right := float64(w)
	switch {
	case it.content == nil:
	case it.content != it.frame:
		// День или «Новые сообщения» в наружном фрейме — на всю ширину.
		fr := tmp(lay.FrameBoundingRect(it.content))
		bottom = max(bottom, chatAvatarBottom(it, fr.Top()-scroll, tmp(it.content.FrameFormat()).TopMargin()))
	default:
		bottom = max(bottom, chatAvatarBottom(it, outer.Top()-scroll, ff.TopMargin()))
		if len(it.frame.ChildFrames()) == 0 {
			right = f.chatInkRight(lay, it, w)
		}
	}
	return chatbg.Row{Top: top, Bottom: bottom, Right: right}
}

func chatAvatarBottom(it *postItem, top, margin float64) float64 {
	if it.avatar != "" {
		return top + margin + 32 + 2
	}
	return math.Inf(-1)
}

// chatInkRight — правый край самого длинного реально разложенного ряда
// (не всей колонки QTextFrame). Сложные вложения и таблицы считаем
// полноширинными; если раскладка ещё не готова, тоже не рискуем.
func (f *Feed) chatInkRight(lay *qt.QAbstractTextDocumentLayout, it *postItem, w int) float64 {
	right := float64(feedAvatarCol)
	const guard = 12
	lines := 0
	for b := tmp(f.doc.FindBlock(it.frame.FirstPosition())); b.IsValid() && b.Position() <= it.frame.LastPosition(); b = tmp(b.Next()) {
		if b.Length() <= 1 {
			continue
		}
		layout := b.Layout()
		n := layout.LineCount()
		lines += n
		if n == 0 || lines > 24 {
			return float64(w)
		}
		left := tmp(lay.BlockBoundingRect(b)).Left()
		for i := range n {
			line := tmp(layout.LineAt(i))
			right = max(right, left+tmp(line.NaturalTextRect()).Right())
			if right+guard >= float64(w-feedPadRight) {
				return float64(w)
			}
		}
	}
	return min(float64(w), right+guard)
}
