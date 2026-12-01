package node

// 共享文件夹：电脑把一个文件夹设为共享（只读，默认不共享），设备圈里的其他设备浏览它、挑文件下载。
// 浏览是一问一答（ShareRequest / ShareReply）；下载时共享的一方把挑中的文件当作一次普通发送排进
// 自己的发送队列，报价带上请求方给的令牌（Offer.fetch_token），请求方认出来就直接接收，不按接收方式询问。
// 安全：只有设备圈成员能问（routeStream 已经检查）；路径必须是清理过的相对路径，用 os.Root 打开，
// 出不了共享文件夹（包括经符号链接）；列出时不含隐藏文件和符号链接；没有任何写操作。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/quic-go/quic-go"

	"portide/core/i18n"
	"portide/core/pb"
	"portide/core/store"
	"portide/core/transfer"
	"portide/core/wire"
)

// FeatureShare 是握手里声明"能共享文件夹"的功能名（只有桌面端声明，见 Options.Share）。
const FeatureShare = "share"

const (
	shareTimeout    = 15 * time.Second
	shareMaxEntries = 5000
	shareMaxFetch   = 100
	// fetchKeep 是要下载的东西多久之内到达都直接接收（对方离线时它会在发送队列里等）。
	fetchKeep = 24 * time.Hour
)

// ShareReply.error 的取值。
const (
	shareOff      = "off"
	shareNotFound = "not_found"
	shareInvalid  = "invalid"
	shareError    = "error"
)

var (
	ErrShareOff         = errors.New("node: the device doesn't share a folder")
	ErrShareNotFound    = errors.New("node: no such file or folder in the shared folder")
	ErrShareInvalid     = errors.New("node: invalid shared folder request")
	ErrShareFailed      = errors.New("node: the device couldn't read its shared folder")
	ErrShareUnsupported = errors.New("node: the device can't share folders")
	ErrPeerOffline      = errors.New("node: the device is offline")
)

// ShareEntry 是共享文件夹里的一项。
type ShareEntry struct {
	Name  string
	Dir   bool
	Size  int64
	Mtime time.Time
}

// ShareListing 是共享文件夹里一层的内容。
type ShareListing struct {
	Name      string // 共享文件夹的名字
	Entries   []ShareEntry
	Truncated bool
}

type fetchWant struct {
	peer  string
	until time.Time
}

// ShareDir 返回共享的文件夹；为空表示不共享。
func (n *Node) ShareDir() string {
	v, _, _ := n.store.GetMeta(store.MetaShareDir)
	return v
}

// SetShareDir 共享一个文件夹（只读）；dir 为空表示停止共享。
func (n *Node) SetShareDir(dir string) error {
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return errors.New("node: not a folder")
		}
		dir = abs
	}
	if err := n.store.SetMeta(store.MetaShareDir, dir); err != nil {
		return err
	}
	n.notifyChange(store.ChangeSettings)
	return nil
}

// CanShare 报告设备 keyID 能不能共享文件夹（它在最近一次握手里声明了 "share"）。
func (n *Node) CanShare(keyID string) bool {
	feats, err := n.store.PeerFeatures()
	return err == nil && slices.Contains(feats[keyID], FeatureShare)
}

// BrowseShare 列出设备 peer 共享文件夹里 path 这一层（path 为空是共享文件夹本身）。
func (n *Node) BrowseShare(ctx context.Context, peer, path string) (ShareListing, error) {
	if path != "" {
		c, err := transfer.CleanPath(path)
		if err != nil || c != path {
			return ShareListing{}, ErrShareInvalid
		}
	}
	reply, err := n.askShare(ctx, peer, &pb.ShareRequest{Op: &pb.ShareRequest_List{List: &pb.ShareList{Path: path}}})
	if err != nil {
		return ShareListing{}, err
	}
	out := ShareListing{Name: reply.Name, Truncated: reply.Truncated, Entries: []ShareEntry{}}
	for _, e := range reply.Entries {
		if c, err := transfer.CleanPath(e.Name); err != nil || c != e.Name || strings.Contains(e.Name, "/") {
			continue // 不是一层的合法名字：不显示，也就没法用它拼出别的路径
		}
		out.Entries = append(out.Entries, ShareEntry{Name: e.Name, Dir: e.Dir, Size: int64(e.Size), Mtime: time.UnixMilli(e.Mtime)})
	}
	return out, nil
}

