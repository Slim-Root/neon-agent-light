package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Slim-Root/neon-agent-light/quota"
)

// 設定檔只改 statusLine 這一項,其他內容與順序原樣保留。

type kv struct {
	key string
	raw json.RawMessage
}

func parseObj(b []byte) ([]kv, error) {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff"))))
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim('{') {
		return nil, errors.New("內容不是 JSON 物件")
	}
	var out []kv
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		out = append(out, kv{k.(string), raw})
	}
	if _, err = d.Token(); err != nil {
		return nil, err
	}
	if d.More() {
		return nil, errors.New("JSON 後面有多餘內容")
	}
	return out, nil
}

func quote(s string) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return bytes.TrimSpace(b.Bytes())
}

func writeObj(o []kv, indent string) []byte {
	var b bytes.Buffer
	b.WriteString("{")
	for i, x := range o {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n%s  %s: %s", indent, quote(x.key), x.raw)
	}
	fmt.Fprintf(&b, "\n%s}", indent)
	return b.Bytes()
}

func find(o []kv, k string) int {
	for i, x := range o {
		if x.key == k {
			return i
		}
	}
	return -1
}

var (
	quoted = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	tapRe  = regexp.MustCompile(`^\S*statusline-tap\.exe (code|agy)( -quiet| \| )`)
)

// pipeable:指令串裡若有 ; && || 或換行,接管線會改變意思,寧可不動。
func pipeable(cmd string) bool {
	s := strings.TrimPrefix(strings.TrimSpace(quoted.ReplaceAllString(cmd, "Q")), "&")
	return s != "" && !strings.ContainsAny(s, ";\n&") && !strings.Contains(s, "||")
}

var errNoStatusLine = errors.New("設定檔裡的 statusLine 沒有 command,看不懂這個設定,所以沒有修改任何東西。")

// connect 回傳改好的設定檔內容。tap 是 statusline-tap.exe 的路徑。
func connect(b []byte, src, tap string) ([]byte, error) {
	o, err := parseObj(b)
	if err != nil {
		return nil, err
	}
	i := find(o, "statusLine")
	var sl []kv
	cmd := ""
	if i >= 0 {
		if sl, err = parseObj(o[i].raw); err != nil {
			return nil, fmt.Errorf("statusLine: %w", err)
		}
		if j := find(sl, "command"); j >= 0 {
			if err := json.Unmarshal(sl[j].raw, &cmd); err != nil {
				return nil, err
			}
		}
	}
	if tapRe.MatchString(cmd) {
		return b, nil
	}
	if cmd == "" {
		if i >= 0 {
			return nil, errNoStatusLine
		}
		// 沒有自訂狀態列:加一個只記額度、不印任何東西的指令
		sl = []kv{{"type", quote("command")}, {"command", quote(tap + " " + src + " -quiet")}}
		if src == "agy" { // 保留內建那一列
			sl = append(sl, kv{"stack_with_default", json.RawMessage("true")})
		}
		o = append(o, kv{"statusLine", writeObj(sl, "  ")})
		return append(writeObj(o, ""), '\n'), nil
	}
	if !pipeable(cmd) {
		return nil, errors.New("原本的狀態列指令太複雜,自動接上可能會壞掉,所以沒有修改。\n" + cmd)
	}
	sl[find(sl, "command")].raw = quote(tap + " " + src + " | " + cmd)
	o[i].raw = writeObj(sl, "  ")
	return append(writeObj(o, ""), '\n'), nil
}

func disconnect(b []byte) ([]byte, error) {
	o, err := parseObj(b)
	if err != nil {
		return nil, err
	}
	i := find(o, "statusLine")
	if i < 0 {
		return b, nil
	}
	sl, err := parseObj(o[i].raw)
	if err != nil {
		return nil, err
	}
	j := find(sl, "command")
	if j < 0 {
		return b, nil
	}
	var cmd string
	if err := json.Unmarshal(sl[j].raw, &cmd); err != nil {
		return nil, err
	}
	m := tapRe.FindString(cmd)
	if m == "" {
		return b, nil
	}
	if strings.HasSuffix(m, "-quiet") {
		o = append(o[:i], o[i+1:]...)
	} else {
		sl[j].raw = quote(cmd[len(m):])
		o[i].raw = writeObj(sl, "  ")
	}
	return append(writeObj(o, ""), '\n'), nil
}

func hasStatusLine(src string) bool {
	b, err := os.ReadFile(settingsPath(src))
	if err != nil {
		return false
	}
	o, err := parseObj(b)
	return err == nil && find(o, "statusLine") >= 0
}

func settingsPath(src string) string {
	home, _ := os.UserHomeDir()
	if src == "agy" {
		return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	}
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "settings.json")
	}
	return filepath.Join(home, ".claude", "settings.json")
}

func connected(src string) bool {
	b, err := os.ReadFile(settingsPath(src))
	if err != nil {
		return false
	}
	return bytes.Contains(b, []byte("statusline-tap.exe "+src))
}

// toggleHookup 改設定檔前先備份成 settings.json.agentlight-backup。
func toggleHookup(src string) error {
	path := settingsPath(src)
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if _, e := os.Stat(filepath.Dir(path)); e == nil {
			b, err = []byte("{}"), nil
		}
	}
	if err != nil {
		return err
	}
	var out []byte
	if connected(src) {
		out, err = disconnect(b)
	} else {
		var tap string
		if tap, err = installTap(); err != nil {
			return err
		}
		if src == "code" { // Git Bash 會吃掉反斜線
			tap = filepath.ToSlash(tap)
		}
		out, err = connect(b, src, tap)
	}
	if err != nil {
		return err
	}
	if !connected(src) { // 移除時不覆寫,保留接上之前的原始備份
		if err := quota.WriteAtomic(path+".agentlight-backup", b); err != nil {
			return err
		}
	}
	return quota.WriteAtomic(path, out)
}

// installTap 把小程式複製到固定位置,之後搬動 AgentLight 資料夾也不影響。
func installTap() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "statusline-tap.exe"))
	if err != nil {
		return "", errors.New("找不到 statusline-tap.exe,請跟 AgentLight.exe 放在同一個資料夾")
	}
	dst := filepath.Join(quota.Dir(), "statusline-tap.exe")
	if cur, e := os.ReadFile(dst); e != nil || !bytes.Equal(cur, b) {
		if err := quota.WriteAtomic(dst, b); err != nil {
			return "", err
		}
	}
	if dst = shortPath(dst); strings.ContainsAny(dst, " '&()") {
		return "", errors.New("使用者資料夾路徑含有空白或特殊字元,無法安全接上狀態列")
	}
	return dst, nil
}
