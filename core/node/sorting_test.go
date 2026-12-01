package node

import (
	"os"
	"path/filepath"
	"testing"

	"portide/core/pb"
	"portide/core/store"
)

func TestSortFolder(t *testing.T) {
	file := func(p string) *pb.Item { return &pb.Item{Kind: pb.ItemKind_ITEM_KIND_FILE, Path: p} }
	text := &pb.Item{Kind: pb.ItemKind_ITEM_KIND_TEXT, Text: "hi"}
	for _, c := range []struct {
		items []*pb.Item
		want  string
	}{
		{[]*pb.Item{file("a.JPG"), file("b.heic")}, "图片"},
		{[]*pb.Item{file("a.mov")}, "视频"},
		{[]*pb.Item{file("a.jpg"), file("b.mp4"), text}, "照片和视频"},
		{[]*pb.Item{file("报告.pdf"), file("表.xlsx")}, "文档"},
		{[]*pb.Item{file("a.zip")}, "压缩包"},
		{[]*pb.Item{file("a.mp3")}, "音频"},
		{[]*pb.Item{file("a.pdf"), file("b.jpg")}, ""},
		{[]*pb.Item{file("a.unknown")}, ""},
		{[]*pb.Item{text}, ""},
		{[]*pb.Item{{Kind: pb.ItemKind_ITEM_KIND_DIR, Path: "相册"}, file("相册/a.jpg")}, ""},
	} {
		if got := sortFolder(&pb.Offer{Items: c.items}); got != c.want {
			t.Errorf("sortFolder(%v) = %q, want %q", c.items, got, c.want)
		}
	}
}

// 按类型整理：打开后收到的照片放进"图片"子文件夹（重名照样改名），历史记的是子文件夹；关掉后照旧放在保存目录下。
func TestReceiveSortedByType(t *testing.T) {
	laptop, desktop := pairOnline(t, nil)
	if desktop.n.SortByType() {
		t.Fatal("sorting must be off by default")
	}
	if err := desktop.n.SetSortByType(true); err != nil {
		t.Fatal(err)
	}
	dir, _ := desktop.n.SaveDir()
	if err := os.MkdirAll(filepath.Join(dir, "图片"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "图片", "a.jpg"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	peer := desktop.n.Identity().KeyID
	id, err := laptop.n.QueueSend(peer, plan(t, "", map[string]string{"a.jpg": "new"}))
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, laptop, id, store.SendDone)
	if got := received(t, desktop, filepath.Join("图片", "a (1).jpg")); got != "new" {
		t.Fatalf("content = %q", got)
	}
	var h []HistoryEntry
	eventually(t, "history written", func() bool { h, _ = desktop.n.History("", 10); return len(h) == 1 })
	if h[0].Body.Dir != filepath.Join(dir, "图片") || len(h[0].Body.Files) != 1 || h[0].Body.Files[0].Path != "a (1).jpg" {
		t.Fatalf("history = %+v", h[0].Body)
	}

	if err := desktop.n.SetSortByType(false); err != nil {
		t.Fatal(err)
	}
	id, err = laptop.n.QueueSend(peer, plan(t, "", map[string]string{"b.jpg": "b"}))
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, laptop, id, store.SendDone)
	if got := received(t, desktop, "b.jpg"); got != "b" {
		t.Fatalf("content = %q", got)
	}
}
