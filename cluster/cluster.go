package cluster

import (
	"strings"
	"sync"

	"godis/config"
)

const NumSlots = 16384

// CRC16-XMODEM 查找表
var crc16tab [256]uint16

func init() {
	for i := 0; i < 256; i++ {
		crc := uint16(i) << 8
		for j := 0; j < 8; j++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
		crc16tab[i] = crc
	}
}

func crc16(data []byte) uint16 {
	crc := uint16(0)
	for _, b := range data {
		crc = (crc << 8) ^ crc16tab[byte(crc>>8)^b]
	}
	return crc
}

// SlotForKey 计算 key 所属的 hash slot
func SlotForKey(key string) int {
	if s := strings.IndexByte(key, '{'); s != -1 {
		if e := strings.IndexByte(key[s+1:], '}'); e != -1 && e > 0 {
			key = key[s+1 : s+1+e]
		}
	}
	return int(crc16([]byte(key))) % NumSlots
}

// GetCommandKey 提取命令操作的 key
func GetCommandKey(cmdName string, args []string) string {
	if len(args) < 2 {
		return ""
	}
	switch strings.ToUpper(cmdName) {
	case "GET", "SET", "DEL", "TYPE", "EXISTS", "TTL", "PTTL",
		"EXPIRE", "PEXPIRE", "EXPIREAT", "PERSIST",
		"STRLEN", "GETRANGE", "APPEND", "INCR", "INCRBY",
		"DECR", "DECRBY", "GETSET", "TOUCH",
		"LPUSH", "LPUSHX", "RPUSH", "RPUSHX", "LPOP", "RPOP",
		"LLEN", "LRANGE", "LREM", "LSET", "LINDEX", "LPOS",
		"HSET", "HGET", "HDEL", "HEXISTS", "HGETALL", "HKEYS",
		"HVALS", "HLEN", "HSTRLEN", "HMGET", "HSCAN",
		"SADD", "SREM", "SMEMBERS", "SCARD", "SISMEMBER",
		"SPOP", "SRANDMEMBER", "SSCAN",
		"ZADD", "ZREM", "ZCARD", "ZSCORE", "ZRANK", "ZREVRANK",
		"ZINCRBY", "ZCOUNT", "ZRANGE", "ZREVRANGE", "ZRANGEBYSCORE",
		"ZRANGEBYLEX", "ZPOPMAX", "ZPOPMIN", "ZRANDMEMBER",
		"ZUNIONSTORE", "ZINTERSTORE", "ZDIFFSTORE", "ZRANGESTORE", "ZSCAN",
		"LMOVE", "BLMOVE", "BLPOP", "BRPOP",
		"MGET", "MOVE", "SMOVE", "RENAME", "RENAMENX", "LINSERT",
		"SCAN":
		return args[1]
	}
	return ""
}

// IsMySlot 判断 slot 是否属于当前节点
func IsMySlot(slot int) bool {
	if !config.Global.Cluster.Enabled {
		return true
	}
	return slot >= config.Global.Cluster.SlotsStart &&
		slot <= config.Global.Cluster.SlotsEnd
}

// FindSlotNode 根据 slot 查找目标节点
func FindSlotNode(slot int) (string, int) {
	cfg := config.Global.Cluster
	if slot >= cfg.SlotsStart && slot <= cfg.SlotsEnd {
		return config.Global.Bind, config.Global.Port
	}
	for _, p := range cfg.Peers {
		if slot >= p.SlotsStart && slot <= p.SlotsEnd {
			return p.Host, p.Port
		}
	}
	return config.Global.Bind, config.Global.Port
}

// ——— Slot 迁移状态 ———

type RoutingState struct {
	mu          sync.RWMutex
	importing   map[int]bool
	migrating   map[int]bool
	migratePeer string
}

var routing = &RoutingState{
	importing: make(map[int]bool),
	migrating: make(map[int]bool),
}

func SetSlotImporting(slot int) {
	routing.mu.Lock()
	routing.importing[slot] = true
	routing.mu.Unlock()
}

func IsSlotImporting(slot int) bool {
	routing.mu.RLock()
	defer routing.mu.RUnlock()
	return routing.importing[slot]
}

func SetSlotMigrating(slot int, target string) {
	routing.mu.Lock()
	routing.migrating[slot] = true
	routing.migratePeer = target
	routing.mu.Unlock()
}

func IsSlotMigrating(slot int) (bool, string) {
	routing.mu.RLock()
	defer routing.mu.RUnlock()
	return routing.migrating[slot], routing.migratePeer
}

// RedirectError 构建 MOVED 响应
func RedirectError(slot int, host string, port int) string {
	return "-MOVED " + itoa(slot) + " " + host + ":" + itoa(port) + "\r\n"
}

// ASKError 构建 ASK 重定向
func ASKError(slot int, host string, port int) string {
	return "-ASK " + itoa(slot) + " " + host + ":" + itoa(port) + "\r\n"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		s = "-" + s
	}
	return s
}
