package ui

import (
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
	"github.com/mappu/miqt/qt6/multimedia"
)

// videoReadback читает кадры для обычного QWidget или превью. Декодер Qt
// не меняем. Перенос кадра из GPU в память может ждать драйвер несколько
// секунд, поэтому Map — в горутине и не больше одного кадра в работе.
// Состояние и done — в потоке Qt; nil означает, что кадр не удалось прочитать.
type videoReadback struct {
	busy, stopped bool
}

func (r *videoReadback) read(f *multimedia.QVideoFrame, done func(*qt.QImage)) {
	if r.stopped || r.busy || !f.IsValid() {
		return
	}
	r.busy = true
	frame := multimedia.NewQVideoFrame3(f) // аргумент сигнала Qt живёт только до выхода из слота
	go func() {
		mapped := frame.Map(multimedia.QVideoFrame__ReadOnly)
		readable := mapped && videoHasPixels(frame)
		mainthread.Start(func() {
			var img *qt.QImage
			if !r.stopped && readable {
				// В Qt 6.8 ошибка Map внутри toImage может привести к SIGSEGV
				// в createTextures. Оставляем успешный ReadOnly map открытым:
				// вложенный ReadOnly map не обращается к драйверу повторно.
				// Сама конверсия — здесь: Qt может создать OpenGL-поверхность.
				img = frame.ToImage()
			}
			if mapped {
				frame.Unmap()
			}
			free(frame)
			r.busy = false
			if r.stopped {
				free(img)
				return
			}
			if img != nil && img.IsNull() {
				free(img)
				img = nil
			}
			done(img)
		})
	}()
}

func videoHasPixels(f *multimedia.QVideoFrame) bool {
	// FFmpeg-бэкенд Qt может оставить пустые плоскости после неудачного
	// переноса, тогда повторный Map сообщает об успехе, но читать нечего.
	n := f.PlaneCount()
	for i := 0; i < n; i++ {
		if f.BitsWithPlane(i) == nil || f.MappedBytes(i) <= 0 {
			return false
		}
	}
	return n > 0
}
