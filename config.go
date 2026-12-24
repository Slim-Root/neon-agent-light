package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Slim-Root/neon-agent-light/quota"
)

// DesktopApp 描述一個用「畫面按鈕」判斷狀態的桌面程式。
type DesktopApp struct {
	Name    string `json:"name"`
	Process string `json:"process"` // 執行檔名稱的正規表示式,不分大小寫
	Stop    string `json:"stop"`    // 出現符合的按鈕 = 工作中
	Allow   string `json:"allow"`   // allow 與 deny 同時出現 = 等你處理
	Deny    string `json:"deny"`

	process, stop, allow, deny *regexp.Regexp
}

type Config struct {
	HerdrPath    string       `json:"herdr_path"`     // 空白 = 自動尋找
	Machines     []string     `json:"herdr_machines"` // 空字串 = 本機;其他 = herdr machine 名稱
	HerdrSec     int          `json:"herdr_seconds"`
	RemoteSec    int          `json:"herdr_remote_seconds"`
	DesktopSec   int          `json:"desktop_seconds"`
	Mute         bool         `json:"mute"`
	Sound        string       `json:"sound"`             // 音效組
	Volume       int          `json:"volume"`            // 0-100
	MinWork      int          `json:"sound_min_seconds"` // 工作超過幾秒,做完才出聲
	Pinned       bool         `json:"always_expanded"`   // false = 平常只顯示燈,滑鼠移上去才展開
	Opacity      int          `json:"opacity"`           // 平常的不透明度 20-100
	ClickThrough bool         `json:"click_through"`     // 滑鼠穿透,Ctrl+Alt+L 切換
	X            *int         `json:"x,omitempty"`
	Y            *int         `json:"y,omitempty"`
	DesktopApps  []DesktopApp `json:"desktop_apps"`
}

const (
	defStop  = `^(stop|stop (response|responding|generating|streaming|task|claude|gemini|muse)|cancel response|停止|停止(回應|回覆|生成|產生|產生回覆|產生回應|執行|工作)|中斷回應)$`
	defAllow = `^(allow|allow once|always allow|allow for this (chat|session|task)|approve|允許|允許一次|一律允許|核准|同意)\b?.*$`
	defDeny  = `^(deny|don.t allow|reject|decline|拒絕|不允許)\b?.*$`
)

func defaultConfig() Config {
	app := func(n, p string) DesktopApp {
		return DesktopApp{Name: n, Process: p, Stop: defStop, Allow: defAllow, Deny: defDeny}
	}
	return Config{
		Machines: []string{""}, HerdrSec: 2, RemoteSec: 15, DesktopSec: 2, Opacity: 70, Sound: "house", Volume: 50, MinWork: 15,
		DesktopApps: []DesktopApp{
			app("Claude", `^claude\.exe$`),
			app("Gemini", `gemini.*\.exe$`),
			app("Muse", `muse.*\.exe$`),
		},
	}
}

func configPath() string {
	return filepath.Join(quota.Dir(), "config.json")
}

func (c *Config) compile() error {
	for i := range c.DesktopApps {
		a := &c.DesktopApps[i]
		for _, p := range []struct {
			src string
			dst **regexp.Regexp
		}{{a.Process, &a.process}, {a.Stop, &a.stop}, {a.Allow, &a.allow}, {a.Deny, &a.deny}} {
			re, err := regexp.Compile("(?i)" + p.src)
			if err != nil {
				return err
			}
			*p.dst = re
		}
	}
	c.Opacity = min(max(c.Opacity, 20), 100)
	c.MinWork = max(c.MinWork, 0)
	c.Volume = min(max(c.Volume, 0), 100)
	if !validPack(c.Sound) {
		c.Sound = "house"
	}
	if c.HerdrSec < 1 {
		c.HerdrSec = 2
	}
	if c.RemoteSec < 5 {
		c.RemoteSec = 5
	}
	if c.DesktopSec < 1 {
		c.DesktopSec = 2
	}
	return nil
}

// loadConfig 讀設定檔;不存在就建立,壞掉就用預設值並回傳錯誤(不覆寫原檔)。
func loadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		c := defaultConfig()
		_ = c.compile()
		return c, saveConfig(path, c)
	}
	c := defaultConfig()
	if err == nil {
		c.DesktopApps = nil
		err = json.Unmarshal(b, &c)
	}
	if err == nil {
		err = c.compile()
	}
	if err != nil {
		c = defaultConfig()
		_ = c.compile()
	}
	return c, err
}

func saveConfig(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "config-*.tmp")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err = enc.Encode(c)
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
