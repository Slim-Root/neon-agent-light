package main

import "time"

// State 是所有來源共用的狀態;數字越大越緊急。
type State int

const (
	Off     State = iota // 沒開啟/連不到
	Unknown              // 有在跑但判斷不出來
	Idle
	Done
	Working
	Blocked
)

func (s State) Label() string {
	return [...]string{"未開啟", "不明", "閒置", "完成", "工作中", "等你處理"}[s]
}

// Item 是清單上的一列。
type Item struct {
	Key, Name, Detail string
	State             State
	Since             time.Time
	Quota             float64 // 剩餘百分比
	HasQuota, Stale   bool
	NoHook            bool // 額度讀取還沒接上
}

// overall 決定總燈號:紅 > 黃 > 綠。
func overall(items []Item) State {
	top := Off
	for _, it := range items {
		if it.State > top {
			top = it.State
		}
	}
	return top
}

// merge 用新資料取代舊清單,保留狀態沒變者的起始時間。
func merge(old, cur []Item, now time.Time) (out []Item) {
	prev := map[string]Item{}
	for _, o := range old {
		prev[o.Key] = o
	}
	for _, it := range cur {
		p, seen := prev[it.Key]
		it.Since = now
		if seen && p.State == it.State {
			it.Since = p.Since
		}
		out = append(out, it)
	}
	return out
}

// lampOf:哪一顆大燈亮。1=綠 2=黃 3=紅 0=都不亮。
func lampOf(s State) int {
	switch s {
	case Blocked:
		return 3
	case Working:
		return 2
	case Idle, Done:
		return 1
	}
	return 0
}
