package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// shareFixture：台式机共享一个文件夹，笔记本（手机也一样）来浏览、下载。笔记本要求每次确认接收，
// 用来检查要来的下载不会再问。
func shareFixture(t *testing.T) (laptop, desktop *testDevice, shared string) {
	t.Helper()
	laptop, desktop = newDevice(t, "笔记本"), newDevice(t, "台式机")
	desktop.n.opts.Share = true
	desktop.n.features = append(slices.Clone(features), FeatureShare)
	pairDevices(t, laptop, desktop)
	if err := laptop.n.SetReceivePolicy(ReceivePolicy{Mode: PolicyAsk}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "laptop knows the desktop can share", func() bool { return laptop.n.CanShare(desktop.n.Identity().KeyID) })

	shared = filepath.Join(t.TempDir(), "资料")
	write := func(rel, body string) {
		p := filepath.Join(shared, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("b.txt", "bbb")
	write("A 报告.pdf", "pdf")
	write("照片/1.jpg", "jpg")
	write(".hidden", "secret")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(shared, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(shared, "linkdir")); err != nil {
		t.Fatal(err)
	}
	return laptop, desktop, shared
}

func TestShareBrowseAndFetch(t *testing.T) {
	laptop, desktop, shared := shareFixture(t)
	peer := desktop.n.Identity().KeyID
	ctx := context.Background()

	if _, err := laptop.n.BrowseShare(ctx, peer, ""); !errors.Is(err, ErrShareOff) {
		t.Fatalf("not shared yet: %v", err)
	}
	if err := desktop.n.SetShareDir(shared); err != nil {
		t.Fatal(err)
	}
	l, err := laptop.n.BrowseShare(ctx, peer, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range l.Entries {
		names = append(names, e.Name)
	}
	if l.Name != "资料" || !slices.Equal(names, []string{"照片", "A 报告.pdf", "b.txt"}) {
		t.Fatalf("listing = %q %v (folders first; no hidden files or symlinks)", l.Name, names)
	}
	if l.Entries[0].Dir != true || l.Entries[2].Size != 3 {
		t.Fatalf("entries = %+v", l.Entries)
	}
	sub, err := laptop.n.BrowseShare(ctx, peer, "照片")
	if err != nil || len(sub.Entries) != 1 || sub.Entries[0].Name != "1.jpg" {
		t.Fatalf("subfolder = %+v, %v", sub, err)
	}

	for _, bad := range []string{"../x", "/etc", "linkdir", "照片/../../x"} {
		if _, err := laptop.n.BrowseShare(ctx, peer, bad); err == nil {
			t.Errorf("BrowseShare(%q) succeeded", bad)
		}
	}
	if _, err := laptop.n.BrowseShare(ctx, peer, "没有"); !errors.Is(err, ErrShareNotFound) {
		t.Errorf("missing folder: %v", err)
	}
	for _, bad := range [][]string{{"link.txt"}, {"linkdir/outside.txt"}, {"../outside.txt"}, {}} {
		if _, err := laptop.n.FetchShare(ctx, peer, bad); err == nil {
			t.Errorf("FetchShare(%q) succeeded", bad)
		}
	}

	total, err := laptop.n.FetchShare(ctx, peer, []string{"b.txt", "照片"})
	if err != nil || total != 6 {
		t.Fatalf("FetchShare = %d, %v", total, err)
	}
	eventually(t, "fetched files arrive without asking", func() bool {
		dir, _ := laptop.n.SaveDir()
		a, _ := os.ReadFile(filepath.Join(dir, "b.txt"))
		b, _ := os.ReadFile(filepath.Join(dir, "照片", "1.jpg"))
		return string(a) == "bbb" && string(b) == "jpg"
	})
	if e, _ := laptop.n.Store().PendingInbox(time.Now()); len(e) != 0 {
		t.Fatalf("fetched files were asked about: %+v", e)
	}

	// 普通发送照旧按接收方式询问。
	if _, err := desktop.n.QueueSend(laptop.n.Identity().KeyID, plan(t, "", map[string]string{"c.txt": "c"})); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a normal send still asks", func() bool {
		e, _ := laptop.n.Store().PendingInbox(time.Now())
		return len(e) == 1
	})

	if err := desktop.n.SetShareDir(""); err != nil {
		t.Fatal(err)
	}
	if _, err := laptop.n.BrowseShare(ctx, peer, ""); !errors.Is(err, ErrShareOff) {
		t.Fatalf("after stopping: %v", err)
	}
}

// 不共享的设备（手机）不声明 "share"：浏览直接报不支持，不发请求。
func TestShareUnsupported(t *testing.T) {
	laptop, desktop := pairOnline(t, nil)
	if laptop.n.CanShare(desktop.n.Identity().KeyID) {
		t.Fatal("a device without Options.Share must not advertise sharing")
	}
	if _, err := laptop.n.BrowseShare(context.Background(), desktop.n.Identity().KeyID, ""); !errors.Is(err, ErrShareUnsupported) {
		t.Fatalf("BrowseShare = %v", err)
	}
	if _, err := laptop.n.BrowseShare(context.Background(), "FFFF", ""); !errors.Is(err, ErrPeerOffline) {
		t.Fatalf("unknown device: %v", err)
	}
}
