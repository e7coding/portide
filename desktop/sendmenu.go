package main

// "用 Portide 发送"：在访达 / 资源管理器 / 文件管理器的右键菜单里发送选中的文件。
// 菜单项运行 portide-desktop --send <路径…>：Portide 已经在运行时由单实例转给它（OnSecondInstanceLaunch），
// 没在运行就启动它；macOS 上用"打开方式"打开时走 ApplicationOpenedWithFile。收到的路径和拖进窗口一样
// 由界面决定发给哪台设备（store/drop.ts）。菜单项由设置开关安装到当前用户（sendmenu_*.go），默认不装；
// 每次启动时如果开着就重写一遍，程序换了位置（升级、挪到别的文件夹）菜单也跟着走。

import (
	"os"
	"slices"
	"sync"
	"time"

	"portide/core/i18n"
)

// sendFlag 后面跟着要发送的路径。
const sendFlag = "--send"

// sendArgs 从命令行参数里取出 --send 之后、还存在的路径（去重）。
func sendArgs(args []string) []string {
	i := slices.Index(args, sendFlag)
	if i < 0 {
		return nil
	}
	var out []string
	for _, p := range args[i+1:] {
		if p == "" || slices.Contains(out, p) {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// sendQueue 把右键菜单送来的路径合并后交给界面：Windows 上多选时每个文件各启动一次，
// macOS 用"打开方式"时也是一个文件一个事件，等 wait 内没有新的再一起发出去。
// 界面还没准备好（刚启动）时先存着，界面加载后用 Platform.TakeLaunchFiles 取走。
type sendQueue struct {
	wait  time.Duration
	emit  func(paths []string) // 界面准备好之后调用
	mu    sync.Mutex
	paths []string
	ready bool
	timer *time.Timer
}

func (q *sendQueue) add(paths ...string) {
	if len(paths) == 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, p := range paths {
		if !slices.Contains(q.paths, p) {
			q.paths = append(q.paths, p)
		}
	}
	if !q.ready {
		return
	}
	if q.timer != nil {
		q.timer.Stop()
	}
	q.timer = time.AfterFunc(q.wait, q.flush)
}

func (q *sendQueue) flush() {
	q.mu.Lock()
	paths := q.paths
	q.paths = nil
	q.timer = nil
	q.mu.Unlock()
	if len(paths) > 0 {
		q.emit(paths)
	}
}

// take 由界面在加载后调用一次：取走启动时带来的路径，之后的直接发事件。
// 启动时也稍等一下，让同时到达的其他文件（多选）合并进来。
func (q *sendQueue) take() []string {
	time.Sleep(q.wait)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ready = true
	paths := q.paths
	q.paths = nil
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
	return paths
}

// sendMenuLabel 是菜单项的文字（安装时的界面语言）。
func sendMenuLabel() string { return i18n.T("用 Portide 发送") }

// SetContextMenu 安装或移除右键菜单（装没装记在偏好的 contextMenu 里）。
func (p *Platform) SetContextMenu(on bool) error {
	var err error
	if on {
		err = installSendMenu()
	} else {
		err = removeSendMenu()
	}
	if err != nil {
		if on {
			return i18n.New("没能添加右键菜单：%v", err)
		}
		return i18n.New("没能移除右键菜单：%v", err)
	}
	return p.prefs.update(func(d *DesktopPrefs) { d.ContextMenu = on })
}

// TakeLaunchFiles 返回从右键菜单启动 Portide 时带来的文件（界面加载后调用一次）。
func (p *Platform) TakeLaunchFiles() []string {
	if p.sends == nil {
		return nil
	}
	if paths := p.sends.take(); paths != nil {
		return paths
	}
	return []string{}
}

// refreshSendMenu 在启动时调用：开着的话重写菜单，让它指向当前程序的位置。
func refreshSendMenu(prefs *prefsStore, logf func(string, ...any)) {
	if !prefs.load().ContextMenu {
		return
	}
	if err := installSendMenu(); err != nil {
		logf("context menu: %v", err)
	}
}
