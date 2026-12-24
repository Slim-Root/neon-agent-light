package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHerdr(t *testing.T) {
	a := `{"id":"x","result":{"type":"agent_list","agents":[{"pane_id":"w1:p1","workspace_id":"w1","agent":"claude","agent_status":"blocked"},{"pane_id":"w1:p2","workspace_id":"w1","agent":"codex","agent_status":"working"},{"pane_id":"w1:p3","workspace_id":"w9","agent":"agy","agent_status":"weird"}]}}`
	w := `{"id":"x","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"demo"}]}}`
	it, err := parseHerdr("", []byte(a), []byte(w))
	if err != nil || len(it) != 3 || it[0].State != Blocked || it[0].Name != "code" || it[0].Detail != "demo" || it[2].State != Unknown || it[2].Detail != "w9" {
		t.Fatalf("%+v %v", it, err)
	}
	if overall(it) != Blocked {
		t.Fatal("總燈號")
	}
	if _, err := parseHerdr("", []byte(`{"error":{"code":"x","message":"m"}}`), nil); err == nil {
		t.Fatal("錯誤回應要回報")
	}
}

func TestClassify(t *testing.T) {
	c := defaultConfig()
	if err := c.compile(); err != nil {
		t.Fatal(err)
	}
	a := &c.DesktopApps[0]
	for _, x := range []struct {
		b []string
		s State
	}{
		{[]string{"New chat", "Send"}, Idle},
		{[]string{"Stop response"}, Working}, {[]string{"停止回覆"}, Working}, {[]string{"停止"}, Working},
		{[]string{"Stop using sugar 食譜"}, Idle}, {[]string{"Allow list 設定"}, Idle},
		{[]string{"Allow once", "Deny", "Stop"}, Blocked}, {[]string{"允許一次", "拒絕"}, Blocked},
	} {
		if g := a.classify(x.b); g != x.s {
			t.Errorf("%v => %v", x.b, g.Label())
		}
	}
	if a.process.MatchString("notclaude.exe") || !a.process.MatchString("Claude.exe") {
		t.Error("process")
	}
}

func TestDebounceMerge(t *testing.T) {
	var d debounce
	for i, x := range []struct{ in, out State }{{Idle, Idle}, {Working, Working}, {Idle, Working}, {Working, Working}, {Idle, Working}, {Idle, Done}, {Idle, Done}, {Working, Working}, {Off, Off}, {Idle, Idle}} {
		if g := d.next(x.in); g != x.out {
			t.Fatalf("step %d %v", i, g.Label())
		}
	}
}

func TestCues(t *testing.T) {
	t0 := time.Now()
	run := func(steps ...any) []Cue { // 秒數, 狀態字串(每個字一個 agent:W工作 B等待 I閒置 D完成 O關閉)
		c := Cues{MinWork: 15 * time.Second}
		var got []Cue
		for i := 0; i < len(steps); i += 2 {
			var it []Item
			for k, ch := range steps[i+1].(string) {
				it = append(it, Item{Key: string(rune('a' + k)), State: map[rune]State{'W': Working, 'B': Blocked, 'I': Idle, 'D': Done, 'O': Off, 'U': Unknown}[ch]})
			}
			end := 1e9
			if i+2 < len(steps) {
				end = steps[i+2].(float64)
			} else {
				end = steps[i].(float64) + 10
			}
			for s := steps[i].(float64); s < end; s += .5 {
				if q := c.Update(it, t0.Add(time.Duration(s*float64(time.Second)))); q != CueNone {
					got = append(got, q)
				}
			}
		}
		return got
	}
	for name, x := range map[string]struct{ got, want []Cue }{
		"剛開程式不出聲":     {run(0.0, "BWD"), nil},
		"單一做完":        {run(0.0, "I", 1.0, "W", 30.0, "D"), []Cue{CueDone}},
		"太短不出聲":       {run(0.0, "I", 1.0, "W", 10.0, "D"), nil},
		"做完一個還有人在跑":   {run(0.0, "II", 1.0, "WW", 30.0, "DW"), []Cue{CueDone}},
		"全部做完":        {run(0.0, "II", 1.0, "WW", 30.0, "DW", 60.0, "DD"), []Cue{CueDone, CueAll}},
		"一起做完只響一次":    {run(0.0, "III", 1.0, "WWW", 30.0, "DWW", 30.5, "DDW", 31.0, "DDD"), []Cue{CueAll}},
		"三秒內不連響":      {run(0.0, "IIII", 1.0, "WWWW", 30.0, "DWWW", 32.0, "DDWW"), []Cue{CueDone}},
		"等待加提醒只各一次":   {run(0.0, "I", 1.0, "W", 5.0, "B", 400.0, "B"), []Cue{CueWait, CueRemind}},
		"處理後繼續不出聲":    {run(0.0, "I", 1.0, "W", 5.0, "B", 20.0, "W", 40.0, "I"), []Cue{CueWait, CueDone}},
		"關掉程式不算做完":    {run(0.0, "I", 1.0, "W", 30.0, "O"), nil},
		"中途讀不到不歸零":    {run(0.0, "I", 1.0, "W", 14.0, "U", 18.0, "W", 24.0, "D"), []Cue{CueDone}},
		"停幾秒又繼續":      {run(0.0, "I", 1.0, "W", 12.0, "D", 17.0, "W", 22.0, "D"), []Cue{CueDone}},
		"下一輪單獨一個不算全部": {run(0.0, "II", 1.0, "WW", 30.0, "DD", 60.0, "WD", 90.0, "DD"), []Cue{CueAll, CueDone}},
	} {
		if !slices.Equal(x.got, x.want) {
			t.Errorf("%s: got %v want %v", name, x.got, x.want)
		}
	}
}

