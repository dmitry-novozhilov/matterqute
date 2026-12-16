package ui

import (
	"log/slog"
	"strings"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"
)

func TestComposerFocusDebugLogsOverlayClick(t *testing.T) {
	_, s := startFake(t, model.CollapsedThreadsAlwaysOn)
	onMain(func() {
		var logs syncBuffer
		log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		m := NewMainWindow(s, log, "", t.TempDir())
		defer m.Close()
		root := openTown(t, m)
		if root == nil {
			return
		}
		m.openThread(root.Id)
		if !waitFor(t, "thread loaded", func() bool { return m.thread.tl.Loaded }) {
			return
		}
		settle()

		edit := m.panel.composer.edit
		win := edit.Window()
		overlay := qt.NewQWidget(win)
		defer overlay.Delete()
		setName(overlay.QObject, "testOverlay")
		at := tmp(edit.MapTo2(win, tmp(qt.NewQPoint2(0, 0))))
		overlay.SetGeometry(at.X(), at.Y(), edit.Width(), edit.Height())
		overlay.Show()
		overlay.Raise()
		pressed := false
		overlay.OnMousePressEvent(func(_ func(*qt.QMouseEvent), e *qt.QMouseEvent) {
			pressed = true
			e.Accept()
		})
		pos := tmp(overlay.MapToGlobalWithQPoint(tmp(qt.NewQPoint2(8, 8))))
		e := qt.NewQMouseEvent2(qt.QEvent__MouseButtonPress, tmp(qt.NewQPointF3(8, 8)),
			tmp(qt.NewQPointF3(float64(pos.X()), float64(pos.Y()))), qt.LeftButton, qt.LeftButton, qt.NoModifier)
		defer e.Delete()
		qt.QCoreApplication_SendEvent(overlay.QObject, e.QEvent)
		if !pressed {
			t.Error("the debug filter swallowed the mouse press")
		}
		if got := logs.String(); !strings.Contains(got, `msg="composer click"`) ||
			!strings.Contains(got, "field=thread receiver=testOverlay") || !strings.Contains(got, "hit=testOverlay enabled=true") {
			t.Errorf("no composer click recorded for the overlay:\n%s", got)
		}
	})
}
