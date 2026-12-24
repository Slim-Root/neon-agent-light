package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

// TestDemo 產生 README 動態截圖的影格:DEMO=資料夾 go test -run Demo .
func TestDemo(t *testing.T) {
	dir := os.Getenv("DEMO")
	if dir == "" {
		t.Skip()
	}
	const fps = 25
	r := newRenderer(1.5)
	mk := func(a, b, c, d State) []Item {
		return []Item{{Name: "code", State: a, Quota: 83, HasQuota: true}, {Name: "codex", State: b, Quota: 64, HasQuota: true}, {Name: "agy", State: c, Quota: 38, HasQuota: true},
			{Name: "Claude", State: d, Quota: 83, HasQuota: true}, {Name: "Gemini", State: Idle}, {Name: "Muse", State: Off}}
	}
	steps := []struct {
		at    float64
		items []Item
	}{{0, mk(Working, Working, Idle, Working)}, {3.4, mk(Blocked, Working, Idle, Working)}, {6.6, mk(Working, Done, Idle, Done)}, {9.4, mk(Done, Done, Idle, Done)}}
	bg := image.NewUniform(color.RGBA{24, 25, 32, 255})
	slide, content, party, lamp := 0.0, 0.0, -9.0, 0
	for f := 0; f < 14*fps; f++ {
		now := float64(f) / fps
		items := steps[0].items
		for _, s := range steps {
			if now >= s.at {
				items = s.items
			}
		}
		if l := lampOf(overall(items)); l != lamp {
			if lamp != 0 {
				party = now
			}
			lamp = l
		}
		if now > 1 && now < 12.4 {
			slide = min(1, slide+1000.0/fps/openMs)
			content += 1000.0 / fps
		} else {
			slide, content = max(0, slide-1000.0/fps/closeMs), 0
		}
		v := View{Left: true, Slide: slide, Content: content, Party: min(max(4-(now-party), 0), 1)}
		clock := now
		if v.Party > 0 {
			clock = now - party
		}
		r.Prepare(items, true)
		fr := r.Frame(items, v, clock)
		img := image.NewRGBA(fr.Rect)
		draw.Draw(img, img.Rect, bg, image.Point{}, draw.Src)
		draw.Draw(img, img.Rect, fr, image.Point{}, draw.Over)
		o, err := os.Create(fmt.Sprintf("%s/%04d.png", dir, f))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(o, img)
		o.Close()
	}
}
