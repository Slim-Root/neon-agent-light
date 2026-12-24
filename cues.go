package main

import (
	"fmt"
	"time"
)

// Cue 是要播的提示音。
type Cue int

const (
	CueNone   Cue = iota
	CueWait       // 有 agent 等你處理
	CueRemind     // 2 分鐘後小聲再提醒一次
	CueDone       // 做完一個
	CueAll        // 好幾個一起跑,全部做完
)

const (
	resume     = 10 * time.Second // 停下又在這段時間內繼續,算同一件工作
	gather     = 1500 * time.Millisecond
	quiet      = 3 * time.Second
	remindTime = 2 * time.Minute
)

type track struct {
	state    State
	began    time.Time // 這次工作開始的時間
	ended    time.Time
	blocked  time.Time
	reminded bool
}

// Cues 決定什麼時候出聲。規則集中在這裡,跟畫面無關。
type Cues struct {
	MinWork time.Duration // 比這短的工作不出聲,你多半還在看
	Log     []string      // 最近的判斷,供「匯出偵測資訊」查為什麼有響或沒響
	seen    map[string]*track
	batch   map[string]bool // 從上次全部閒下來之後,開工過的 agent
	pending time.Time       // 有人做完,等一下看看還有沒有別人一起做完
	last    time.Time
}

func (c *Cues) note(now time.Time, f string, v ...any) {
	c.Log = append(c.Log, now.Format("15:04:05 ")+fmt.Sprintf(f, v...))
	if len(c.Log) > 40 {
		c.Log = c.Log[len(c.Log)-40:]
	}
}

func (c *Cues) Update(items []Item, now time.Time) Cue {
	if c.seen == nil {
		c.seen, c.batch = map[string]*track{}, map[string]bool{}
	}
	out, busy := CueNone, false
	alive := map[string]bool{}
	for _, it := range items {
		alive[it.Key] = true
		if t, ok := c.seen[it.Key]; ok && it.State == Unknown { // 一時讀不到,沿用上次的狀態
			it.State = t.state
		}
		active := it.State == Working || it.State == Blocked
		busy = busy || active
		t, ok := c.seen[it.Key]
		if !ok { // 第一次看到的不出聲
			t = &track{state: it.State, began: now, blocked: now, reminded: true}
			c.seen[it.Key] = t
			if active {
				c.batch[it.Key] = true
			}
			continue
		}
		was := t.state == Working || t.state == Blocked
		if active && !was {
			if t.ended.IsZero() || now.Sub(t.ended) > resume {
				t.began = now
			}
			c.note(now, "%s 開始工作", it.Name)
			c.batch[it.Key] = true
		}
		if it.State == Blocked && t.state != Blocked {
			t.blocked, t.reminded = now, false
			c.note(now, "%s 等你處理 → 響", it.Name)
			out = CueWait
		} else if it.State == Blocked && !t.reminded && now.Sub(t.blocked) >= remindTime {
			t.reminded = true
			if out == CueNone {
				out = CueRemind
			}
		}
		if was && (it.State == Done || it.State == Idle) {
			t.ended = now
			if d := now.Sub(t.began); d < c.MinWork {
				c.note(now, "%s 做完,只花 %.0f 秒,少於 %.0f 秒 → 不出聲", it.Name, d.Seconds(), c.MinWork.Seconds())
			} else {
				c.note(now, "%s 做完,花了 %.0f 秒", it.Name, d.Seconds())
				if c.pending.IsZero() {
					c.pending = now
				}
			}
		}
		t.state = it.State
	}
	for k := range c.seen {
		if !alive[k] {
			delete(c.seen, k)
		}
	}
	if !c.pending.IsZero() && now.Sub(c.pending) >= gather && out == CueNone {
		c.pending = time.Time{}
		if !busy && len(c.batch) >= 2 {
			out = CueAll
		} else if now.Sub(c.last) >= quiet {
			out = CueDone
		} else {
			c.note(now, "離上一次不到 3 秒 → 不重複響")
		}
		if out != CueNone {
			c.last = now
			c.note(now, "→ 響:%s", map[Cue]string{CueDone: "做完一個", CueAll: "全部做完"}[out])
		}
	}
	if !busy && c.pending.IsZero() {
		clear(c.batch)
	}
	return out
}
