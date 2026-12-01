package main

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// Linux 的文件管理器复制文件时在剪贴板里放 text/uri-list（GNOME 文件另有 x-special/gnome-copied-files）。
// 用 wl-paste（Wayland）或 xclip（X11）读取；都没装时返回空，网页那边仍可以粘贴图片。
func clipboardFiles() []string {
	var tools [][]string
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		tools = append(tools, []string{"wl-paste", "--no-newline", "--type"})
	}
	tools = append(tools, []string{"xclip", "-selection", "clipboard", "-out", "-target"})
	for _, tool := range tools {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		for _, typ := range []string{"text/uri-list", "x-special/gnome-copied-files"} {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			out, err := exec.CommandContext(ctx, tool[0], append(tool[1:], typ)...).Output()
			cancel()
			if err == nil {
				if paths := fileURIs(string(out)); len(paths) > 0 {
					return paths
				}
			}
		}
	}
	return nil
}
