package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"fileyi/internal/app"
	"fileyi/internal/discovery"
)

func main() {
	fs := flag.NewFlagSet("fileyi", flag.ExitOnError)
	host := fs.String("host", "0.0.0.0", "监听地址（默认监听所有网卡）")
	port := fs.Int("port", discovery.DefaultHTTPPort, "HTTP 服务端口（TCP）")
	discoveryPort := fs.Int("discovery-port", discovery.DefaultUDPPort, "局域网自动发现端口（UDP）")
	inbox := fs.String("inbox", "", "接收文件夹路径（默认 ~/Downloads/fileYi）")
	name := fs.String("name", "", "设备名称（默认使用主机名）")
	configDir := fs.String("config-dir", "", "配置目录（默认用户配置目录下的 fileyi）")
	noOpen := fs.Bool("no-open", false, "启动后不自动打开浏览器")
	noDiscovery := fs.Bool("no-discovery", false, "关闭局域网自动发现（仅使用手动添加设备）")
	showVersion := fs.Bool("version", false, "显示版本号并退出")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "fileYi %s · 局域网文件快传\n\n用法：\n  fileyi [选项]\n\n选项：\n", app.Version)
		fs.PrintDefaults()
	}
	_ = fs.Parse(os.Args[1:])

	if *showVersion {
		fmt.Printf("fileYi %s\n", app.Version)
		return
	}

	dataDir := *configDir
	if dataDir == "" {
		base, err := os.UserConfigDir()
		if err != nil || base == "" {
			home, _ := os.UserHomeDir()
			base = filepath.Join(home, ".config")
		}
		dataDir = filepath.Join(base, "fileyi")
	}

	listenAddr := net.JoinHostPort(*host, strconv.Itoa(*port))
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fileYi 启动失败：无法监听 %s（%v）\n", listenAddr, err)
		if errors.Is(err, syscall.EADDRINUSE) {
			fmt.Fprintf(os.Stderr, "端口 %d 已被占用，可使用 --port 指定其他端口。\n", *port)
		}
		os.Exit(1)
	}
	actualPort := *port
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}

	a, err := app.New(app.Options{
		DataDir:          dataDir,
		Host:             *host,
		Port:             actualPort,
		DiscoveryPort:    *discoveryPort,
		DisableDiscovery: *noDiscovery,
		InboxOverride:    *inbox,
		NameOverride:     *name,
		Warn: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "提示：%s\n", fmt.Sprintf(format, args...))
		},
	})
	if err != nil {
		_ = listener.Close()
		fmt.Fprintf(os.Stderr, "fileYi 启动失败：%v\n", err)
		os.Exit(1)
	}

	server := &http.Server{
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	if err := a.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "提示：%v\n", err)
	}

	printBanner(a, *discoveryPort)

	localURL := a.LocalURL()
	if !*noOpen {
		if err := openBrowser(localURL); err != nil {
			fmt.Fprintf(os.Stderr, "无法自动打开浏览器，请手动访问 %s\n", localURL)
		}
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-sigCtx.Done():
	case err := <-serveErr:
		if err != nil {
			fmt.Fprintf(os.Stderr, "服务异常退出：%v\n", err)
		}
	}

	a.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
	}
}

func printBanner(a *app.App, discoveryPort int) {
	state := a.State()
	fmt.Printf("fileYi %s 已启动 · %s\n", app.Version, state.Self.Name)
	fmt.Printf("  本机页面    %s\n", a.LocalURL())
	for _, u := range state.Self.URLs {
		if u == a.LocalURL() {
			continue
		}
		fmt.Printf("  局域网地址  %s\n", u)
	}
	fmt.Printf("  接收文件夹  %s\n", state.Self.InboxDisplay)
	if state.Self.DiscoveryEnabled {
		fmt.Printf("  自动发现    已开启（UDP %d）\n", discoveryPort)
	} else {
		fmt.Printf("  自动发现    已关闭（手动添加设备）\n")
	}
	fmt.Println("  按 Ctrl+C 停止")
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
