package easytier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// startupTimeout 启动后等待 RPC 就绪的最长时间。
	startupTimeout = 8 * time.Second
	// stopGraceTimeout 停止时等待 SIGTERM 生效的时间，超时后发 SIGKILL。
	stopGraceTimeout = 5 * time.Second
	// checkConfigTimeout --check-config 预检超时。
	checkConfigTimeout = 5 * time.Second
	// rpc 端口候选范围（默认 15888，被占用依次尝试后续端口）。
	rpcPortStart = 15888
	rpcPortEnd   = 15897
	rpcHost      = "127.0.0.1"
	// consoleTailMax 内存中保留的控制台输出上限，用于启动失败时回传原因。
	consoleTailMax = 8 * 1024
)

// Supervisor 管理唯一一个 easytier-core 子进程：启动/停止、配置预检、
// 就绪检测、自动恢复与退出监视。同一时刻只允许一个网络运行。
type Supervisor struct {
	store    *Store
	cli      *CLI
	coreBin  string
	routeBin string // 最小权限路由助手（带 cap_net_admin），用于补 WireGuard 门户回程路由
	dataDir  string
	logDir   string
	xdgDir   string

	// opMu 串行化 Start/Stop/AutoRestore 等生命周期操作。
	opMu sync.Mutex
	// closed 由 opMu 保护：管理器退出后拒绝新的 Start，避免退出过程中又拉起内核。
	closed bool
	// mu 保护下列运行态字段（只做短临界区，不做进程等待）。
	mu            sync.Mutex
	cmd           *exec.Cmd
	waitCh        chan struct{}
	cancelRoutes  context.CancelFunc // 绑定当前内核的异步路由任务，切换或退出时立即取消。
	stopping      bool
	running       bool
	runningConfig string
	pid           int
	rpcPortal     string
	startedAt     time.Time
	lastError     string
	lastExitCode  *int
}

// StateSnapshot 是并发安全的运行态快照（供 API 拼装 /api/status）。
type StateSnapshot struct {
	Running      bool   `json:"running"`
	Config       string `json:"config,omitempty"`
	PID          int    `json:"pid,omitempty"`
	RPCPortal    string `json:"rpcPortal,omitempty"`
	StartedAt    int64  `json:"startedAt,omitempty"`
	LastError    string `json:"lastError,omitempty"`
	LastExitCode *int   `json:"lastExitCode,omitempty"`
}

// NewSupervisor 创建进程管理器；binDir 下应包含 easytier-core 与 easytier-cli。
func NewSupervisor(dataDir, binDir string, store *Store, cli *CLI) *Supervisor {
	return &Supervisor{
		store:    store,
		cli:      cli,
		coreBin:  filepath.Join(binDir, "easytier-core"),
		routeBin: filepath.Join(binDir, "tierdesk-route"),
		dataDir:  dataDir,
		logDir:   store.LogsDir(),
		xdgDir:   store.XDGDataHome(),
	}
}

// Snapshot 返回当前运行态快照。
func (s *Supervisor) Snapshot() StateSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := StateSnapshot{
		Running:   s.running,
		Config:    s.runningConfig,
		PID:       s.pid,
		RPCPortal: s.rpcPortal,
		LastError: s.lastError,
	}
	if !s.startedAt.IsZero() {
		snap.StartedAt = s.startedAt.Unix()
	}
	if s.lastExitCode != nil {
		code := *s.lastExitCode
		snap.LastExitCode = &code
	}
	return snap
}

// Start 先检查目标配置，再切换正在运行的网络。
func (s *Supervisor) Start(name string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closed {
		return errors.New("管理器正在退出，无法启动内核")
	}
	return s.startLocked(name, false)
}

// ErrConfigRunning 表示目标配置正在运行，且调用方未要求重启使其生效。
var ErrConfigRunning = errors.New("配置正在运行")

