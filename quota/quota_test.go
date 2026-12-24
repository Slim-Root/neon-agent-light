package quota

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	n := time.Unix(1000000, 0)
	u, err := ParseClaude([]byte(`{"rate_limits":{"five_hour":{"used_percentage":33,"resets_at":1000500},"seven_day":{"used_percentage":17.4,"resets_at":1200000}}}`), n)
	if l, _ := u.Lowest(n); err != nil || l != 67 {
		t.Fatal(u, err)
	}
	if l, _ := u.Lowest(time.Unix(1000600, 0)); l < 82.5 || l > 82.7 {
		t.Fatal("5h 過期後應只看每週", l)
	}
	if _, err := ParseClaude([]byte(`{"model":{}}`), n); err == nil {
		t.Fatal()
	}
	u, err = ParseAgy([]byte(`{"quota":{"gemini-weekly":{"remaining_fraction":0.9378,"reset_time":"2026-07-06T07:50:32Z"},"gemini-5h":{"remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"},"3p-5h":{"remaining_fraction":0}}}`), n)
	if l, _ := u.Lowest(n); err != nil || l < 93.7 || l > 93.8 {
		t.Fatal(u, err)
	}
	u, err = ParseCodex([]byte(`{"rateLimits":{"primary":{"usedPercent":19,"windowDurationMins":300,"resetsAt":1000500},"secondary":{"usedPercent":5,"resetsAt":null}}}`), n)
	if l, _ := u.Lowest(n); err != nil || l != 81 {
		t.Fatal(u, err)
	}
}

func TestFetchedAfterReset(t *testing.T) {
	u := Usage{At: 1000, Windows: []Window{{"5 小時", 40, 900}}}
	if l, _ := u.Lowest(time.Unix(1001, 0)); l != 40 {
		t.Fatal("重置時間早於抓取時間時,不可誤報 100%", l)
	}
}

func TestMergeASCII(t *testing.T) {
	a := Usage{Windows: []Window{{"5h", 40, 5000}}, At: 1000}
	if m := Merge(a, Usage{Windows: []Window{{"5h", 60, 5000}}, At: 1001}); m.Windows[0].Left != 40 {
		t.Fatal("舊 session 不該蓋掉")
	}
	if m := Merge(a, Usage{Windows: []Window{{"5h", 100, 23000}}, At: 5001}); m.Windows[0].Left != 100 {
		t.Fatal("重置後要更新")
	}
	if m := Merge(Usage{Windows: []Window{{"5h", 90, 23000}}}, Usage{Windows: []Window{{"5h", 10, 5000}}}); m.Windows[0].Left != 90 {
		t.Fatal("更舊時段")
	}
	in := `{"a":"中文😀"}`
	var x, y map[string]string
	json.Unmarshal([]byte(in), &x)
	if o := ASCII([]byte(in)); json.Unmarshal(o, &y) != nil || x["a"] != y["a"] {
		t.Fatal(string(o))
	}
}
