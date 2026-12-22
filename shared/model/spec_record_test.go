package model

import "testing"

// TestProtocol_Transport は、http と tcp は TCP、udp は UDP になることを確かめる。
func TestProtocol_Transport(test *testing.T) {
	for protocol, want := range map[Protocol]string{ProtocolHTTP: "tcp", ProtocolTCP: "tcp", ProtocolUDP: "udp"} {
		if got := protocol.Transport(); got != want {
			test.Errorf("%s は %s のはずが %s でした", protocol, want, got)
		}
	}
}
