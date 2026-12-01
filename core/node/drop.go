package node

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"

	"portide/core/discovery"
	"portide/core/i18n"
	"portide/core/pairing"
	"portide/core/pb"
	"portide/core/store"
	"portide/core/transfer"
	"portide/core/transport"
	"portide/core/wire"
)

// 发给朋友：把文件或文字发给一台不在本设备圈里、但装了 Portide 的设备，一次性的。
// 发送方显示一个配对码（和二维码），对方输入后经局域网连上来，用配对码确认彼此（CPace，见 pairing/drop.go），
// 之后发送方在这条连接上按普通传输发出，对方自动接收进保存位置、记进历史。双方的设备圈都不变，
// 发完连接就关了，不能续传；配对码 10 分钟内有效，输错 3 次作废。

const (
	dropValid   = 10 * time.Minute
	friendKeyPx = "friend:" // 历史里朋友的"设备 ID"前缀：不是真的设备密钥，每次传输一个
)

// Drop 的状态。
const (
	DropWaiting   = "waiting"   // 等对方输入配对码
	DropSending   = "sending"   // 正在发送
	DropDone      = "done"      // 已送达
	DropFailed    = "failed"    // 失败（Error 是原因）
	DropExpired   = "expired"   // 配对码过期了，没人来收
	DropCancelled = "cancelled" // 本机取消了
)

var (
	// ErrDropEmpty 表示没有可发送的内容。
	ErrDropEmpty = errors.New("node: nothing to send")
	// ErrDropNotRunning 表示守护进程没有在运行（"发给朋友"要监听连接）。
	ErrDropNotRunning = errors.New("node: the daemon is not running")
	// ErrNoDropSender 表示局域网里没找到正在"发给朋友"的设备。
	ErrNoDropSender = errors.New("node: no device on the local network is sending with this code")
)

// Drop 是本机当前（或最近一次）"发给朋友"的状态。
type Drop struct {
	ID         int64
	Code       string
	Addrs      []string // 本机的局域网地址（ip:端口），放进二维码，对方不用 mDNS 也能连
	ExpiresAt  time.Time
	Status     string
	Peer       string // 对方的设备名（确认配对码之后才有）
	Summary    string
	BytesDone  int64
	BytesTotal int64
	Error      string
}

type dropSession struct {
	Drop
	plan     *transfer.Plan
	attempts int
	busy     bool // 有连接正在确认配对码
	cancel   context.CancelCauseFunc
	stopAd   context.CancelFunc
	done     atomic.Int64
}

var dropSeq atomic.Int64

// StartDrop 准备把 paths（文件或文件夹）和 texts 发给朋友，返回配对码。之前的"发给朋友"如果还在等或在发，会被取消。
func (n *Node) StartDrop(paths, texts []string) (*Drop, error) {
	d := n.daemon
	if d == nil {
		return nil, ErrDropNotRunning
	}
	d.mu.Lock()
	t, ctx := d.t, d.ctx
	d.mu.Unlock()
	if t == nil || ctx == nil {
		return nil, ErrDropNotRunning
	}
	if n.Name() == "" {
		return nil, ErrNoName
	}
	plan := &transfer.Plan{}
	for _, p := range paths {
		if err := plan.AddPath(p); err != nil {
			return nil, err
		}
	}
	now := time.Now()
	for _, s := range texts {
		if s == "" {
			continue
		}
		if err := plan.AddText(s, now); err != nil {
			return nil, err
		}
	}
	if len(plan.Items) == 0 {
		return nil, ErrDropEmpty
	}
	o, err := plan.Offer(transfer.NewTransferID())
	if err != nil {
		return nil, err
	}
	summary, total := transfer.Describe(o)
	code, err := pairing.NewCode()
	if err != nil {
		return nil, err
	}
	s := &dropSession{plan: plan}
	s.Drop = Drop{
		ID: dropSeq.Add(1), Code: code, Addrs: dropAddrs(t.Addr().Port), ExpiresAt: now.Add(dropValid),
		Status: DropWaiting, Summary: summary, BytesTotal: total,
	}

	n.dropMu.Lock()
	old := n.drop
	n.drop = s
	n.dropMu.Unlock()
	if old != nil {
		n.endDrop(old, DropCancelled, "")
	}
	t.SetDropping(true)
	if !n.opts.DisableMDNS {
		actx, cancel := context.WithDeadline(ctx, s.ExpiresAt)
		n.dropMu.Lock()
		s.stopAd = cancel
		n.dropMu.Unlock()
		port := t.Addr().Port
		d.spawn(func() { _ = n.discoverer().Announce(actx, discovery.DropService, randomInstance(), port) })
	}
	id := s.ID
	time.AfterFunc(dropValid, func() {
		n.dropMu.Lock()
		cur := n.drop
		n.dropMu.Unlock()
		if cur != nil && cur.ID == id {
			n.endDropIf(cur, DropWaiting, DropExpired, "") // 已经开始发了就让它发完
		}
	})
	n.notifyChange(store.ChangeDrop)
	n.opts.Logf(i18n.T("发给朋友：配对码 %s，%d 分钟内有效"), pairing.FormatCode(code), int(dropValid.Minutes()))
	out := s.Drop
	return &out, nil
}

