package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"fileyi/internal/discovery"
)

type Options struct {
	DataDir          string
	Host             string
	Port             int
	DiscoveryPort    int
	DisableDiscovery bool
	InboxOverride    string
	NameOverride     string
	Warn             func(format string, args ...any)

	peerTTL               time.Duration
	manualRefreshInterval time.Duration
}

type peer struct {
	ID       string
	Name     string
	OS       string
	Version  string
	IP       string
	Port     int
	Address  string
	Manual   bool
	LastSeen time.Time
}

type activeTransfer struct {
	ActiveIncoming
	TempPath        string
	FinalPath       string
	lastSampleAt    time.Time
	lastSampleBytes int64
}

type App struct {
	opts    Options
	selfID  string
	version string

	mu                    sync.RWMutex
	name                  string
	inbox                 string
	manualAddrs           []string
	peers                 map[string]*peer
	active                map[string]*activeTransfer
	reserved              map[string]struct{}
	history               []InboundRecord
	messages              []TextRecord
	lastProgressBroadcast time.Time
	discoverySvc          *discovery.Service

	addresses []string
	urls      []string

	hub         *Hub
	broadcastMu sync.Mutex
	client      *http.Client
	mux         *http.ServeMux
	webFS       fs.FS

	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	done      chan struct{}
	closeOnce sync.Once
	started   bool
}

func New(opts Options) (*App, error) {
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, fmt.Errorf("配置目录不能为空")
	}
	if opts.Port <= 0 || opts.Port > 65535 {
		return nil, fmt.Errorf("无效的服务端口: %d", opts.Port)
	}
	if opts.DiscoveryPort <= 0 {
		opts.DiscoveryPort = discovery.DefaultUDPPort
	}
	if opts.Warn == nil {
		opts.Warn = func(string, ...any) {}
	}
	if opts.peerTTL <= 0 {
		opts.peerTTL = 12 * time.Second
	}
	if opts.manualRefreshInterval <= 0 {
		opts.manualRefreshInterval = 3 * time.Second
	}

	data, err := LoadData(opts.DataDir)
	if err != nil {
		return nil, err
	}
	if data.ID == "" {
		data.ID = randomID(16)
	}
	defaultName := hostnameOrDefault()
	name := data.Name
	if name == "" {
		name = defaultName
	}
	if opts.NameOverride != "" {
		name = opts.NameOverride
	}
	cleanName, err := validateDeviceName(name)
	if err != nil {
		if opts.NameOverride != "" {
			return nil, fmt.Errorf("设备名称无效: %w", err)
		}
		cleanName = defaultName
	}
	inbox := data.Inbox
	if inbox == "" {
		inbox = defaultInbox()
	}
	if opts.InboxOverride != "" {
		inbox = opts.InboxOverride
	}
	inbox, err = prepareInbox(inbox)
	if err != nil {
		return nil, fmt.Errorf("接收文件夹不可用: %w", err)
	}

	manualAddrs := uniqueStrings(data.ManualPeers)

	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   3 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		DisableCompression:    true,
		ForceAttemptHTTP2:     false,
		WriteBufferSize:       256 * 1024,
		ReadBufferSize:        64 * 1024,
		ExpectContinueTimeout: time.Second,
	}

	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		opts:        opts,
		selfID:      data.ID,
		version:     Version,
		name:        cleanName,
		inbox:       inbox,
		manualAddrs: manualAddrs,
		peers:       make(map[string]*peer),
		active:      make(map[string]*activeTransfer),
		reserved:    make(map[string]struct{}),
		history:     append([]InboundRecord(nil), data.History...),
		messages:    append([]TextRecord(nil), data.Messages...),
		hub:         newHub(),
		client:      &http.Client{Transport: transport},
		mux:         http.NewServeMux(),
		ctx:         ctx,
		cancel:      cancel,
		done:        make(chan struct{}),
	}
	if a.history == nil {
		a.history = []InboundRecord{}
	}
	if a.messages == nil {
		a.messages = []TextRecord{}
	}
	if len(a.history) > maxHistory {
		a.history = a.history[:maxHistory]
	}
	if len(a.messages) > maxMessages {
		a.messages = a.messages[:maxMessages]
	}
	a.addresses, a.urls = discoverSelfURLs(opts.Host, opts.Port)
	a.webFS, err = fs.Sub(webContent, "web")
	if err != nil {
		cancel()
		return nil, err
	}
	a.routes()

	a.mu.Lock()
	saveErr := a.saveLocked()
	a.mu.Unlock()
	if saveErr != nil {
		cancel()
		return nil, fmt.Errorf("保存配置失败: %w", saveErr)
	}
	return a, nil
}

