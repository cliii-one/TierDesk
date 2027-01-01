/* ==========================================================================
   临时凭证页：为访客生成限时、可撤销的 EasyTier 接入凭证。
   - 生成与撤销需要管理员权限（由后端统一网关鉴权）；
   - 凭证密钥只在生成时返回一次，列表不包含密钥，页面只在本次生成后展示；
   - 网络未运行时后端返回 409，这里展示引导而不是报错。
   ========================================================================== */
(function () {
  'use strict';

  var ET = window.ET;

  var rootEl = null;
  var lastHtml = '';

  // 页面状态：列表、生成结果、加载与错误。
  var state = {
    loaded: false,
    loading: false,
    items: [],
    error: '',
    generated: null, // 刚生成的凭证（含只显示一次的密钥）
    busy: false
  };

  // 表单状态：轮询重绘时保留用户输入，避免输入框被清空。
  var form = {
    ttl: '3600',
    groups: '',
    cidrs: '',
    reusable: true,
    allowRelay: false
  };

  /** 有效期选项：覆盖常见访客场景，避免手填秒数出错。 */
  var TTL_OPTIONS = [
    { value: '3600', label: '1 小时' },
    { value: '21600', label: '6 小时' },
    { value: '86400', label: '1 天' },
    { value: '604800', label: '7 天' },
    { value: '2592000', label: '30 天' }
  ];

  function statusRunning() {
    var st = ET.getStatus();
    return !!(st && st.running);
  }

  /** 把剩余秒数转成中文时长，过期返回“已过期”。 */
  function remainingText(expiryUnix) {
    var left = Number(expiryUnix) - Math.floor(Date.now() / 1000);
    if (!isFinite(left) || left <= 0) return '已过期';
    var days = Math.floor(left / 86400);
    var hours = Math.floor((left % 86400) / 3600);
    var mins = Math.floor((left % 3600) / 60);
    if (days > 0) return '剩余 ' + days + ' 天 ' + hours + ' 小时';
    if (hours > 0) return '剩余 ' + hours + ' 小时 ' + mins + ' 分钟';
    return '剩余 ' + mins + ' 分钟';
  }

  /** 分组或网段输入：支持逗号、中文逗号、空格分隔。 */
  function splitList(value) {
    return String(value || '')
      .split(/[,，\s]+/)
      .map(function (s) { return s.trim(); })
      .filter(function (s) { return s.length > 0; });
  }

  /** 生成表单卡片：有效期、分组、可复用、允许中继、允许代理网段。 */
  function generatePanel() {
    var options = TTL_OPTIONS.map(function (opt) {
      return '<option value="' + opt.value + '"' + (form.ttl === opt.value ? ' selected' : '') + '>' + opt.label + '</option>';
    }).join('');
    return (
      '<section class="card cred-form-card">' +
      '<div class="card-head"><h2 class="card-title">' + ET.icon('key') + '生成临时凭证</h2></div>' +
      '<div class="form-stack">' +
      '<label class="field"><span class="field-label">有效期</span>' +
      '<select class="select" id="credTtl" aria-label="凭证有效期">' + options + '</select>' +
      '<span class="field-hint">到期后凭证自动失效，访客无法再接入。</span></label>' +
      '<label class="field"><span class="field-label">ACL 分组（可选）</span>' +
      '<input class="input" id="credGroups" type="text" placeholder="如 staff, guest" value="' + ET.esc(form.groups) + '" autocomplete="off" spellcheck="false" />' +
      '<span class="field-hint">用于配合 ACL 规则限制访客可访问的范围；留空表示不分组。</span></label>' +
      '<label class="field"><span class="field-label">允许代理的网段（可选）</span>' +
      '<input class="input" id="credCidrs" type="text" placeholder="如 192.168.1.0/24" value="' + ET.esc(form.cidrs) + '" autocomplete="off" spellcheck="false" />' +
      '<span class="field-hint">限制该凭证可代理的子网网段，多个用逗号分隔。</span></label>' +
      '<div class="switch-row"><div class="switch-text"><div class="switch-title">可重复使用</div>' +
      '<div class="switch-desc">关闭后该凭证只能被一个访客接入，适合一对一分享。</div></div>' +
      '<label class="switch"><input type="checkbox" id="credReusable" ' + (form.reusable ? 'checked ' : '') +
      'aria-label="可重复使用" /><span class="slider"></span></label></div>' +
      '<div class="switch-row"><div class="switch-text"><div class="switch-title">允许中继</div>' +
      '<div class="switch-desc">允许该访客的流量经由本节点中转。</div></div>' +
      '<label class="switch"><input type="checkbox" id="credAllowRelay" ' + (form.allowRelay ? 'checked ' : '') +
      'aria-label="允许中继" /><span class="slider"></span></label></div>' +
      '<div><button type="button" class="btn btn--primary" data-cred-action="generate"' +
      (state.busy ? ' disabled' : '') + '>' + ET.icon(state.busy ? 'refresh' : 'plus') +
      '<span>' + (state.busy ? '生成中…' : '生成凭证') + '</span></button></div>' +
      '</div></section>'
    );
  }

  /** 刚生成的凭证：密钥只显示这一次，给出醒目的提示与复制入口。 */
  function generatedPanel() {
    var g = state.generated;
    if (!g) return '';
    return (
      '<section class="card cred-result-card">' +
      '<div class="card-head"><h2 class="card-title">' + ET.icon('check') + '新凭证已生成</h2>' +
      '<button type="button" class="icon-btn" data-cred-action="dismiss" aria-label="关闭提示" data-tip="关闭">' + ET.icon('x') + '</button></div>' +
      '<div class="cred-secret-box">' +
      '<div class="cred-secret-row"><span class="cred-secret-label">凭证 ID</span>' +
      '<code class="cred-secret-value">' + ET.esc(g.credentialId) + '</code></div>' +
      '<div class="cred-secret-row"><span class="cred-secret-label">凭证密钥</span>' +
      '<code class="cred-secret-value cred-secret-value--secret">' + ET.esc(g.credentialSecret) + '</code></div>' +
      '</div>' +
      '<div class="cred-result-actions">' +
      '<button type="button" class="btn btn--primary btn--sm" data-cred-action="copy-secret">' + ET.icon('copy') + '<span>复制密钥</span></button>' +
      '<button type="button" class="btn btn--secondary btn--sm" data-cred-action="copy-id">' + ET.icon('copy') + '<span>复制凭证 ID</span></button>' +
      '</div>' +
      '<p class="cred-warn">' + ET.icon('alert', 'ic--sm') +
      '<span>密钥只在这里显示一次，关闭或刷新后无法再次查看，请立即复制并发送给访客。</span></p>' +
      '</section>'
    );
  }

  /** 单条凭证行：ID、分组、到期时间与剩余、指纹、撤销按钮。 */
  function credentialRow(item) {
    var groups = Array.isArray(item.groups) && item.groups.length
      ? item.groups.map(function (g) { return '<span class="badge badge--neutral">' + ET.esc(g) + '</span>'; }).join('')
      : '<span class="cred-muted">未分组</span>';
    var fp = item.fingerprint ? String(item.fingerprint).slice(0, 12) : '';
    var expired = Number(item.expiryUnix) * 1000 <= Date.now();
    return (
      '<li class="cred-item' + (expired ? ' cred-item--expired' : '') + '">' +
      '<div class="cred-item-main">' +
      '<code class="cred-id" data-tip="' + ET.esc(item.credentialId) + '">' + ET.esc(item.credentialId) + '</code>' +
      '<div class="cred-meta">' +
      '<span class="cred-expiry">' + ET.esc(ET.fmt.fmtDateTime(item.expiryUnix)) +
      ' · ' + ET.esc(remainingText(item.expiryUnix)) + '</span>' +
      '<span class="cred-tags">' + groups +
      (item.reusable ? '<span class="badge badge--neutral">可复用</span>' : '<span class="badge badge--warning">一次性</span>') +
      (fp ? '<span class="cred-fp" data-tip="公钥指纹">指纹 ' + ET.esc(fp) + '</span>' : '') +
      '</span></div></div>' +
      '<button type="button" class="btn btn--ghost btn--sm cred-revoke" data-cred-action="revoke" data-id="' +
      ET.esc(item.credentialId) + '">' + ET.icon('trash') + '<span>撤销</span></button>' +
      '</li>'
    );
  }

  /** 凭证列表卡片：加载、空态、错误三种状态都在卡片内呈现。 */
  function listPanel() {
    var body;
    if (state.loading && !state.loaded) {
      body = '<div class="skeleton skeleton-lg"></div>';
    } else if (state.error) {
      body = '<div class="empty"><div class="empty-title">读取凭证失败</div>' +
        '<div class="empty-desc">' + ET.esc(state.error) + '</div>' +
        '<div class="empty-actions"><button type="button" class="btn btn--primary" data-cred-action="refresh">' +
        ET.icon('refresh') + '<span>重试</span></button></div></div>';
    } else if (!state.items.length) {
      body = '<div class="empty">' + ET.emptyArt('shield') +
        '<div class="empty-title">暂无有效凭证</div>' +
        '<div class="empty-desc">在左侧生成一条临时凭证，把凭证密钥发给访客即可接入网络，无需分享永久网络密钥。</div></div>';
    } else {
      body = '<ul class="cred-list">' + state.items.map(credentialRow).join('') + '</ul>';
    }
    return (
      '<section class="card cred-list-card">' +
      '<div class="card-head"><h2 class="card-title">' + ET.icon('shield') + '当前有效凭证</h2>' +
      '<span class="cred-count">' + (state.loaded ? state.items.length + ' 条' : '') + '</span></div>' +
      body + '</section>'
    );
  }

  /** 页面整体：未运行时给出引导；运行中展示生成表单与凭证列表。 */
  function buildHtml() {
    var head =
      '<div class="page-head"><div><h1>临时凭证</h1>' +
      '<p class="page-sub">为访客生成限时、可撤销的接入凭证，不必分享网络密钥</p></div></div>';
    var st = ET.getStatus();
    if (!st) {
      return head + '<div class="card"><div class="skeleton skeleton-lg"></div></div>';
    }
    if (!st.running) {
      return (
        head +
        '<section class="card"><div class="empty">' + ET.emptyArt('shield') +
        '<div class="empty-title">内核未运行</div>' +
        '<div class="empty-desc">临时凭证依赖正在运行的 EasyTier 内核。请先启动一个网络，再回到这里生成访客凭证。</div>' +
        '<div class="empty-actions"><button type="button" class="btn btn--primary" data-cred-action="go-configs">' +
        ET.icon('sliders') + '<span>去配置页</span></button></div></div></section>'
      );
    }
    return head + generatedPanel() +
      '<div class="cred-layout">' + generatePanel() + listPanel() + '</div>';
  }

  function render() {
    if (!rootEl || !ET) return;
    var html = buildHtml();
    if (html === lastHtml) return;
    rootEl.innerHTML = html;
    lastHtml = html;
  }

  /** 拉取凭证列表；网络未运行时清空列表并提示。 */
  async function load() {
    if (!statusRunning()) {
      state.items = [];
      state.error = '';
      state.loaded = true;
      render();
      return;
    }
    if (state.loading) return;
    state.loading = true;
    try {
      var data = await ET.api('api/credentials');
      state.items = Array.isArray(data.items) ? data.items : [];
      state.error = '';
    } catch (e) {
      state.error = e.message || '读取凭证失败';
    } finally {
      state.loading = false;
      state.loaded = true;
      render();
    }
  }

  /** 收集表单输入到内存，重绘后仍然保留。 */
  function syncForm() {
    var ttl = document.getElementById('credTtl');
    var groups = document.getElementById('credGroups');
    var cidrs = document.getElementById('credCidrs');
    var reusable = document.getElementById('credReusable');
    var relay = document.getElementById('credAllowRelay');
    if (ttl) form.ttl = ttl.value;
    if (groups) form.groups = groups.value;
    if (cidrs) form.cidrs = cidrs.value;
    if (reusable) form.reusable = reusable.checked;
    if (relay) form.allowRelay = relay.checked;
  }

  async function generate() {
    if (state.busy) return;
    syncForm();
    state.busy = true;
    render();
    try {
      var payload = {
        ttlSeconds: parseInt(form.ttl, 10) || 3600,
        groups: splitList(form.groups),
        allowedProxyCidrs: splitList(form.cidrs),
        reusable: form.reusable,
        allowRelay: form.allowRelay
      };
      var created = await ET.api('api/credentials', { method: 'POST', body: payload });
      state.generated = created;
      ET.toast('临时凭证已生成，请立即复制密钥', 'success');
      await load();
    } catch (e) {
      ET.toast(e.message || '生成凭证失败', 'error');
    } finally {
      state.busy = false;
      render();
    }
  }

  async function revoke(id) {
    if (!id) return;
    var ok = await ET.confirm({
      title: '撤销临时凭证',
      message: '撤销后该凭证立即失效，使用它的访客将无法继续接入。确定撤销吗？',
      confirmText: '撤销',
      danger: true
    });
    if (!ok) return;
    try {
      await ET.api('api/credentials/' + encodeURIComponent(id), { method: 'DELETE' });
      ET.toast('凭证已撤销', 'success');
      if (state.generated && state.generated.credentialId === id) state.generated = null;
      await load();
    } catch (e) {
      ET.toast(e.message || '撤销失败', 'error');
    }
  }

  function onRootClick(e) {
    var target = e.target && e.target.closest ? e.target.closest('[data-cred-action]') : null;
    if (!target) return;
    var action = target.getAttribute('data-cred-action');
    if (action === 'generate') generate();
    else if (action === 'revoke') revoke(target.getAttribute('data-id'));
    else if (action === 'refresh') { state.loaded = false; load(); }
    else if (action === 'dismiss') { state.generated = null; render(); }
    else if (action === 'copy-secret' && state.generated) ET.copyText(state.generated.credentialSecret, '凭证密钥已复制');
    else if (action === 'copy-id' && state.generated) ET.copyText(state.generated.credentialId, '凭证 ID 已复制');
    else if (action === 'go-configs' && ET.switchTab) ET.switchTab('configs');
  }

  function onRootInput(e) {
    if (e.target && /^(credTtl|credGroups|credCidrs|credReusable|credAllowRelay)$/.test(e.target.id)) syncForm();
  }

  window.Credentials = {
    init: function (root) {
      rootEl = root;
      if (!rootEl) return;
      rootEl.addEventListener('click', onRootClick);
      rootEl.addEventListener('input', onRootInput);
      rootEl.addEventListener('change', onRootInput);
    },
    render: function () {
      render();
      load();
    },
    // 状态刷新（启停网络）后重新判断是否可管理凭证。
    refresh: function () {
      if (!rootEl) return;
      if (!statusRunning()) {
        state.items = [];
        state.generated = null;
        state.error = '';
        lastHtml = '';
      }
      render();
      if (statusRunning()) load();
    }
  };
})();
