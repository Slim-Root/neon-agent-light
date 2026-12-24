// Package quota 解析與儲存各家額度。只存百分比與重置時間,不存對話或帳號資料。
package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Window struct {
	Name  string  `json:"name"`
	Left  float64 `json:"left"`            // 剩餘百分比 0-100
	Reset int64   `json:"reset,omitempty"` // Unix 秒,0 = 不明
}

type Usage struct {
	Windows []Window `json:"windows"`
	At      int64    `json:"at"`
}

func Dir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "AgentLight")
}

func clamp(v float64) float64 { return min(max(v, 0), 100) }

// left:抓到資料之後才過了重置時間,該時段才視為全滿。
// 若抓資料當下重置時間就已過去,代表對方的重置時間不可信,照百分比顯示。
func (u Usage) left(w Window, now time.Time) float64 {
	if w.Reset > u.At && now.Unix() >= w.Reset {
		return 100
	}
	return clamp(w.Left)
}

// Detail 列出每個時段,供使用者核對。
func (u Usage) Detail(now time.Time) string {
	var sb strings.Builder
	for _, w := range u.Windows {
		l := u.left(w, now)
		fmt.Fprintf(&sb, "  %s:剩 %.0f%%(已用 %.0f%%)", w.Name, l, 100-l)
		if w.Reset > now.Unix() {
			fmt.Fprintf(&sb, ",%s 重置", time.Unix(w.Reset, 0).Format("01/02 15:04"))
		}
		sb.WriteString("\n")
	}
	fmt.Fprintf(&sb, "  資料時間 %s\n", time.Unix(u.At, 0).Format("01/02 15:04:05"))
	return sb.String()
}

// Lowest 回傳剩最少的那個時段。
func (u Usage) Lowest(now time.Time) (float64, bool) {
	best, ok := 101.0, false
	for _, w := range u.Windows {
		l := u.left(w, now)
		if l < best {
			best, ok = l, true
		}
	}
	return best, ok
}

// Merge 合併新舊資料。同一時段(重置時間相同)額度只會變少,
// 所以取較低值,避免閒置的舊 session 用舊數字蓋掉新的。
func Merge(old, cur Usage) Usage {
	for _, o := range old.Windows {
		found := false
		for i, c := range cur.Windows {
			if c.Name != o.Name {
				continue
			}
			found = true
			if d := o.Reset - c.Reset; o.Reset > 0 && c.Reset > 0 && d > 120 {
				cur.Windows[i] = o
			} else if o.Reset > 0 && d >= -120 && o.Left < c.Left {
				cur.Windows[i].Left = o.Left
			}
		}
		if !found && o.Reset > cur.At {
			cur.Windows = append(cur.Windows, o)
		}
	}
	return cur
}

func ParseClaude(b []byte, now time.Time) (Usage, error) {
	var v struct {
		RL map[string]struct {
			Used  *float64 `json:"used_percentage"`
			Reset float64  `json:"resets_at"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return Usage{}, err
	}
	u := Usage{At: now.Unix()}
	for _, k := range []string{"five_hour", "seven_day"} {
		name := map[string]string{"five_hour": "5 小時", "seven_day": "每週"}[k]
		if w, ok := v.RL[k]; ok && w.Used != nil {
			u.Windows = append(u.Windows, Window{name, clamp(100 - *w.Used), int64(w.Reset)})
		}
	}
	if len(u.Windows) == 0 {
		return u, errors.New("沒有額度資料")
	}
	return u, nil
}

func ParseAgy(b []byte, now time.Time) (Usage, error) {
	var v struct {
		Quota map[string]struct {
			Left     *float64 `json:"remaining_fraction"`
			Reset    string   `json:"reset_time"`
			Disabled bool     `json:"disabled"`
		} `json:"quota"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return Usage{}, err
	}
	u := Usage{At: now.Unix()}
	for _, k := range []string{"gemini-5h", "gemini-weekly"} {
		w, ok := v.Quota[k]
		if !ok || w.Left == nil || w.Disabled {
			continue
		}
		x := Window{Name: map[string]string{"gemini-5h": "5 小時", "gemini-weekly": "每週"}[k], Left: clamp(*w.Left * 100)}
		if t, err := time.Parse(time.RFC3339, w.Reset); err == nil && t.Unix() > 86400 { // 1970 = 還沒開始用
			x.Reset = t.Unix()
		}
		u.Windows = append(u.Windows, x)
	}
	if len(u.Windows) == 0 {
		return u, errors.New("沒有額度資料")
	}
	return u, nil
}

// ParseCodex 解析 account/rateLimits/read 的 result。
func ParseCodex(b []byte, now time.Time) (Usage, error) {
	type win struct {
		Used  float64 `json:"usedPercent"`
		Reset *int64  `json:"resetsAt"`
		Mins  int64   `json:"windowDurationMins"`
	}
	type snap struct{ Primary, Secondary *win }
	var v struct {
		RateLimits snap            `json:"rateLimits"`
		ByID       map[string]snap `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return Usage{}, err
	}
	s := v.RateLimits
	if x, ok := v.ByID["codex"]; ok {
		s = x
	}
	u := Usage{At: now.Unix()}
	for i, w := range []*win{s.Primary, s.Secondary} {
		if w == nil {
			continue
		}
		x := Window{Name: windowName(w.Mins, i), Left: clamp(100 - w.Used)}
		if w.Reset != nil {
			x.Reset = *w.Reset
		}
		u.Windows = append(u.Windows, x)
	}
	if len(u.Windows) == 0 {
		return u, errors.New("沒有額度資料")
	}
	return u, nil
}

func windowName(mins int64, i int) string {
	switch {
	case mins >= 295 && mins <= 305:
		return "5 小時"
	case mins >= 10000 && mins <= 10200:
		return "每週"
	case mins >= 1440:
		return fmt.Sprintf("%d 天", mins/1440)
	case mins > 0:
		return fmt.Sprintf("%d 小時", mins/60)
	}
	return []string{"時段一", "時段二"}[i]
}

func file(dir, src string) string { return filepath.Join(dir, "usage-"+src+".json") }

func Load(dir, src string) (Usage, error) {
	var u Usage
	b, err := os.ReadFile(file(dir, src))
	if err == nil {
		err = json.Unmarshal(b, &u)
	}
	return u, err
}

func Save(dir, src string, u Usage) error {
	if old, err := Load(dir, src); err == nil {
		u = Merge(old, u)
	}
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return WriteAtomic(file(dir, src), b)
}

func WriteAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".agentlight-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// ASCII 把非 ASCII 字元改成 \uXXXX(JSON 語意不變),避免 PowerShell 管線弄壞編碼。
func ASCII(b []byte) []byte {
	const hex = "0123456789abcdef"
	var sb strings.Builder
	put := func(r rune) {
		sb.WriteString(`\u`)
		for s := 12; s >= 0; s -= 4 {
			sb.WriteByte(hex[(r>>s)&15])
		}
	}
	for _, r := range string(b) {
		switch {
		case r < 128:
			sb.WriteRune(r)
		case r > 0xffff:
			r -= 0x10000
			put(0xd800 + r>>10)
			put(0xdc00 + r&0x3ff)
		default:
			put(r)
		}
	}
	return []byte(sb.String())
}
