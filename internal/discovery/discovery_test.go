package discovery

import (
	"encoding/json"
	"net"
	"testing"
	"time"
)

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	_ = conn.Close()
	return port
}

func TestServiceReceivesAnnounce(t *testing.T) {
	port := freeUDPPort(t)
	peers := make(chan Peer, 8)
	byes := make(chan string, 4)
	svc := New(Config{
		ID:               "self-device",
		Name:             "Me",
		OS:               "linux",
		Version:          "1.0.0",
		HTTPPort:         47110,
		UDPPort:          port,
		Interval:         50 * time.Millisecond,
		DisableBroadcast: true,
		OnPeer:           func(p Peer) { peers <- p },
		OnBye:            func(id string) { byes <- id },
	})
	if err := svc.Start(); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	t.Cleanup(svc.Stop)

	sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	dest := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}

	send := func(p packet) {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sender.WriteToUDP(raw, dest); err != nil {
			t.Fatal(err)
		}
	}

	send(packet{Magic: Magic, Type: "announce", ID: "peer-1", Name: "Alice", OS: "darwin", Version: "1.0.0", Port: 47120})
	select {
	case peer := <-peers:
		if peer.ID != "peer-1" || peer.Name != "Alice" || peer.OS != "darwin" || peer.Port != 47120 || peer.IP != "127.0.0.1" {
			t.Fatalf("unexpected peer: %+v", peer)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for peer")
	}

	// Invalid packets and self packets must be ignored.
	send(packet{Magic: "other/1", Type: "announce", ID: "bad", Port: 47120})
	send(packet{Magic: Magic, Type: "announce", ID: "self-device", Port: 47120})
	send(packet{Magic: Magic, Type: "announce", ID: "bad-port", Port: 0})
	select {
	case peer := <-peers:
		t.Fatalf("unexpected peer from invalid packet: %+v", peer)
	case <-time.After(120 * time.Millisecond):
	}

	send(packet{Magic: Magic, Type: "probe", ID: "peer-2", Name: "Bob", OS: "windows", Version: "1.0.0", Port: 47121})
	select {
	case peer := <-peers:
		if peer.ID != "peer-2" || peer.Name != "Bob" {
			t.Fatalf("unexpected peer: %+v", peer)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for probe peer")
	}

	send(packet{Magic: Magic, Type: "bye", ID: "peer-1"})
	select {
	case id := <-byes:
		if id != "peer-1" {
			t.Fatalf("unexpected bye id: %s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for bye")
	}

	svc.Stop()
	svc.Stop()
}

func TestBroadcastAddrs(t *testing.T) {
	addrs := broadcastAddrs(47111)
	if len(addrs) == 0 {
		t.Fatal("expected at least the global broadcast address")
	}
	foundGlobal := false
	for _, addr := range addrs {
		if addr.Port != 47111 {
			t.Fatalf("unexpected port: %d", addr.Port)
		}
		if addr.IP.Equal(net.IPv4bcast) {
			foundGlobal = true
		}
	}
	if !foundGlobal {
		t.Fatal("global broadcast address missing")
	}
}

func TestStartRejectsInvalidPort(t *testing.T) {
	svc := New(Config{ID: "x", UDPPort: 0})
	if err := svc.Start(); err == nil {
		t.Fatal("expected error for invalid port")
	}
}
