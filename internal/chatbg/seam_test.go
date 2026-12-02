package chatbg

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

func TestSeamStableAndVaried(t *testing.T) {
	upper := Row{Top: 40, Bottom: 76, Right: 195}
	lower := Row{Top: 105, Bottom: 141, Right: 240}
	original := NewSeam("chat", "first", "second", 530, upper, lower)
	if again := NewSeam("chat", "first", "second", 530, upper, lower); !reflect.DeepEqual(original, again) {
		t.Fatal("same posts and same layout produced a different seam")
	}
	if other := NewSeam("chat", "second", "third", 530, upper, lower); reflect.DeepEqual(original.Edge, other.Edge) {
		t.Fatal("different pairs produced the same silhouette")
	}
	if other := NewSeam("other-chat", "first", "second", 530, upper, lower); reflect.DeepEqual(original.Edge, other.Edge) {
		t.Fatal("channel ID didn't affect the seam")
	}
	// Scroll only changes the y origin. In particular it must not move an
	// island from one part of the seam to another.
	const dy = 91.0
	upper.Top, upper.Bottom = upper.Top-dy, upper.Bottom-dy
	lower.Top, lower.Bottom = lower.Top-dy, lower.Bottom-dy
	moved := NewSeam("chat", "first", "second", 530, upper, lower)
	checkMoved := func(a, b []Point) {
		t.Helper()
		if len(a) != len(b) {
			t.Fatalf("contour changed size after scroll: %d to %d", len(a), len(b))
		}
		for i, p := range a {
			if p.X != b[i].X || math.Abs(p.Y-b[i].Y-dy) > 1e-9 {
				t.Fatalf("point %d changed its position in document coordinates: %v to %v", i, p, b[i])
			}
		}
	}
	checkMoved(original.Edge, moved.Edge)
	if (original.Island == nil) != (moved.Island == nil) {
		t.Fatal("scroll changed whether an island was drawn")
	}
	if original.Island != nil {
		if original.Island.Below != moved.Island.Below {
			t.Fatal("scroll changed the island's color")
		}
		checkMoved(original.Island.Edge, moved.Island.Edge)
	}
}

func TestSeamWidthDoesNotStretchContour(t *testing.T) {
	upper := Row{Top: 40, Bottom: 76, Right: 195}
	lower := Row{Top: 105, Bottom: 141, Right: 240}
	for i := range 32 {
		id := fmt.Sprint(i)
		wide := NewSeam("chat", "first", id, 3840, upper, lower)
		for _, w := range []float64{170, 315, 530, 1100} {
			narrow := NewSeam("chat", "first", id, w, upper, lower)
			if len(narrow.Edge) >= len(wide.Edge) ||
				!reflect.DeepEqual(narrow.Edge, wide.Edge[:len(narrow.Edge)]) {
				t.Fatalf("resizing from %.0f changed existing bends for seam %s", w, id)
			}
			if narrow.Island != nil && !reflect.DeepEqual(narrow.Island, wide.Island) {
				t.Fatalf("resizing from %.0f moved or stretched an existing island for seam %s", w, id)
			}
		}
	}
}

func TestSeamProtectsRows(t *testing.T) {
	var freeSpace, backward, islands, anyWithoutIsland bool
	for _, width := range []float64{175, 518, 890, 1920, 3840} {
		for _, upperRight := range []float64{120, width * .37, width} {
			for i := range 80 {
				upper := Row{Top: 0, Bottom: 42, Right: upperRight}
				lower := Row{Top: 65, Bottom: 145, Right: width * .85}
				seam := NewSeam("chat", "upper", fmt.Sprint(i), width, upper, lower)
				end := seam.Edge[len(seam.Edge)-1].X
				if seam.Edge[0].X != 0 || end < width {
					t.Fatalf("seam did not span width %g", width)
				}
				check := func(p Point) {
					t.Helper()
					if math.IsNaN(p.Y) || p.X < 0 || p.X > end || p.Y < seam.Min || p.Y > seam.Max ||
						p.X <= upper.Right && p.Y < upper.Bottom || p.X <= lower.Right && p.Y > lower.Top {
						t.Fatalf("point %+v for width %.0f overlaps content or escapes seam bounds: %+v / %+v", p, width, upper, lower)
					}
				}
				for j, p := range seam.Edge {
					check(p)
					if j > 0 {
						prev := seam.Edge[j-1]
						backward = backward || p.X < prev.X
						for i := 1; i < 5; i++ {
							k := float64(i) / 5
							check(Point{mix(prev.X, p.X, k), mix(prev.Y, p.Y, k)})
						}
					}
					freeSpace = freeSpace || p.Y < upper.Bottom-3 || p.Y > lower.Top+3
				}
				island := seam.Island
				if island == nil {
					anyWithoutIsland = true
					continue
				}
				islands = true
				x0, x1, y0, y1 := end, 0., seam.Max, seam.Min
				for _, p := range island.Edge {
					check(p)
					x0, x1 = min(x0, p.X), max(x1, p.X)
					y0, y1 = min(y0, p.Y), max(y1, p.Y)
				}
				top, bottom := reach(seam.Edge, x0, x1)
				if island.Below && y0-bottom < 3 || !island.Below && top-y1 < 3 {
					t.Fatalf("island has no clearance from its seam: %.2f–%.2f vs %.2f–%.2f", y0, y1, top, bottom)
				}
			}
		}
	}
	if !freeSpace || !backward || !islands || !anyWithoutIsland {
		t.Fatalf("missing shapes: free-space intrusion=%v, folded contour=%v, island=%v, plain seam=%v", freeSpace, backward, islands, anyWithoutIsland)
	}
}
