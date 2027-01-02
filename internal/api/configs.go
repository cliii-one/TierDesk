package api

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"tierdesk/internal/easytier"
)

// configSummary 是配置列表里的单条摘要。
type configSummary struct {
	Name        string `json:"name"`
	NetworkName string `json:"networkName"`
	Hostname    string `json:"hostname"`
	DHCP        bool   `json:"dhcp"`
	IPv4        string `json:"ipv4"`
	PeersCount  int    `json:"peersCount"`
	WGEnabled   bool   `json:"wgEnabled"`
	WGListen    string `json:"wgListen,omitempty"`
	WGClients   int    `json:"wgClients"`
	UpdatedAt   int64  `json:"updatedAt"`
	Running     bool   `json:"running"`
	Error       string `json:"error,omitempty"`
}

// configDetail 是单个配置的详情（原文 + 表单模型）。
type configDetail struct {
	Name       string              `json:"name"`
	Toml       string              `json:"toml"`
	Form       easytier.FormConfig `json:"form"`
	ParseError string              `json:"parseError,omitempty"`
}

// configPayload 是新建/更新/预览的请求体。
type configPayload struct {
	Name string               `json:"name"`
	Form *easytier.FormConfig `json:"form"`
	TOML *string              `json:"toml"`
	// Restart 为 true 且目标配置正在运行时，保存后自动重启网络使新配置生效。
	Restart bool `json:"restart"`
	// 仅供表单合并；显式空串表示用户清空了底稿，不应回退到磁盘旧值。
	BaseTOML *string `json:"baseToml"`
}

// isRunningConfig 判断指定配置是否为当前正在运行的网络。
// 运行中的配置不允许修改、删除或预览，磁盘内容必须与运行态保持一致。
func (s *Server) isRunningConfig(name string) bool {
	snap := s.sup.Snapshot()
	return snap.Running && snap.Config == name
}

func (s *Server) handleListConfigs(w http.ResponseWriter, r *http.Request) {
	files, err := s.store.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	snap := s.sup.Snapshot()
	items := make([]configSummary, 0, len(files))
	for _, f := range files {
		item := configSummary{Name: f.Name, UpdatedAt: f.UpdatedAt.Unix(), Running: snap.Running && snap.Config == f.Name}
		if content, err := s.store.Read(f.Name); err != nil {
			item.Error = "读取配置失败"
		} else if form, err := easytier.FormFromToml(f.Name, content); err != nil {
			item.Error = err.Error()
		} else {
			item.NetworkName = form.NetworkName
			item.Hostname = form.Hostname
			item.DHCP = form.DHCP
			item.IPv4 = form.IPv4
			item.PeersCount = len(form.Peers)
			item.WGEnabled = form.WG.Enabled
			item.WGListen = form.WG.Listen
			item.WGClients = len(form.WG.Clients)
		}
		items = append(items, item)
	}
	// 运行中的配置始终排在列表最前面，其余保持按名称排序，方便一眼找到当前使用的配置。
	sort.SliceStable(items, func(i, j int) bool { return items[i].Running && !items[j].Running })
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := easytier.ValidateConfigName(name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	content, err := s.store.Read(name)
	if errors.Is(err, easytier.ErrConfigNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "配置不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	detail := configDetail{Name: name, Toml: content}
	form, err := easytier.FormFromToml(name, content)
	if err != nil {
		detail.ParseError = err.Error()
		detail.Form = easytier.FormConfig{Name: name}
	} else {
		detail.Form = form
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleCreateConfig(w http.ResponseWriter, r *http.Request) {
	var payload configPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" && payload.Form != nil {
		name = strings.TrimSpace(payload.Form.Name)
	}
	if err := easytier.ValidateConfigName(name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	if s.store.Exists(name) {
		writeError(w, http.StatusConflict, "conflict", "已存在同名配置，请更换配置名")
		return
	}
	switch {
	case payload.TOML != nil:
		if err := easytier.ValidateTomlDocument(*payload.TOML); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
			return
		}
		if err := s.store.Write(name, *payload.TOML); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"name": name, "toml": *payload.TOML})
	case payload.Form != nil:
		content, err := payload.buildFormToml(name, false)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
			return
		}
		if err := s.store.Write(name, content); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"name": name, "toml": content})
	default:
		writeError(w, http.StatusBadRequest, "invalid_body", "缺少配置内容（form 或 toml）")
	}
}

