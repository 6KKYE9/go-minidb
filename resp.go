package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// RESP 是 Redis 序列化协议。这里实现客户端/服务端都要用的读写部分。
// 参考 https://redis.io/docs/latest/develop/reference/protocol-spec/

// respType 是各类回复的类型前缀。
type respType byte

const (
	typeSimple  respType = '+'
	typeError   respType = '-'
	typeInteger respType = ':'
	typeBulk    respType = '$'
	typeArray   respType = '*'
)

// value 是解析出来的一个 RESP 值，可能是字符串、整数、数组或错误。
type value struct {
	typ   respType
	str   string // 简单字符串 / 错误 / 批量字符串内容
	num   int64  // 整数
	array []value
	isNil bool // 批量字符串的空和 nil 不同（$0\r\n vs $-1\r\n）
	err   bool
}

// readValue 从 reader 读出一个完整的 RESP 值。
func readValue(r *bufio.Reader) (value, error) {
	b, err := r.ReadByte()
	if err != nil {
		return value{}, err
	}
	switch respType(b) {
	case typeSimple:
		line, err := r.ReadString('\n')
		if err != nil {
			return value{}, err
		}
		return value{typ: typeSimple, str: strings.TrimRight(line, "\r\n")}, nil
	case typeError:
		line, err := r.ReadString('\n')
		if err != nil {
			return value{}, err
		}
		return value{typ: typeError, str: strings.TrimRight(line, "\r\n"), err: true}, nil
	case typeInteger:
		line, err := r.ReadString('\n')
		if err != nil {
			return value{}, err
		}
		n, err := strconv.ParseInt(strings.TrimRight(line, "\r\n"), 10, 64)
		if err != nil {
			return value{}, err
		}
		return value{typ: typeInteger, num: n}, nil
	case typeBulk:
		// 先读长度
		line, err := r.ReadString('\n')
		if err != nil {
			return value{}, err
		}
		length, err := strconv.Atoi(strings.TrimRight(line, "\r\n"))
		if err != nil {
			return value{}, err
		}
		if length < 0 {
			// $-1 表示 nil
			return value{typ: typeBulk, isNil: true}, nil
		}
		buf := make([]byte, length+2) // 内容 + \r\n
		if _, err := io.ReadFull(r, buf); err != nil {
			return value{}, err
		}
		return value{typ: typeBulk, str: string(buf[:length])}, nil
	case typeArray:
		line, err := r.ReadString('\n')
		if err != nil {
			return value{}, err
		}
		count, err := strconv.Atoi(strings.TrimRight(line, "\r\n"))
		if err != nil {
			return value{}, err
		}
		if count < 0 {
			return value{typ: typeArray}, nil
		}
		arr := make([]value, 0, count)
		for i := 0; i < count; i++ {
			v, err := readValue(r)
			if err != nil {
				return value{}, err
			}
			arr = append(arr, v)
		}
		return value{typ: typeArray, array: arr}, nil
	default:
		return value{}, fmt.Errorf("无法识别的 RESP 类型: %c", b)
	}
}

// writeValue 把回复写回 writer。
func writeValue(w *bufio.Writer, v value) error {
	switch v.typ {
	case typeSimple:
		if _, err := fmt.Fprintf(w, "+%s\r\n", v.str); err != nil {
			return err
		}
	case typeError:
		if _, err := fmt.Fprintf(w, "-%s\r\n", v.str); err != nil {
			return err
		}
	case typeInteger:
		if _, err := fmt.Fprintf(w, ":%d\r\n", v.num); err != nil {
			return err
		}
	case typeBulk:
		if v.isNil {
			if _, err := fmt.Fprintf(w, "$-1\r\n"); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "$%d\r\n%s\r\n", len(v.str), v.str); err != nil {
				return err
			}
		}
	case typeArray:
		if _, err := fmt.Fprintf(w, "*%d\r\n", len(v.array)); err != nil {
			return err
		}
		for _, item := range v.array {
			if err := writeValue(w, item); err != nil {
				return err
			}
		}
	}
	return w.Flush()
}

// command 从已解析的数组值里取出命令名和参数。
func (v value) command() (string, []string, error) {
	if v.typ != typeArray || len(v.array) == 0 {
		return "", nil, errors.New("命令必须是一个非空数组")
	}
	if v.array[0].typ != typeBulk && v.array[0].typ != typeSimple {
		return "", nil, errors.New("命令名格式不对")
	}
	name := strings.ToUpper(v.array[0].str)
	args := make([]string, 0, len(v.array)-1)
	for _, a := range v.array[1:] {
		args = append(args, a.str)
	}
	return name, args, nil
}

// okReply / errReply 是常用的两种回复构造器。
func okReply() value            { return value{typ: typeSimple, str: "OK"} }
func nilReply() value           { return value{typ: typeBulk, isNil: true} }
func errReply(msg string) value { return value{typ: typeError, str: msg, err: true} }
func intReply(n int64) value    { return value{typ: typeInteger, num: n} }
func bulkReply(s string) value  { return value{typ: typeBulk, str: s} }
