package main

import "strings"

// classify 由視窗上的按鈕名稱判斷狀態。
func (a *DesktopApp) classify(buttons []string) State {
	var stop, allow, deny bool
	for _, b := range buttons {
		b = strings.TrimSpace(b)
		stop = stop || a.stop.MatchString(b)
		allow = allow || a.allow.MatchString(b)
		deny = deny || a.deny.MatchString(b)
	}
	switch {
	case allow && deny:
		return Blocked
	case stop:
		return Working
	}
	return Idle
}

// debounce 避免畫面重繪的瞬間按鈕消失,被誤判成完成:離開工作/等待要連續兩次才算。
type debounce struct {
	cur  State
	miss int
	lost int
}

func (d *debounce) next(raw State) State {
	if raw == Idle && (d.cur == Working || d.cur == Blocked) {
		if d.miss++; d.miss < 2 {
			return d.cur
		}
		d.miss = 0
		d.cur = Done
		return d.cur
	}
	if raw == Unknown && (d.cur == Working || d.cur == Blocked) { // 一時讀不到按鈕,最多沿用 5 次
		if d.lost++; d.lost <= 5 {
			return d.cur
		}
	}
	d.lost = 0
	d.miss = 0
	if raw == Idle && d.cur == Done {
		return Done // 維持「完成」,直到下一次開始工作或關閉程式
	}
	d.cur = raw
	return d.cur
}
