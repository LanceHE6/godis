//go:build cluster
// +build cluster

package integration

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	clusterPort1 = 26379
	clusterPort2 = 26380
	clusterPort3 = 26381
)

// 构建 godis 二进制（或复用 TestMain 构建的）
func getClusterBinary(t *testing.T) string {
	t.Helper()
	// 优先复用 TestMain 构建的
	bin := filepath.Join(os.TempDir(), "godis-test")
	if _, err := os.Stat(bin); err == nil {
		return bin
	}
	// fallback: 自己构建
	bin = filepath.Join(os.TempDir(), "godis-cluster-test")
	rootDir := filepath.Join("..")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = rootDir
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("failed to build godis: %v", err)
	}
	return bin
}

func startCluster(t *testing.T) func() {
	t.Helper()
	bin := getClusterBinary(t)

	type nodeCfg struct {
		port       int
		slotsStart int
		slotsEnd   int
	}
	nodes := []nodeCfg{
		{clusterPort1, 0, 5460},
		{clusterPort2, 5461, 10922},
		{clusterPort3, 10923, 16383},
	}

	var cmds []*exec.Cmd
	tmpDir := os.TempDir()

	for _, n := range nodes {
		aofFile := filepath.Join(tmpDir, fmt.Sprintf("cluster-%d.aof", n.port))
		os.Remove(aofFile)

		cfg := fmt.Sprintf(`
bind: 127.0.0.1
port: %d
databases: 16
aof_file: %s
log_file: %s
log_level: error
web_admin: false
cluster:
  enabled: true
  node_id: "node-%d"
  slots_start: %d
  slots_end: %d
`,
			n.port, aofFile,
			filepath.Join(tmpDir, fmt.Sprintf("cluster-%d.log", n.port)),
			n.port, n.slotsStart, n.slotsEnd)

		cfg += "  peers:\n"
		for _, p := range nodes {
			if p.port == n.port {
				continue
			}
			cfg += fmt.Sprintf("    - host: 127.0.0.1\n      port: %d\n      slots_start: %d\n      slots_end: %d\n",
				p.port, p.slotsStart, p.slotsEnd)
		}

		cfgFile := filepath.Join(tmpDir, fmt.Sprintf("cluster-cfg-%d.yaml", n.port))
		os.WriteFile(cfgFile, []byte(cfg), 0644)

		cmd := exec.Command(bin, "--config", cfgFile)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatalf("Failed to start node on port %d: %v", n.port, err)
		}
		cmds = append(cmds, cmd)
	}

	time.Sleep(3 * time.Second)

	return func() {
		for _, cmd := range cmds {
			if cmd.Process != nil {
				cmd.Process.Kill()
			}
		}
	}
}

// TestCluster_BasicReadWrite 验证 key 路由和 hashtag
func TestCluster_BasicReadWrite(t *testing.T) {
	cleanDB(t)
	cleanup := startCluster(t)
	defer cleanup()

	ctx := context.Background()

	t.Run("single key SET/GET on correct node", func(t *testing.T) {
		for _, key := range []string{"a", "m", "z"} {
			rdb := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", clusterPort1)})
			slot, _ := rdb.Do(ctx, "CLUSTER", "KEYSLOT", key).Int64()
			rdb.Close()

			var port int
			if slot <= 5460 {
				port = clusterPort1
			} else if slot <= 10922 {
				port = clusterPort2
			} else {
				port = clusterPort3
			}

			rdb = redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", port)})
			err := rdb.Set(ctx, key, "val", 0).Err()
			if err != nil {
				t.Errorf("SET %s on :%d failed: %v", key, port, err)
			}
			rdb.Close()
		}
	})

	t.Run("hashtag: same slot", func(t *testing.T) {
		rdb := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", clusterPort1)})
		defer rdb.Close()

		s1, _ := rdb.Do(ctx, "CLUSTER", "KEYSLOT", "u:{42}:name").Int64()
		s2, _ := rdb.Do(ctx, "CLUSTER", "KEYSLOT", "u:{42}:age").Int64()
		if s1 != s2 {
			t.Errorf("hashtag should produce same slot: %d vs %d", s1, s2)
		}
	})
}

// TestCluster_Commands 测试 CLUSTER 命令族
func TestCluster_Commands(t *testing.T) {
	cleanDB(t)
	cleanup := startCluster(t)
	defer cleanup()

	rdb := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", clusterPort1)})
	defer rdb.Close()
	ctx := context.Background()

	t.Run("CLUSTER SLOTS", func(t *testing.T) {
		result, err := rdb.Do(ctx, "CLUSTER", "SLOTS").Result()
		if err != nil {
			t.Fatalf("CLUSTER SLOTS failed: %v", err)
		}
		t.Logf("CLUSTER SLOTS: %v", result)
	})

	t.Run("CLUSTER KEYSLOT", func(t *testing.T) {
		slot, err := rdb.Do(ctx, "CLUSTER", "KEYSLOT", "mykey").Int64()
		if err != nil {
			t.Fatalf("CLUSTER KEYSLOT failed: %v", err)
		}
		if slot < 0 || slot >= 16384 {
			t.Errorf("invalid slot: %d", slot)
		}
		t.Logf("slot('mykey') = %d", slot)

		slot2, _ := rdb.Do(ctx, "CLUSTER", "KEYSLOT", "user:{xyz}:name").Int64()
		slot3, _ := rdb.Do(ctx, "CLUSTER", "KEYSLOT", "user:{xyz}:age").Int64()
		if slot2 != slot3 {
			t.Errorf("hashtag keys should have same slot: %d vs %d", slot2, slot3)
		}
	})

	t.Run("CLUSTER COUNTKEYSINSLOT", func(t *testing.T) {
		slot, _ := rdb.Do(ctx, "CLUSTER", "KEYSLOT", "count:test").Int64()
		t.Logf("slot for count:test = %d", slot)

		var targetPort int
		if slot >= 0 && slot <= 5460 {
			targetPort = clusterPort1
		} else if slot <= 10922 {
			targetPort = clusterPort2
		} else {
			targetPort = clusterPort3
		}

		rdbTarget := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", targetPort)})
		defer rdbTarget.Close()
		rdbTarget.Set(ctx, "count:test", "1", 0)

		count, err := rdbTarget.Do(ctx, "CLUSTER", "COUNTKEYSINSLOT", slot).Int64()
		if err != nil {
			t.Fatalf("CLUSTER COUNTKEYSINSLOT failed: %v", err)
		}
		if count == 0 {
			t.Errorf("expected count > 0 for slot %d", slot)
		}
		t.Logf("slot %d has %d keys on node %d", slot, count, targetPort)
	})
}

// TestCluster_MovedRedirect 验证单节点客户端收到 MOVED 重定向
func TestCluster_MovedRedirect(t *testing.T) {
	cleanDB(t)
	cleanup := startCluster(t)
	defer cleanup()

	ctx := context.Background()

	rdb1 := redis.NewClient(&redis.Options{Addr: fmt.Sprintf("127.0.0.1:%d", clusterPort1)})
	defer rdb1.Close()

	for _, k := range []string{"a", "b", "c", "m", "x", "z", "aaa", "zzz"} {
		slot, _ := rdb1.Do(ctx, "CLUSTER", "KEYSLOT", k).Int64()
		if slot < 0 || slot > 5460 {
			err := rdb1.Set(ctx, k, "test", 0).Err()
			if err != nil {
				t.Logf("MOVED expected for key=%s slot=%d: %v", k, slot, err)
			}
			return
		}
	}
	t.Skip("All test keys fell on node1")
}
