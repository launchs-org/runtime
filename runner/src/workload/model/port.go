package model

import (
	"fmt"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// maxPorts は、1つの Spec のポートの最大の数。
const maxPorts = 50

// Protocol は、ポートの protocol(shared/model と同じもの。reconciler と同じ意味で使う)。
type Protocol = sharedmodel.Protocol

const (
	// ProtocolHTTP は、Route で外に出せる TCP のポート。
	ProtocolHTTP = sharedmodel.ProtocolHTTP
	// ProtocolTCP は、同じ Tenant の中だけで使う TCP のポート。
	ProtocolTCP = sharedmodel.ProtocolTCP
	// ProtocolUDP は、同じ Tenant の中だけで使う UDP のポート。
	ProtocolUDP = sharedmodel.ProtocolUDP
)

// PortInput は、API で受け取ったポート。
type PortInput struct {
	Name     string
	Port     int
	Protocol string
}

// Port は、Workload が受け付けるポート。
type Port struct {
	name     Name
	number   int
	protocol Protocol
}

// Name はポートの name を返す。
func (port Port) Name() Name { return port.name }

// Number はポートの番号を返す。
func (port Port) Number() int { return port.number }

// Protocol はポートの protocol を返す。
func (port Port) Protocol() Protocol { return port.protocol }

// newPorts は、ポートの一覧を確かめて作る。name の重複と、同じ番号と L4 のプロトコルの重複は断る
// (Kubernetes の Service が、同じ番号と L4 のプロトコルの組を2つ持てないため)。
func newPorts(list *problemList, prefix string, inputs []PortInput) []Port {
	if len(inputs) > maxPorts {
		list.Add(prefix, fmt.Sprintf("%d 個までにしてください", maxPorts))
		return nil
	}
	ports := make([]Port, 0, len(inputs))
	names := map[Name]bool{}
	bindings := map[string]bool{}
	for index, input := range inputs {
		field := fmt.Sprintf("%s[%d]", prefix, index)
		port, ok := newPort(list, field, input)
		if !ok {
			continue
		}
		binding := fmt.Sprintf("%s/%d", port.protocol.Transport(), port.number)
		switch {
		case names[port.name]:
			list.Add(field+".name", "同じ name のポートがあります")
		case bindings[binding]:
			list.Add(field+".port", "同じ番号と通信の種類(http と tcp は同じ TCP)のポートがあります")
		default:
			names[port.name], bindings[binding] = true, true
			ports = append(ports, port)
		}
	}
	return ports
}

// newPort は、1つのポートを確かめる。不正なら理由を list に足して false を返す。
func newPort(list *problemList, field string, input PortInput) (Port, bool) {
	valid := true
	name, message := Name(input.Name), rule.Name(input.Name)
	if message != "" {
		list.Add(field+".name", message)
		valid = false
	}
	if input.Port < 1 || input.Port > 65535 {
		list.Add(field+".port", "1 以上 65535 以下にしてください")
		valid = false
	}
	protocol := Protocol(input.Protocol)
	if protocol != ProtocolHTTP && protocol != ProtocolTCP && protocol != ProtocolUDP {
		list.Add(field+".protocol", "http、tcp、udp のどれかにしてください")
		valid = false
	}
	return Port{name: name, number: input.Port, protocol: protocol}, valid
}
