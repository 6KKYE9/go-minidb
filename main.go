// go-minidb 是一个用 Go 标准库实现的迷你内存数据库服务器，
// 兼容 Redis 的 RESP 协议，可以用 redis-cli 直接连。支持字符串、列表、哈希、
// 键过期、并发安全读写和简单的文件持久化。
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// netListen 包一层便于以后换实现，目前就是标准库监听。
func netListen(addr string) (net.Listener, error) {
	return net.Listen("tcp", addr)
}

// writeFileAtomic 先写临时文件再 fsync，交给调用方改名，避免写到一半进程挂掉。
func writeFileAtomic(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// renameFile 同目录改名。Windows 上 os.Rename 不覆盖已有文件，先删掉目标。
func renameFile(old, new string) error {
	os.Remove(new)
	return os.Rename(old, new)
}

func main() {
	addr := flag.String("addr", ":6399", "监听地址，默认 :6399")
	dump := flag.String("dump", "", "启动时从这里加载数据，SAVE 时也写回这里")
	purge := flag.Duration("purge", 5*time.Second, "过期键清理间隔")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法: go-minidb [-addr :6399] [-dump 文件] [-purge 5s]")
	}
	flag.Parse()

	s := newStore()
	if *dump != "" {
		if err := s.load(*dump); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "加载持久化文件失败: %v\n", err)
		}
	}

	// 后台定期清理过期键
	if *purge > 0 {
		go func() {
			t := time.NewTicker(*purge)
			defer t.Stop()
			for range t.C {
				s.purgeExpired()
			}
		}()
	}

	ln, err := netListen(*addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "监听失败: %v\n", err)
		os.Exit(1)
	}
	defer ln.Close()
	fmt.Printf("go-minidb 监听 %s\n", *addr)

	// 收到中断信号时把数据落盘再退出
	if *dump != "" {
		go func() {
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
			<-sig
			_ = saveDump(s, *dump)
			os.Exit(0)
		}()
	}

	for {
		conn, err := ln.Accept()
		if err != nil {
			continue
		}
		go handleConn(conn, s, *dump)
	}
}
