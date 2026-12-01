package main

import (
	"log"
	"strings"

	"portide/app"
	"portide/core/i18n"
	"portide/core/node"
)

// linkOpener：收到的消息只是一个网页链接时，按设置（默认关）自动用默认浏览器打开。
// 只认整条消息就是一个 http 或 https 链接的情况；带了文件、多段文字或链接前后还有别的字都不打开。
type linkOpener struct {
	svc   *app.Service
	on    func() bool             // 设置项：收到的网页链接自动在浏览器打开
	open  func(link string) error // 用默认浏览器打开
	limit int                     // 在最近多少条历史里找这条消息
}

// received 由 node.Options.OnEvent 调用，不能阻塞：读历史和打开浏览器放到新的 goroutine 里。
func (l *linkOpener) received(e node.Event) {
	if e.Kind != node.EventReceived || e.Files > 0 || !l.on() {
		return
	}
	go func() {
		items, err := l.svc.Timeline("", l.limit)
		if err != nil {
			return
		}
		for _, it := range items {
			if it.Kind != "message" || it.ID != e.HistoryID {
				continue
			}
			if it.Direction != "in" || it.FileCount > 0 {
				return
			}
			if link := singleLink(it.Texts); link != "" {
				if err := l.open(link); err != nil {
					log.Printf(i18n.T("打开链接失败：%v"), err)
				}
			}
			return
		}
	}()
}

// singleLink 返回整条消息里唯一的网页链接；不是只有一个 http 或 https 链接时返回空串。
func singleLink(texts []string) string {
	if len(texts) != 1 {
		return ""
	}
	t := strings.TrimSpace(texts[0])
	if t == "" || strings.ContainsAny(t, " \t\r\n") || !allowedURL(t) {
		return ""
	}
	return t
}
