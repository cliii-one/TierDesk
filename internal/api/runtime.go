package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"

	"tierdesk/internal/easytier"
)

// statusCacheTTL CLI 查询结果缓存时间，避免网页 3 秒轮询触发重复 CLI 进程。
const statusCacheTTL = 1500 * time.Millisecond

// statusResponse 是 /api/status 的返回结构。
type statusResponse struct {
	Running       bool                    `json:"running"`
	DesiredConfig string                  `json:"desiredConfig"`
	Config        string                  `json:"config,omitempty"`
	PID           int                     `json:"pid,omitempty"`
	RPCPortal     string                  `json:"rpcPortal,omitempty"`
	StartedAt     int64                   `json:"startedAt,omitempty"`
	Node          json.RawMessage         `json:"node,omitempty"`
	Peers         json.RawMessage         `json:"peers,omitempty"`
	Routes        []easytier.RouteEntry   `json:"routes,omitempty"`
	Traffic       *easytier.TrafficSample `json:"traffic,omitempty"`
	Portal        *easytier.PortalInfo    `json:"portal,omitempty"`
	Stale         bool                    `json:"stale"`
	Error         string                  `json:"error,omitempty"`
	LastError     string                  `json:"lastError,omitempty"`
	LastExitCode  *int                    `json:"lastExitCode,omitempty"`
	CheckedAt     int64                   `json:"checkedAt"`
}

// cliSnapshot 是缓存中的 CLI 查询结果。
type cliSnapshot struct {
	Node    json.RawMessage
	Peers   json.RawMessage
	Routes  []easytier.RouteEntry
	Traffic *easytier.TrafficSample
	Portal  *easytier.PortalInfo
	Stale   bool
	Error   string
}

// statusCache 缓存指定配置的 CLI 查询结果。
type statusCache struct {
	mu  sync.Mutex
	key string
	at  time.Time
	val cliSnapshot
}

func (c *statusCache) get(key string) (cliSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if key != "" && c.key == key && time.Since(c.at) < statusCacheTTL {
		return c.val, true
	}
	return cliSnapshot{}, false
}

func (c *statusCache) set(key string, val cliSnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.key = key
	c.at = time.Now()
	c.val = val
}

func (c *statusCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.key = ""
	c.at = time.Time{}
	c.val = cliSnapshot{}
}

func (s *Server) invalidateStatus() {
	s.cache.clear()
}

// 概览的秒级流量查询与整页状态共用最近一次计数，避免多个窗口同时启动重复的 CLI。
// 仅在收到请求时采样，不在 NAS 上常驻轮询任务。不同内核进程不能共用样本。
type trafficCache struct {
	mu        sync.Mutex
	pid       int
	startedAt int64
	at        time.Time
	sample    *easytier.TrafficSample
}

func (s *Server) sampleTraffic(ctx context.Context, snap easytier.StateSnapshot, ttl time.Duration) *easytier.TrafficSample {
	c := &s.traffic
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pid == snap.PID && c.startedAt == snap.StartedAt && time.Since(c.at) < ttl {
		return c.sample
	}
	if ctx.Err() != nil {
		return nil
	}
	started := time.Now()
	qctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	sample, err := s.cli.QueryTraffic(qctx, snap.RPCPortal)
	if err != nil {
		return nil
	}
	c.pid, c.startedAt, c.at, c.sample = snap.PID, snap.StartedAt, started, sample
	return sample
}

// 只发送实例标识和字节计数，不重复查询节点、对端和 WireGuard 配置。
func (s *Server) handleTraffic(w http.ResponseWriter, r *http.Request) {
	snap := s.sup.Snapshot()
	var sample *easytier.TrafficSample
	if snap.Running && snap.RPCPortal != "" {
		sample = s.sampleTraffic(r.Context(), snap, 650*time.Millisecond)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"running": snap.Running, "pid": snap.PID, "startedAt": snap.StartedAt, "traffic": sample,
	})
}

// 状态页只用到配置中的这几个字段，不需要每次刷新都构造完整的编辑表单。
type statusConfig struct {
	Instance string `toml:"instance_name"`
	DHCP     bool   `toml:"dhcp"`
	Network  struct {
		Name string `toml:"network_name"`
	} `toml:"network_identity"`
	Portal *struct {
		Enabled *bool `toml:"enabled"`
	} `toml:"vpn_portal_config"`
}