func hostnameOrDefault() string {
	host, err := os.Hostname()
	if err != nil {
		return "fileYi 设备"
	}
	host = strings.TrimSpace(host)
	if i := strings.IndexByte(host, '.'); i > 0 {
		host = host[:i]
	}
	if clean, err := validateDeviceName(host); err == nil {
		return clean
	}
	return "fileYi 设备"
}

func discoverSelfURLs(host string, port int) ([]string, []string) {
	var addrs []string
	h := strings.TrimSpace(host)
	if h == "" || h == "0.0.0.0" || h == "::" || h == "[::]" {
		addrs = interfaceIPv4s()
		if preferred := outboundIPv4(); preferred != "" {
			addrs = append([]string{preferred}, addrs...)
		}
		addrs = uniqueStrings(addrs)
		if len(addrs) == 0 {
			addrs = []string{"127.0.0.1"}
		}
	} else if h == "localhost" {
		addrs = []string{"127.0.0.1"}
	} else {
		addrs = []string{h}
	}
	urls := make([]string, 0, len(addrs))
	for _, ip := range addrs {
		urls = append(urls, "http://"+net.JoinHostPort(ip, strconv.Itoa(port)))
	}
	return addrs, urls
}

func interfaceIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
				continue
			}
			out = append(out, ip4.String())
		}
	}
	return out
}

func outboundIPv4() string {
	conn, err := net.Dial("udp4", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil || addr.IP.IsUnspecified() {
		return ""
	}
	return addr.IP.String()
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func (a *App) Start() error {
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		return nil
	}
	a.started = true
	name := a.name
	a.mu.Unlock()

	if !a.opts.DisableDiscovery {
		svc := discovery.New(discovery.Config{
			ID:       a.selfID,
			Name:     name,
			OS:       runtime.GOOS,
			Version:  a.version,
			HTTPPort: a.opts.Port,
			UDPPort:  a.opts.DiscoveryPort,
			OnPeer:   a.onDiscoveredPeer,
			OnBye:    a.onPeerBye,
		})
		if err := svc.Start(); err != nil {
			a.warn("局域网自动发现不可用（%v），可使用“手动添加设备”", err)
		} else {
			a.mu.Lock()
			a.discoverySvc = svc
			a.mu.Unlock()
			a.BroadcastState()
		}
	}

	a.wg.Add(2)
	go a.peerJanitor()
	go a.manualRefreshLoop()
	return nil
}

func (a *App) Close() {
	a.closeOnce.Do(func() {
		close(a.done)
		a.cancel()
		a.mu.RLock()
		svc := a.discoverySvc
		a.mu.RUnlock()
		if svc != nil {
			svc.Stop()
		}
		a.wg.Wait()
		a.client.CloseIdleConnections()
	})
}

func (a *App) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		a.mux.ServeHTTP(w, r)
	})
}

func (a *App) LocalURL() string {
	host := strings.TrimSpace(a.opts.Host)
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(a.opts.Port))
}

func (a *App) PrimaryURL() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if len(a.urls) > 0 {
		return a.urls[0]
	}
	return a.LocalURL()
}

func (a *App) InboxPath() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.inbox
}

func (a *App) Name() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.name
}

func (a *App) State() State {
	return a.snapshot()
}

func (a *App) warn(format string, args ...any) {
	if a.opts.Warn != nil {
		a.opts.Warn(format, args...)
	}
}

func (a *App) saveLocked() error {
	data := PersistedData{
		Version:     1,
		ID:          a.selfID,
		Name:        a.name,
		Inbox:       a.inbox,
		ManualPeers: append([]string(nil), a.manualAddrs...),
		History:     append([]InboundRecord(nil), a.history...),
		Messages:    append([]TextRecord(nil), a.messages...),
	}
	return SaveData(a.opts.DataDir, data)
}

func (a *App) onDiscoveredPeer(p discovery.Peer) {
	ip := p.IP
	port := p.Port
	peer := &peer{
		ID:      p.ID,
		Name:    sanitizeRemoteName(p.Name, "fileYi 设备"),
		OS:      sanitizeShort(p.OS, 20),
		Version: sanitizeShort(p.Version, 20),
		IP:      ip,
		Port:    port,
		Address: net.JoinHostPort(ip, strconv.Itoa(port)),
	}
	if a.upsertPeer(peer, false) {
		a.BroadcastState()
	}
}

func (a *App) onPeerBye(id string) {
	a.mu.Lock()
	_, ok := a.peers[id]
	if ok {
		delete(a.peers, id)
	}
	a.mu.Unlock()
	if ok {
		a.BroadcastState()
	}
}