// UpdateConfig 保存配置更新并处理“运行中”的情况：
//   - 目标配置未运行：直接写盘，不重启内核；
//   - 目标配置正在运行且 restart=false：返回 ErrConfigRunning，不写盘；
//   - 目标配置正在运行且 restart=true：写入新配置并重启内核使其生效；新配置校验或
//     启动失败时自动恢复旧配置（必要时重新拉起旧网络），避免留下磁盘与运行态不一致。
//
// 返回值 restarted 表示本次是否真的执行了重启（内容未变化或未运行时为 false）。
func (s *Supervisor) UpdateConfig(name, newContent string, restart bool) (bool, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closed {
		return false, errors.New("管理器正在退出，无法修改配置")
	}
	before := s.Snapshot()
	if !before.Running || before.Config != name {
		return false, s.store.Write(name, newContent)
	}
	if !restart {
		return false, ErrConfigRunning
	}
	oldContent, err := s.store.Read(name)
	if err != nil {
		return false, err
	}
	// 新配置与磁盘原文完全一致时不白白重启网络。
	if oldContent == newContent {
		return false, nil
	}
	if err := s.store.Write(name, newContent); err != nil {
		return false, fmt.Errorf("写入新配置失败：%v", err)
	}
	if err := s.startLocked(name, false); err != nil {
		return true, s.rollbackRunningConfig(name, oldContent, before.PID, err)
	}
	return true, nil
}

// rollbackRunningConfig 在运行中配置更新失败后恢复旧配置文件。
// 旧内核可能仍在运行（新配置在停旧之前就被校验拦下），也可能已经停止需要重新拉起；
// 两种情况都返回可读的错误信息，避免界面残留过期错误或文档与运行态不一致。
func (s *Supervisor) rollbackRunningConfig(name, oldContent string, oldPID int, startErr error) error {
	if err := s.store.Write(name, oldContent); err != nil {
		msg := fmt.Sprintf("新配置启动失败（%v），且恢复旧配置失败（%v）", startErr, err)
		s.setLastError(msg)
		return errors.New(msg)
	}
	after := s.Snapshot()
	if after.Running && after.PID == oldPID {
		// 新配置在停旧内核前就被拦住，原网络一直在运行：清掉预检留下的临时错误。
		s.setLastError("")
		return fmt.Errorf("新配置未通过校验，已恢复原配置（原网络未受影响）：%v", startErr)
	}
	// 旧内核已经停止：按旧配置重新启动，尽量恢复原网络。
	if err := s.startLocked(name, false); err != nil {
		return fmt.Errorf("新配置启动失败（%v），恢复原配置也失败（%v）", startErr, err)
	}
	return fmt.Errorf("新配置启动失败，已恢复原配置并重新启动原网络：%v", startErr)
}

