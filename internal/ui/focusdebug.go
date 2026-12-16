package ui

import (
	"log/slog"

	qt "github.com/mappu/miqt/qt6"
)

// Фильтр на приложении, а не на редакторе: если поле перекрыто, нажатие
// придёт другому виджету. Фильтр не меняет доставку событий и живёт с окном.
func (m *MainWindow) watchComposerFocus() {
	if !m.log.Enabled(m.ctx, slog.LevelDebug) {
		return
	}
	editors := []struct {
		name string
		c    *Composer
	}{{"channel", m.composer}, {"thread", m.panel.composer}}
	filter := qt.NewQObject2(m.w.QObject)
	filter.OnEventFilter(func(_ func(*qt.QObject, *qt.QEvent) bool, watched *qt.QObject, e *qt.QEvent) bool {
		if m.closed {
			return false
		}
		switch e.Type() {
		case qt.QEvent__FocusIn, qt.QEvent__FocusOut, qt.QEvent__EnabledChange:
			for _, field := range editors {
				if watched.UnsafePointer() == field.c.edit.QObject.UnsafePointer() {
					event := "enabled"
					reason := -1
					if e.Type() != qt.QEvent__EnabledChange {
						event = "focus out"
						if e.Type() == qt.QEvent__FocusIn {
							event = "focus in"
						}
						reason = int(qt.UnsafeNewQFocusEvent(e.UnsafePointer()).Reason())
					}
					m.log.Debug("composer state", "field", field.name, "event", event,
						"reason", reason, "enabled", field.c.edit.IsEnabled())
				}
			}
		case qt.QEvent__MouseButtonPress:
			mouse := qt.UnsafeNewQMouseEvent(e.UnsafePointer())
			onWindow := watched.IsWindowType()
			if mouse.Button() != qt.LeftButton || !(onWindow || watched.IsWidgetType()) {
				break
			}
			at := tmp(tmp(mouse.GlobalPosition()).ToPoint())
			for _, field := range editors {
				edit := field.c.edit
				if !edit.IsVisible() || !tmp(edit.Rect()).ContainsWithQPoint(tmp(edit.MapFromGlobalWithQPoint(at))) {
					continue
				}
				win := edit.Window()
				hit := win.ChildAtWithQPoint(tmp(win.MapFromGlobalWithQPoint(at)))
				m.log.Debug("composer click", "field", field.name, "receiver", focusObject(watched), "window_event", onWindow,
					"hit", focusWidget(hit), "enabled", edit.IsEnabled(), "read_only", edit.IsReadOnly(),
					"focused", edit.HasFocus(), "active", win.IsActiveWindow(),
					"popup", focusWidget(qt.QApplication_ActivePopupWidget()),
					"mouse_grabber", focusWidget(qt.QWidget_MouseGrabber()))
			}
		}
		return false
	})
	qt.QCoreApplication_Instance().InstallEventFilter(filter)
}

func focusWidget(w *qt.QWidget) string {
	if w == nil {
		return ""
	}
	return focusObject(w.QObject)
}

// Ближайшее служебное имя: например, у viewport — имя ленты или редактора.
func focusObject(o *qt.QObject) string {
	for ; o != nil; o = o.Parent() {
		if name := o.ObjectName(); name != "" {
			return name
		}
	}
	return "(unnamed)"
}