// DropStatus 返回本机当前（或最近一次）"发给朋友"的状态；从来没有时返回 nil。
func (n *Node) DropStatus() *Drop {
	n.dropMu.Lock()
	defer n.dropMu.Unlock()
	if n.drop == nil {
		return nil
	}
	out := n.drop.Drop
	if out.Status == DropSending {
		out.BytesDone = n.drop.done.Load()
	}
	return &out
}

// CancelDrop 取消正在等或正在发的"发给朋友"。
func (n *Node) CancelDrop() {
	n.dropMu.Lock()
	s := n.drop
	n.dropMu.Unlock()
	if s != nil {
		n.endDrop(s, DropCancelled, "")
	}
}

// endDrop 把会话结束为 status（已经结束的不变），关闭"发给朋友"的入口；正在发送的被取消。
func (n *Node) endDrop(s *dropSession, status, msg string) { n.endDropIf(s, "", status, msg) }

// endDropIf 同 endDrop，但 from 非空时只结束处于 from 状态的会话。
func (n *Node) endDropIf(s *dropSession, from, status, msg string) {
	n.dropMu.Lock()
	if (s.Status != DropWaiting && s.Status != DropSending) || (from != "" && s.Status != from) {
		n.dropMu.Unlock()
		return
	}
	s.Status, s.Error = status, msg
	if status == DropDone {
		s.BytesDone = s.BytesTotal
	} else {
		s.BytesDone = s.done.Load()
	}
	cancel, stopAd := s.cancel, s.stopAd
	last := n.drop == s
	n.dropMu.Unlock()
	if stopAd != nil {
		stopAd()
	}
	if cancel != nil && status != DropDone {
		cancel(transfer.ErrUserCancel)
	}
	if last {
		if d := n.daemon; d != nil {
			d.mu.Lock()
			if d.t != nil {
				d.t.SetDropping(false)
			}
			d.mu.Unlock()
		}
	}
	n.notifyChange(store.ChangeDrop)
}

