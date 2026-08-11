package commands

import (
	"fmt"
	"strconv"
	"strings"

	"godis/cluster"
	"godis/config"
	"godis/protocol"
)

func init() {
	Register("CLUSTER", -2, FlagReadonly, 0, 0, 0, handleCluster)
}

func handleCluster(ctx *CommandContext) string {
	if len(ctx.Args) < 2 {
		return protocol.MakeError("ERR wrong number of arguments for CLUSTER")
	}

	sub := strings.ToUpper(ctx.Args[1])
	switch sub {
	case "SLOTS":
		return handleClusterSlots()
	case "NODES":
		return handleClusterNodes()
	case "INFO":
		return handleClusterInfo()
	case "KEYSLOT":
		if len(ctx.Args) < 3 {
			return protocol.MakeError("ERR wrong number of arguments for CLUSTER KEYSLOT")
		}
		slot := cluster.SlotForKey(ctx.Args[2])
		return protocol.MakeInt(slot)
	case "SETSLOT":
		return handleClusterSetSlot(ctx.Args)
	case "COUNTKEYSINSLOT":
		return handleClusterCountKeysInSlot(ctx)
	case "GETKEYSINSLOT":
		return handleClusterGetKeysInSlot(ctx)
	default:
		return protocol.MakeError(fmt.Sprintf("ERR unknown CLUSTER subcommand '%s'", sub))
	}
}

// CLUSTER SLOTS
func handleClusterSlots() string {
	cfg := config.Global.Cluster
	if !cfg.Enabled {
		return fmt.Sprintf("*1\r\n*3\r\n:0\r\n:%d\r\n*2\r\n$%d\r\n%s\r\n:%d\r\n",
			cluster.NumSlots-1, len(cfg.NodeID), cfg.NodeID, config.Global.Port)
	}

	sb := new(strings.Builder)
	peerCount := len(cfg.Peers) + 1
	sb.WriteString(fmt.Sprintf("*%d\r\n", peerCount))

	appendEntry(sb, cfg.SlotsStart, cfg.SlotsEnd, cfg.NodeID, config.Global.Port)
	for _, p := range cfg.Peers {
		name := fmt.Sprintf("node-%s:%d", p.Host, p.Port)
		appendEntry(sb, p.SlotsStart, p.SlotsEnd, name, p.Port)
	}
	return sb.String()
}

func appendEntry(sb *strings.Builder, start, end int, name string, port int) {
	sb.WriteString(fmt.Sprintf("*3\r\n:%d\r\n:%d\r\n*2\r\n$%d\r\n%s\r\n:%d\r\n",
		start, end, len(name), name, port))
}

// CLUSTER NODES
func handleClusterNodes() string {
	cfg := config.Global.Cluster
	sb := new(strings.Builder)

	sb.WriteString(fmt.Sprintf("%s %s:%d@%d myself,master - 0 0 1 connected %d-%d\n",
		cfg.NodeID, config.Global.Bind, config.Global.Port, config.Global.Port+10000,
		cfg.SlotsStart, cfg.SlotsEnd))

	for _, p := range cfg.Peers {
		name := fmt.Sprintf("node-%s:%d", p.Host, p.Port)
		sb.WriteString(fmt.Sprintf("%s %s:%d@%d master - 0 0 1 connected %d-%d\n",
			name, p.Host, p.Port, p.Port+10000,
			p.SlotsStart, p.SlotsEnd))
	}

	text := sb.String()
	return fmt.Sprintf("$%d\r\n%s\r\n", len(text), text)
}

// CLUSTER INFO
func handleClusterInfo() string {
	cfg := config.Global.Cluster
	peerCount := len(cfg.Peers)
	totalSlots := cfg.SlotsEnd - cfg.SlotsStart + 1
	for _, p := range cfg.Peers {
		totalSlots += (p.SlotsEnd - p.SlotsStart + 1)
	}
	text := fmt.Sprintf(
		"cluster_state:ok\r\ncluster_slots_assigned:%d\r\ncluster_slots_ok:%d\r\ncluster_known_nodes:%d\r\ncluster_size:%d\r\n",
		totalSlots, totalSlots, peerCount+1, peerCount+1,
	)
	return fmt.Sprintf("$%d\r\n%s\r\n", len(text), text)
}

// CLUSTER SETSLOT <slot> IMPORTING|MIGRATING <node-id>|NODE <node-id>|STABLE
func handleClusterSetSlot(args []string) string {
	if len(args) < 4 {
		return protocol.MakeError("ERR wrong number of arguments for CLUSTER SETSLOT")
	}
	slot, err := strconv.Atoi(args[2])
	if err != nil || slot < 0 || slot >= cluster.NumSlots {
		return protocol.MakeError("ERR invalid slot")
	}
	action := strings.ToUpper(args[3])
	switch action {
	case "IMPORTING":
		cluster.SetSlotImporting(slot)
		return "+OK\r\n"
	case "MIGRATING":
		if len(args) < 5 {
			return protocol.MakeError("ERR missing target node ID for CLUSTER SETSLOT MIGRATING")
		}
		cluster.SetSlotMigrating(slot, args[4])
		return "+OK\r\n"
	case "NODE", "STABLE":
		return "+OK\r\n"
	default:
		return protocol.MakeError("ERR invalid CLUSTER SETSLOT action")
	}
}

// CLUSTER COUNTKEYSINSLOT <slot>
func handleClusterCountKeysInSlot(ctx *CommandContext) string {
	if len(ctx.Args) < 3 {
		return protocol.MakeError("ERR wrong number of arguments for CLUSTER COUNTKEYSINSLOT")
	}
	slot, _ := strconv.Atoi(ctx.Args[2])
	count := 0
	for _, key := range ctx.DB.Keys() {
		if cluster.SlotForKey(key) == slot {
			count++
		}
	}
	return protocol.MakeInt(count)
}

// CLUSTER GETKEYSINSLOT <slot> <count>
func handleClusterGetKeysInSlot(ctx *CommandContext) string {
	if len(ctx.Args) < 4 {
		return protocol.MakeError("ERR wrong number of arguments for CLUSTER GETKEYSINSLOT")
	}
	slot, _ := strconv.Atoi(ctx.Args[2])
	count, _ := strconv.Atoi(ctx.Args[3])
	keys := make([]string, 0, count)
	for _, key := range ctx.DB.Keys() {
		if cluster.SlotForKey(key) == slot {
			keys = append(keys, key)
			if len(keys) >= count {
				break
			}
		}
	}
	return protocol.MakeArray(keys)
}
