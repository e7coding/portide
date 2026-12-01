package pairing

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"filippo.io/cpace"

	"portide/core/pb"
	"portide/core/wire"
)

// "发给朋友"：发送方显示一个配对码，对方（不在同一个设备圈）输入后连上来收一次。双方用配对码做 CPace，
// 绑定 TLS 导出值；上下文、导出标签和确认标签都与配对不同，一个配对码不能拿去另一种流程里用。
// 确认之后只交换设备名，不交换设备密钥，也不改动任何一方的设备圈。

const (
	// DropExporterLabel 是"发给朋友"使用的 TLS 导出标签。
	DropExporterLabel = "portide-drop-v1"

	dropAssociatedData = "portide-drop-v1\x00"
	busyMsg            = "busy"
	maxDropName        = 96
)

// ErrDropBusy 表示发送方已经在发给别人了。
var ErrDropBusy = errors.New("pairing: the sender is already sending to someone else")

func dropContext(exporter []byte) *cpace.ContextInfo {
	return cpace.NewContextInfo("portide-drop-receiver", "portide-drop-sender", append([]byte(dropAssociatedData), exporter...))
}

func dropTag(key []byte, role string) ([]byte, error) {
	mk, err := hkdf.Expand(sha256.New, key, "portide-drop-confirm-v1", 32)
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, mk)
	m.Write([]byte(role))
	return m.Sum(nil), nil
}

func cutName(s string) string {
	if len(s) > maxDropName {
		s = s[:maxDropName]
	}
	return s
}

// ServeDrop 是发送方：确认对方知道 code，返回对方的设备名。ready 返回非空时拒绝（例如已经在发给别人），
// 只在对方证明了配对码之后才调用，也只有那时才把本机设备名发出去。
func ServeDrop(rw io.ReadWriter, exporter []byte, code, name string, ready func() error) (string, error) {
	if len(exporter) != ExporterLen {
		return "", fmt.Errorf("pairing: exporter must be %d bytes", ExporterLen)
	}
	var hello pb.PairHello
	if err := wire.ReadMax(rw, &hello, maxPreAuthSize); err != nil {
		return "", fmt.Errorf("pairing: read hello: %w", err)
	}
	msgB, key, err := cpace.Exchange(code, dropContext(exporter), hello.CpaceMsgA)
	if err != nil {
		return "", fmt.Errorf("pairing: cpace: %w", err)
	}
	respTag, err := dropTag(key, roleResponder)
	if err != nil {
		return "", err
	}
	if err := wire.Write(rw, &pb.PairChallenge{CpaceMsgB: msgB, ResponderTag: respTag}); err != nil {
		return "", err
	}
	var confirm pb.DropConfirm
	if err := wire.ReadMax(rw, &confirm, maxPreAuthSize); err != nil {
		return "", ErrWrongCode // 对方校验我们的标签后放弃：配对码不一致
	}
	want, err := dropTag(key, roleInitiator)
	if err != nil {
		return "", err
	}
	if !hmac.Equal(confirm.InitiatorTag, want) {
		_ = wire.Write(rw, &pb.DropReady{Error: wrongCodeMsg})
		return "", ErrWrongCode
	}
	if ready != nil {
		if err := ready(); err != nil {
			_ = wire.Write(rw, &pb.DropReady{Error: busyMsg})
			return "", err
		}
	}
	if err := wire.Write(rw, &pb.DropReady{DeviceName: cutName(name)}); err != nil {
		return "", err
	}
	return cutName(confirm.DeviceName), nil
}

// JoinDrop 是接收方：用 code 连上发送方，返回发送方的设备名。
func JoinDrop(rw io.ReadWriter, exporter []byte, code, name string) (string, error) {
	if len(exporter) != ExporterLen {
		return "", fmt.Errorf("pairing: exporter must be %d bytes", ExporterLen)
	}
	msgA, st, err := cpace.Start(code, dropContext(exporter))
	if err != nil {
		return "", fmt.Errorf("pairing: cpace: %w", err)
	}
	if err := wire.Write(rw, &pb.PairHello{CpaceMsgA: msgA}); err != nil {
		return "", err
	}
	var ch pb.PairChallenge
	if err := wire.ReadMax(rw, &ch, maxPreAuthSize); err != nil {
		return "", fmt.Errorf("pairing: read challenge: %w", err)
	}
	key, err := st.Finish(ch.CpaceMsgB)
	if err != nil {
		return "", fmt.Errorf("pairing: cpace: %w", err)
	}
	wantResp, err := dropTag(key, roleResponder)
	if err != nil {
		return "", err
	}
	if !hmac.Equal(ch.ResponderTag, wantResp) {
		return "", ErrWrongCode // 不发出设备名
	}
	tag, err := dropTag(key, roleInitiator)
	if err != nil {
		return "", err
	}
	if err := wire.Write(rw, &pb.DropConfirm{InitiatorTag: tag, DeviceName: cutName(name)}); err != nil {
		return "", err
	}
	var r pb.DropReady
	if err := wire.ReadMax(rw, &r, maxPreAuthSize); err != nil {
		return "", fmt.Errorf("pairing: read ready: %w", err)
	}
	switch r.Error {
	case "":
		return cutName(r.DeviceName), nil
	case wrongCodeMsg:
		return "", ErrWrongCode
	case busyMsg:
		return "", ErrDropBusy
	default:
		return "", fmt.Errorf("pairing: sender refused: %s", r.Error)
	}
}
