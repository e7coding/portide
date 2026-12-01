package main

// Linux：GNOME 文件（Nautilus）的"脚本"菜单和 KDE Dolphin 的服务菜单。都放在当前用户的目录里。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func sendMenuFiles() (script, service string, err error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "nautilus", "scripts", "Portide"), filepath.Join(data, "kio", "servicemenus", "portide-send.desktop"), nil
}

func installSendMenu() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	script, service, err := sendMenuFiles()
	if err != nil {
		return err
	}
	q := "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	body := fmt.Sprintf("#!/bin/sh\n# %s\nexec %s %s \"$@\"\n", sendMenuLabel(), q, sendFlag)
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		return err
	}
	desktop := fmt.Sprintf("[Desktop Entry]\nType=Service\nMimeType=all/all;\nActions=portideSend;\nX-KDE-ServiceTypes=KonqPopupMenu/Plugin\n\n[Desktop Action portideSend]\nName=%s\nIcon=portide\nExec=%s %s %%F\n",
		sendMenuLabel(), strings.ReplaceAll(exe, " ", `\s`), sendFlag)
	if err := os.MkdirAll(filepath.Dir(service), 0o755); err != nil {
		return err
	}
	return os.WriteFile(service, []byte(desktop), 0o755)
}

func removeSendMenu() error {
	script, service, err := sendMenuFiles()
	if err != nil {
		return err
	}
	for _, f := range []string{script, service} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
