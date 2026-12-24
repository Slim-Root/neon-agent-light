package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type herdrReply struct {
	Result struct {
		Agents []struct {
			PaneID       string `json:"pane_id"`
			WorkspaceID  string `json:"workspace_id"`
			Name         string `json:"name"`
			Agent        string `json:"agent"`
			DisplayAgent string `json:"display_agent"`
			Status       string `json:"agent_status"`
		} `json:"agents"`
		Workspaces []struct {
			ID    string `json:"workspace_id"`
			Label string `json:"label"`
		} `json:"workspaces"`
	} `json:"result"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

var herdrStates = map[string]State{"idle": Idle, "done": Done, "working": Working, "blocked": Blocked}

func parseHerdr(machine string, agents, workspaces []byte) ([]Item, error) {
	var a, w herdrReply
	if err := json.Unmarshal(agents, &a); err != nil {
		return nil, err
	}
	if a.Error != nil {
		return nil, errors.New(a.Error.Message)
	}
	_ = json.Unmarshal(workspaces, &w) // 名稱拿不到時退回顯示 id
	label := map[string]string{}
	for _, x := range w.Result.Workspaces {
		label[x.ID] = x.Label
	}
	count := map[string]int{}
	var out []Item
	for _, x := range a.Result.Agents {
		name := shortName(first(x.Agent, x.DisplayAgent, x.Name, "agent"))
		if count[name]++; count[name] > 1 {
			name = fmt.Sprintf("%s %d", name, count[name])
		}
		st, ok := herdrStates[x.Status]
		if !ok {
			st = Unknown
		}
		detail := first(label[x.WorkspaceID], x.WorkspaceID)
		if machine != "" {
			detail = machine + ":" + detail
		}
		out = append(out, Item{Key: "herdr/" + machine + "/" + x.PaneID, Name: name, Detail: detail, State: st})
	}
	return out, nil
}

// shortName:herdr 的 claude 顯示成 code,跟 Claude 桌面版區分。
func shortName(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.HasPrefix(l, "claude"):
		return "code"
	case strings.HasPrefix(l, "antigravity"), l == "agy":
		return "agy"
	}
	return l
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func findHerdr(configured string) string {
	if configured != "" {
		return configured
	}
	if p, err := exec.LookPath("herdr"); err == nil {
		return p
	}
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Herdr", "bin", "herdr.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

func runHerdr(bin, machine string, args ...string) ([]byte, error) {
	timeout := 5 * time.Second
	if machine != "" {
		args = append([]string{"--machine", machine}, args...)
		timeout = 12 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	hideConsole(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			err = errors.New(msg)
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// pollHerdr 只讀取狀態。連不到時回傳一列「未開啟」,而不是讓燈停在舊狀態。
func pollHerdr(configured, machine string) ([]Item, error) {
	off := []Item{{Key: "herdr/" + machine, Name: "herdr", Detail: machine, State: Off}}
	bin := findHerdr(configured)
	if bin == "" {
		return off, errors.New("找不到 herdr.exe,請在設定檔填 herdr_path")
	}
	a, err := runHerdr(bin, machine, "agent", "list")
	if err != nil {
		return off, err
	}
	w, _ := runHerdr(bin, machine, "workspace", "list")
	items, err := parseHerdr(machine, a, w)
	if err != nil {
		return off, err
	}
	return items, nil
}
