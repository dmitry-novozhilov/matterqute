// Package chatbg строит маски стыков фоновых полос. Координаты и размеры
// содержимого отдаёт лента после раскладки; этот пакет от Qt не зависит.
package chatbg

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"math/rand/v2"
)

type Point struct{ X, Y float64 }

// Row — защищённая область реплики: по вертикали [Top, Bottom], по
// горизонтали [0, Right]. В свободном месте справа границу можно углубить.
type Row struct{ Top, Bottom, Right float64 }

type Island struct {
	Edge  []Point
	Below bool // пятно цвета верхней реплики на нижней
}

type Seam struct {
	Center, Min, Max float64
	Edge             []Point // последний изгиб может выйти за правый край окна
	Island           *Island
}

// NewSeam — граница между двумя авторами. Изгибы строятся в логических
// пикселях от левого края, не в долях ширины. Окно обрезает готовый
// контур: при расширении видны новые участки, а прежние не растягиваются.
func NewSeam(chat, upperID, lowerID string, width float64, upper, lower Row) Seam {
	halfGap := (lower.Top - upper.Bottom) / 2
	mid := upper.Bottom + halfGap
	if halfGap <= 0 || width < 2 {
		return Seam{Center: mid, Min: mid, Max: mid, Edge: []Point{{0, mid}, {width, mid}}}
	}
	// На свободном краю можно подойти к середине соседней реплики, но не
	// дальше: два последовательных стыка не встретятся даже у короткой строки.
	upRoom := max(halfGap, min(48, halfGap+(upper.Bottom-upper.Top)/2-2))
	downRoom := max(halfGap, min(48, halfGap+(lower.Bottom-lower.Top)/2-2))
	const fade = 42
	bounds := func(x float64) (float64, float64) {
		return -mix(halfGap, upRoom, smooth((x-upper.Right)/fade)),
			mix(halfGap, downRoom, smooth((x-lower.Right)/fade))
	}
	seed := sha256.Sum256([]byte(chat + "\x00" + upperID + "\x00" + lowerID))
	r := rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:16])))
	between := func(a, b float64) float64 { return mix(a, b, r.Float64()) }
	// Отдельная последовательность: наличие места для пятна не меняет
	// параметры следующих изгибов.
	spots := rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[16:24]), binary.LittleEndian.Uint64(seed[24:])))
	wantIsland := spots.Float64() < .66
	ripple := min(4.5, halfGap*.36)
	// Строим вокруг y=0 и добавляем смещение в конце: прокрутка
	// не должна влиять даже на решение, поместился ли изгиб.
	s := Seam{Center: mid, Min: mid - upRoom, Max: mid + downRoom, Edge: make([]Point, 1, 32*(int(width/90)+1))}
	s.Edge[0] = Point{0, between(-ripple, ripple)}
	for end := 0.; end < width; {
		start, n := end, len(s.Edge)
		// Чередуем короткие и более крупные выступы, не периодическую волну.
		h := between(17, 39)
		w := h * between(1.65, 2.65)
		left := start + between(6, 28)
		end = left + w + between(8, 30)
		base, endY := between(-ripple, ripple), between(-ripple, ripple)
		lo, hi := bounds(left)
		up := r.Uint64()%2 == 0
		depth := hi - base
		if up {
			depth = base - lo
		}
		// В тесном месте уменьшаем весь выступ равномерно, а не
		// сплющиваем его. Вся фигура поместится в просвете у левого
		// края (дальше вправо допустимая глубина только растёт).
		scale := min(1, depth/h)
		left += w * (1 - scale) / 2
		w, h = w*scale, h*scale
		if up {
			h = -h
		}
		lean := r.Uint64()%2 == 0
		neck := between(.29, .54)
		tip := between(.12, .42)
		s.Edge = join(s.Edge, Point{left, base})
		s.Edge = lobe(s.Edge, left, base, w, h, neck, tip, lean)
		s.Edge = join(s.Edge, Point{end, endY})

		// Пятно целиком помещается на этом участке, с просветом от
		// контура, включая его нависающие части. Место не зависит от
		// того, виден ли уже весь этот участок в окне.
		if wantIsland && s.Island == nil && start >= 72 {
			w := mix(15, 27, spots.Float64())
			h := w * mix(.39, .56, spots.Float64())
			x := mix(start+2, end-w-2, spots.Float64())
			lo, hi := bounds(x - 2)
			top, bottom := reach(s.Edge[n-1:], x-2, x+w+2)
			for _, below := range [2]bool{up, !up} {
				y := top - 4 - h
				if below {
					y = bottom + 4
				}
				if y >= lo+1 && y+h <= hi-1 {
					s.Island = &Island{spot(x, y, w, h, mix(.06, .24, spots.Float64()), lean), below}
					break
				}
			}
		}
	}
	for i := range s.Edge {
		s.Edge[i].Y += mid
	}
	if s.Island != nil {
		for i := range s.Island.Edge {
			s.Island.Edge[i].Y += mid
		}
	}
	return s
}