// FetchShare 请设备 peer 把共享文件夹里的 paths 发过来，返回要发送的总字节数。
// 对方把它们排进自己的发送队列，送达后和平常收到的一样出现在历史里。
func (n *Node) FetchShare(ctx context.Context, peer string, paths []string) (int64, error) {
	if len(paths) == 0 || len(paths) > shareMaxFetch {
		return 0, ErrShareInvalid
	}
	for _, p := range paths {
		if c, err := transfer.CleanPath(p); err != nil || c != p {
			return 0, ErrShareInvalid
		}
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return 0, err
	}
	// 先记下令牌：对方可能在回复之前就开始发了。
	n.expectFetch(peer, token)
	reply, err := n.askShare(ctx, peer, &pb.ShareRequest{Op: &pb.ShareRequest_Fetch{Fetch: &pb.ShareFetch{Paths: paths, Token: token}}})
	if err != nil {
		n.dropFetch(token)
		return 0, err
	}
	return int64(reply.Total), nil
}

func (n *Node) expectFetch(peer string, token []byte) {
	n.fetchMu.Lock()
	defer n.fetchMu.Unlock()
	now := time.Now()
	if n.fetches == nil {
		n.fetches = map[string]fetchWant{}
	}
	for k, w := range n.fetches {
		if now.After(w.until) {
			delete(n.fetches, k)
		}
	}
	n.fetches[hex.EncodeToString(token)] = fetchWant{peer: peer, until: now.Add(fetchKeep)}
}

func (n *Node) dropFetch(token []byte) {
	n.fetchMu.Lock()
	defer n.fetchMu.Unlock()
	delete(n.fetches, hex.EncodeToString(token))
}

// fetched 报告报价是不是本机向 peer 要的下载（令牌对、没过期）。
func (n *Node) fetched(peer string, o *pb.Offer) bool {
	if len(o.FetchToken) == 0 {
		return false
	}
	n.fetchMu.Lock()
	defer n.fetchMu.Unlock()
	w, ok := n.fetches[hex.EncodeToString(o.FetchToken)]
	return ok && w.peer == peer && time.Now().Before(w.until)
}

// askShare 在和 peer 的成员连接上发一个 ShareRequest 并等回复。
func (n *Node) askShare(ctx context.Context, peer string, req *pb.ShareRequest) (*pb.ShareReply, error) {
	d := n.daemon
	if d == nil {
		return nil, ErrPeerOffline
	}
	d.mu.Lock()
	mc := d.conns[peer]
	d.mu.Unlock()
	if mc == nil || mc.conn.Context().Err() != nil {
		return nil, ErrPeerOffline
	}
	if !n.CanShare(peer) {
		return nil, ErrShareUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, shareTimeout)
	defer cancel()
	str, err := mc.conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, ErrPeerOffline
	}
	defer str.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = str.SetDeadline(dl)
	}
	if err := wire.Write(str, &pb.Envelope{Msg: &pb.Envelope_ShareRequest{ShareRequest: req}}); err != nil {
		return nil, ErrPeerOffline
	}
	var reply pb.ShareReply
	if err := wire.Read(str, &reply); err != nil {
		return nil, ErrPeerOffline
	}
	switch reply.Error {
	case "":
		return &reply, nil
	case shareOff:
		return nil, ErrShareOff
	case shareNotFound:
		return nil, ErrShareNotFound
	case shareInvalid:
		return nil, ErrShareInvalid
	default:
		return nil, ErrShareFailed
	}
}

// handleShareRequest 回答成员 peer 的浏览或下载请求。
func (n *Node) handleShareRequest(peer streamPeer, str *quic.Stream, req *pb.ShareRequest) {
	defer str.Close()
	_ = str.SetDeadline(time.Now().Add(shareTimeout))
	reply := n.answerShare(peer, req)
	_ = wire.Write(str, reply)
}