func TestSounds(t *testing.T) {
	for _, p := range soundPacks {
		for _, c := range []Cue{CueWait, CueRemind, CueDone, CueAll} {
			b := wavFor(p.id, c, 100)
			if len(b) < 5000 || string(b[:4]) != "RIFF" || string(b[36:40]) != "data" {
				t.Fatal(p.id, c, len(b))
			}
		}
	}
}

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "config.json")
	if _, err := loadConfig(p); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfig(p); err != nil || len(c.DesktopApps) != 3 || c.DesktopApps[2].stop == nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("{bad"), 0o644)
	if c, err := loadConfig(p); err == nil || len(c.DesktopApps) != 3 {
		t.Fatal("壞檔要報錯並用預設")
	}
}

func TestHookup(t *testing.T) {
	src := "{\n  \"model\": \"opus\",\n  \"statusLine\": {\"type\":\"command\",\"command\":\"node \\\"C:/a b/s.mjs\\\" --x\",\"padding\":0},\n  \"hooks\": {\"b\":1, \"a\":[1.0]}\n}"
	out, err := connect([]byte(src), "code", "C:/u/statusline-tap.exe")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		StatusLine struct{ Command string }
	}
	if json.Unmarshal(out, &v); v.StatusLine.Command != `C:/u/statusline-tap.exe code | node "C:/a b/s.mjs" --x` {
		t.Fatal(v.StatusLine.Command)
	}
	if !strings.Contains(string(out), `{"b":1, "a":[1.0]}`) {
		t.Fatal("其他設定被動到")
	}
	if again, _ := connect(out, "code", "C:/u/statusline-tap.exe"); string(again) != string(out) {
		t.Fatal("不能重複接")
	}
	back, err := disconnect(out)
	if json.Unmarshal(back, &v); err != nil || v.StatusLine.Command != `node "C:/a b/s.mjs" --x` {
		t.Fatal("還原失敗")
	}
	q, err := connect([]byte(`{"model":"opus"}`), "code", "C:/u/statusline-tap.exe")
	if err != nil || !strings.Contains(string(q), "statusline-tap.exe code -quiet") || strings.Contains(string(q), "stack_with_default") {
		t.Fatal(string(q), err)
	}
	if d, _ := disconnect(q); strings.Contains(string(d), "statusLine") || !strings.Contains(string(d), "opus") {
		t.Fatal("code 還原失敗")
	}
	if _, err := connect([]byte(`{"statusLine":{}}`), "code", "x"); err == nil {
		t.Fatal("看不懂的 statusLine 不該改")
	}
	a, err := connect([]byte("{}"), "agy", `C:\\u\\statusline-tap.exe`)
	if err != nil || !strings.Contains(string(a), "stack_with_default") {
		t.Fatal(err)
	}
	if d, _ := disconnect(a); strings.Contains(string(d), "statusLine") {
		t.Fatal("agy 還原失敗")
	}
	for c, want := range map[string]bool{"a | b": true, "& \"C:/x y\"": true, "a; b": false, "a && b": false, "echo \"a;b\"": true, "": false} {
		if pipeable(c) != want {
			t.Error(c)
		}
	}
	if _, err := connect([]byte("{ // c\n}"), "code", "x"); err == nil {
		t.Fatal("看不懂的設定檔要拒絕")
	}
}

