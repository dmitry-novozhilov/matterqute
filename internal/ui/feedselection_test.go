package ui

import (
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"
)

func TestFeedMouseSelection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		samePost bool
	}{
		{name: "across posts"},
		{name: "into code", samePost: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			onMain(func() {
				f := NewFeed(FeedDeps{Me: &model.User{Id: "me"}, Names: func(id string) string { return id }})
				defer f.view.Delete()
				defer f.dispose()
				f.backdrop = &chatBackground{}
				f.backdropOn = f.backdrop.enabled()
				f.view.Resize(530, 320)
				f.view.Show()
				posts := makePosts(100, 8)
				post := posts[len(posts)-2]
				post.Message = "Пропустить оставить 🙂"
				const lastLine = "Сохранить пропустить"
				if tc.samePost {
					post.Message += "\n\n```\n" + lastLine + "\n```"
				} else {
					posts[len(posts)-1].Message = lastLine
				}
				f.SetPosts(posts, false)
				drained(f)

				begin := tmp(f.doc.Find("Пропустить")).SelectionEnd() + 1
				end := tmp(f.doc.Find("Сохранить")).SelectionEnd()
				pointAt := func(pos int) *qt.QPoint {
					c := tmp(qt.NewQTextCursor2(f.doc))
					c.SetPosition(pos)
					return tmp(tmp(f.cursorRect(c)).Center())
				}
				a, z := pointAt(begin), pointAt(end)
				for _, pt := range []struct {
					point *qt.QPoint
					pos   int
				}{{a, begin}, {z, end}} {
					got := tmp(f.view.CursorForPosition(pt.point)).Position()
					if got != pt.pos || !tmp(f.view.Viewport().Rect()).ContainsWithQPoint(pt.point) {
						t.Errorf("mouse at (%d,%d) hits %d, want visible position %d", pt.point.X(), pt.point.Y(), got, pt.pos)
						return
					}
				}
				send := func(typ qt.QEvent__Type, at *qt.QPoint, button, buttons qt.MouseButton) {
					p := tmp(qt.NewQPointF3(float64(at.X()), float64(at.Y())))
					e := tmp(qt.NewQMouseEvent(typ, p, button, buttons, qt.NoModifier))
					qt.QCoreApplication_SendEvent(f.view.Viewport().QObject, e.QEvent)
				}
				for i, dir := range []struct {
					from, to *qt.QPoint
				}{{a, z}, {z, a}} {
					if i > 0 {
						before := pointAt(begin - 5)
						send(qt.QEvent__MouseButtonPress, before, qt.LeftButton, qt.LeftButton)
						send(qt.QEvent__MouseButtonRelease, before, qt.LeftButton, qt.NoButton)
					}
					send(qt.QEvent__MouseButtonPress, dir.from, qt.LeftButton, qt.LeftButton)
					send(qt.QEvent__MouseMove, dir.to, qt.NoButton, qt.LeftButton)
					send(qt.QEvent__MouseButtonRelease, dir.to, qt.LeftButton, qt.NoButton)
					f.view.Copy()
					got := qt.QGuiApplication_Clipboard().Text()
					if !strings.HasPrefix(got, "оставить 🙂") || !strings.HasSuffix(got, "Сохранить") || strings.Contains(strings.ToLower(got), "пропустить") {
						t.Errorf("copied text: %q, want from «оставить 🙂» to «Сохранить», without the words outside the selection", got)
					}
					if tc.samePost {
						if quote := f.selectionIn(f.items[len(f.items)-2]); quote != got {
							t.Errorf("quoted %q, copied %q", quote, got)
						}
					}
				}

				img := tmp(tmp(f.view.Viewport().Grab()).ToImage())
				highlight := qcolor(Pal().SelBg).Rgb()
				hasHighlight := func(from, to *qt.QPoint) bool {
					dpr := img.DevicePixelRatio()
					for y := from.Y() - 3; y <= from.Y()+3; y++ {
						for x := from.X() + 2; x < to.X()-2; x++ {
							if img.Pixel(int(float64(x)*dpr), int(float64(y)*dpr)) == highlight {
								return true
							}
						}
					}
					return false
				}
				prefix, first := hasHighlight(pointAt(begin-5), a), hasHighlight(a, pointAt(begin+5))
				last, suffix := hasHighlight(pointAt(end-5), z), hasHighlight(z, pointAt(end+5))
				if prefix || !first || !last || suffix {
					t.Errorf("highlight before, inside start/end, and after selection: %v %v %v %v, want false true true false", prefix, first, last, suffix)
				}
				f.view.SelectAll()
				f.view.Copy()
				if got := qt.QGuiApplication_Clipboard().Text(); !strings.Contains(got, "Пропустить оставить 🙂") || !strings.Contains(got, "Сохранить пропустить") {
					t.Errorf("select all after mouse selection copied %q, want both lines in full", got)
				}
			})
		})
	}
}
