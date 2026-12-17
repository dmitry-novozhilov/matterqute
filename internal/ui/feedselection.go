package ui

import (
	"strings"

	qt "github.com/mappu/miqt/qt6"
)

// Qt при KeepAnchor между фреймами или ячейками таблицы округляет
// выделение до их границ. Оставляем ему жест, автопрокрутку и ссылки,
// но для подсветки и копирования берём неокруглённые позиции: Anchor()
// сохраняет точку нажатия, конец берём из CursorForPosition.
func (f *Feed) updateDragSelection(end *qt.QTextCursor) {
	cur := tmp(f.view.TextCursor())
	a, z := cur.Anchor(), end.Position()
	if !cur.HasSelection() || z < 0 || (min(a, z) == cur.SelectionStart() && max(a, z) == cur.SelectionEnd()) {
		free(end)
		f.setDragEnd(nil)
		return
	}
	f.setDragEnd(end)
}

func (f *Feed) setDragEnd(end *qt.QTextCursor) {
	if f.dragEnd == nil && end == nil {
		return
	}
	free(f.dragEnd)
	f.dragEnd = end
	if !f.disposed {
		f.view.Viewport().Update()
	}
}

func (f *Feed) dragRange() (start, end int, ok bool) {
	if f.dragEnd == nil {
		return 0, 0, false
	}
	cur := tmp(f.view.TextCursor())
	a, z := cur.Anchor(), f.dragEnd.Position()
	return min(a, z), max(a, z), cur.HasSelection() && a >= 0 && z >= 0
}

// Не даём Qt начать перетаскивание выделенного при нажатии на текст,
// который попал только в округлённый диапазон.
func (f *Feed) pressOutsideSelection(at *qt.QPoint) {
	start, end, ok := f.dragRange()
	if !ok {
		return
	}
	c := tmp(f.view.CursorForPosition(at))
	pos := c.Position()
	cur := tmp(f.view.TextCursor())
	if (pos < start || pos > end) && pos >= cur.SelectionStart() && pos <= cur.SelectionEnd() {
		f.view.SetTextCursor(c)
	}
}

// paintDragSelection заменяет только отрисовку округлённого выделения.
// Текст рисует та же раскладка Qt, с отдельным диапазоном на каждый
// видимый абзац: внутри абзаца Qt не меняет границы.
func (f *Feed) paintDragSelection(e *qt.QPaintEvent) bool {
	start, end, ok := f.dragRange()
	if !ok {
		return false
	}
	hbar := f.view.HorizontalScrollBar()
	x, y := hbar.Value(), f.bar.Value()
	if f.view.LayoutDirection() == qt.RightToLeft {
		x = hbar.Maximum() - x
	}
	clip := tmp(qt.NewQRectF5(e.Rect()))
	clip.Translate(float64(x), float64(y))
	lay := f.doc.DocumentLayout()
	// Не обходим выделенное над окном. Начинаем с начала первого
	// задетого поста, а не с hitTest: таблица может иметь несколько ячеек в ряд.
	if i := f.firstPostBelow(clip.Top()); i > 0 {
		start = max(start, f.items[i-1].frame.LastPosition()+1)
	}
	if i := f.firstPostBelow(clip.Bottom()); i < len(f.items) {
		end = min(end, f.items[i].frame.LastPosition())
	}

	palette := f.view.Palette()
	format := tmp(qt.NewQTextCharFormat())
	format.SetBackground(qbrush(Pal().SelBg))
	format.SetForeground(qbrush(Pal().Tx))
	var selected []qt.QAbstractTextDocumentLayout__Selection
	c := tmp(qt.NewQTextCursor2(f.doc))
	if start < end {
		for b := tmp(f.doc.FindBlock(start)); b.IsValid() && b.Position() < end; b = tmp(b.Next()) {
			lo, hi := max(start, b.Position()), min(end, b.Position()+b.Length()-1)
			if lo >= hi || !tmp(lay.BlockBoundingRect(b)).Intersects(clip) {
				continue
			}
			c.SetPosition(lo)
			c.SetPosition2(hi, qt.QTextCursor__KeepAnchor)
			s := tmp(qt.NewQAbstractTextDocumentLayout__Selection2())
			s.SetCursor(*c)
			s.SetFormat(*format)
			selected = append(selected, *s)
		}
	}

	ctx := tmp(qt.NewQAbstractTextDocumentLayout__PaintContext())
	ctx.SetPalette(*palette)
	ctx.SetClip(*clip)
	ctx.SetSelections(selected)
	p := qt.NewQPainter2(f.view.Viewport().QPaintDevice)
	defer free(p)
	p.Translate2(-float64(x), -float64(y))
	p.SetClipRect(clip)
	lay.Draw(p, ctx)
	return true
}

// dragText читает по абзацам, не округляя диапазон при создании
// QTextDocumentFragment. Позиции Qt — в UTF-16, не в байтах Go.
func (f *Feed) dragText(start, end int) string {
	var out strings.Builder
	c := tmp(qt.NewQTextCursor2(f.doc))
	b := f.doc.FindBlock(start)
	for b.IsValid() && b.Position() < end {
		pos := b.Position()
		last := pos + b.Length() - 1
		lo, hi := max(start, pos), min(end, last)
		switch {
		case lo >= hi:
		case lo == pos && hi == last:
			out.WriteString(b.Text())
		default:
			c.SetPosition(lo)
			c.SetPosition2(hi, qt.QTextCursor__KeepAnchor)
			out.WriteString(c.SelectedText())
		}
		if end > last {
			out.WriteByte('\n')
		}
		next := b.Next()
		free(b)
		b = next
	}
	free(b)
	return out.String()
}