func mix(a, b, t float64) float64 { return a + (b-a)*t }
func smooth(t float64) float64 {
	t = min(1, max(0, t))
	return t * t * (3 - 2*t)
}

// join — спокойный переход между изгибами, целиком в просвете между рядами.
func join(edge []Point, to Point) []Point {
	from := edge[len(edge)-1]
	for i := 1; i < 4; i++ {
		t := float64(i) / 4
		edge = append(edge, Point{mix(from.X, to.X, t), mix(from.Y, to.Y, smooth(t))})
	}
	return append(edge, to)
}

// У части изгибов плечо нависает над узкой шейкой (X идёт обратно).
func lobe(edge []Point, x, y, w, h, neck, tip float64, flip bool) []Point {
	curves := [...][4]Point{
		{{0, 0}, {.17, 0}, {neck + .05, .14}, {neck, .38}},
		{{neck, .38}, {neck - .01, .58}, {tip - .08, .63}, {tip, .83}},
		{{tip, .83}, {tip + .09, 1}, {.70, 1}, {.82, .63}},
		{{.82, .63}, {.94, .42}, {.86, 0}, {1, 0}},
	}
	for i, c := range curves {
		if flip {
			c = curves[len(curves)-1-i]
		}
		for j := 1; j <= 6; j++ {
			t := float64(j) / 6
			if flip {
				t = 1 - t
			}
			p := cubic(c, t)
			if flip {
				p.X = 1 - p.X
			}
			edge = append(edge, Point{x + p.X*w, y + p.Y*h})
		}
	}
	return edge
}

func cubic(c [4]Point, t float64) Point {
	u := 1 - t
	a, b, d, e := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
	return Point{a*c[0].X + b*c[1].X + d*c[2].X + e*c[3].X,
		a*c[0].Y + b*c[1].Y + d*c[2].Y + e*c[3].Y}
}

// reach — диапазон Y контура над всем отрезком [left, right].
func reach(edge []Point, left, right float64) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for i := 1; i < len(edge); i++ {
		a, b := edge[i-1], edge[i]
		if a.X > b.X {
			a, b = b, a
		}
		if b.X < left || a.X > right {
			continue
		}
		l, h := a.Y, b.Y
		if b.X != a.X {
			l = mix(a.Y, b.Y, max(0, (left-a.X)/(b.X-a.X)))
			h = mix(a.Y, b.Y, min(1, (right-a.X)/(b.X-a.X)))
		}
		lo, hi = min(lo, l, h), max(hi, l, h)
	}
	return lo, hi
}

func spot(x, y, w, h, skew float64, flip bool) []Point {
	curves := [][4]Point{
		{{.02, .57}, {.12, .21}, {.30, 0}, {.53, .06}},
		{{.53, .06}, {.69, .10}, {.74, .32}, {.96, .24}},
		{{.96, .24}, {1, .58}, {.65, .91}, {.34, .97}},
		{{.34, .97}, {.09, 1}, {skew, .66}, {.02, .57}},
	}
	edge := make([]Point, 0, 24)
	for _, c := range curves {
		for j := range 6 {
			p := cubic(c, float64(j)/6)
			if flip {
				p.X = 1 - p.X
			}
			edge = append(edge, Point{x + p.X*w, y + p.Y*h})
		}
	}
	return edge
}