func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := easytier.ValidateConfigName(name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	if !s.store.Exists(name) {
		writeError(w, http.StatusNotFound, "not_found", "配置不存在")
		return
	}
	var payload configPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	var content string
	switch {
	case payload.TOML != nil:
		if err := easytier.ValidateTomlDocument(*payload.TOML); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
			return
		}
		content = *payload.TOML
	case payload.Form != nil:
		if !s.loadFormBase(w, name, &payload) {
			return
		}
		built, err := payload.buildFormToml(name, false)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
			return
		}
		content = built
	default:
		writeError(w, http.StatusBadRequest, "invalid_body", "缺少配置内容（form 或 toml）")
		return
	}
	// 运行中的配置由 Supervisor 统一处理“保存并重启”与失败回滚；
	// 未运行时只写盘，不触碰正在运行的其他配置。
	restarted, err := s.sup.UpdateConfig(name, content, payload.Restart)
	if errors.Is(err, easytier.ErrConfigRunning) {
		writeError(w, http.StatusConflict, "conflict", "配置正在运行，请使用保存并重启，或先停止后再修改")
		return
	}
	if err != nil {
		s.invalidateStatus()
		writeError(w, http.StatusInternalServerError, "restart_failed", err.Error())
		return
	}
	s.invalidateStatus()
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "toml": content, "restarted": restarted})
}

func (s *Server) handleDeleteConfig(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := easytier.ValidateConfigName(name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	if s.isRunningConfig(name) {
		writeError(w, http.StatusConflict, "conflict", "配置正在运行，请先停止后再删除")
		return
	}
	err := s.store.Delete(name)
	if errors.Is(err, easytier.ErrConfigNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "配置不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.invalidateStatus()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// loadFormBase 仅在没有高级编辑草稿时读取磁盘原文。显式提供的底稿也可以是
// 用户刚修正的内容，此时即使磁盘原文损坏，也允许继续用表单编辑。
func (s *Server) loadFormBase(w http.ResponseWriter, name string, payload *configPayload) bool {
	if payload.BaseTOML != nil {
		return true
	}
	content, err := s.store.Read(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return false
	}
	payload.BaseTOML = &content
	return true
}

// handlePreviewConfig 用表单生成 TOML 预览（不落盘），供“表单 → 高级 TOML”切换使用。
func (s *Server) handlePreviewConfig(w http.ResponseWriter, r *http.Request) {
	var payload configPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	if payload.Form == nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "缺少 form")
		return
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		name = strings.TrimSpace(payload.Form.Name)
	}
	if name != "" && easytier.ValidateConfigName(name) != nil {
		name = ""
	}
	if name != "" && s.store.Exists(name) && !s.loadFormBase(w, name, &payload) {
		return
	}
	// 预览只生成 TOML、不做严格校验：允许用户在表单尚未填完（例如缺少网络密钥）时
	// 切到“高级 TOML”继续编辑；真正保存时再由 Create/Update 严格校验。
	content, err := payload.buildFormToml(name, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"toml": content})
}

// handleParseConfig 把高级 TOML 解析为表单模型，供“高级 TOML → 表单”切换使用。
func (s *Server) handleParseConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TOML string `json:"toml"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	form, err := easytier.FormFromToml("", body.TOML)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"form": form})
}

// 预览和保存共用同一份底稿与合并规则。即使只是预览，也不能把解析失败
// 当成空配置，否则下一次切换到高级模式时将覆盖用户的原文。
func (p configPayload) buildFormToml(name string, preview bool) (string, error) {
	var existing map[string]any
	if p.BaseTOML != nil {
		var err error
		existing, err = easytier.ParseTomlMap(*p.BaseTOML)
		if err != nil {
			return "", err
		}
	}
	form := *p.Form
	form.Name = name
	// 表单不建模 [secure_mode]；从底稿识别凭证接入，避免 WireGuard 校验误报缺少网络密钥。
	if p.BaseTOML != nil {
		if base, err := easytier.FormFromToml(name, *p.BaseTOML); err == nil && base.CredentialMode {
			form.CredentialMode = true
		}
	}
	form.Normalize()
	if err := easytier.EnsureWGPrivateKey(&form); err != nil {
		return "", err
	}
	if !preview {
		if err := easytier.ValidateForm(form, false); err != nil {
			return "", err
		}
	}
	return easytier.BuildFormToml(name, form, existing)
}

// handleWGKeygen 生成一个新的 WireGuard 私钥（供“重新生成密钥”按钮使用）。
func (s *Server) handleWGKeygen(w http.ResponseWriter, r *http.Request) {
	key, err := easytier.GenerateWGPrivateKey()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"privateKey": key})
}
