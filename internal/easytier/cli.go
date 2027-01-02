package easytier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// defaultCLITimeout 单次 easytier-cli 查询超时。
const defaultCLITimeout = 3 * time.Second

// CLI 封装 easytier-cli 的 JSON 查询（node / peer / stats / vpn-portal）。
type CLI struct {
	bin     string
	timeout time.Duration
}

// NewCLI 创建 CLI 客户端；bin 为空时回退到 PATH 中的 easytier-cli。
func NewCLI(bin string) *CLI {
	if bin == "" {
		bin = executableName("easytier-cli")
	}
	return &CLI{bin: bin, timeout: defaultCLITimeout}
}

func (c *CLI) timeoutOrDefault() time.Duration {
	if c.timeout <= 0 {
		return defaultCLITimeout
	}
	return c.timeout
}

// run 执行 easytier-cli -p <rpc> --output json <args...> 并返回 stdout。
func (c *CLI) run(ctx context.Context, rpcPortal string, args ...string) ([]byte, error) {
	if c.bin == "" {
		return nil, fmt.Errorf("未配置 easytier-cli 路径")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeoutOrDefault())
	defer cancel()
	full := append([]string{"-p", rpcPortal, "--output", "json"}, args...)
	cmd := exec.CommandContext(ctx, c.bin, full...)
	// Windows 下不创建控制台窗口：状态轮询会频繁调用 easytier-cli，否则黑框会反复闪现。
	configureChildProcess(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("查询超时")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		msg = truncateRunes(msg, 300)
		return nil, fmt.Errorf("查询失败：%s", msg)
	}
	return stdout.Bytes(), nil
}

// QueryNode 查询本节点信息，返回原始 JSON 对象（字段由内核输出决定，前端容错展示）。
func (c *CLI) QueryNode(ctx context.Context, rpcPortal string) (json.RawMessage, error) {
	raw, err := c.run(ctx, rpcPortal, "node")
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, fmt.Errorf("节点数据解析失败：返回不是合法的 JSON 对象")
	}
	return json.RawMessage(trimmed), nil
}

// QueryPeers 查询对等节点列表，返回原始 JSON 数组。
func (c *CLI) QueryPeers(ctx context.Context, rpcPortal string) (json.RawMessage, error) {
	raw, err := c.run(ctx, rpcPortal, "peer")
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' || !json.Valid(trimmed) {
		return nil, fmt.Errorf("对等节点数据解析失败：返回不是合法的 JSON 数组")
	}
	return json.RawMessage(trimmed), nil
}

// TrafficSample 仅返回本节点收发字节，不把对端、转发或控制流量的其他指标重复相加。
// 采样时间与计数一起缓存，前端可区分缓存命中和真正的零速率。
type TrafficSample struct {
	TxBytes   uint64 `json:"txBytes"`
	RxBytes   uint64 `json:"rxBytes"`
	SampledAt int64  `json:"sampledAt"`
}

// QueryTraffic 查询当前内核实例的累计字节数。旧内核缺少指标时不影响主状态查询。
func (c *CLI) QueryTraffic(ctx context.Context, rpcPortal string) (*TrafficSample, error) {
	raw, err := c.run(ctx, rpcPortal, "stats", "show")
	if err != nil {
		return nil, err
	}
	return parseTraffic(raw, time.Now().UnixMilli())
}

func parseTraffic(raw []byte, sampledAt int64) (*TrafficSample, error) {
	var rows []struct {
		Name  string          `json:"name"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	sample := &TrafficSample{SampledAt: sampledAt}
	var tx, rx bool
	for _, row := range rows {
		if row.Name != "traffic_bytes_self_tx" && row.Name != "traffic_bytes_self_rx" {
			continue
		}
		// v2.7.2 在计数为 0 时省略 value，但保留指标行；缺整行才表示指标不可用。
		var n uint64
		if len(row.Value) != 0 {
			value, err := strconv.ParseUint(strings.Trim(string(row.Value), `"`), 10, 64)
			if err != nil {
				return nil, err
			}
			n = value
		}
		if row.Name == "traffic_bytes_self_tx" {
			sample.TxBytes += n
			tx = true
		} else {
			sample.RxBytes += n
			rx = true
		}
	}
	if !tx || !rx {
		return nil, fmt.Errorf("内核未返回完整的本机流量统计")
	}
	return sample, nil
}

