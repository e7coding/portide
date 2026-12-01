package main

// Windows：在当前用户的注册表（HKCU\Software\Classes）里给所有文件（*）和文件夹（Directory）
// 加一个右键菜单项。多选时资源管理器每个文件各运行一次，由单实例转给已经在运行的 Portide，再由 sendQueue 合并。
// Windows 11 上它在"显示更多选项"里。

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const sendMenuKey = `PortideSend`

var sendMenuRoots = []string{`Software\Classes\*\shell\`, `Software\Classes\Directory\shell\`}

func installSendMenu() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.Abs(exe)
	for _, root := range sendMenuRoots {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, root+sendMenuKey, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = k.SetStringValue("MUIVerb", sendMenuLabel())
		if err == nil {
			err = k.SetStringValue("Icon", `"`+exe+`",0`)
		}
		if err == nil {
			err = k.SetStringValue("MultiSelectModel", "Player")
		}
		k.Close()
		if err != nil {
			return err
		}
		c, _, err := registry.CreateKey(registry.CURRENT_USER, root+sendMenuKey+`\command`, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = c.SetStringValue("", `"`+exe+`" `+sendFlag+` "%1"`)
		c.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func removeSendMenu() error {
	for _, root := range sendMenuRoots {
		for _, k := range []string{root + sendMenuKey + `\command`, root + sendMenuKey} {
			if err := registry.DeleteKey(registry.CURRENT_USER, k); err != nil && err != registry.ErrNotExist {
				return err
			}
		}
	}
	return nil
}