func TestRender(t *testing.T) {
	out := os.Getenv("SHOT")
	if out == "" {
		t.Skip()
	}
	it := []Item{{Name: "code", State: Blocked, Quota: 67, HasQuota: true}, {Name: "codex", State: Working, Quota: 81, HasQuota: true}, {Name: "agy", State: Idle, Quota: 14, HasQuota: true},
		{Name: "Claude", State: Done, Quota: 67, HasQuota: true, Stale: true}, {Name: "Gemini", State: Working}, {Name: "Muse", State: Off}}
	r := newRenderer(1)
	for _, left := range []bool{true, false} {
		r.Prepare(it, left)
		w, h := r.Size(len(it))
		sheet := image.NewRGBA(image.Rect(0, 0, w*2, h*4))
		for i, ms := range []float64{0, 40, 90, 150, 230, 330, 450, 900} {
			v := View{Left: left, Slide: min(1, ms/openMs), Content: ms, Button: ms > 0}
			draw.Draw(sheet, image.Rect(i%2*w, i/2*h, i%2*w+w, i/2*h+h), r.Frame(it, v, .1), image.Point{}, draw.Src)
		}
		f, _ := os.Create(fmt.Sprintf("%s-%v.png", out, left))
		png.Encode(f, sheet)
		f.Close()
	}
}

func TestParty(t *testing.T) {
	n, last := 0, 0.0
	for x := 0.0; x < 1; x += .001 { // 每秒爆亮次數要 <= 3
		if b := beat(x); b > .9 && last <= .9 {
			n++
			last = b
		} else {
			last = b
		}
	}
	if n > 3 {
		t.Fatal(n)
	}
	out := os.Getenv("SHOT")
	if out == "" {
		t.Skip()
	}
	it := []Item{{Name: "code", State: Working, Quota: 83, HasQuota: true}, {Name: "codex", Quota: 100, HasQuota: true}, {Name: "agy", Quota: 88, HasQuota: true}, {Name: "Claude", Quota: 83, HasQuota: true}, {Name: "Gemini"}, {Name: "Muse"}}
	r := newRenderer(1)
	r.Prepare(it, true)
	w, h := r.Size(len(it))
	pw := w - r.Offset(true)
	sheet := image.NewRGBA(image.Rect(0, 0, pw*6+w, h))
	for i, x := range []float64{-1, .04, .12, .25, .46, .88} {
		v := View{Left: true}
		if x >= 0 {
			v.Party = 1
		}
		draw.Draw(sheet, image.Rect(i*pw, 0, i*pw+pw, h), r.Frame(it, v, max(x, .6)*boolf(x < 0)+max(x, 0)*boolf(x >= 0)), image.Pt(w-pw, 0), draw.Src)
	}
	draw.Draw(sheet, image.Rect(6*pw, 0, 6*pw+w, h), r.Frame(it, View{Left: true, Slide: 1, Content: 2000, Party: 1, Button: true}, .88), image.Point{}, draw.Src)
	f, _ := os.Create(out + "-party.png")
	png.Encode(f, sheet)
	f.Close()
}

func boolf(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func BenchmarkFrame(b *testing.B) {
	it := []Item{{Name: "code", State: Working, Quota: 67, HasQuota: true}, {Name: "codex", Quota: 81, HasQuota: true}, {Name: "agy", Quota: 88, HasQuota: true}, {Name: "Claude", Quota: 67, HasQuota: true}, {Name: "Gemini"}, {Name: "Muse"}}
	r := newRenderer(1.5)
	r.Prepare(it, true)
	for b.Loop() {
		r.Frame(it, View{Left: true, Slide: .5, Content: 300, Button: true, Party: 1}, 1)
	}
}
