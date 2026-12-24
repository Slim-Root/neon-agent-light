package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Slim-Root/neon-agent-light/quota"
)

func findCodex() string {
	if p, err := exec.LookPath("codex"); err == nil {
		return p
	}
	for _, n := range []string{"codex.cmd", "codex.exe"} {
		p := filepath.Join(os.Getenv("APPDATA"), "npm", n)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// readCodex 透過官方 codex app-server 問額度;不讀登入憑證,也不會開始對話。
func readCodex(bin string) (quota.Usage, error) {
	var none quota.Usage
	cmd := exec.Command(bin, "app-server")
	hideConsole(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return none, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return none, err
	}
	if err := cmd.Start(); err != nil {
		return none, err
	}
	timer := time.AfterFunc(25*time.Second, func() { killTree(cmd) })
	defer func() {
		in.Close() // 關閉輸入後 app-server 會自行結束;沒結束就由計時器收掉
		timer.Reset(3 * time.Second)
		_ = cmd.Wait()
		timer.Stop()
	}()
	send := func(s string) { _, _ = in.Write([]byte(s + "\n")) }
	send(`{"method":"initialize","id":0,"params":{"clientInfo":{"name":"agentlight","title":"AgentLight","version":"0.3.0"}}}`)
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		var m struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.ID == nil || m.Method != "" {
			continue
		}
		if m.Error != nil {
			return none, errors.New(m.Error.Message)
		}
		switch *m.ID {
		case 0:
			send(`{"method":"initialized","params":{}}`)
			send(`{"method":"account/rateLimits/read","id":1}`)
		case 1:
			return quota.ParseCodex(m.Result, time.Now())
		}
	}
	return none, errors.New("codex app-server 沒有回應額度")
}
