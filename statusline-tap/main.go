// statusline-tap 接在狀態列指令前面:記下額度,再把資料原封交給原本的指令。
// 用法: statusline-tap code|agy [-quiet]。任何錯誤都不影響原本的狀態列。
package main

import (
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/Slim-Root/neon-agent-light/quota"
)

func main() {
	b, _ := io.ReadAll(os.Stdin)
	if len(os.Args) < 3 { // -quiet:後面沒有接別的指令
		if json.Valid(b) {
			b = quota.ASCII(b)
		}
		os.Stdout.Write(b)
		os.Stdout.Close()
	}
	if len(os.Args) < 2 {
		return
	}
	parse := map[string]func([]byte, time.Time) (quota.Usage, error){"code": quota.ParseClaude, "agy": quota.ParseAgy}[os.Args[1]]
	if parse == nil {
		return
	}
	if u, err := parse(b, time.Now()); err == nil {
		_ = quota.Save(quota.Dir(), os.Args[1], u)
	}
}
