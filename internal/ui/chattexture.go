package ui

import (
	"fmt"
	"math"
	"os"
	"slices"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"

	"matterqute/internal/config"
	"matterqute/resources/bg"
)

const (
	chatDefaultBrightness = 85
	chatTileMax           = 768 // логических пикселей по длинной стороне
	chatImageMaxPixels    = 20_000_000
	chatImageMaxBytes     = 32 << 20
)

// chatBackground один на все ленты приложения. Он владеет одной небольшой
// плиткой, а не держит отдельные текстуры для каналов, авторов или полос.
type chatBackground struct {
	settings config.ChatBackground
	tile     *qt.QPixmap
}

func (b *chatBackground) enabled() bool { return b != nil && !b.settings.Disabled && !Pal().Dark }

func chatBrightness(settings config.ChatBackground) int {
	if settings.Brightness == nil {
		return chatDefaultBrightness
	}
	return min(100, max(0, *settings.Brightness))
}

func chatTextureID(settings config.ChatBackground) string {
	if settings.Texture == "" {
		return bg.Default
	}
	return settings.Texture
}

func loadChatTexture(settings config.ChatBackground) (*qt.QPixmap, error) {
	var r *qt.QImageReader
	switch id := chatTextureID(settings); id {
	case "none":
		return nil, nil
	case "file":
		st, err := os.Stat(settings.File)
		if err != nil {
			return nil, fmt.Errorf("Не удалось открыть файл текстуры: %w", err)
		}
		if !st.Mode().IsRegular() || st.Size() > chatImageMaxBytes {
			return nil, fmt.Errorf("Выберите обычный файл изображения до 32 МБ")
		}
		r = qt.NewQImageReader3(settings.File)
	default:
		data, err := bg.Read(id)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, fmt.Errorf("Неизвестная текстура: %s", id)
		}
		buf := qt.NewQBuffer()
		defer free(buf)
		buf.SetData(data)
		r = qt.NewQImageReader2(buf.QIODevice)
	}
	defer free(r)
	// Только растровые картинки; не открываем SVG и документы как текстуры.
	if format := string(r.Format()); !slices.Contains([]string{"png", "jpeg", "webp", "bmp", "gif"}, format) {
		return nil, fmt.Errorf("Текстура должна быть изображением PNG, JPEG, WebP, BMP или GIF")
	}
	r.SetAutoTransform(true)
	size := r.Size()
	w, h := size.Width(), size.Height()
	free(size)
	if w <= 0 || h <= 0 || int64(w)*int64(h) > chatImageMaxPixels {
		return nil, fmt.Errorf("Не удалось прочитать размер текстуры или она больше 20 мегапикселей")
	}
	if side := max(w, h); side > chatTileMax {
		r.SetScaledSize(tmp(qt.NewQSize2(max(1, w*chatTileMax/side), max(1, h*chatTileMax/side))))
	}
	img := r.Read()
	defer free(img)
	if img.IsNull() {
		return nil, fmt.Errorf("Не удалось прочитать текстуру: %s", r.ErrorString())
	}
	if max(img.Width(), img.Height()) > chatTileMax {
		scaled := img.Scaled3(chatTileMax, chatTileMax, qt.KeepAspectRatio, qt.SmoothTransformation)
		defer free(scaled)
		return chatLuminanceTile(scaled), nil
	}
	return chatLuminanceTile(img), nil
}

// chatLuminanceTile отбрасывает исходный оттенок. Средняя яркость картинки
// нейтральна; отклонения от неё дают полупрозрачные светлые и тёмные зёрна.
// Текстура накладывается один раз поверх всех цветов в режиме SourceOver.
func chatLuminanceTile(img *qt.QImage) *qt.QPixmap {
	rgba := img.ConvertToFormat(qt.QImage__Format_RGBA8888)
	defer free(rgba)
	src := unsafe.Slice(rgba.ConstBits(), int(rgba.SizeInBytes()))
	w, h, stride := rgba.Width(), rgba.Height(), int(rgba.BytesPerLine())
	luma := make([]byte, w*h)
	for y := range h {
		for x := range w {
			i := y*stride + x*4
			v := (54*int(src[i]) + 183*int(src[i+1]) + 19*int(src[i+2])) / 256
			a := int(src[i+3])
			luma[y*w+x] = byte((v*a + 128*(255-a) + 127) / 255)
		}
	}
	tile, tw, th := loopLuminance(luma, w, h)
	var sum, sq float64
	for _, b := range tile {
		v := float64(b)
		sum += v
		sq += v * v
	}
	mean := sum / float64(len(tile))
	sigma := math.Sqrt(max(1, sq/float64(len(tile))-mean*mean))
	gain := min(1.4, 5.5/sigma)
	dst := qt.NewQImage3(tw, th, qt.QImage__Format_RGBA8888)
	defer free(dst)
	data := unsafe.Slice(dst.Bits(), int(dst.SizeInBytes()))
	stride = int(dst.BytesPerLine())
	for y := range th {
		for x := range tw {
			d := (float64(tile[y*tw+x]) - mean) * gain
			i := y*stride + x*4
			var c, a byte
			if d >= 0 {
				c, a = 255, byte(math.Round(min(74, d*255/37)))
			} else {
				a = byte(math.Round(min(18, -d*255/218)))
			}
			data[i], data[i+1], data[i+2], data[i+3] = c, c, c, a
		}
	}
	return qt.QPixmap_FromImage(dst)
}

// loopLuminance — небольшой нахлёст противоположных краёв: и у своего
// файла, который не делали для тайлинга, не будет резких линий при повторе.
func loopLuminance(src []byte, w, h int) (tile []byte, tw, th int) {
	ox, oy := min(22, w/8), min(22, h/8)
	tw, th = w-ox, h-oy
	tile = make([]byte, tw*th)
	blend := func(a, b, i, n int) int {
		t := float64(i) / float64(n)
		t = t * t * (3 - 2*t)
		return int(math.Round(float64(a) + float64(b-a)*t))
	}
	row := func(x, y int) int {
		v := int(src[y*w+x])
		if x < ox {
			v = blend(int(src[y*w+x+tw]), v, x, ox)
		}
		return v
	}
	for y := range th {
		for x := range tw {
			v := row(x, y)
			if y < oy {
				v = blend(row(x, y+th), v, y, oy)
			}
			tile[y*tw+x] = byte(v)
		}
	}
	return tile, tw, th
}
