package pairing

import (
	"errors"
	"net"
	"testing"
)

const otherCode = "654321"

func drop(t *testing.T, sendCode string, sendExp []byte, recvCode string, recvExp []byte, ready func() error) (string, string, error, error) {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	type out struct {
		name string
		err  error
	}
	ch := make(chan out, 1)
	go func() {
		name, err := ServeDrop(a, sendExp, sendCode, "Mac", ready)
		a.Close()
		ch <- out{name, err}
	}()
	got, jerr := JoinDrop(b, recvExp, recvCode, "Friend phone")
	b.Close()
	s := <-ch
	return s.name, got, s.err, jerr
}

func TestDrop(t *testing.T) {
	friend, sender, serr, jerr := drop(t, testCode, exporterA, testCode, exporterA, nil)
	if serr != nil || jerr != nil || friend != "Friend phone" || sender != "Mac" {
		t.Fatalf("got %q %q %v %v", friend, sender, serr, jerr)
	}
}

func TestDropWrongCode(t *testing.T) {
	_, sender, serr, jerr := drop(t, testCode, exporterA, otherCode, exporterA, nil)
	if !errors.Is(serr, ErrWrongCode) || !errors.Is(jerr, ErrWrongCode) || sender != "" {
		t.Fatalf("got %q %v %v", sender, serr, jerr)
	}
}

// 中间人：两条 TLS 连接的导出值不同，配对码对也连不上。
func TestDropExporterMismatch(t *testing.T) {
	_, _, serr, jerr := drop(t, testCode, exporterA, testCode, exporterB, nil)
	if !errors.Is(serr, ErrWrongCode) || !errors.Is(jerr, ErrWrongCode) {
		t.Fatalf("got %v %v", serr, jerr)
	}
}

func TestDropBusy(t *testing.T) {
	_, sender, serr, jerr := drop(t, testCode, exporterA, testCode, exporterA, func() error { return ErrDropBusy })
	if !errors.Is(serr, ErrDropBusy) || !errors.Is(jerr, ErrDropBusy) || sender != "" {
		t.Fatalf("got %q %v %v", sender, serr, jerr)
	}
}
