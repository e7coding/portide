package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"portide/core/pairing"
)

// dropFixture：两台互不相识的设备；"我的电脑"发给"朋友手机"。朋友要求每次确认接收，用来检查输了配对码就不再问。
func dropFixture(t *testing.T) (me, friend *testDevice, addr string) {
	t.Helper()
	me, friend = newDevice(t, "我的电脑"), newDevice(t, "朋友手机")
	me.start(t)
	friend.start(t)
	<-me.n.Ready()
	<-friend.n.Ready()
	if err := friend.n.SetReceivePolicy(ReceivePolicy{Mode: PolicyAsk}); err != nil {
		t.Fatal(err)
	}
	return me, friend, me.n.Addr()
}

func TestDropToFriend(t *testing.T) {
	me, friend, addr := dropFixture(t)
	src := filepath.Join(t.TempDir(), "合同.pdf")
	if err := os.WriteFile(src, []byte("contract"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := friend.n.ReceiveDrop(context.Background(), "12345678", []string{addr}); err == nil {
		t.Fatal("received with nothing being sent")
	}
	d, err := me.n.StartDrop([]string{src}, []string{"你好"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != DropWaiting || d.BytesTotal != 8 {
		t.Fatalf("drop = %+v", d)
	}

	// 输错一次：本机还在等。
	wrong := "00000000"
	if wrong == d.Code {
		wrong = "00000001"
	}
	if _, err := friend.n.ReceiveDrop(context.Background(), wrong, []string{addr}); !errors.Is(err, pairing.ErrWrongCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if s := me.n.DropStatus(); s.Status != DropWaiting {
		t.Fatalf("after wrong code: %+v", s)
	}

	sender, err := friend.n.ReceiveDrop(context.Background(), pairing.FormatCode(d.Code), []string{addr})
	if err != nil || sender != "我的电脑" {
		t.Fatalf("ReceiveDrop = %q, %v", sender, err)
	}
	eventually(t, "the drop is delivered", func() bool { return me.n.DropStatus().Status == DropDone })
	if s := me.n.DropStatus(); s.Peer != "朋友手机" || s.BytesDone != 8 {
		t.Fatalf("status = %+v", s)
	}
	dir, _ := friend.n.SaveDir()
	eventually(t, "the file arrives without asking", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "合同.pdf"))
		return string(b) == "contract"
	})
	if e, _ := friend.n.Store().PendingInbox(time.Now()); len(e) != 0 {
		t.Fatalf("asked about a drop: %+v", e)
	}
	eventually(t, "both sides record it in history", func() bool {
		in, _ := friend.n.History("", 10)
		out, _ := me.n.History("", 10)
		return len(in) == 1 && len(out) == 1 && in[0].Body.PeerName == "我的电脑" && out[0].Body.PeerName == "朋友手机" &&
			len(in[0].Body.Texts) == 1 && in[0].Body.Texts[0] == "你好"
	})
	// 两边都没有因此进到对方的设备圈（测试设备本来不在任何圈里）。
	if c, _ := friend.n.snapshot(); c != nil {
		t.Fatal("the friend joined a circle")
	}

	// 一次性的：同一个配对码不能再收一次。
	if _, err := friend.n.ReceiveDrop(context.Background(), d.Code, []string{addr}); err == nil {
		t.Fatal("received the same drop twice")
	}
}

func TestDropWrongCodeLimit(t *testing.T) {
	me, friend, addr := dropFixture(t)
	d, err := me.n.StartDrop(nil, []string{"hi"})
	if err != nil {
		t.Fatal(err)
	}
	wrong := "00000000"
	if wrong == d.Code {
		wrong = "00000001"
	}
	for range pairing.MaxAttempts {
		if _, err := friend.n.ReceiveDrop(context.Background(), wrong, []string{addr}); !errors.Is(err, pairing.ErrWrongCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	eventually(t, "the code is void", func() bool { return me.n.DropStatus().Status == DropFailed })
	if _, err := friend.n.ReceiveDrop(context.Background(), d.Code, []string{addr}); err == nil {
		t.Fatal("received after the code became void")
	}
}

func TestDropCancel(t *testing.T) {
	me, _, _ := dropFixture(t)
	if _, err := me.n.StartDrop(nil, nil); !errors.Is(err, ErrDropEmpty) {
		t.Fatalf("empty: %v", err)
	}
	src := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(src, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := me.n.StartDrop([]string{src}, nil); err != nil {
		t.Fatal(err)
	}
	// iOS 清理发件箱时不能删掉正在等着发给朋友的文件。
	if p, _ := me.n.PendingSourcePaths(); len(p) != 1 || p[0] != src {
		t.Fatalf("pending sources = %v", p)
	}
	me.n.CancelDrop()
	if p, _ := me.n.PendingSourcePaths(); len(p) != 0 {
		t.Fatalf("pending sources after cancel = %v", p)
	}
	if s := me.n.DropStatus(); s.Status != DropCancelled {
		t.Fatalf("status = %+v", s)
	}
}