// startLocked 由持有 opMu 的调用方执行。自动恢复只读取原有期望状态，
// 不做先清空再补写的操作，避免启动中断或恢复失败后丢失开机自启记录。
func (s *Supervisor) startLocked(name string, restoring bool) error {
	// 1. 语法、表单及内核预检都不需要占用监听端口，必须在断开原网络前完成。
	content, err := s.store.Read(name)
	if err != nil {
		return err
	}
	if err := ValidateTomlDocument(content); err != nil {
		return err
	}
	form, err := FormFromToml(name, content)
	if err != nil {
		return err
	}
	form.Name = name
	form.Normalize()
	if err := ValidateForm(form, true); err != nil {
		s.setLastError(err.Error())
		return err
	}
	// 管理器以非 root 身份运行时没有修改系统 DNS 的权限，魔法 DNS 无法工作。
	if form.Flags.AcceptDNS && os.Geteuid() != 0 {
		err := errors.New("魔法 DNS（accept_dns）需要 root 权限，当前应用以非 root 身份运行，请关闭该选项后再启动")
		s.setLastError(err.Error())
		return err
	}
	cfgPath := filepath.Join(s.store.ConfigsDir(), name+".toml")
	if err := s.checkConfig(cfgPath); err != nil {
		s.setLastError(err.Error())
		return err
	}

	// 2. 两个配置可以复用同一监听端口，真实绑定检查必须等原进程退出。
	if !restoring {
		if err := s.stopLocked(true); err != nil {
			return err
		}
	}
	// 监听端口预检：抢在启动内核之前把“端口被占用”转成中文可操作提示，
	// 并附带空闲端口建议；避免把内核的英文报错直接抛给用户。
	if conflicts := CheckListenerConflicts(form.Listeners); len(conflicts) > 0 {
		msg := BuildPortConflictMessage(conflicts)
		s.setLastError(msg)
		return errors.New(msg)
	}

	// 3. 挑选可用的 RPC 端口。
	rpc, err := pickRPCPortal(form.Listeners)
	if err != nil {
		msg := fmt.Sprintf("查找可用的 RPC 端口失败：%v", err)
		s.setLastError(msg)
		return errors.New(msg)
	}

	// 4. 准备目录与日志文件。
	if err := os.MkdirAll(s.logDir, 0o700); err != nil {
		msg := fmt.Sprintf("创建日志目录失败：%v", err)
		s.setLastError(msg)
		return errors.New(msg)
	}
	if err := os.MkdirAll(s.xdgDir, 0o700); err != nil {
		msg := fmt.Sprintf("创建数据目录失败：%v", err)
		s.setLastError(msg)
		return errors.New(msg)
	}
	consolePath := filepath.Join(s.logDir, "console.log")
	// 升级后首次启动时清掉历史 console.log 中由状态轮询触发的 RPC 警告，避免旧噪音一直存在
	compactConsoleLogBestEffort(consolePath)
	logFile, err := os.OpenFile(consolePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		msg := fmt.Sprintf("打开日志文件失败：%v", err)
		s.setLastError(msg)
		return errors.New(msg)
	}

	// 5. 组装命令。所有参数为常量或已校验的文件名，不经过 shell。
	tail := newTailBuffer(consoleTailMax)
	cmd := exec.Command(
		s.coreBin,
		"-c", cfgPath,
		"--rpc-portal", rpc,
		"--file-log-dir", s.logDir,
		"--file-log-level", "info",
		"--file-log-size", "10",
		"--file-log-count", "3",
		"--console-log-level", "warn",
		// 临时凭证持久化到数据目录，重启网络后已生成的凭证仍然有效。
		"--credential-file", filepath.Join(s.dataDir, "credentials.json"),
	)
	cmd.Dir = s.dataDir
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+s.xdgDir)
	// 独立进程组，停止时可连同内核派生的子进程一起结束。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// 控制台输出先经过按行过滤，丢弃本应用查询状态触发的 RPC 断开警告，
	// 其余警告/错误照常写入日志文件与启动失败排查缓冲
	consoleWriter := newLogFilterWriter(io.MultiWriter(logFile, tail))
	cmd.Stdout = consoleWriter
	cmd.Stderr = consoleWriter

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		msg := fmt.Sprintf("启动内核失败：%v", err)
		s.setLastError(msg)
		return errors.New(msg)
	}

	waitCh := make(chan struct{})
	s.mu.Lock()
	s.cmd = cmd
	s.waitCh = waitCh
	s.stopping = false
	s.running = true
	s.runningConfig = name
	s.pid = cmd.Process.Pid
	s.rpcPortal = rpc
	s.startedAt = time.Now()
	s.lastError = ""
	s.lastExitCode = nil
	s.mu.Unlock()

	// 后台等待进程退出（关闭 waitCh 并更新状态、关闭日志文件）。
	go s.waitProcess(cmd, waitCh, logFile, tail, consoleWriter)

	// 6. 等待 RPC 就绪：每 150ms 查询一次 node，最多 8 秒。
	// 同时保留首次成功的 node 数据，后续用于定位 EasyTier 虚拟网卡并补齐门户回程路由。
	deadline := time.Now().Add(startupTimeout)
	ready := false
	var readyNode json.RawMessage
	for time.Now().Before(deadline) {
		s.mu.Lock()
		alive := s.cmd == cmd && s.running
		s.mu.Unlock()
		if !alive {
			break
		}
		probeCtx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		raw, qerr := s.cli.QueryNode(probeCtx, rpc)
		cancel()
		if qerr == nil {
			ready = true
			readyNode = raw
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	if !ready {
		msg := s.abortStart(cmd, waitCh, tail)
		s.setLastError(msg)
		return errors.New(msg)
	}

	// 7. RPC 可用时 DHCP 可能尚未分配地址。异步等待本次内核的 TUN，
	// 在同一把锁下登记取消函数，避免进程退出时遗漏刚启动的路由任务。
	s.mu.Lock()
	stillRunning := s.cmd == cmd && s.running
	if stillRunning && form.WG.Enabled && !form.Flags.NoTun && len(form.WG.Clients) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), portalRouteTimeout)
		s.cancelRoutes = cancel
		go func() {
			defer cancel()
			setupPortalRoutes(ctx, s.cli, rpc, readyNode, form, findTunnelInterface, s.routeBin)
		}()
	}
	s.mu.Unlock()
	if !stillRunning {
		msg := s.startFailureMessage(tail)
		return errors.New(msg)
	}

	// 8. 记录期望运行状态，供应用/NAS 重启后自动恢复。
	if !restoring {
		if err := s.store.SetActive(name); err != nil {
			log.Printf("[supervisor] 记录运行状态失败: %v", err)
		}
	}
	return nil
}

