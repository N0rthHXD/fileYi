package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	Magic           = "fileyi/1"
	DefaultHTTPPort = 47110
	DefaultUDPPort  = 47111
	DefaultInterval = 3 * time.Second
)

type Peer struct {
	ID       string
	Name     string
	OS       string
	Version  string
	IP       string
	Port     int
	LastSeen time.Time
}

type Config struct {
	ID               string
	Name             string
	OS               string
	Version          string
	HTTPPort         int
	UDPPort          int
	Interval         time.Duration
	DisableBroadcast bool
	OnPeer           func(Peer)
	OnBye            func(id string)
}

type packet struct {
	Magic   string `json:"magic"`
	Type    string `json:"type"`
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	OS      string `json:"os,omitempty"`
	Version string `json:"version,omitempty"`
	Port    int    `json:"port,omitempty"`
}

type Service struct {
	cfg      Config
	mu       sync.RWMutex
	name     string
	conn     *net.UDPConn
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	stopOnce sync.Once
	started  bool
}

func New(cfg Config) *Service {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	return &Service{cfg: cfg, name: cfg.Name}
}

func (s *Service) Start() error {
	if s.cfg.UDPPort <= 0 || s.cfg.UDPPort > 65535 {
		return fmt.Errorf("无效的发现端口: %d", s.cfg.UDPPort)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: s.cfg.UDPPort})
	if err != nil {
		return fmt.Errorf("监听 UDP 端口 %d 失败: %w", s.cfg.UDPPort, err)
	}

	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		_ = conn.Close()
		return errors.New("发现服务已启动")
	}
	s.conn = conn
	s.started = true
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(2)
	go s.readLoop(ctx, conn)
	go s.announceLoop(ctx)

	if !s.cfg.DisableBroadcast {
		s.send("probe")
	}
	return nil
}

func (s *Service) Stop() {
	s.stopOnce.Do(func() {
		s.mu.RLock()
		started := s.started
		conn := s.conn
		cancel := s.cancel
		s.mu.RUnlock()
		if !started || conn == nil {
			return
		}
		if !s.cfg.DisableBroadcast {
			s.send("bye")
		}
		if cancel != nil {
			cancel()
		}
		_ = conn.Close()
		s.mu.Lock()
		s.conn = nil
		s.mu.Unlock()
		s.wg.Wait()
	})
}

func (s *Service) SetName(name string) {
	s.mu.Lock()
	s.name = name
	s.mu.Unlock()
	if !s.cfg.DisableBroadcast {
		s.send("announce")
	}
}

func (s *Service) readLoop(ctx context.Context, conn *net.UDPConn) {
	defer s.wg.Done()
	buf := make([]byte, 4096)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		s.handleDatagram(buf[:n], addr)
	}
}

func (s *Service) handleDatagram(data []byte, addr *net.UDPAddr) {
	var p packet
	if err := json.Unmarshal(data, &p); err != nil || p.Magic != Magic {
		return
	}
	if p.ID == "" || p.ID == s.cfg.ID {
		return
	}
	switch p.Type {
	case "bye":
		if s.cfg.OnBye != nil {
			s.cfg.OnBye(p.ID)
		}
		return
	case "announce", "probe":
	default:
		return
	}
	if p.Port <= 0 || p.Port > 65535 {
		return
	}

	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "fileYi 设备"
	}
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	peer := Peer{
		ID:       p.ID,
		Name:     name,
		OS:       p.OS,
		Version:  p.Version,
		IP:       addr.IP.String(),
		Port:     p.Port,
		LastSeen: time.Now(),
	}
	if s.cfg.OnPeer != nil {
		s.cfg.OnPeer(peer)
	}
	if p.Type == "probe" && !s.cfg.DisableBroadcast {
		s.sendTo("announce", addr)
	}
}

func (s *Service) announceLoop(ctx context.Context) {
	defer s.wg.Done()
	if !s.cfg.DisableBroadcast {
		s.send("announce")
	}
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.cfg.DisableBroadcast {
				s.send("announce")
			}
		}
	}
}

func (s *Service) packet(typ string) packet {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return packet{
		Magic:   Magic,
		Type:    typ,
		ID:      s.cfg.ID,
		Name:    s.name,
		OS:      s.cfg.OS,
		Version: s.cfg.Version,
		Port:    s.cfg.HTTPPort,
	}
}

func (s *Service) sendTo(typ string, addr *net.UDPAddr) {
	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()
	if conn == nil || addr == nil {
		return
	}
	data, err := json.Marshal(s.packet(typ))
	if err != nil {
		return
	}
	_, _ = conn.WriteToUDP(data, addr)
}

func (s *Service) send(typ string) {
	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()
	if conn == nil {
		return
	}
	data, err := json.Marshal(s.packet(typ))
	if err != nil {
		return
	}
	for _, addr := range broadcastAddrs(s.cfg.UDPPort) {
		_, _ = conn.WriteToUDP(data, addr)
	}
}

func broadcastAddrs(port int) []*net.UDPAddr {
	seen := map[string]struct{}{}
	var out []*net.UDPAddr
	add := func(ip net.IP) {
		key := ip.String()
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, &net.UDPAddr{IP: ip, Port: port})
	}

	ifaces, _ := net.Interfaces()
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() {
				continue
			}
			mask := ipnet.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			if len(mask) != 4 {
				continue
			}
			bcast := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				bcast[i] = ip4[i] | ^mask[i]
			}
			add(bcast)
		}
	}
	add(net.IPv4bcast)
	return out
}