// statusView 描述一次状态查询需要哪些可选数据。
// 页面用不到的数据不查询，避免每次轮询都白白拉起 easytier-cli 子进程。
type statusView struct {
	Node    bool
	Portal  bool
	Peers   bool
	Routes  bool
	Traffic bool
}

// fullStatusView 返回全部字段，供启动/停止响应和未指定 view 的请求使用，保持接口兼容。
var fullStatusView = statusView{Node: true, Portal: true, Peers: true, Routes: true, Traffic: true}

// parseStatusView 按前端传入的 view 裁剪查询：
//
//	overview：概览页（对端、路由、流量），不需要 WireGuard 门户；
//	wg：WireGuard 页（门户、节点），不需要对端、路由、流量；
//	min：凭证等只需要运行状态的页面，全部跳过；
//	缺省或未知值：返回完整数据。
func parseStatusView(r *http.Request) statusView {
	switch r.URL.Query().Get("view") {
	case "overview":
		return statusView{Node: true, Peers: true, Routes: true, Traffic: true}
	case "wg":
		return statusView{Node: true, Portal: true}
	case "min":
		return statusView{}
	default:
		return fullStatusView
	}
}

// viewKey 生成用于状态缓存的视图标识，不同视图的缓存互不串用。
func (v statusView) key() string {
	b := []byte{'0', '0', '0', '0', '0'}
	if v.Node {
		b[0] = '1'
	}
	if v.Portal {
		b[1] = '1'
	}
	if v.Peers {
		b[2] = '1'
	}
	if v.Routes {
		b[3] = '1'
	}
	if v.Traffic {
		b[4] = '1'
	}
	return string(b)
}

// buildStatus 汇总运行态与（按需缓存的）CLI 数据。
func (s *Server) buildStatus(ctx context.Context, view statusView) statusResponse {
	snap := s.sup.Snapshot()
	state := s.store.LoadState()
	resp := statusResponse{
		Running:       snap.Running,
		DesiredConfig: state.Active,
		Config:        snap.Config,
		PID:           snap.PID,
		RPCPortal:     snap.RPCPortal,
		StartedAt:     snap.StartedAt,
		LastError:     snap.LastError,
		LastExitCode:  snap.LastExitCode,
		CheckedAt:     nowUnix(),
	}
	if !snap.Running || snap.RPCPortal == "" {
		return resp
	}
	// 运行中的配置禁止编辑，同一个进程的快速刷新可直接复用已整理的快照。
	key := snap.Config + "|" + snap.RPCPortal + "|" + strconv.Itoa(snap.PID) + "|" +
		strconv.FormatInt(snap.StartedAt, 10) + "|" + view.key()
	snapShot, ok := s.cache.get(key)
	if !ok {
		var cfg statusConfig
		if raw, err := s.store.Read(snap.Config); err == nil {
			if err := toml.Unmarshal([]byte(raw), &cfg); err != nil {
				cfg = statusConfig{}
			}
		}
		if cfg.Instance == "" {
			cfg.Instance = snap.Config
		}
		portalEnabled := cfg.Portal != nil && (cfg.Portal.Enabled == nil || *cfg.Portal.Enabled)
		snapShot = s.queryCLI(ctx, snap, portalEnabled, view)
		snapShot.Node = statusNode(snapShot.Node, cfg)
		// 浏览器取消的查询不能污染后续正常请求。
		if ctx.Err() == nil {
			s.cache.set(key, snapShot)
		}
	}
	resp.Node = snapShot.Node
	resp.Peers = snapShot.Peers
	resp.Routes = snapShot.Routes
	resp.Traffic = snapShot.Traffic
	resp.Portal = snapShot.Portal
	resp.Stale = snapShot.Stale
	resp.Error = snapShot.Error
	return resp
}

