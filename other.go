//go:build !windows

package main

import "os/exec"

func killTree(c *exec.Cmd)      { _ = c.Process.Kill() }
func shortPath(s string) string { return s }

func hideConsole(*exec.Cmd) {}
func main()                 {}
