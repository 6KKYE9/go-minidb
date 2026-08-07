# go-minidb

一个用 **Go 标准库**实现的迷你内存数据库服务器，兼容 Redis 的 **RESP 协议**——也就是说 `redis-cli` 能直接连上来当 Redis 用。

没有用任何第三方库，从 TCP 服务器、RESP 协议编解码、到存储引擎和数据结构全是手写的。

## 特性

- **字符串**：`SET` / `GET` / `DEL` / `EXISTS` / `INCR` / `EXPIRE` / `TTL`，`SET` 支持 `EX` 过期
- **列表**：`LPUSH` / `RPUSH` / `LRANGE`（支持负数下标）/ `LLEN`
- **哈希**：`HSET` / `HGET` / `HGETALL`
- **键管理**：`KEYS`（支持 `*` 和前缀 `*` 通配）/ `FLUSHALL`
- **过期清理**：后台 goroutine 定期扫过期键
- **并发安全**：所有读写都加 `sync.RWMutex`，多连接同时打也不乱
- **持久化**：`SAVE` 把内存数据落盘成 JSON，启动时 `-dump` 加载，收到中断信号也会自动存一次

## 用法

```
# 启动，默认监听 :6399
go run . 

# 指定地址和持久化文件
go run . -addr :6399 -dump data.db
```

然后用 redis-cli 连：

```
redis-cli -p 6399
127.0.0.1:6399> SET name mini
OK
127.0.0.1:6399> GET name
"mini"
127.0.0.1:6399> RPUSH tasks a b c
(integer) 3
127.0.0.1:6399> LRANGE tasks 0 -1
1) "a"
2) "b"
3) "c"
```

没有 redis-cli 也能用 telnet 直接发 RESP 协议测试。

## 支持的命令

| 命令 | 说明 |
|------|------|
| PING [msg] | 心跳，回 PONG/原样回 msg |
| ECHO msg | 原样返回 |
| SET key val [EX sec] | 设值，可带过期秒数 |
| GET key | 取值 |
| DEL key... | 删键，返回删除个数 |
| EXISTS key | 是否存在 |
| INCR key | 整数自增 |
| EXPIRE key sec | 设置过期 |
| TTL key | 剩余秒数（-1 无过期，-2 已过期） |
| LPUSH/RPUSH key val... | 头/尾插入列表 |
| LRANGE key start stop | 取列表区间（支持负下标） |
| LLEN key | 列表长度 |
| HSET/HGET/HGETALL | 哈希操作 |
| KEYS pattern | 列出键（`*` 或 `prefix*`） |
| FLUSHALL | 清空 |
| SAVE | 落盘（需启动时指定 -dump） |

## 实现要点

- RESP 协议在 `resp.go`：批量字符串、数组、整数、简单字符串、错误五种类型全实现
- 存储引擎在 `db.go`：字符串/列表/哈希三套结构，过期用独立 map 记录截止时刻
- 命令分发在 `server.go`：每个客户端连接起一个 goroutine，循环读命令写回复

这是一个教学向但能真跑的迷你 Redis，适合拿来理解"一个数据库服务器是怎么从零搭起来的"。