// queryCLI 并发查询 node 及 view 需要的 peer、route、stats、vpn-portal。
func (s *Server) queryCLI(ctx context.Context, snap easytier.StateSnapshot, portalEnabled bool, view statusView) cliSnapshot {
	rpc := snap.RPCPortal
	qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	var out cliSnapshot
	var nodeErr, peerErr, portalErr error
	var portalInfo *easytier.PortalInfo
	var wg sync.WaitGroup

	// 每个协程只写各自的字段，统一在 Wait 之后读取；未请求的项不启动协程，也不拉起 CLI 进程。
	if view.Node {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out.Node, nodeErr = s.cli.QueryNode(qctx, rpc)
		}()
	}
	if view.Traffic {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out.Traffic = s.sampleTraffic(qctx, snap, statusCacheTTL)
		}()
	}
	if view.Peers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out.Peers, peerErr = s.cli.QueryPeers(qctx, rpc)
		}()
	}
	if view.Routes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// 路由表是拓扑增强信息，失败不标记为 stale，仅让前端退回无路由展示。
			out.Routes = s.queryRoutesCached(qctx, snap)
		}()
	}
	if portalEnabled && view.Portal {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := s.cli.QueryPortal(qctx, rpc)
			if err != nil {
				portalErr = err
			} else {
				// 客户端原文只在用户主动导出时需要，不随轮询快照缓存或下发。
				for i := range info.Clients {
					info.Clients[i].ClientConfig = ""
				}
				portalInfo = &info
			}
		}()
	}
	wg.Wait()

	errs := make([]string, 0, 3)
	if nodeErr != nil {
		errs = append(errs, nodeErr.Error())
	}
	if peerErr != nil {
		errs = append(errs, peerErr.Error())
	}
	if portalErr != nil {
		errs = append(errs, portalErr.Error())
	}
	if len(errs) > 0 {
		out.Stale = true
		out.Error = strings.Join(errs, "；")
	}
	if portalEnabled && view.Portal {
		if portalInfo != nil {
			out.Portal = portalInfo
		} else {
			msg := ""
			if portalErr != nil {
				msg = portalErr.Error()
			}
			out.Portal = &easytier.PortalInfo{Enabled: true, Clients: []easytier.PortalClient{}, Error: msg}
		}
	}
	return out
}

// routeCacheTTL 路由表变化很慢（只有节点上下线或路径切换才会变），
// 单独缓存 10 秒，避免每次状态轮询都拉起一个 easytier-cli 进程查询 route list。
const routeCacheTTL = 10 * time.Second

// routeCache 缓存最近一次路由表查询结果，按内核进程标识区分。
type routeCache struct {
	mu        sync.Mutex
	pid       int
	startedAt int64
	at        time.Time
	routes    []easytier.RouteEntry
}

// queryRoutesCached 返回缓存中的路由表；过期或未命中时才调用 CLI，
// 查询失败不覆盖已有缓存，由调用方按空结果降级。
func (s *Server) queryRoutesCached(ctx context.Context, snap easytier.StateSnapshot) []easytier.RouteEntry {
	c := &s.routes
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pid == snap.PID && c.startedAt == snap.StartedAt && !c.at.IsZero() && time.Since(c.at) < routeCacheTTL {
		return c.routes
	}
	if ctx.Err() != nil {
		return nil
	}
	routes, err := s.cli.QueryRoutes(ctx, snap.RPCPortal)
	if err != nil {
		return nil
	}
	c.pid, c.startedAt, c.at, c.routes = snap.PID, snap.StartedAt, time.Now(), routes
	return routes
}

// 内核的 config 包含完整 TOML。无论配置文件能否读取，都先剔除该字段；
// 其他内核字段使用 RawMessage 保留原数值精度，不改变现有展示数据。
func statusNode(raw json.RawMessage, cfg statusConfig) json.RawMessage {
	var node map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &node) != nil || node == nil {
		return nil
	}
	delete(node, "config")
	if _, ok := node["_network_name"]; !ok && cfg.Network.Name != "" {
		node["_network_name"], _ = json.Marshal(cfg.Network.Name)
	}
	if _, ok := node["_dhcp"]; !ok {
		node["_dhcp"], _ = json.Marshal(cfg.DHCP)
	}
	if _, ok := node["_instance_name"]; !ok {
		node["_instance_name"], _ = json.Marshal(cfg.Instance)
	}
	out, err := json.Marshal(node)
	if err != nil {
		return nil
	}
	return out
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildStatus(r.Context(), parseStatusView(r)))
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := easytier.ValidateConfigName(name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	if !s.store.Exists(name) {
		writeError(w, http.StatusNotFound, "not_found", "配置不存在")
		return
	}
	s.invalidateStatus()
	if err := s.sup.Start(name); err != nil {
		writeError(w, http.StatusInternalServerError, "start_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatus(r.Context(), fullStatusView))
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	s.invalidateStatus()
	if err := s.sup.Stop(); err != nil {
		writeError(w, http.StatusInternalServerError, "stop_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatus(r.Context(), fullStatusView))
}