// Stop 是界面上的“手动停止”：停止内核并清空期望状态（之后重启应用不会自动拉起）。
func (s *Supervisor) Stop() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stopLocked(true)
}

// Shutdown 管理器退出时调用（应用被飞牛停止、系统重启/关机、升级替换前）：
// 先拒绝新的启动，再停止当前内核实例，但**保留期望状态**，
// 这样下次应用启动时 AutoRestore 能自动恢复上次运行的网络。
// 与 Stop 的差别：不清理 state.active，并置 closed 标记防止在途启动留下孤儿进程。
func (s *Supervisor) Shutdown() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.closed = true
	_ = s.stopLocked(false)
}

// stopLocked 内部停止实现，调用方必须已持有 opMu。
// clearDesired 为 true 表示用户主动停止（清空 state.active）；false 表示管理器被动退出（保留期望状态）。
func (s *Supervisor) stopLocked(clearDesired bool) error {
	s.mu.Lock()
	cmd := s.cmd
	waitCh := s.waitCh
	pid := s.pid
	if cmd == nil || cmd.Process == nil {
		s.running = false
		s.pid = 0
		s.runningConfig = ""
		s.rpcPortal = ""
		s.stopping = false
		s.mu.Unlock()
		if clearDesired {
			_ = s.store.SetActive("")
		}
		return nil
	}
	s.stopping = true
	s.cancelRoutesLocked()
	s.mu.Unlock()

	// 先发 SIGTERM 给整个进程组，最多等 5 秒；未退出再 SIGKILL。
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	if !waitForChannel(waitCh, stopGraceTimeout) {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		waitForChannel(waitCh, 2*time.Second)
	}

	// waitProcess 可能已先一步把 cmd 置空；只要本次确实处于停止流程，就统一清理运行态字段。
	s.mu.Lock()
	if s.cmd == cmd {
		s.cmd = nil
		s.waitCh = nil
	}
	s.running = false
	s.pid = 0
	s.runningConfig = ""
	s.rpcPortal = ""
	s.stopping = false
	s.startedAt = time.Time{}
	s.mu.Unlock()

	if clearDesired {
		_ = s.store.SetActive("")
	}
	return nil
}

// AutoRestore 在管理器启动时自动恢复上次运行的配置（异步，不阻塞 HTTP 监听）。
// 期望运行状态由界面启动/停止维护：启动即记住，手动停止才清除。
func (s *Supervisor) AutoRestore() {
	st := s.store.LoadState()
	if st.Active == "" || !s.store.Exists(st.Active) {
		return
	}
	name := st.Active
	go func() {
		s.opMu.Lock()
		defer s.opMu.Unlock()
		// 调度等待期间用户可能已停止或切换网络；不能用旧快照覆盖手动操作。
		if s.closed || s.Snapshot().Running || s.store.LoadState().Active != name {
			return
		}
		if err := s.startLocked(name, true); err != nil {
			s.setLastError(fmt.Sprintf("自动恢复配置 %q 失败：%v", name, err))
			log.Printf("[supervisor] 自动恢复配置 %q 失败: %v", name, err)
		}
	}()
}

// waitProcess 等待子进程退出并更新状态。只在仍是当前进程时改动运行态，
// 避免旧进程退出覆盖新进程的状态。
func (s *Supervisor) waitProcess(cmd *exec.Cmd, waitCh chan struct{}, logFile *os.File, tail *tailBuffer, consoleWriter *logFilterWriter) {
	err := cmd.Wait()
	// 先吐出过滤器中尚未换行的残余内容，再关闭日志文件
	if consoleWriter != nil {
		_ = consoleWriter.Flush()
	}
	_ = logFile.Close()
	close(waitCh)

	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			code = -1
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != cmd {
		return
	}
	s.cancelRoutesLocked()
	wasStopping := s.stopping
	s.cmd = nil
	s.waitCh = nil
	s.running = false
	s.pid = 0
	s.runningConfig = ""
	s.rpcPortal = ""
	s.startedAt = time.Time{}
	if !wasStopping {
		// 意外退出：记录原因与退出码；期望状态（state.active）保留，便于下次启动重试。
		exit := code
		s.lastExitCode = &exit
		if code != 0 {
			s.lastError = formatStartFailure(fmt.Sprintf("内核已意外退出（退出码 %d）", code), tailDetail(tail))
		} else {
			s.lastError = "内核进程已退出"
		}
	}
}