func (n *Node) answerShare(peer streamPeer, req *pb.ShareRequest) *pb.ShareReply {
	dir := n.ShareDir()
	if !n.opts.Share || dir == "" {
		return &pb.ShareReply{Error: shareOff}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		n.opts.Logf(i18n.T("打不开共享文件夹：%v"), err)
		return &pb.ShareReply{Error: shareError}
	}
	defer root.Close()
	name := filepath.Base(dir)
	switch op := req.Op.(type) {
	case *pb.ShareRequest_List:
		r := listShare(root, op.List.Path)
		r.Name = name
		return r
	case *pb.ShareRequest_Fetch:
		r := n.fetchShare(root, dir, peer, op.Fetch)
		r.Name = name
		return r
	}
	return &pb.ShareReply{Error: shareInvalid}
}

// shareRel 检查请求里的相对路径，返回 os.Root 用的形式（"." 表示共享文件夹本身）。
func shareRel(p string, allowRoot bool) (string, bool) {
	if p == "" {
		return ".", allowRoot
	}
	c, err := transfer.CleanPath(p)
	if err != nil || c != p {
		return "", false
	}
	return filepath.FromSlash(c), true
}

func listShare(root *os.Root, path string) *pb.ShareReply {
	rel, ok := shareRel(path, true)
	if !ok {
		return &pb.ShareReply{Error: shareInvalid}
	}
	f, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &pb.ShareReply{Error: shareNotFound}
		}
		return &pb.ShareReply{Error: shareInvalid} // 出了共享文件夹（经符号链接）等
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.IsDir() {
		return &pb.ShareReply{Error: shareNotFound}
	}
	list, err := f.ReadDir(-1)
	if err != nil {
		return &pb.ShareReply{Error: shareError}
	}
	reply := &pb.ShareReply{}
	for _, e := range list {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !(e.IsDir() || e.Type().IsRegular()) {
			continue // 隐藏文件、符号链接、设备文件……
		}
		if c, err := transfer.CleanPath(name); err != nil || c != name {
			continue // 别的系统上存不下的名字：列出来也下载不了
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		it := &pb.ShareEntry{Name: name, Dir: e.IsDir(), Mtime: info.ModTime().UnixMilli()}
		if !it.Dir {
			it.Size = uint64(info.Size())
		}
		reply.Entries = append(reply.Entries, it)
	}
	sort.SliceStable(reply.Entries, func(i, j int) bool {
		a, b := reply.Entries[i], reply.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	if len(reply.Entries) > shareMaxEntries {
		reply.Entries, reply.Truncated = reply.Entries[:shareMaxEntries], true
	}
	return reply
}

func (n *Node) fetchShare(root *os.Root, dir string, peer streamPeer, f *pb.ShareFetch) *pb.ShareReply {
	if len(f.Paths) == 0 || len(f.Paths) > shareMaxFetch || len(f.Token) != 16 {
		return &pb.ShareReply{Error: shareInvalid}
	}
	var plan transfer.Plan
	for _, p := range f.Paths {
		rel, ok := shareRel(p, false)
		if !ok {
			return &pb.ShareReply{Error: shareInvalid}
		}
		// root.Lstat 出不了共享文件夹；最后一层是符号链接的也不发。
		fi, err := root.Lstat(rel)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return &pb.ShareReply{Error: shareNotFound}
			}
			return &pb.ShareReply{Error: shareInvalid}
		}
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			return &pb.ShareReply{Error: shareInvalid}
		}
		if err := plan.AddPath(filepath.Join(dir, rel)); err != nil {
			return &pb.ShareReply{Error: shareError}
		}
	}
	id, err := n.queueSend(peer.KeyID, &plan, f.Token)
	if err != nil {
		n.opts.Logf(i18n.T("没能把共享文件夹里的文件发给「%s」：%v"), peer.Name, err)
		return &pb.ShareReply{Error: shareError}
	}
	n.opts.Logf(i18n.T("「%s」从共享文件夹下载 %d 项（任务 %d）"), peer.Name, len(f.Paths), id)
	return &pb.ShareReply{Total: uint64(plan.Total())}
}
