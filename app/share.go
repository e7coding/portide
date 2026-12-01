package app

import (
	"context"
	"time"

	"portide/core/i18n"
)

// ShareEntry 是共享文件夹里的一项。
type ShareEntry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"` // Unix 毫秒
}

// ShareListing 是共享文件夹里一层的内容。
type ShareListing struct {
	Name      string       `json:"name"` // 共享文件夹的名字
	Path      string       `json:"path"` // 这一层的相对路径（"/" 分隔）；空串是共享文件夹本身
	Entries   []ShareEntry `json:"entries"`
	Truncated bool         `json:"truncated"` // 条目太多，只列出了一部分
}

// FetchResult 是"下载"的结果：对方把它们排进了发送队列，送达后出现在时间线里。
type FetchResult struct {
	Total int64 `json:"total"` // 要发送的总字节数
}

// shareWait 是浏览、下载请求最长等多久（核心自己还有 15 秒的超时）。
const shareWait = 20 * time.Second

// SetShareDir 共享一个文件夹给设备圈里的其他设备（只读）；dir 为空表示停止共享。只有桌面端能共享。
func (s *Service) SetShareDir(dir string) error {
	if !s.cfg.Share {
		return i18n.New("这台设备不能共享文件夹")
	}
	n, err := s.node()
	if err != nil {
		return err
	}
	if err := n.SetShareDir(dir); err != nil {
		return i18n.New("不能共享这个文件夹：%v", err)
	}
	return nil
}

// BrowseShare 列出设备 keyID 共享文件夹里 path 这一层（path 为空是共享文件夹本身）。
func (s *Service) BrowseShare(keyID, path string) (ShareListing, error) {
	n, err := s.node()
	if err != nil {
		return ShareListing{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), shareWait)
	defer cancel()
	l, err := n.BrowseShare(ctx, keyID, path)
	if err != nil {
		return ShareListing{}, uiError(err)
	}
	out := ShareListing{Name: l.Name, Path: path, Truncated: l.Truncated, Entries: make([]ShareEntry, 0, len(l.Entries))}
	for _, e := range l.Entries {
		out.Entries = append(out.Entries, ShareEntry{Name: e.Name, Dir: e.Dir, Size: e.Size, Mtime: e.Mtime.UnixMilli()})
	}
	return out, nil
}

// FetchShare 请设备 keyID 把共享文件夹里的 paths（相对路径，可以是文件夹）发过来。
func (s *Service) FetchShare(keyID string, paths []string) (FetchResult, error) {
	n, err := s.node()
	if err != nil {
		return FetchResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), shareWait)
	defer cancel()
	total, err := n.FetchShare(ctx, keyID, paths)
	if err != nil {
		return FetchResult{}, uiError(err)
	}
	return FetchResult{Total: total}, nil
}
