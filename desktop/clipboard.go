package main

// 粘贴发送：在访达、资源管理器或文件管理器里复制了文件，回到 Portide 窗口按 Cmd/Ctrl+V 就发送。
// 网页里的粘贴事件拿不到文件在磁盘上的路径（也拿不到文件夹），所以由这里直接读系统剪贴板。

import (
	"net/url"
	"os"
	"strings"
)

// ClipboardFiles 返回系统剪贴板里复制的文件和文件夹的路径；剪贴板里不是文件（文字、截图）时返回空列表。
func (p *Platform) ClipboardFiles() []string {
	paths := []string{}
	for _, path := range clipboardFiles() {
		if _, err := os.Lstat(path); err == nil {
			paths = append(paths, path)
		}
	}
	return paths
}

// fileURIs 从 text/uri-list（或 GNOME 的 x-special/gnome-copied-files）里取出 file:// 链接对应的本机路径。
// 注释行（# 开头）、"copy"/"cut" 这一行和别的协议都跳过。
func fileURIs(list string) []string {
	var paths []string
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r\x00"))
		if !strings.HasPrefix(line, "file://") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Path == "" || (u.Host != "" && u.Host != "localhost") {
			continue
		}
		paths = append(paths, u.Path)
	}
	return paths
}
