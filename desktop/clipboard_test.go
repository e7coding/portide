package main

import (
	"reflect"
	"testing"
)

func TestFileURIs(t *testing.T) {
	list := "copy\n# comment\r\nfile:///home/me/a%20b.txt\r\nfile://localhost/tmp/dir\nfile://other-host/x\nhttps://example.com/y\n\x00"
	got := fileURIs(list)
	want := []string{"/home/me/a b.txt", "/tmp/dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fileURIs = %q, want %q", got, want)
	}
	if fileURIs("hello") != nil {
		t.Fatal("plain text is not a file list")
	}
}
