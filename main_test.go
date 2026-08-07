package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// encode 把一个命令数组编码成 RESP 请求字节，方便测试当客户端用。
func encode(name string, args ...string) string {
	all := append([]string{name}, args...)
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(all))
	for _, a := range all {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	return b.String()
}

func TestRESPRoundTrip(t *testing.T) {
	v := value{typ: typeArray, array: []value{
		bulkReply("SET"), bulkReply("k"), bulkReply("v"),
	}}
	// 写到 buffer 再读回来，验证编解码一致
	buf := bufio.NewWriter(&strings.Builder{})
	_ = buf
	// 直接验证 writeValue 输出可被 readValue 还原
	var sb strings.Builder
	w := bufio.NewWriter(&sb)
	if err := writeValue(w, v); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(strings.NewReader(sb.String()))
	got, err := readValue(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.typ != typeArray || len(got.array) != 3 {
		t.Fatalf("解码结果不对: %+v", got)
	}
	if got.array[1].str != "k" || got.array[2].str != "v" {
		t.Errorf("内容不对: %+v", got.array)
	}
}

func TestStoreStrings(t *testing.T) {
	s := newStore()
	s.set("a", "1", 0)
	if v, ok := s.get("a"); !ok || v != "1" {
		t.Errorf("get 失败: %v %v", v, ok)
	}
	if n, err := s.incr("a"); err != nil || n != 2 {
		t.Errorf("incr 失败: %d %v", n, err)
	}
	// 不存在的 key 当成 0 自增，返回 1（和 redis 一致）
	if n, err := s.incr("missing"); err != nil || n != 1 {
		t.Errorf("incr 缺失 key 应当作 0: %d %v", n, err)
	}
	// 存在但非整数才报错
	s.set("word", "hello", 0)
	if _, err := s.incr("word"); err == nil {
		t.Errorf("对存在但非整数字符串 incr 应报错")
	}
}

func TestStoreExpiry(t *testing.T) {
	s := newStore()
	s.set("k", "v", 50*time.Millisecond)
	if _, ok := s.get("k"); !ok {
		t.Fatal("刚设置应当能取到")
	}
	time.Sleep(80 * time.Millisecond)
	if _, ok := s.get("k"); ok {
		t.Errorf("过期后不应再取到")
	}
}

func TestStoreLists(t *testing.T) {
	s := newStore()
	s.rpush("l", []string{"a", "b"})
	s.lpush("l", []string{"x"})
	got := s.lrange("l", 0, -1)
	want := []string{"x", "a", "b"}
	if len(got) != len(want) {
		t.Fatalf("列表内容不对: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 项应为 %q，实际 %q", i, want[i], got[i])
		}
	}
	// 负数下标
	got = s.lrange("l", -1, -1)
	if got[0] != "b" {
		t.Errorf("负数下标应取最后一项 b，实际 %q", got[0])
	}
}

func TestStoreHashes(t *testing.T) {
	s := newStore()
	s.hset("h", "name", "tom")
	if v, ok := s.hget("h", "name"); !ok || v != "tom" {
		t.Errorf("hget 失败: %v %v", v, ok)
	}
	all := s.hgetall("h")
	if all["name"] != "tom" {
		t.Errorf("hgetall 不对: %v", all)
	}
}

func TestStoreDumpLoad(t *testing.T) {
	s := newStore()
	s.set("a", "1", 0)
	s.rpush("l", []string{"x", "y"})
	s.hset("h", "k", "v")
	dump := s.dump()
	s2 := newStore()
	// 直接把 dump 解析回 s2
	if err := loadFromDump(s2, dump); err != nil {
		t.Fatal(err)
	}
	if v, ok := s2.get("a"); !ok || v != "1" {
		t.Errorf("dump/load 后字符串丢失: %v", v)
	}
	if got := s2.lrange("l", 0, -1); len(got) != 2 {
		t.Errorf("dump/load 后列表丢失: %v", got)
	}
	if v, ok := s2.hget("h", "k"); !ok || v != "v" {
		t.Errorf("dump/load 后哈希丢失: %v", v)
	}
}

// loadFromDump 复用 store.load，但 load 读文件，这里直接 unmarshal 测试。
func loadFromDump(s *store, data []byte) error {
	tmp := filepath.Join(os.TempDir(), "d.json")
	if err := writeFileAtomic(tmp, data); err != nil {
		return err
	}
	return s.load(tmp)
}

// TestEndToEndOverTCP 起一个真实监听，用 RESP 协议当客户端连过去跑命令。
func TestEndToEndOverTCP(t *testing.T) {
	s := newStore()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, e := ln.Accept()
			if e != nil {
				return
			}
			go handleConn(conn, s, "")
		}
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)

	send := func(cmd string) value {
		w.WriteString(cmd)
		w.Flush()
		v, e := readValue(r)
		if e != nil {
			t.Fatalf("读回复失败: %v", e)
		}
		return v
	}

	if v := send(encode("PING")); v.typ != typeSimple || v.str != "OK" {
		t.Errorf("PING 应回 +OK，实际 %+v", v)
	}
	send(encode("SET", "foo", "bar"))
	if v := send(encode("GET", "foo")); v.str != "bar" {
		t.Errorf("GET foo 应回 bar，实际 %q", v.str)
	}
	send(encode("RPUSH", "mylist", "1", "2", "3"))
	if v := send(encode("LRANGE", "mylist", "0", "-1")); len(v.array) != 3 {
		t.Errorf("LRANGE 应回 3 个，实际 %d", len(v.array))
	}
	if v := send(encode("DEL", "foo")); v.num != 1 {
		t.Errorf("DEL 应回 1，实际 %d", v.num)
	}
	if v := send(encode("EXISTS", "foo")); v.num != 0 {
		t.Errorf("EXISTS foo 应回 0，实际 %d", v.num)
	}
}
