package app

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"portide/core/i18n"
	"portide/core/node"
	"portide/core/pairing"
	"portide/core/transfer"
)

// DropInfo 是"发给朋友"的状态：配对码、二维码里的链接和进度。
type DropInfo struct {
	ID         int64  `json:"id"`
	Code       string `json:"code"` // "1234-5678"
	Link       string `json:"link"` // 二维码内容：portide://drop?code=…&addr=…
	QR         string `json:"qr"`   // 二维码图片（data:image/png;base64,…），只在等对方时有
	ExpiresAt  int64  `json:"expiresAt"`
	Status     string `json:"status"` // waiting | sending | done | failed | expired | cancelled
	Peer       string `json:"peer"`   // 对方的设备名（开始发送以后才有）
	Summary    string `json:"summary"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	Error      string `json:"error"`
}

// DropReceived 是 ReceiveDrop 的结果：对方开始发来了，进度在"传输"里，收完出现在"全部设备"的时间线里。
type DropReceived struct {
	Peer string `json:"peer"`
}

// dropScheme 是二维码链接的前缀。手机扫码后用 Portide 打开。
const dropScheme = "portide://drop"

// maxDropAddrs 是链接里最多采用的地址数。
const maxDropAddrs = 4

func dropInfo(d *node.Drop) *DropInfo {
	if d == nil {
		return nil
	}
	info := &DropInfo{
		ID: d.ID, Code: pairing.FormatCode(d.Code), Link: dropLink(d.Code, d.Addrs), ExpiresAt: d.ExpiresAt.UnixMilli(),
		Status: d.Status, Peer: d.Peer, Summary: d.Summary, BytesDone: d.BytesDone, BytesTotal: d.BytesTotal, Error: d.Error,
	}
	if d.Status == node.DropWaiting {
		info.QR = qrDataURL(info.Link)
	}
	return info
}

func dropLink(code string, addrs []string) string {
	q := url.Values{"code": {code}}
	if len(addrs) > 0 {
		q.Set("addr", strings.Join(addrs, ","))
	}
	return dropScheme + "?" + q.Encode()
}

// parseDropInput 接受用户输入的配对码，或者扫码得到的链接；返回配对码和链接里的地址。
func parseDropInput(input string) (string, []string, error) {
	input = strings.TrimSpace(input)
	if !strings.HasPrefix(strings.ToLower(input), dropScheme) {
		code, err := pairing.NormalizeCode(input)
		if err != nil {
			return "", nil, i18n.New("配对码是 8 位数字")
		}
		return code, nil, nil
	}
	u, err := url.Parse(input)
	if err != nil {
		return "", nil, i18n.New("这不是 Portide 的二维码")
	}
	code, err := pairing.NormalizeCode(u.Query().Get("code"))
	if err != nil {
		return "", nil, i18n.New("这不是 Portide 的二维码")
	}
	var addrs []string
	for _, a := range strings.Split(u.Query().Get("addr"), ",") {
		host, port, err := net.SplitHostPort(strings.TrimSpace(a))
		if err != nil || port == "" || net.ParseIP(host) == nil {
			continue // 只接受 IP 地址：链接里的域名不去解析
		}
		addrs = append(addrs, net.JoinHostPort(host, port))
		if len(addrs) == maxDropAddrs {
			break
		}
	}
	return code, addrs, nil
}

// StartDrop 准备把 paths（文件或文件夹）和 texts 发给不在设备圈里的朋友，返回配对码和二维码链接。
// 朋友在自己的 Portide 里输入配对码（或扫码），就会收到；10 分钟内有效，只能收一次。
func (s *Service) StartDrop(paths, texts []string) (*DropInfo, error) {
	n, err := s.node()
	if err != nil {
		return nil, err
	}
	d, err := n.StartDrop(paths, texts)
	if err != nil {
		return nil, dropError(err)
	}
	return dropInfo(d), nil
}

// DropStatus 返回当前（或最近一次）"发给朋友"的状态；没有时返回 nil。
func (s *Service) DropStatus() (*DropInfo, error) {
	n, err := s.node()
	if err != nil {
		return nil, err
	}
	return dropInfo(n.DropStatus()), nil
}

// CancelDrop 取消正在等或正在发的"发给朋友"。
func (s *Service) CancelDrop() error {
	n, err := s.node()
	if err != nil {
		return err
	}
	n.CancelDrop()
	return nil
}

// ReceiveDrop 收朋友发来的东西：input 是对方显示的配对码，或者扫码得到的链接。
func (s *Service) ReceiveDrop(input string) (DropReceived, error) {
	code, addrs, err := parseDropInput(input)
	if err != nil {
		return DropReceived{}, err
	}
	n, err := s.node()
	if err != nil {
		return DropReceived{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	peer, err := n.ReceiveDrop(ctx, code, addrs)
	if err != nil {
		return DropReceived{}, dropError(err)
	}
	return DropReceived{Peer: peer}, nil
}

func dropError(err error) error {
	switch {
	case errors.Is(err, node.ErrDropEmpty):
		return i18n.New("没有可以发送的内容")
	case errors.Is(err, node.ErrDropNotRunning):
		return i18n.New("Portide 还没有启动完成，请稍后再试")
	case errors.Is(err, node.ErrNoDropSender):
		return i18n.New("局域网里没有找到对方：请确认两台设备连着同一个 Wi-Fi，对方的配对码还没过期")
	case errors.Is(err, pairing.ErrDropBusy):
		return i18n.New("对方已经在发给别人了")
	case errors.Is(err, transfer.ErrTooManyItems):
		return i18n.New("一次最多发送 %d 个条目，请分批发送或先打包", transfer.MaxItems)
	}
	if mapped := uiError(err); mapped != err {
		return mapped
	}
	return i18n.New("没能完成：%v", err)
}