// serveDrop 处理一条"发给朋友"的连接（本机是发送方）。
func (n *Node) serveDrop(ctx context.Context, conn *quic.Conn) {
	defer conn.CloseWithError(0, "")
	n.dropMu.Lock()
	s := n.drop
	if s == nil || s.Status != DropWaiting || s.busy || time.Now().After(s.ExpiresAt) {
		n.dropMu.Unlock()
		return
	}
	s.busy = true
	code := s.Code
	n.dropMu.Unlock()
	defer func() {
		n.dropMu.Lock()
		s.busy = false
		n.dropMu.Unlock()
	}()

	actx, cancel := context.WithTimeout(ctx, pairTimeout)
	str, err := conn.AcceptStream(actx)
	if err != nil {
		cancel()
		return
	}
	if dl, ok := actx.Deadline(); ok {
		_ = str.SetDeadline(dl)
	}
	exp, err := exportKeyingMaterial(conn, pairing.DropExporterLabel, pairing.ExporterLen)
	if err != nil {
		cancel()
		return
	}
	sctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	friend, err := pairing.ServeDrop(str, exp, code, n.Name(), func() error {
		n.dropMu.Lock()
		defer n.dropMu.Unlock()
		if n.drop != s || s.Status != DropWaiting {
			return pairing.ErrDropBusy
		}
		s.Status = DropSending
		s.cancel = stop
		return nil
	})
	_ = str.Close()
	cancel()
	if errors.Is(err, pairing.ErrWrongCode) {
		n.dropMu.Lock()
		s.attempts++
		tooMany := s.attempts >= pairing.MaxAttempts
		n.dropMu.Unlock()
		n.opts.Logf(i18n.T("发给朋友：对方输错了配对码"))
		if tooMany {
			n.endDrop(s, DropFailed, i18n.T("配对码输错太多次，已作废"))
		}
		return
	}
	if err != nil {
		return
	}
	n.dropMu.Lock()
	s.Peer = friend
	stopAd := s.stopAd
	n.dropMu.Unlock()
	if stopAd != nil {
		stopAd() // 已经有人来收了，不再发布
	}
	n.notifyChange(store.ChangeDrop)

	o, err := s.plan.Offer(transfer.NewTransferID())
	if err != nil {
		n.endDrop(s, DropFailed, i18n.Tf("发送失败：%v", err))
		return
	}
	peerKey := n.addFriend(o.TransferId, friend)
	desc := logDescribe(o)
	n.opts.Logf(i18n.T("发给朋友：开始向「%s」发送 %s"), friend, desc)
	stopTick := make(chan struct{})
	go func() {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stopTick:
				return
			case <-tick.C:
				n.notifyChange(store.ChangeDrop)
			}
		}
	}()
	failures, err := transfer.Send(sctx, conn, o, s.plan.Sources, func(delta int64) { s.done.Add(delta) })
	close(stopTick)

	var rej *transfer.RejectedError
	switch {
	case err == nil && len(failures) == 0:
		n.recordSend(peerKey, o, s.plan.Sources, store.MessageDone, "")
		n.endDrop(s, DropDone, "")
		n.opts.Logf(i18n.T("发给朋友：已向「%s」发送 %s"), friend, desc)
	case errors.Is(context.Cause(sctx), transfer.ErrUserCancel) && err != nil:
		n.recordSend(peerKey, o, s.plan.Sources, store.MessageCancelled, "")
		n.endDrop(s, DropCancelled, "")
	case errors.As(err, &rej):
		msg := rejectMessage(rej.Reason)
		n.recordSend(peerKey, o, s.plan.Sources, store.MessageFailed, msg)
		n.endDrop(s, DropFailed, msg)
	case err != nil:
		msg := i18n.T("连接中断")
		if !errors.Is(err, transfer.ErrInterrupted) {
			msg = i18n.Tf("发送失败：%v", err)
		}
		n.recordSend(peerKey, o, s.plan.Sources, store.MessageFailed, msg)
		n.endDrop(s, DropFailed, msg)
	default:
		msg := i18n.Tf("%d 个文件没有送达", len(failures))
		n.recordSend(peerKey, o, s.plan.Sources, store.MessagePartial, msg)
		n.endDrop(s, DropFailed, msg)
	}
}

// ReceiveDrop 用配对码收朋友发来的东西（本机是接收方），返回对方的设备名。确认配对码之后马上返回，
// 传输在后台进行：和平常的接收一样出现在"传输"里，收完记进历史。addrs 为空时在局域网里找。
func (n *Node) ReceiveDrop(ctx context.Context, code string, addrs []string) (string, error) {
	d := n.daemon
	if d == nil {
		return "", ErrDropNotRunning
	}
	d.mu.Lock()
	recv, runCtx := d.recv, d.ctx
	d.mu.Unlock()
	if recv == nil || runCtx == nil {
		return "", ErrDropNotRunning
	}
	if n.Name() == "" {
		return "", ErrNoName
	}
	code, err := pairing.NormalizeCode(code)
	if err != nil {
		return "", err
	}
	if len(addrs) == 0 {
		if n.opts.DisableMDNS {
			return "", ErrNoDropSender
		}
		addrs = n.browseService(ctx, discovery.DropService)
		if len(addrs) == 0 {
			return "", ErrNoDropSender
		}
	}
	t, err := transport.Listen(":0")
	if err != nil {
		return "", err
	}
	var lastErr error = ErrNoDropSender
	for _, addr := range addrs {
		dialCtx, cancelDial := context.WithTimeout(ctx, dialTimeout)
		conn, err := t.DialDrop(dialCtx, addr)
		cancelDial()
		if err != nil {
			lastErr = err
			continue
		}
		sender, err := n.joinDrop(ctx, conn, code)
		if err != nil {
			_ = conn.CloseWithError(0, "")
			if errors.Is(err, pairing.ErrWrongCode) || errors.Is(err, pairing.ErrDropBusy) {
				_ = t.Close()
				return "", err // 换一台也一样，还会消耗对方的尝试次数
			}
			lastErr = err
			continue
		}
		n.opts.Logf(i18n.T("发给朋友：「%s」开始发来"), sender)
		d.spawn(func() {
			defer t.Close()
			n.receiveDropConn(runCtx, conn, sender, recv)
		})
		return sender, nil
	}
	_ = t.Close()
	return "", lastErr
}

