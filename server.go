package main

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// dispatch 执行一条命令，返回要回复的 RESP 值。
func dispatch(s *store, name string, args []string) value {
	switch name {
	case "PING":
		if len(args) == 0 {
			return okReply()
		}
		return bulkReply(args[0])
	case "ECHO":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'echo'")
		}
		return bulkReply(args[0])
	case "SET":
		if len(args) < 2 {
			return errReply("wrong number of arguments for 'set'")
		}
		key, val := args[0], args[1]
		ttl := time.Duration(0)
		// 支持 SET k v EX 10 这种写法
		for i := 2; i < len(args); i++ {
			switch strings.ToUpper(args[i]) {
			case "EX":
				if i+1 >= len(args) {
					return errReply("invalid expire time")
				}
				sec, err := strconv.Atoi(args[i+1])
				if err != nil || sec <= 0 {
					return errReply("invalid expire time")
				}
				ttl = time.Duration(sec) * time.Second
				i++
			default:
				return errReply("syntax error")
			}
		}
		s.set(key, val, ttl)
		return okReply()
	case "GET":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'get'")
		}
		v, ok := s.get(args[0])
		if !ok {
			return nilReply()
		}
		return bulkReply(v)
	case "DEL":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'del'")
		}
		return intReply(int64(s.del(args)))
	case "EXISTS":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'exists'")
		}
		if s.exists(args[0]) {
			return intReply(1)
		}
		return intReply(0)
	case "EXPIRE":
		if len(args) < 2 {
			return errReply("wrong number of arguments for 'expire'")
		}
		sec, err := strconv.Atoi(args[1])
		if err != nil || sec <= 0 {
			return errReply("invalid expire time")
		}
		s.muExpire(args[0], time.Duration(sec)*time.Second)
		return intReply(1)
	case "TTL":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'ttl'")
		}
		ttl, _ := s.ttl(args[0])
		return intReply(ttl)
	case "INCR":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'incr'")
		}
		n, err := s.incr(args[0])
		if err != nil {
			return errReply(err.Error())
		}
		return intReply(n)
	case "LPUSH":
		if len(args) < 2 {
			return errReply("wrong number of arguments for 'lpush'")
		}
		return intReply(int64(s.lpush(args[0], args[1:])))
	case "RPUSH":
		if len(args) < 2 {
			return errReply("wrong number of arguments for 'rpush'")
		}
		return intReply(int64(s.rpush(args[0], args[1:])))
	case "LRANGE":
		if len(args) < 3 {
			return errReply("wrong number of arguments for 'lrange'")
		}
		start, err1 := strconv.Atoi(args[1])
		stop, err2 := strconv.Atoi(args[2])
		if err1 != nil || err2 != nil {
			return errReply("value is not an integer or out of range")
		}
		items := s.lrange(args[0], start, stop)
		arr := make([]value, len(items))
		for i, it := range items {
			arr[i] = bulkReply(it)
		}
		return value{typ: typeArray, array: arr}
	case "LLEN":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'llen'")
		}
		return intReply(int64(len(s.lrange(args[0], 0, 1<<30))))
	case "HSET":
		if len(args) < 3 {
			return errReply("wrong number of arguments for 'hset'")
		}
		s.hset(args[0], args[1], args[2])
		return intReply(1)
	case "HGET":
		if len(args) < 2 {
			return errReply("wrong number of arguments for 'hget'")
		}
		v, ok := s.hget(args[0], args[1])
		if !ok {
			return nilReply()
		}
		return bulkReply(v)
	case "HGETALL":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'hgetall'")
		}
		h := s.hgetall(args[0])
		arr := make([]value, 0, len(h)*2)
		for k, v := range h {
			arr = append(arr, bulkReply(k), bulkReply(v))
		}
		return value{typ: typeArray, array: arr}
	case "KEYS":
		if len(args) < 1 {
			return errReply("wrong number of arguments for 'keys'")
		}
		pattern := args[0]
		all := s.keys()
		arr := []value{}
		if pattern == "*" {
			for _, k := range all {
				arr = append(arr, bulkReply(k))
			}
		} else {
			// 只支持最末位的 * 通配
			prefix := strings.TrimSuffix(pattern, "*")
			for _, k := range all {
				if strings.HasPrefix(k, prefix) {
					arr = append(arr, bulkReply(k))
				}
			}
		}
		return value{typ: typeArray, array: arr}
	case "FLUSHALL":
		s.flush()
		return okReply()
	case "SAVE":
		return okReply() // 真正的落盘由调用方在 conn 层处理，这里占位
	case "COMMAND":
		return bulkReply("mini redis-compatible server")
	default:
		return errReply(fmt.Sprintf("unknown command '%s'", strings.ToLower(name)))
	}
}

// muExpire 给已存在的 key 设置过期（store 没导出 expires，这里用锁包一层）。
// 为避免循环依赖，直接复用 store 的锁字段不导出，所以单独实现。
func (s *store) muExpire(key string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.strs[key]; !ok {
		if _, ok := s.lists[key]; !ok {
			if _, ok := s.hashes[key]; !ok {
				return
			}
		}
	}
	if d > 0 {
		s.expires[key] = time.Now().Add(d)
	} else {
		delete(s.expires, key)
	}
}

// handleConn 处理一个客户端连接，循环读取命令直到断开。
func handleConn(conn net.Conn, s *store, dumpPath string) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)
	for {
		v, err := readValue(r)
		if err != nil {
			return
		}
		name, args, err := v.command()
		if err != nil {
			writeValue(w, errReply(err.Error()))
			continue
		}
		reply := dispatch(s, name, args)
		// SAVE 需要把内存落盘到文件
		if name == "SAVE" && dumpPath != "" {
			if werr := saveDump(s, dumpPath); werr != nil {
				reply = errReply("save failed: " + werr.Error())
			}
		}
		if werr := writeValue(w, reply); werr != nil {
			return
		}
	}
}

// saveDump 把当前数据写进持久化文件（原子：先写临时再改名）。
func saveDump(s *store, path string) error {
	tmp := path + ".tmp"
	if err := writeFileAtomic(tmp, s.dump()); err != nil {
		return err
	}
	return renameFile(tmp, path)
}
