package main

import (
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"time"
)

// store 是内存数据库的核心，所有读写都加锁保证并发安全。
type store struct {
	mu      sync.RWMutex
	strs    map[string]string
	lists   map[string][]string
	hashes  map[string]map[string]string
	expires map[string]time.Time // key -> 过期时刻，absent 表示永不过期
}

func newStore() *store {
	return &store{
		strs:    map[string]string{},
		lists:   map[string][]string{},
		hashes:  map[string]map[string]string{},
		expires: map[string]time.Time{},
	}
}

// expired 判断 key 是否已过期（内部调用，调用方需持锁）。
func (s *store) expired(key string) bool {
	t, ok := s.expires[key]
	return ok && time.Now().After(t)
}

// purgeExpired 清掉所有已过期的键，由后台 goroutine 周期调用。
func (s *store) purgeExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, t := range s.expires {
		if now.After(t) {
			s.deleteKey(k)
			delete(s.expires, k)
		}
	}
}

// deleteKey 删除一个 key 的全部类型数据（内部调用，需持锁）。
func (s *store) deleteKey(key string) {
	delete(s.strs, key)
	delete(s.lists, key)
	delete(s.hashes, key)
}

// --- 字符串类 ---

func (s *store) set(key, val string, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.strs[key] = val
	if ttl > 0 {
		s.expires[key] = time.Now().Add(ttl)
	} else {
		delete(s.expires, key)
	}
}

func (s *store) get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.expired(key) {
		return "", false
	}
	v, ok := s.strs[key]
	return v, ok
}

func (s *store) incr(key string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expired(key) {
		delete(s.strs, key)
	}
	old, err := strconv.ParseInt(s.strs[key], 10, 64)
	if err != nil {
		// key 不存在当成 0 自增；存在但非整数才报错（和 redis 一致）
		if s.strs[key] != "" {
			return 0, errNotInteger
		}
		old = 0
	}
	old++
	s.strs[key] = strconv.FormatInt(old, 10)
	return old, nil
}

// --- 列表类 ---

func (s *store) lpush(key string, vals []string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expires, key)
	l := s.lists[key]
	// 头部插入，保持顺序
	for i := len(vals) - 1; i >= 0; i-- {
		l = append([]string{vals[i]}, l...)
	}
	s.lists[key] = l
	return len(l)
}

func (s *store) rpush(key string, vals []string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expires, key)
	s.lists[key] = append(s.lists[key], vals...)
	return len(s.lists[key])
}

func (s *store) lrange(key string, start, stop int) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.expired(key) {
		return nil
	}
	l := s.lists[key]
	n := len(l)
	if n == 0 {
		return nil
	}
	if start < 0 {
		start = n + start
	}
	if stop < 0 {
		stop = n + stop
	}
	if start < 0 {
		start = 0
	}
	if stop >= n {
		stop = n - 1
	}
	if start > stop || start >= n {
		return nil
	}
	out := make([]string, 0, stop-start+1)
	for i := start; i <= stop; i++ {
		out = append(out, l[i])
	}
	return out
}

// --- 哈希类 ---

func (s *store) hset(key, field, val string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expires, key)
	h := s.hashes[key]
	if h == nil {
		h = map[string]string{}
		s.hashes[key] = h
	}
	h[field] = val
}

func (s *store) hget(key, field string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.expired(key) {
		return "", false
	}
	h, ok := s.hashes[key]
	if !ok {
		return "", false
	}
	v, ok := h[field]
	return v, ok
}

func (s *store) hgetall(key string) map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.expired(key) {
		return nil
	}
	h, ok := s.hashes[key]
	if !ok {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[k] = v
	}
	return out
}

// --- 通用 ---

func (s *store) del(keys []string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, k := range keys {
		if _, ok := s.strs[k]; ok {
			n++
		} else if _, ok := s.lists[k]; ok {
			n++
		} else if _, ok := s.hashes[k]; ok {
			n++
		}
		s.deleteKey(k)
		delete(s.expires, k)
	}
	return n
}

func (s *store) exists(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.expired(key) {
		return false
	}
	return s.strs[key] != "" || len(s.lists[key]) > 0 || len(s.hashes[key]) > 0
}

func (s *store) ttl(key string) (int64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.expires[key]
	if !ok {
		return -1, false
	}
	if time.Now().After(t) {
		return -2, false // -2 表示已过期（和 redis 一致）
	}
	return int64(time.Until(t).Seconds()), true
}

func (s *store) keys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []string{}
	now := time.Now()
	for k, t := range s.expires {
		if now.After(t) {
			continue
		}
		out = append(out, k)
	}
	for k := range s.strs {
		if _, exp := s.expires[k]; !exp {
			out = append(out, k)
		}
	}
	for k := range s.lists {
		if _, exp := s.expires[k]; !exp {
			out = append(out, k)
		}
	}
	for k := range s.hashes {
		if _, exp := s.expires[k]; !exp {
			out = append(out, k)
		}
	}
	return out
}

func (s *store) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.strs = map[string]string{}
	s.lists = map[string][]string{}
	s.hashes = map[string]map[string]string{}
	s.expires = map[string]time.Time{}
}

// dump 把所有不过期的数据序列化，用于持久化。
func (s *store) dump() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	snap := struct {
		Strs    map[string]string            `json:"strs"`
		Lists   map[string][]string          `json:"lists"`
		Hashes  map[string]map[string]string `json:"hashes"`
		Expires map[string]int64             `json:"expires"` // 剩余秒数
	}{
		Strs:    map[string]string{},
		Lists:   map[string][]string{},
		Hashes:  map[string]map[string]string{},
		Expires: map[string]int64{},
	}
	for k, v := range s.strs {
		if t, ok := s.expires[k]; ok && now.After(t) {
			continue
		}
		snap.Strs[k] = v
	}
	for k, v := range s.lists {
		if t, ok := s.expires[k]; ok && now.After(t) {
			continue
		}
		snap.Lists[k] = v
	}
	for k, v := range s.hashes {
		if t, ok := s.expires[k]; ok && now.After(t) {
			continue
		}
		snap.Hashes[k] = v
	}
	for k, t := range s.expires {
		if now.After(t) {
			continue
		}
		snap.Expires[k] = int64(time.Until(t).Seconds())
	}
	b, _ := json.MarshalIndent(snap, "", "  ")
	return b
}

// load 从持久化文件恢复数据。
func (s *store) load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	snap := struct {
		Strs    map[string]string            `json:"strs"`
		Lists   map[string][]string          `json:"lists"`
		Hashes  map[string]map[string]string `json:"hashes"`
		Expires map[string]int64             `json:"expires"`
	}{}
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.strs = snap.Strs
	if s.strs == nil {
		s.strs = map[string]string{}
	}
	s.lists = snap.Lists
	if s.lists == nil {
		s.lists = map[string][]string{}
	}
	s.hashes = snap.Hashes
	if s.hashes == nil {
		s.hashes = map[string]map[string]string{}
	}
	s.expires = map[string]time.Time{}
	for k, secs := range snap.Expires {
		s.expires[k] = time.Now().Add(time.Duration(secs) * time.Second)
	}
	return nil
}

// errNotInteger 表示对一个非整数字符串做 INCR。
var errNotInteger = &storeError{"value is not an integer or out of range"}

type storeError struct{ msg string }

func (e *storeError) Error() string { return e.msg }