func (n *Node) joinDrop(ctx context.Context, conn *quic.Conn, code string) (string, error) {
	jctx, cancel := context.WithTimeout(ctx, pairTimeout)
	defer cancel()
	str, err := conn.OpenStreamSync(jctx)
	if err != nil {
		return "", err
	}
	defer str.Close()
	if dl, ok := jctx.Deadline(); ok {
		_ = str.SetDeadline(dl)
	}
	exp, err := exportKeyingMaterial(conn, pairing.DropExporterLabel, pairing.ExporterLen)
	if err != nil {
		return "", err
	}
	return pairing.JoinDrop(str, exp, code, n.Name())
}

// receiveDropConn 把发送方在这条连接上打开的流交给接收端，直到连接关闭。只接受一份报价。
func (n *Node) receiveDropConn(ctx context.Context, conn *quic.Conn, sender string, recv *transfer.Receiver) {
	defer conn.CloseWithError(0, "")
	var peer string
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		str, err := conn.AcceptStream(ctx)
		if err != nil {
			return
		}
		_ = str.SetReadDeadline(time.Now().Add(dialTimeout))
		var env pb.Envelope
		if err := wire.Read(str, &env); err != nil {
			str.CancelRead(0)
			_ = str.Close()
			continue
		}
		_ = str.SetReadDeadline(time.Time{})
		switch msg := env.Msg.(type) {
		case *pb.Envelope_Offer:
			if peer != "" {
				str.CancelRead(0)
				_ = str.Close()
				continue
			}
			peer = n.addFriend(msg.Offer.TransferId, sender)
			wg.Add(1)
			go func() {
				defer wg.Done()
				recv.HandleOffer(ctx, peer, str, msg.Offer)
			}()
		case *pb.Envelope_FileData:
			if peer == "" {
				str.CancelRead(0)
				_ = str.Close()
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				recv.HandleFileData(peer, str, msg.FileData)
			}()
		default:
			str.CancelRead(0)
			_ = str.Close()
		}
	}
}

// addFriend 记下这次传输里朋友的名字，返回代表它的 key（历史和"传输"里用）。
func (n *Node) addFriend(transferID []byte, name string) string {
	id := transferID
	if len(id) > 8 {
		id = id[len(id)-8:]
	}
	key := friendKeyPx + hex.EncodeToString(id)
	n.dropMu.Lock()
	if n.friends == nil {
		n.friends = map[string]string{}
	}
	n.friends[key] = name
	n.dropMu.Unlock()
	return key
}

// friendName 返回 key 对应的朋友名字。
func (n *Node) friendName(key string) (string, bool) {
	n.dropMu.Lock()
	defer n.dropMu.Unlock()
	name, ok := n.friends[key]
	return name, ok
}

// IsFriend 报告 key 是否代表一次"发给朋友"里的对方（不是设备圈成员）。
func IsFriend(key string) bool {
	return len(key) > len(friendKeyPx) && key[:len(friendKeyPx)] == friendKeyPx
}

// dropAddrs 返回本机局域网 IPv4 地址加上 port，放进二维码。
func dropAddrs(port int) []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !ipn.IP.IsPrivate() {
				continue
			}
			out = append(out, net.JoinHostPort(ipn.IP.String(), strconv.Itoa(port)))
			if len(out) == 4 {
				return out
			}
		}
	}
	return out
}
