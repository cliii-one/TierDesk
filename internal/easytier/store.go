package easytier

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// maxConfigBytes 单个配置文件大小上限（与 HTTP 请求体上限保持同一量级）。
	maxConfigBytes = 256 * 1024
	stateVersion   = 1
)

// ErrConfigNotFound 表示配置不存在。
var ErrConfigNotFound = errors.New("配置不存在")

// Store 负责配置 TOML 与运行状态文件的持久化（原子写、权限收紧）。
type Store struct {
	dataDir string
	mu      sync.Mutex
}

// NewStore 创建以 dataDir 为根的数据存储。
func NewStore(dataDir string) *Store {
	return &Store{dataDir: dataDir}
}

func (s *Store) DataDir() string     { return s.dataDir }
func (s *Store) ConfigsDir() string  { return filepath.Join(s.dataDir, "configs") }
func (s *Store) LogsDir() string     { return filepath.Join(s.dataDir, "logs") }
func (s *Store) XDGDataHome() string { return filepath.Join(s.dataDir, "xdg") }
func (s *Store) StatePath() string   { return filepath.Join(s.dataDir, "state.json") }

// EnsureDirs 创建全部数据子目录并收紧权限（仅服务用户可访问）。
func (s *Store) EnsureDirs() error {
	for _, dir := range []string{s.ConfigsDir(), s.LogsDir(), s.XDGDataHome()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("创建目录 %s 失败：%v", dir, err)
		}
		_ = os.Chmod(dir, 0o700)
	}
	return nil
}

// configPath 校验名称并返回配置文件绝对路径。
func (s *Store) configPath(name string) (string, error) {
	if err := ValidateConfigName(name); err != nil {
		return "", err
	}
	return filepath.Join(s.ConfigsDir(), name+".toml"), nil
}

// ConfigFile 是配置文件的元信息（列表展示用）。
type ConfigFile struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// List 列出全部合法配置（按名称排序）。
func (s *Store) List() ([]ConfigFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.ConfigsDir())
	if errors.Is(err, os.ErrNotExist) {
		return []ConfigFile{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取配置目录失败：%v", err)
	}
	out := make([]ConfigFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".toml") {
			continue
		}
		cfgName := strings.TrimSuffix(name, ".toml")
		if ValidateConfigName(cfgName) != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, ConfigFile{Name: cfgName, Size: info.Size(), UpdatedAt: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Exists 判断配置是否存在。
func (s *Store) Exists(name string) bool {
	path, err := s.configPath(name)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// Read 读取配置 TOML 原文。
func (s *Store) Read(name string) (string, error) {
	path, err := s.configPath(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrConfigNotFound
	}
	if err != nil {
		return "", fmt.Errorf("读取配置失败：%v", err)
	}
	return string(data), nil
}

// Write 原子写入配置 TOML（覆盖）。
func (s *Store) Write(name, content string) error {
	path, err := s.configPath(name)
	if err != nil {
		return err
	}
	if len(content) > maxConfigBytes {
		return fmt.Errorf("配置内容过大（上限 %d KB）", maxConfigBytes/1024)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.ConfigsDir(), 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败：%v", err)
	}
	return atomicWriteFile(path, []byte(content), 0o600)
}

// Delete 删除配置。
func (s *Store) Delete(name string) error {
	path, err := s.configPath(name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
		return ErrConfigNotFound
	} else if err != nil {
		return fmt.Errorf("删除配置失败：%v", err)
	}
	return nil
}

// State 持久化“希望运行的配置”：active 非空表示期望运行。
//   - 在界面点击启动后写入 active；在界面点击停止时清空 active；
//   - 应用被停止 / 系统重启（SIGTERM 优雅退出）时保留 active，下次启动自动恢复。
type State struct {
	Version   int    `json:"version"`
	Active    string `json:"active"`
	UpdatedAt int64  `json:"updatedAt"`
}

// LoadState 读取状态文件；文件缺失或损坏时回退到默认状态，不阻塞启动。
func (s *Store) LoadState() State {
	st := State{Version: stateVersion}
	data, err := os.ReadFile(s.StatePath())
	if err != nil {
		return st
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return State{Version: stateVersion}
	}
	if st.Version == 0 {
		st.Version = stateVersion
	}
	return st
}

// SaveState 原子写入状态文件。
func (s *Store) SaveState(st State) error {
	st.Version = stateVersion
	st.UpdatedAt = time.Now().Unix()
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return err
	}
	return atomicWriteFile(s.StatePath(), data, 0o600)
}

// SetActive 更新 state.json 的 active 字段。
func (s *Store) SetActive(name string) error {
	st := s.LoadState()
	if st.Active == name {
		return nil
	}
	st.Active = name
	return s.SaveState(st)
}

// atomicWriteFile 同目录临时文件 + Sync + chmod + Rename：写入要么完整生效，要么不生效。
func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建目录失败：%v", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%v", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("写入失败：%v", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("同步失败：%v", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return fmt.Errorf("设置权限失败：%v", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("关闭文件失败：%v", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("替换文件失败：%v", err)
	}
	return nil
}
