package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// 生成的快速操作是合法的属性列表，脚本里的路径做了引号处理。
func TestWorkflowFiles(t *testing.T) {
	dir := t.TempDir()
	exe := "/Applications/Port ide's.app/Contents/MacOS/portide-desktop"
	files := map[string]string{
		"Info.plist":     workflowInfo("用 Portide 发送 & <more>"),
		"document.wflow": workflowDocument(workflowScript(exe)),
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("plutil", "-lint", p).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	if got, want := workflowScript(exe), `'/Applications/Port ide'\''s.app/Contents/MacOS/portide-desktop' --send "$@" >/dev/null 2>&1 &`; got != want {
		t.Fatalf("script = %s", got)
	}
}
