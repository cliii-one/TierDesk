/* WireGuard 接入页：门户状态、客户端卡片、客户端配置/二维码弹窗。
   依赖 app.js 暴露的 window.ET 工具（api / esc / icon / toast / openModal / getStatus 等）。
   本文件只声明函数，不直接访问 ET（加载顺序 wg.js 在 app.js 之前）。 */
(function () {
  'use strict';

  var ENDPOINT_KEY = 'tierdesk.wg.endpoint';
  var rootEl = null;
  var lastHtml = '';
  var endpointValue = '';
  var endpointLoaded = false;

  /* ---------- 端点输入值（用户输入记忆到 localStorage，留空时由服务端自动推导） ---------- */
  function getEndpoint() {
    if (!endpointLoaded) {
      try {
        // 同一飞牛站点首次打开 TierDesk 时沿用原手填地址；主动清空后不再回退。
        var saved = localStorage.getItem(ENDPOINT_KEY);
        endpointValue = saved === null ? localStorage.getItem('et.wg.endpoint') || '' : saved;
      } catch (e) {
        endpointValue = '';
      }
      endpointLoaded = true;
    }
    return endpointValue;
  }

  function setEndpoint(value) {
    endpointValue = value;
    try {
      localStorage.setItem(ENDPOINT_KEY, value);
    } catch (e) {
      /* 隐私模式等场景无法写入 localStorage，忽略即可 */
    }
  }

  /**
   * 推导候选连接地址（IPv6 优先，其次 IPv4），仅用于占位提示与“快速填入”按钮。
   * 端口取门户监听端口；没有任何公网地址时返回空数组。
   */
  function endpointCandidates(status) {
    if (!status) return [];
    var portal = status.portal || {};
    var port = portalPort(portal);
    if (!port) return [];
    var ips = ET.nodePublicIps ? ET.nodePublicIps(status.node || {}) : { ipv4: '', ipv6: '' };
    var list = [];
    var v6 = String(ips.ipv6 || '').replace(/^\[|\]$/g, '');
    var v4 = String(ips.ipv4 || '');
    if (v6) list.push({ family: 'IPv6', value: '[' + v6 + ']:' + port });
    if (v4) list.push({ family: 'IPv4', value: v4 + ':' + port });
    return list;
  }

  function portalPort(portal) {
    var match = String(portal.listener || '').match(/:(\d+)\/?$/);
    return match ? match[1] : '';
  }

  function configQuery(client, extra) {
    var params = new URLSearchParams();
    params.set('client', client);
    var ep = getEndpoint().trim();
    if (ep) params.set('endpoint', ep);
    if (extra) {
      Object.keys(extra).forEach(function (k) {
        params.set(k, extra[k]);
      });
    }
    return params.toString();
  }

  function downloadUrlFor(client) {
    return 'api/wg/config?' + configQuery(client, { download: '1' });
  }

  /* ---------- 渲染 ---------- */
  function stateMeta(state) {
    var map = {
      online: ['在线', 'success'],
      offline: ['离线', 'neutral'],
      connecting: ['连接中', 'warning'],
      error: ['异常', 'danger'],
      unknown: ['未知', 'neutral']
    };
    return map[state] || map.unknown;
  }

  // 连接端点可能是公网 IPv6。只显示脱敏值，端口单独处理，避免误把端口当成地址段。
  function maskEndpoint(full) {
    if (!full) return '—';
    var match = full.match(/^\[([^\]]+)\](:\d+)$/);
    if (match) return '[' + ET.maskPublicIp(match[1]) + ']' + match[2];
    var ipv4 = full.match(/^(\d+(?:\.\d+){3})(:\d+)?$/);
    if (ipv4) return ET.maskPublicIp(ipv4[1]) + (ipv4[2] || '');
    return full.indexOf(':') !== full.lastIndexOf(':') ? ET.maskPublicIp(full) : full;
  }

  /** 设备列表按列对齐。手机换行时使用字段自身的标签，不依赖表头。 */
  function clientRow(client) {
    var meta = stateMeta(client.state);
    var name = ET.esc(client.name);
    var extra = [];
    if (client.tunnelIp && client.tunnelIp !== client.virtualIp) extra.push('隧道 IP：' + client.tunnelIp);
    if (Array.isArray(client.groups) && client.groups.length) extra.push('ACL：' + client.groups.join('、'));
    return '<article class="wg-device">' +
      '<div class="wg-identity"><span class="wg-client-ic">' + ET.icon('key') + '</span>' +
      '<span class="wg-client-title">' + name + '</span></div>' +
      '<span class="badge badge--' + meta[1] + '"><span class="dot"></span>' + meta[0] + '</span>' +
      '<div class="wg-field"><span>虚拟 IP</span><code>' + ET.esc(client.virtualIp || '—') + '</code></div>' +
      '<div class="wg-field"><span>连接端点</span><code>' + ET.esc(maskEndpoint(client.endpoint)) + '</code></div>' +
      '<div class="wg-actions"><button type="button" class="icon-btn" data-wg-action="view-config" data-client="' + name +
      '" aria-label="查看 ' + name + ' 的配置与二维码" title="查看配置与二维码">' + ET.icon('qr') + '</button>' +
      '<a class="icon-btn" data-download="' + name + '" href="' + ET.esc(downloadUrlFor(client.name)) +
      '" download="tierdesk-' + name + '.conf" aria-label="下载 ' + name + ' 的配置文件" title="下载配置文件">' + ET.icon('download') + '</a></div>' +
      (extra.length ? '<div class="wg-extra">' + ET.esc(extra.join(' · ')) + '</div>' : '') +
      (client.error ? '<div class="alert alert--danger">' + ET.esc(client.error) + '</div>' : '') + '</article>';
  }

  /** 门户概况只引用运行态，查询失败不能当作“零台在线”。 */
  function portalPanel(status, clients) {
    var portal = status.portal;
    var port = portalPort(portal);
    var online = clients.filter(function (c) { return c.state === 'online'; }).length;
    var stale = portal.error || status.stale || ET.state.pollFailures;
    var virtual = String((status.node || {}).ipv4_addr || '—').split('/')[0];
    return '<section class="card wg-portal"><div class="wg-portal-top">' + ET.icon('shield') +
      '<h2>接入门户</h2><span class="badge badge--' + (stale ? 'warning' : 'success') + '"><span class="dot"></span>' +
      (stale ? '状态待更新' : '已启用') + '</span></div>' +
      '<div class="wg-profile">' + ET.esc(status.config || '—') + '</div>' +
      '<dl class="wg-metrics"><div><dt>在线客户端</dt><dd>' + (stale ? '—' : online + ' / ' + clients.length) + '</dd></div>' +
      '<div><dt>UDP 端口</dt><dd>' + (port || '—') + '</dd></div>' +
      '<div><dt>本机虚拟 IP</dt><dd>' + ET.esc(virtual) + '</dd></div></dl></section>';
  }

  /** 地址仅显示一次；快速选项用地址族索引实时取值，不把明文写进标题或占位符。 */
  function endpointPanel(status) {
    var choices = endpointCandidates(status);
    var options = choices.map(function (c) {
      return '<button type="button" data-wg-ep="' + c.family + '">' + c.family + '</button>';
    }).join('');
    return '<section class="card wg-address"><div class="card-head"><h2 class="card-title">' + ET.icon('globe') +
      '手机连接地址</h2><span class="card-sub">用于二维码和配置下载</span></div>' +
      '<div class="wg-destination"><code id="wgCurrentEp"></code>' +
      '<button type="button" class="icon-btn" data-wg-action="toggle-current-ep"></button></div>' +
      '<div class="wg-options" role="group" aria-label="选择连接地址"><button type="button" data-wg-ep="auto">自动</button>' + options +
      '<button type="button" data-wg-ep="custom">' + ET.icon('edit', 'ic--sm') + '自定义</button></div>' +
      '<input id="wgEndpoint" hidden class="input mono" aria-label="自定义连接地址" inputmode="url" spellcheck="false" autocomplete="off" placeholder="域名或 IP，含端口" aria-describedby="wgEndpointHint">' +
      '<p class="field-hint" id="wgEndpointHint"></p></section>';
  }

  /** 一台设备也占满一行，操作始终靠右；接入说明按需展开，不把离线等同于故障。 */
  function devicePanel(portal, clients) {
    if (portal.error) return '<div class="alert alert--warning">暂时无法读取门户状态：' + ET.esc(portal.error) + '</div>';
    var rows = clients.length ? '<div class="wg-columns" aria-hidden="true"><span>设备名称</span><span>状态</span><span>虚拟 IP</span><span>连接端点</span><span>操作</span></div>' + clients.map(clientRow).join('') :
      '<div class="empty">' + ET.emptyArt('network', 'sm') + '<div class="empty-title">还没有客户端</div>' +
      '<p class="empty-desc">在配置中添加客户端，保存并重新启动网络后即可扫码接入。</p>' +
      '<button class="btn btn--secondary" type="button" data-wg-action="go-configs">前往配置</button></div>';
    return '<section class="card wg-devices"><div class="card-head"><h2 class="card-title">' + ET.icon('server') +
      '客户端 <span class="card-sub">' + clients.length + ' 台</span></h2>' +
      '<button type="button" class="btn btn--sm btn--ghost" data-wg-action="help" aria-expanded="false">' + ET.icon('info') + '如何接入</button></div>' +
      '<div class="wg-help" hidden>点击设备行的二维码图标，用 WireGuard 扫码后打开隧道。若仍离线，请确认手机能访问连接地址：IPv6 需允许 UDP 入站，内网测试可改用 NAS 局域网地址和端口。更改后请重新导入。</div>' + rows + '</section>';
  }

  function buildHtml(status) {
    var ET = window.ET;
    var head =
      '<div class="page-head"><div><h1>WireGuard 接入</h1>' +
      '<p class="page-sub">让手机等设备用 WireGuard 客户端访问 EasyTier 虚拟网络</p></div></div>';

    if (!status) {
      return head + '<div class="card"><div class="skeleton skeleton-lg"></div></div>';
    }

    // 1. 未运行：空态引导
    if (!status.running) {
      var startName = status.desiredConfig || status.config || '';
      var startBtn = startName
        ? '<button type="button" class="btn btn--primary" data-wg-action="start-config">' +
          ET.icon('refresh') +
          '<span>重启 ' +
          ET.esc(startName) +
          '</span></button>'
        : '';
      return (
        head +
        '<section class="card"><div class="empty">' +
        ET.emptyArt('shield') +
        '<div class="empty-title">内核未运行</div>' +
        '<div class="empty-desc">WireGuard 接入依赖正在运行的 EasyTier 内核。请先启动一个已经启用 WireGuard 接入的配置，再回到这里查看客户端状态、导出配置与二维码。</div>' +
        '<div class="empty-actions">' +
        startBtn +
        '<button type="button" class="btn btn--secondary" data-wg-action="go-configs">' +
        ET.icon('sliders') +
        '<span>去配置页</span></button>' +
        '</div></div></section>'
      );
    }

    // 2. 运行中但未启用门户
    var portal = status.portal;
    if (!portal || !portal.enabled) {
      return (
        head +
        '<section class="card"><div class="empty">' +
        ET.emptyArt('shield') +
        '<div class="empty-title">当前配置未启用 WireGuard 接入</div>' +
        '<div class="empty-desc">请先在配置页停止当前网络，再编辑配置：打开“WireGuard 接入”、添加客户端并填写网络密钥。保存并重新启动后，即可在这里导出配置与二维码。</div>' +
        '<div class="empty-actions">' +
        '<button type="button" class="btn btn--primary" data-wg-action="go-configs">' +
        ET.icon('sliders') +
        '<span>前往配置页</span></button>' +
        '</div></div></section>'
      );
    }

    var clients = Array.isArray(portal.clients) ? portal.clients : [];
    return head + '<div class="wg-layout">' + portalPanel(status, clients) + endpointPanel(status) +
      '</div>' + devicePanel(portal, clients);
  }

  var currentEpShown = false;
  var editing = false;

  /** 输入、切换与轮询都同步到同一个预览，下载与二维码始终使用同一份选择。 */
  function syncEndpointInput() {
    var input = document.getElementById('wgEndpoint');
    if (!input) return;
    var choices = endpointCandidates(ET.getStatus());
    var custom = getEndpoint().trim();
    var selected = choices.find(function (c) { return c.value === custom; });
    var mode = editing ? 'custom' : !custom ? 'auto' : selected ? selected.family : 'custom';
    var full = custom || (choices.length ? choices[0].value : '');
    input.hidden = !editing;
    if (editing && document.activeElement !== input) input.value = getEndpoint();
    if (!editing) input.value = '';
    rootEl.querySelectorAll('[data-wg-ep]').forEach(function (btn) {
      btn.setAttribute('aria-pressed', String(btn.dataset.wgEp === mode));
    });
    document.getElementById('wgCurrentEp').textContent = full ? (currentEpShown ? full : maskEndpoint(full)) : '暂未检测到地址';
    var toggle = rootEl.querySelector('[data-wg-action="toggle-current-ep"]');
    toggle.disabled = !full;
    toggle.setAttribute('aria-label', currentEpShown ? '隐藏当前地址' : '显示当前地址');
    toggle.innerHTML = ET.icon(currentEpShown ? 'eye-off' : 'eye');
    document.getElementById('wgEndpointHint').textContent = editing ? '输入域名:端口或 [IPv6]:端口，留空使用自动地址。' :
      !full ? '可手动填写手机能访问的地址和端口。' : custom ? '使用已保存的地址。选择「自动」可跟随公网地址变化。' :
      '自动选择 ' + choices[0].family + '，公网地址变更后需重新导入配置。';
    rootEl.querySelectorAll('[data-download]').forEach(function (link) {
      link.href = downloadUrlFor(link.dataset.download);
    });
  }

  function render() {
    if (!rootEl) return;
    var ET = window.ET;
    if (!ET) return;
    var status = ET.getStatus();
    var html = buildHtml(status);
    // 状态未变化不重绘：避免打断用户在输入框中的编辑。
    if (html === lastHtml) {
      syncEndpointInput();
      return;
    }
    var active = document.activeElement;
    var helpOpen = rootEl.querySelector('.wg-help:not([hidden])');
    var wasEndpoint = active && active.id === 'wgEndpoint';
    var caret = wasEndpoint ? active.selectionStart : null;
    rootEl.innerHTML = html;
    lastHtml = html;
    syncEndpointInput();
    if (helpOpen && rootEl.querySelector('.wg-help')) {
      rootEl.querySelector('.wg-help').hidden = false;
      rootEl.querySelector('[data-wg-action=help]').setAttribute('aria-expanded', 'true');
    }
    if (wasEndpoint) {
      var input = document.getElementById('wgEndpoint');
      if (input) {
        input.focus();
        if (caret !== null && caret !== undefined) {
          try {
            input.setSelectionRange(caret, caret);
          } catch (e) {
            /* 某些输入类型不支持 setSelectionRange，忽略 */
          }
        }
      }
    }
  }

  /* ---------- 客户端配置 / 二维码弹窗 ---------- */
  function openClientConfig(clientName) {
    var ET = window.ET;
    var query = configQuery(clientName);
    ET.api('api/wg/config?' + query)
      .then(function (data) {
        // 将本次解析出的地址固定到二维码，避免两次请求之间公网地址发生变化。
        var qrParams = new URLSearchParams(query);
        if (data.endpoint) qrParams.set('endpoint', data.endpoint);
        var qrUrl = 'api/wg/qr?' + qrParams;
        var body = document.createElement('div');
        body.innerHTML =
          '<div class="wg-endpoint-note">' +
          '<span class="wg-endpoint-ic">' + ET.icon('globe') + '</span>' +
          '<div class="wg-endpoint-body">' +
          '<span class="wg-endpoint-label">手机实际连接的地址（Endpoint）</span>' +
          '<code class="wg-endpoint-value"></code>' +
          '<span class="field-hint wg-endpoint-tip"></span>' +
          '</div>' +
          '</div>' +
          '<div class="wg-config-layout">' +
          '<div>' +
          '<p class="field-hint" style="margin-bottom:8px">客户端 <strong></strong> 的 WireGuard 配置（已替换 Endpoint，并自动加入当前 EasyTier 虚拟网段）</p>' +
          '<pre class="wg-conf"></pre>' +
          '</div>' +
          '<div class="wg-qr-box">' +
          '<img class="wg-qr-img" alt="" loading="lazy" />' +
          '<ol class="wg-steps">' +
          '<li><span class="wg-step-num">1</span><span>手机安装 WireGuard 客户端，扫码添加隧道（或导入左侧配置）。</span></li>' +
          '<li><span class="wg-step-num">2</span><span>在手机 App 中打开该隧道的开关；仅添加不开启不会在线。</span></li>' +
          '<li><span class="wg-step-num">3</span><span>确认 Endpoint 可达：同 Wi-Fi 用 NAS 内网 IP:端口；外网需放行/转发 UDP 端口 <span class="mono wg-port"></span>，或使用公网 IPv6 / DDNS（路由器需允许入站）。</span></li>' +
          '<li><span class="wg-step-num">4</span><span>连接建立后等待 10~30 秒再刷新本页，状态应变为“在线”。</span></li>' +
          '</ol>' +
          '</div>' +
          '</div>';
        body.querySelector('strong').textContent = clientName;
        body.querySelector('.wg-conf').textContent = data.config || '';
        body.querySelector('.wg-endpoint-value').textContent = data.endpoint || '—';
        // 按 Endpoint 地址族给出针对性提示（IPv6 需要路由器放行入站与 DDNS 习惯）
        var epText = String(data.endpoint || '');
        body.querySelector('.wg-endpoint-tip').textContent = epText.charAt(0) === '['
          ? '当前 Endpoint 为 IPv6：请确认手机所在网络支持 IPv6，且路由器防火墙已放行该 UDP 端口入站；IPv6 前缀变化时建议填写 IPv6 DDNS。同 Wi-Fi 测试可改用 NAS 内网 IP:端口。'
          : '同 Wi-Fi 请改用 NAS 内网 IP:端口后重新生成二维码；外网访问需在路由器把 UDP 端口转发到 NAS。手机 WireGuard App 需打开隧道开关，等待 10~30 秒再刷新本页。';
        var img = body.querySelector('.wg-qr-img');
        img.src = qrUrl;
        img.alt = '客户端 ' + clientName + ' 的 WireGuard 配置二维码';
        var port = String(data.endpoint || '').split(':').pop() || '';
        body.querySelector('.wg-port').textContent = port || '—';

        // 右上角 X 已可关闭弹窗，去掉重复的“关闭”；下载入口保留在客户端卡片上，弹窗内不再重复放“下载 .conf”
        var footer = document.createElement('div');
        footer.innerHTML =
          '<button type="button" class="btn btn--primary" data-modal-action="copy">' +
          ET.icon('copy') +
          '<span>复制配置</span></button>';

        ET.openModal({
          title: 'WireGuard 客户端 · ' + clientName,
          body: body,
          footer: footer,
          size: 'wide',
          onMount: function () {
            footer
              .querySelector('[data-modal-action="copy"]')
              .addEventListener('click', function () {
                ET.copyText(data.config || '', 'WireGuard 配置已复制');
              });
          }
        });
      })
      .catch(function (err) {
        ET.toast(err.message || '获取客户端配置失败', 'error');
        if (err.code === 'endpoint_required' || err.code === 'invalid_endpoint') {
          var input = document.getElementById('wgEndpoint');
          if (input) { editing = true; syncEndpointInput(); input.focus(); }
        }
      });
  }

  /* ---------- 事件 ---------- */
  function onRootClick(e) {
    var epBtn = e.target.closest('[data-wg-ep]');
    if (epBtn) {
      var mode = epBtn.dataset.wgEp;
      var candidate = endpointCandidates(ET.getStatus()).find(function (c) { return c.family === mode; });
      editing = mode === 'custom' && !editing;
      currentEpShown = false;
      if (mode === 'auto') setEndpoint('');
      else if (candidate) setEndpoint(candidate.value);
      syncEndpointInput();
      if (editing) document.getElementById('wgEndpoint').focus();
      return;
    }
    var target = e.target && e.target.closest ? e.target.closest('[data-wg-action]') : null;
    if (!target) return;
    var action = target.getAttribute('data-wg-action');
    var status = ET.getStatus() || {};
    if (action === 'toggle-current-ep') {
      currentEpShown = !currentEpShown;
      syncEndpointInput();
    } else if (action === 'help') {
      var help = rootEl.querySelector('.wg-help');
      help.hidden = !help.hidden;
      target.setAttribute('aria-expanded', String(!help.hidden));
    } else if (action === 'go-configs') {
      ET.switchTab('configs');
    } else if (action === 'start-config') {
      var startName = status.desiredConfig || status.config || '';
      if (startName) ET.startConfig(startName);
    } else if (action === 'view-config') {
      openClientConfig(target.getAttribute('data-client') || '');
    }
  }

  function onRootInput(e) {
    if (e.target && e.target.id === 'wgEndpoint') {
      setEndpoint(e.target.value);
      syncEndpointInput();
    }
  }

  window.WG = {
    init: function (root) {
      rootEl = root;
      if (!rootEl) return;
      rootEl.addEventListener('click', onRootClick);
      rootEl.addEventListener('input', onRootInput);
    },
    // 离开页面后重新遮盖地址，避免切回时还保留明文。
    hideAddress: function () { currentEpShown = editing = false; syncEndpointInput(); },
    render: render
  };
})();