// RouteEntry 是路由表中一个目标节点的可达信息：经由哪个下一跳、跳数、路径延迟，
// 以及该节点对外代理的子网网段。next_hop 为 "DIRECT" 表示与本机直连。
type RouteEntry struct {
	Hostname    string   `json:"hostname"`
	IPv4        string   `json:"ipv4"`
	NextHop     string   `json:"nextHop"`
	PathLen     int      `json:"pathLen"`
	PathLatency int64    `json:"pathLatency"`
	ProxyCIDRs  []string `json:"proxyCidrs"`
}

// QueryRoutes 查询内核路由表，归一为按主机名索引的可达信息。
// 路由查询是辅助信息，失败时由调用方决定是否降级，不影响主状态。
func (c *CLI) QueryRoutes(ctx context.Context, rpcPortal string) ([]RouteEntry, error) {
	raw, err := c.run(ctx, rpcPortal, "route", "list")
	if err != nil {
		return nil, err
	}
	return parseRoutes(raw)
}

// parseRoutes 把官方 route list 的 JSON 数组转换为 RouteEntry。
// 兼容 proxy_cidrs 为字符串或数组两种写法；next_hop 为 "-" 或 "Local" 视为本机。
func parseRoutes(raw []byte) ([]RouteEntry, error) {
	var rows []struct {
		Hostname    string          `json:"hostname"`
		IPv4        string          `json:"ipv4"`
		NextHop     string          `json:"next_hop_hostname"`
		PathLen     json.Number     `json:"path_len"`
		PathLatency json.Number     `json:"path_latency"`
		ProxyCIDRs  json.RawMessage `json:"proxy_cidrs"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&rows); err != nil {
		return nil, err
	}
	out := make([]RouteEntry, 0, len(rows))
	for _, r := range rows {
		e := RouteEntry{
			Hostname: strings.TrimSpace(r.Hostname),
			IPv4:     strings.TrimSpace(r.IPv4),
			NextHop:  strings.TrimSpace(r.NextHop),
		}
		if e.NextHop == "-" || strings.EqualFold(e.NextHop, "Local") {
			e.NextHop = ""
		}
		if n, err := r.PathLen.Int64(); err == nil {
			e.PathLen = int(n)
		}
		if n, err := r.PathLatency.Int64(); err == nil && n > 0 {
			e.PathLatency = n
		}
		e.ProxyCIDRs = parseProxyCIDRs(r.ProxyCIDRs)
		out = append(out, e)
	}
	return out, nil
}

// parseProxyCIDRs 兼容 "a/24" / "a/24,b/24" / ["a/24"] 三种形式，并过滤空项。
func parseProxyCIDRs(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var items []string
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		items = strings.Split(single, ",")
	} else if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it != "" {
			out = append(out, it)
		}
	}
	return out
}

// QueryPortal 查询 WireGuard 门户信息并归一化。
func (c *CLI) QueryPortal(ctx context.Context, rpcPortal string) (PortalInfo, error) {
	raw, err := c.run(ctx, rpcPortal, "vpn-portal")
	if err != nil {
		return PortalInfo{}, err
	}
	return ParsePortalInfo(raw)
}

// CoreVersion 执行 `easytier-core --version` 并提取版本号（如 2.7.2-xxxx）；失败返回空串。
func CoreVersion(coreBin string) string {
	if coreBin == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, coreBin, "--version")
	configureChildProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	fields := strings.Fields(line)
	if len(fields) >= 2 {
		return fields[1]
	}
	return line
}

// truncateRunes 按字符截断，避免截断中文产生乱码。
func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}