// cancelRoutesLocked 同时用于主动停止与意外退出，只在持有 mu 且进程匹配时调用。
func (s *Supervisor) cancelRoutesLocked() {
	if s.cancelRoutes != nil {
		s.cancelRoutes()
		s.cancelRoutes = nil
	}
}

// abortStart 在启动就绪失败时终止进程并返回可读的错误信息。
func (s *Supervisor) abortStart(cmd *exec.Cmd, waitCh chan struct{}, tail *tailBuffer) string {
	s.mu.Lock()
	if s.cmd == cmd && s.running && cmd.Process != nil {
		s.stopping = true
		pid := cmd.Process.Pid
		s.mu.Unlock()
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		if !waitForChannel(waitCh, 2*time.Second) {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			waitForChannel(waitCh, time.Second)
		}
	} else {
		s.mu.Unlock()
	}
	// 清除运行态，避免残留“假运行”。
	s.mu.Lock()
	if s.cmd == cmd {
		s.cmd = nil
		s.waitCh = nil
		s.running = false
		s.pid = 0
		s.runningConfig = ""
		s.rpcPortal = ""
		s.stopping = false
	}
	code := s.lastExitCode
	s.mu.Unlock()

	prefix := "内核启动超时：8 秒内未就绪"
	if code != nil {
		prefix = fmt.Sprintf("内核启动失败（退出码 %d）", *code)
	}
	return formatStartFailure(prefix, tailDetail(tail))
}

// startFailureMessage 用退出码与控制台尾部构造启动失败信息。
func (s *Supervisor) startFailureMessage(tail *tailBuffer) string {
	prefix := "内核启动失败"
	s.mu.Lock()
	if s.lastExitCode != nil {
		prefix = fmt.Sprintf("内核启动失败（退出码 %d）", *s.lastExitCode)
	}
	s.mu.Unlock()
	return formatStartFailure(prefix, tailDetail(tail))
}

// checkConfig 调用 easytier-core --check-config 校验配置；失败返回 stderr 尾部摘要。
func (s *Supervisor) checkConfig(cfgPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), checkConfigTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.coreBin, "--check-config", "-c", cfgPath)
	cmd.Dir = s.dataDir
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+s.xdgDir)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("配置校验超时（%v）", checkConfigTimeout)
	}
	detail := lastLines(out.String(), 4)
	if detail == "" {
		detail = err.Error()
	}
	return fmt.Errorf("配置校验失败：%s", truncateRunes(detail, 500))
}

func (s *Supervisor) setLastError(msg string) {
	s.mu.Lock()
	s.lastError = msg
	s.mu.Unlock()
}

// pickRPCPortal 排除即将启动的监听器，再探测系统中尚未被使用的 RPC 端口。
func pickRPCPortal(listeners []string) (string, error) {
	reserved := make(map[int]bool)
	for _, ep := range ParseListenerEndpoints(listeners) {
		// 域名无法静态判断是否解析到本机回环地址，保守地换一个 RPC 端口。
		ip := net.ParseIP(ep.Host)
		if ep.Network == "tcp" && (ip == nil || ip.IsUnspecified() || ip.Equal(net.ParseIP(rpcHost))) {
			reserved[ep.Port] = true
		}
	}
	for port := rpcPortStart; port <= rpcPortEnd; port++ {
		if reserved[port] {
			continue
		}
		addr := net.JoinHostPort(rpcHost, strconv.Itoa(port))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			continue
		}
		_ = ln.Close()
		return addr, nil
	}
	return "", fmt.Errorf("端口 %d-%d 均被占用", rpcPortStart, rpcPortEnd)
}

// waitForChannel 等待 ch 关闭或超时；返回是否已关闭。
func waitForChannel(ch <-chan struct{}, timeout time.Duration) bool {
	if ch == nil {
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}

// lastLines 取文本最后 n 个非空行，用 " | " 连接。
func lastLines(s string, n int) string {
	rawLines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if t := strings.TrimSpace(line); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

func tailDetail(tail *tailBuffer) string {
	if tail == nil {
		return ""
	}
	return truncateRunes(lastLines(tail.String(), 4), 400)
}

// tailBuffer 并发安全地保留最近 max 字节的输出。
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func newTailBuffer(max int) *tailBuffer {
	if max <= 0 {
		max = consoleTailMax
	}
	return &tailBuffer{max: max}
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
