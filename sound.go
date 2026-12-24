package main

import (
	"embed"
	"encoding/binary"
)

//go:embed assets/sounds/*.wav
var soundFS embed.FS

var soundPacks = []struct{ id, name string }{
	{"house", "經典 House"}, {"techno", "地下 Techno"}, {"trance", "大廳 Trance"}, {"futurebass", "Future Bass"},
	{"dubstep", "Dubstep"}, {"disco", "Disco Funk"}, {"scratch", "DJ 搓盤"}, {"lounge", "Lounge 酒吧"},
	{"marimba", "泡泡木琴"}, {"8bit", "8-bit"}, {"funny", "搞笑"},
}

func validPack(id string) bool {
	for _, p := range soundPacks {
		if p.id == id {
			return true
		}
	}
	return false
}

const leadMs = 800

// wavFor 取出音效並套用音量(0-100)。
func wavFor(pack string, c Cue, volume int) []byte {
	name := map[Cue]string{CueWait: "wait", CueRemind: "wait", CueDone: "done", CueAll: "all"}[c]
	b, err := soundFS.ReadFile("assets/sounds/" + pack + "-" + name + ".wav")
	if err != nil || len(b) < 44 {
		return nil
	}
	k := float64(volume) / 100
	k *= k // 聽感接近線性
	if c == CueRemind {
		k *= .3
	}
	// 前面墊一小段靜音:音效裝置(尤其藍牙、HDMI)休眠後要時間醒來,不墊會吃掉開頭
	pad := make([]byte, leadMs*64) // 32 kHz、16-bit、單聲道 = 每毫秒 64 位元組
	out := append(append(append([]byte(nil), b[:44]...), pad...), b[44:]...)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	binary.LittleEndian.PutUint32(out[40:], uint32(len(out)-44))
	for i := 44; i+1 < len(out); i += 2 { // render.py 固定輸出 44 位元組檔頭、16-bit
		v := int16(binary.LittleEndian.Uint16(out[i:]))
		binary.LittleEndian.PutUint16(out[i:], uint16(int16(float64(v)*k)))
	}
	return out
}