func (a *App) upsertPeer(p *peer, fromManual bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.ID == "" || p.ID == a.selfID {
		return false
	}
	if fromManual && !containsString(a.manualAddrs, p.Address) {
		return false
	}
	now := time.Now()
	existing, ok := a.peers[p.ID]
	if !ok {
		p.LastSeen = now
		p.Manual = fromManual
		a.peers[p.ID] = p
		return true
	}
	changed := existing.Name != p.Name || existing.OS != p.OS || existing.Version != p.Version
	updateAddr := fromManual || !existing.Manual
	if updateAddr && (existing.IP != p.IP || existing.Port != p.Port || existing.Address != p.Address) {
		existing.IP = p.IP
		existing.Port = p.Port
		existing.Address = p.Address
		changed = true
	}
	if fromManual && !existing.Manual {
		existing.Manual = true
		changed = true
	}
	existing.Name = p.Name
	existing.OS = p.OS
	existing.Version = p.Version
	existing.LastSeen = now
	return changed
}

func (a *App) peerJanitor() {
	defer a.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-a.opts.peerTTL)
			removed := false
			a.mu.Lock()
			for id, p := range a.peers {
				if p.LastSeen.Before(cutoff) {
					delete(a.peers, id)
					removed = true
				}
			}
			a.mu.Unlock()
			if removed {
				a.BroadcastState()
			}
		}
	}
}

func (a *App) manualRefreshLoop() {
	defer a.wg.Done()
	a.refreshManualPeers()
	ticker := time.NewTicker(a.opts.manualRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.refreshManualPeers()
		}
	}
}

func (a *App) refreshManualPeers() {
	a.mu.RLock()
	addrs := append([]string(nil), a.manualAddrs...)
	a.mu.RUnlock()
	if len(addrs) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, addr := range addrs {
		wg.Add(1)
		go func(addr string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(a.ctx, 2*time.Second)
			defer cancel()
			info, err := a.probePeer(ctx, "http://"+addr)
			if err != nil || info.ID == a.selfID {
				return
			}
			host, port := splitHostPort(addr)
			p := &peer{
				ID:      sanitizeToken(info.ID),
				Name:    sanitizeRemoteName(info.Name, "fileYi 设备"),
				OS:      sanitizeShort(info.OS, 20),
				Version: sanitizeShort(info.Version, 20),
				IP:      host,
				Port:    port,
				Address: addr,
			}
			if p.ID == "" {
				return
			}
			if a.upsertPeer(p, true) {
				a.BroadcastState()
			}
		}(addr)
	}
	wg.Wait()
}

func (a *App) snapshot() State {
	a.mu.RLock()
	defer a.mu.RUnlock()

	peers := make([]PeerView, 0, len(a.peers))
	for _, p := range a.peers {
		peers = append(peers, PeerView{
			ID:      p.ID,
			Name:    p.Name,
			OS:      p.OS,
			Version: p.Version,
			IP:      p.IP,
			Port:    p.Port,
			Address: p.Address,
			Manual:  p.Manual,
		})
	}
	sort.Slice(peers, func(i, j int) bool {
		li, lj := strings.ToLower(peers[i].Name), strings.ToLower(peers[j].Name)
		if li != lj {
			return li < lj
		}
		return peers[i].Address < peers[j].Address
	})

	active := make([]ActiveIncoming, 0, len(a.active))
	for _, at := range a.active {
		active = append(active, at.ActiveIncoming)
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].StartedAt.Before(active[j].StartedAt)
	})

	inbox := append([]InboundRecord{}, a.history...)
	messages := append([]TextRecord{}, a.messages...)
	manual := append([]string{}, a.manualAddrs...)
	addresses := append([]string{}, a.addresses...)
	urls := append([]string{}, a.urls...)

	return State{
		Self: SelfView{
			ID:               a.selfID,
			Name:             a.name,
			OS:               runtime.GOOS,
			Version:          a.version,
			Port:             a.opts.Port,
			Addresses:        addresses,
			URLs:             urls,
			Inbox:            a.inbox,
			InboxDisplay:     compactHome(a.inbox),
			DiscoveryPort:    a.opts.DiscoveryPort,
			DiscoveryEnabled: a.discoverySvc != nil,
		},
		Peers:          peers,
		ActiveIncoming: active,
		Inbox:          inbox,
		Messages:       messages,
		ManualPeers:    manual,
		ServerTime:     time.Now(),
	}
}

func (a *App) BroadcastState() {
	a.broadcastMu.Lock()
	defer a.broadcastMu.Unlock()
	data, err := json.Marshal(a.snapshot())
	if err != nil {
		a.warn("序列化状态失败: %v", err)
		return
	}
	a.hub.Publish([]byte("event: state\ndata: " + string(data) + "\n\n"))
}

func (a *App) inboxPath() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.inbox
}
