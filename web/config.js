/* 配置页与配置编辑弹窗：配置卡片列表、表单/高级 TOML 双模式编辑、确认弹窗。
   依赖 core.js 暴露的 window.ET；页面跳转与运行控制（switchTab/startConfig 等）由 app.js 提供。 */
(function () {
  'use strict';

  var ET = window.ET;
  var state = ET.state;
  var esc = ET.esc;
  var icon = ET.icon;

  function qs(sel, root) {
    return (root || document).querySelector(sel);
  }

  function qsa(sel, root) {
    return Array.prototype.slice.call((root || document).querySelectorAll(sel));
  }

  /* ---------- 表单模型 ---------- */
  // flags 布尔开关分组：字段名与后端 FlagsForm 的 JSON 字段一致。
  // 默认值原则：正向优化开关默认启用（延迟优先、多线程、私有模式、加密、IPv6、绑定网卡、KCP/QUIC 代理、UDP FEC），
  // 限制/禁用类开关默认关闭，方便新手开箱即用；与后端 DefaultFormConfig 保持一致。
  var FLAG_BOOL_DEFAULTS = {
    latencyFirst: true, multiThread: true, privateMode: true, enableEncryption: true,
    enableIpv6: true, bindDevice: true, enableKcpProxy: true, enableQuicProxy: true, enableUdpFec: true
  };
  var FLAG_BOOL_GROUPS = [
    {
      title: '基础与协议',
      items: [
        { key: 'latencyFirst', label: '延迟优先', desc: '优先选择低延迟路径转发流量' },
        { key: 'multiThread', label: '多线程', desc: '使用多线程运行时；更耗 CPU，低功耗设备可关闭' },
        { key: 'privateMode', label: '私有模式', desc: '拒绝不同网络名称或密钥的节点经本节点握手与中转' },
        { key: 'enableEncryption', label: '启用加密', desc: '加密节点间通信（双方需一致）' },
        { key: 'acceptDns', label: '魔法 DNS', desc: '用 <主机名>.et.net 访问节点；会修改系统 DNS，谨慎开启' },
        { key: 'noTun', label: '不创建 TUN 设备（no-tun）', desc: '不创建虚拟网卡，适合仅被访问的场景' },
        { key: 'enableIpv6', label: '启用 IPv6', desc: '允许 IPv6 通信' },
        { key: 'bindDevice', label: '绑定物理网卡', desc: '将出站连接绑定到物理网卡，避免路由冲突' },
        { key: 'enableExitNode', label: '允许作为出口节点', desc: '允许其他节点把全部流量转发到本节点出口' }
      ]
    },
    {
      title: 'P2P 与 NAT 穿透',
      items: [
        { key: 'disableP2p', label: '禁用自动 P2P', desc: '不主动建立普通 P2P（仍可与 need-p2p 节点直连）' },
        { key: 'p2pOnly', label: '仅 P2P 通信', desc: '只与已建立 P2P 直连的对端通信' },
        { key: 'lazyP2p', label: '延迟建立 P2P', desc: '仅在有流量需要时才尝试建立 P2P' },
        { key: 'needP2p', label: '主动请求 P2P', desc: '即使对端启用 lazy-p2p，也主动建立 P2P' },
        { key: 'disableUpnp', label: '禁用 UPnP', desc: '不通过 UPnP / NAT-PMP 映射端口' },
        { key: 'disableTcpHolePunching', label: '禁用 TCP 打洞', desc: '关闭 TCP 打洞' },
        { key: 'disableUdpHolePunching', label: '禁用 UDP 打洞', desc: '关闭 UDP 打洞' },
        { key: 'disableSymHolePunching', label: '禁用对称 NAT 打洞', desc: '关闭对称型 NAT（NAT4）的特殊 UDP 打洞' }
      ]
    },
    {
      title: '代理与加速',
      items: [
        { key: 'enableKcpProxy', label: '启用 KCP 代理', desc: '用 KCP 代理 TCP 流，改善丢包网络的延迟与吞吐' },
        { key: 'enableQuicProxy', label: '启用 QUIC 代理', desc: '用 QUIC 代理 TCP 流，改善丢包网络的延迟与吞吐' },
        { key: 'enableUdpFec', label: '启用 UDP FEC', desc: '为 UDP 连接启用前向纠错（仅需一端开启）' }
      ]
    }
  ];

  function flagBoolKeys() {
    var keys = [];
    FLAG_BOOL_GROUPS.forEach(function (group) {
      group.items.forEach(function (item) { keys.push(item.key); });
    });
    return keys;
  }

  function defaultFlags() {
    var flags = {};
    flagBoolKeys().forEach(function (key) { flags[key] = !!FLAG_BOOL_DEFAULTS[key]; });
    return flags;
  }

  function defaultForm(hostname) {
    return {
      name: '',
      networkName: '',
      networkSecret: '',
      hostname: hostname || '',
      dhcp: true,
      dhcpCidr: '',
      ipv4: '',
      ipv6: '',
      dhcpv6: false,
      dhcpv6Cidr: '',
      peers: [],
      listeners: ['tcp://0.0.0.0:11010', 'udp://0.0.0.0:11010'],
      proxyNetworks: [],
      portForwards: [],
      flags: defaultFlags(),
      wg: { enabled: false, listen: '0.0.0.0:11013', privateKey: '', clients: [], legacy: false }
    };
  }

  /** 补齐后端返回表单可能缺失的字段，保证前端渲染安全。 */
  function ensureFormShape(raw) {
    var f = raw && typeof raw === 'object' ? raw : {};
    var out = {
      name: f.name || '',
      networkName: f.networkName || '',
      networkSecret: f.networkSecret || '',
      hostname: f.hostname || '',
      dhcp: typeof f.dhcp === 'boolean' ? f.dhcp : true,
      dhcpCidr: f.dhcpCidr || '',
      ipv4: f.ipv4 || '',
      ipv6: f.ipv6 || '',
      dhcpv6: !!f.dhcpv6,
      dhcpv6Cidr: f.dhcpv6Cidr || '',
      peers: Array.isArray(f.peers) ? f.peers.slice() : [],
      listeners: Array.isArray(f.listeners) ? f.listeners.slice() : [],
      proxyNetworks: Array.isArray(f.proxyNetworks) ? f.proxyNetworks.slice() : [],
      portForwards: Array.isArray(f.portForwards) ? f.portForwards.map(function (x) { return { proto: x.proto || 'tcp', bindAddr: x.bindAddr || '', dstAddr: x.dstAddr || '', comment: x.comment || '' }; }) : [],
      flags: defaultFlags(),
      wg: { enabled: false, listen: '', privateKey: '', clients: [], legacy: false }
    };
    var fl = f.flags || {};
    flagBoolKeys().forEach(function (key) {
      out.flags[key] = typeof fl[key] === 'boolean' ? fl[key] : !!FLAG_BOOL_DEFAULTS[key];
    });
    var wg = f.wg || {};
    out.wg = {
      enabled: !!wg.enabled,
      listen: wg.listen || '',
      privateKey: wg.privateKey || '',
      clients: Array.isArray(wg.clients)
        ? wg.clients.map(function (c) {
            var groups = c && Array.isArray(c.groups) ? c.groups.slice() : [];
            return { name: (c && c.name) || '', virtualIp: (c && (c.virtualIp || c.virtual_ip)) || '', groups: groups };
          })
        : [],
      legacy: !!wg.legacy
    };
    return out;
  }

  /* ---------- 表单 HTML 片段 ---------- */
  /** 端口转发行：协议 + 本机监听地址 + 虚拟网内目标地址 + 删除按钮。 */
  function portForwardRowHtml(pf) {
    var f = pf || {};
    var proto = (f.proto || 'tcp').toLowerCase();
    return (
      '<div class="pf-row">' +
      '<select class="select pf-proto" aria-label="转发协议">' +
      '<option value="tcp"' + (proto !== 'udp' ? ' selected' : '') + '>TCP</option>' +
      '<option value="udp"' + (proto === 'udp' ? ' selected' : '') + '>UDP</option>' +
      '</select>' +
      '<input class="input pf-bind" type="text" placeholder="本机监听，如 0.0.0.0:5666" aria-label="本机监听地址" value="' +
      esc(f.bindAddr || '') + '" autocomplete="off" spellcheck="false" />' +
      '<input class="input pf-dst" type="text" placeholder="目标地址，如 10.10.100.1:5666" aria-label="虚拟网内目标地址" value="' +
      esc(f.dstAddr || '') + '" autocomplete="off" spellcheck="false" />' +
      '<input class="input pf-comment" type="text" placeholder="备注（可选），如 NAS 管理页面" aria-label="备注" maxlength="100" value="' +
      esc(f.comment || '') + '" autocomplete="off" spellcheck="false" />' +
      '<button type="button" class="icon-btn" data-form-action="remove-forward" aria-label="删除该端口转发" data-tip="删除该端口转发">' +
      icon('trash') +
      '</button>' +
      '</div>'
    );
  }

  /** 子网代理行：源网段 + 可选映射目标网段 + 删除按钮。 */
  function proxyRowHtml(entry) {
    var parts = String(entry || '').split('->');
    var cidr = (parts[0] || '').trim();
    var mapped = parts.length > 1 ? parts.slice(1).join('->').trim() : '';
    return (
      '<div class="proxy-row">' +
      '<input class="input proxy-cidr" type="text" placeholder="源网段，如 192.168.1.0/24" aria-label="子网代理源网段" value="' +
      esc(cidr) +
      '" autocomplete="off" spellcheck="false" />' +
      '<input class="input proxy-mapped" type="text" placeholder="映射网段（可选），如 10.8.0.0/24" aria-label="映射目标网段" value="' +
      esc(mapped) +
      '" autocomplete="off" spellcheck="false" />' +
      '<button type="button" class="icon-btn" data-form-action="remove-proxy" aria-label="删除该子网代理" data-tip="删除该子网代理">' +
      icon('trash') +
      '</button>' +
      '</div>'
    );
  }

  /* ---------- 对端节点 / 监听地址：协议选择 + 地址输入（与端口转发行风格一致） ---------- */
  // 协议列表与地址格式提示，顺序对齐 EasyTier v2.7.2 官方协议表。
  var PEER_PROTOCOLS = [
    { value: 'tcp', hint: '主机:端口，如 public.easytier.top:11010' },
    { value: 'udp', hint: '主机:端口，如 1.2.3.4:11010' },
    { value: 'ws', hint: '主机:端口，如 example.com:11011/ws' },
    { value: 'wss', hint: '主机:端口，如 example.com:11012/ws' },
    { value: 'wg', hint: '主机:端口，如 example.com:11011' },
    { value: 'quic', hint: '主机:端口，如 example.com:11012' },
    { value: 'faketcp', hint: '主机:端口，如 example.com:11010' },
    { value: 'derp', hint: 'DERP 中继，如 relay.example.com:443' },
    { value: 'http', hint: '发现地址，如 discovery.example.com/peer' },
    { value: 'https', hint: '发现地址，如 discovery.example.com/peer' },
    { value: 'txt', hint: '域名（查询 TXT 记录），如 example.com' },
    { value: 'srv', hint: '域名（查询 SRV 记录），如 example.com' },
    { value: 'ring', hint: '本机 ring 实例名，如 local' },
    { value: 'unix', hint: 'Socket 绝对路径，如 /tmp/easytier.sock' }
  ];
  var LISTENER_PROTOCOLS = [
    { value: 'tcp', hint: '监听地址，如 0.0.0.0:11010' },
    { value: 'udp', hint: '监听地址，如 0.0.0.0:11010' },
    { value: 'ws', hint: '监听地址，如 0.0.0.0:11011' },
    { value: 'wss', hint: '监听地址，如 0.0.0.0:11012' },
    { value: 'wg', hint: '监听地址，如 0.0.0.0:11011' },
    { value: 'quic', hint: '监听地址，如 0.0.0.0:11012' },
    { value: 'faketcp', hint: '监听地址，如 0.0.0.0:11013' },
    { value: 'ring', hint: '本机 ring 实例名，如 local' },
    { value: 'unix', hint: 'Socket 绝对路径，如 /tmp/easytier.sock' },
    { value: 'port', label: '自动端口', hint: '端口号，如 11010（自动展开多协议监听）' }
  ];

  function endpointProtocols(kind) {
    return kind === 'listener' ? LISTENER_PROTOCOLS : PEER_PROTOCOLS;
  }

  /** 组装协议的 label / hint，并兼容下拉列表未收录的未知协议值。 */
  function protocolChoices(kind, selected) {
    var list = endpointProtocols(kind).map(function (item) {
      return { value: item.value, label: item.label || item.value, hint: item.hint || '' };
    });
    if (!list.some(function (item) { return item.value === selected; })) {
      list.push({ value: selected, label: selected, hint: '' });
    }
    return list;
  }

  /** 取协议对应的地址输入框占位提示。 */
  function endpointHint(kind, proto) {
    var hit = endpointProtocols(kind).filter(function (item) { return item.value === proto; })[0];
    return hit ? hit.hint : '';
  }

  /** 生成一行“协议下拉 + 地址输入 + 删除按钮”。kind 为 peer 或 listener。 */
  function endpointRowHtml(kind, proto, addr) {
    var selected = proto || 'tcp';
    var choices = protocolChoices(kind, selected);
    var current = choices.filter(function (item) { return item.value === selected; })[0] || choices[0];
    var isListener = kind === 'listener';
    var noun = isListener ? '监听地址' : '对端节点';
    return (
      '<div class="ep-row" data-ep-kind="' + kind + '">' +
      '<div class="ep-select">' +
      '<button type="button" class="select ep-proto-btn" aria-haspopup="listbox" aria-expanded="false" aria-label="' +
      (isListener ? '监听协议' : '对端协议') + '">' +
      '<span class="ep-proto-label">' + esc(current ? current.label : selected) + '</span>' +
      icon('chevron') +
      '</button>' +
      // 隐藏输入框继续保存协议值，表单收集与旧逻辑无须改动。
      '<input type="hidden" class="ep-proto" value="' + esc(selected) + '" />' +
      '</div>' +
      '<input class="input ep-addr" type="text" placeholder="' + esc(endpointHint(kind, selected)) +
      '" aria-label="' + noun + '" value="' + esc(addr || '') + '" autocomplete="off" spellcheck="false" />' +
      '<button type="button" class="icon-btn" data-form-action="remove-' + kind +
      '" aria-label="删除该' + noun + '" data-tip="删除该' + noun + '">' + icon('trash') + '</button>' +
      '</div>'
    );
  }

  /* ---------- 协议下拉菜单：在弹窗内部绝对定位，避免原生 select 选项溢出对话框 ---------- */
  var activeProtoMenu = null;

  function closeProtoMenu(restoreFocus) {
    if (!activeProtoMenu) return;
    var state = activeProtoMenu;
    activeProtoMenu = null;
    if (state.cleanup) state.cleanup();
    if (state.menu && state.menu.parentNode) state.menu.parentNode.removeChild(state.menu);
    state.btn.setAttribute('aria-expanded', 'false');
    if (restoreFocus && state.btn && document.contains(state.btn)) {
      try {
        state.btn.focus({ preventScroll: true });
      } catch (e) {
        state.btn.focus();
      }
    }
  }

  /** 按按钮位置计算菜单的坐标与最大高度：空间不足时向上翻转，始终留在弹窗内。 */
  function positionProtoMenu(menu, btn, modal) {
    var mr = modal.getBoundingClientRect();
    var br = btn.getBoundingClientRect();
    var pad = 8;
    var width = Math.max(br.width, 132);
    var maxH = Math.max(120, Math.min(280, mr.height - pad * 2));
    menu.style.width = Math.round(width) + 'px';
    menu.style.maxHeight = Math.round(maxH) + 'px';
    menu.hidden = false;
    var menuH = Math.min(menu.scrollHeight, maxH);
    var below = br.bottom - mr.top + 4;
    var above = br.top - mr.top - menuH - 4;
    var top = below;
    if (below + menuH > mr.height - pad) {
      top = above;
    }
    // 无论按钮位置如何，最终都把菜单强制限制在弹窗上下边界内。
    var maxTop = Math.max(pad, mr.height - pad - menuH);
    top = Math.min(Math.max(top, pad), maxTop);
    var left = br.left - mr.left;
    if (left + width > mr.width - pad) left = mr.width - pad - width;
    if (left < pad) left = pad;
    menu.style.left = Math.round(left) + 'px';
    menu.style.top = Math.round(top) + 'px';
  }

  /** 选中菜单项：同步隐藏输入框、协议按钮文字与地址占位提示。 */
  function chooseProtocolOption(optionEl) {
    if (!activeProtoMenu) return;
    var btn = activeProtoMenu.btn;
    var row = btn.closest && btn.closest('.ep-row');
    var hidden = row ? row.querySelector('.ep-proto') : null;
    var value = optionEl.getAttribute('data-value') || 'tcp';
    var labelEl = btn.querySelector('.ep-proto-label');
    var textEl = optionEl.querySelector('span');
    if (labelEl && textEl) labelEl.textContent = textEl.textContent;
    if (hidden) {
      hidden.value = value;
      // 复用表单原有的 change 处理，更新地址输入框的占位提示。
      hidden.dispatchEvent(new Event('change', { bubbles: true }));
    }
    closeProtoMenu(true);
  }

  function onProtoMenuKeydown(e) {
    if (!activeProtoMenu) return;
    var options = Array.prototype.slice.call(activeProtoMenu.menu.querySelectorAll('.ep-option'));
    var idx = options.indexOf(document.activeElement);
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      closeProtoMenu(true);
      return;
    }
    if (e.key === 'Tab') {
      // 关闭菜单后把焦点交还给输入流程，而不是跳到页面底部。
      e.preventDefault();
      var row = activeProtoMenu.btn.closest && activeProtoMenu.btn.closest('.ep-row');
      var target = e.shiftKey ? activeProtoMenu.btn : (row ? row.querySelector('.ep-addr') : null);
      closeProtoMenu(false);
      if (target) target.focus();
      return;
    }
    var next = -1;
    if (e.key === 'ArrowDown') next = (idx + 1) % options.length;
    else if (e.key === 'ArrowUp') next = (idx - 1 + options.length) % options.length;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = options.length - 1;
    if (next >= 0) {
      e.preventDefault();
      options[next].focus();
    }
  }

  /** 打开协议菜单；菜单挂到弹窗节点下并限制在弹窗可见范围内。 */
  function openProtoMenu(btn) {
    if (activeProtoMenu && activeProtoMenu.btn === btn) {
      closeProtoMenu(true);
      return;
    }
    closeProtoMenu(false);
    var row = btn.closest && btn.closest('.ep-row');
    var modal = btn.closest && btn.closest('.modal');
    if (!row || !modal) return;
    var kind = row.getAttribute('data-ep-kind') === 'listener' ? 'listener' : 'peer';
    var hidden = row.querySelector('.ep-proto');
    var current = hidden ? hidden.value : 'tcp';
    var menu = document.createElement('div');
    menu.className = 'ep-menu';
    menu.setAttribute('role', 'listbox');
    menu.setAttribute('aria-label', kind === 'listener' ? '选择监听协议' : '选择对端协议');
    menu.hidden = true;
    menu.innerHTML = protocolChoices(kind, current).map(function (item) {
      var selected = item.value === current;
      return '<button type="button" class="ep-option" role="option" data-value="' + esc(item.value) +
        '" aria-selected="' + (selected ? 'true' : 'false') + '"><span>' + esc(item.label) + '</span>' +
        (selected ? icon('check') : '') + '</button>';
    }).join('');
    modal.appendChild(menu);
    positionProtoMenu(menu, btn, modal);
    activeProtoMenu = { menu: menu, btn: btn, modal: modal, cleanup: null };
    btn.setAttribute('aria-expanded', 'true');

    menu.addEventListener('click', function (e) {
      var opt = e.target && e.target.closest ? e.target.closest('.ep-option') : null;
      if (opt) chooseProtocolOption(opt);
    });
    menu.addEventListener('keydown', onProtoMenuKeydown);

    // 弹窗内容滚动或窗口尺寸变化时收起，避免菜单与所属行错位。
    var modalBody = modal.querySelector('.modal-body');
    var onViewportChange = function () { closeProtoMenu(false); };
    if (modalBody) modalBody.addEventListener('scroll', onViewportChange, { passive: true });
    window.addEventListener('resize', onViewportChange);
    activeProtoMenu.cleanup = function () {
      if (modalBody) modalBody.removeEventListener('scroll', onViewportChange);
      window.removeEventListener('resize', onViewportChange);
    };

    var selectedOpt = menu.querySelector('.ep-option[aria-selected="true"]') || menu.querySelector('.ep-option');
    if (selectedOpt) selectedOpt.focus({ preventScroll: true });
  }

  // 菜单打开时：点击外部收起；Esc 先收起菜单而不是直接关闭整个编辑弹窗。
  document.addEventListener('mousedown', function (e) {
    if (!activeProtoMenu) return;
    var t = e.target;
    if (activeProtoMenu.menu.contains(t) || activeProtoMenu.btn.contains(t)) return;
    closeProtoMenu(false);
  });
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && activeProtoMenu) {
      e.preventDefault();
      e.stopImmediatePropagation();
      closeProtoMenu(true);
    }
  }, true);

  /**
   * 把一行地址解析为 { proto, addr }，用于渲染成结构化行。
   * 兼容历史写法：无协议 host:port 按 tcp 处理；监听地址支持 proto:port 简写与裸端口。
   */
  function parseEndpointLine(line, kind) {
    var raw = String(line || '').trim();
    if (!raw) return null;
    var full = raw.match(/^([A-Za-z][A-Za-z0-9+.-]*):\/\/(.*)$/);
    if (full) return { proto: full[1].toLowerCase(), addr: full[2] };
    var short = raw.match(/^([A-Za-z][A-Za-z0-9-]*):(\d+)$/);
    if (kind === 'listener' && short) {
      // wg:11011 简写统一展开为完整监听地址，保存时写回 wg://0.0.0.0:11011。
      return { proto: short[1].toLowerCase(), addr: '0.0.0.0:' + short[2] };
    }
    if (kind === 'listener' && /^\d+$/.test(raw)) {
      return { proto: 'port', addr: raw };
    }
    // 旧版不带协议的 host:port 按 tcp 处理。
    return { proto: 'tcp', addr: raw };
  }

  /** 协议 + 地址还原为 TOML 中保存的写法；地址为空的行丢弃。 */
  function serializeEndpoint(proto, addr) {
    addr = String(addr || '').trim();
    if (!addr) return '';
    return proto === 'port' ? addr : proto + '://' + addr;
  }

  // 裸端口监听按官方端口偏移展开为显式 URL：TOML 的 listeners 只接受 URL（或 proto:port 简写），
  // 纯端口号只在命令行 -l 有效，直接写入 TOML 会被内核拒绝。
  var LISTENER_PORT_OFFSETS = [
    { scheme: 'tcp', offset: 0 }, { scheme: 'udp', offset: 0 },
    { scheme: 'wg', offset: 1 }, { scheme: 'ws', offset: 1 },
    { scheme: 'quic', offset: 2 }, { scheme: 'wss', offset: 2 },
    { scheme: 'faketcp', offset: 3 }
  ];

  function expandBarePortListener(port) {
    var out = [];
    LISTENER_PORT_OFFSETS.forEach(function (item) {
      var p = port + item.offset;
      if (p <= 65535) out.push(item.scheme + '://0.0.0.0:' + p);
    });
    return out;
  }

  /** 收集表单里指定类型（peer/listener）的全部结构化行。 */
  function collectEndpoints(root, kind) {
    var out = [];
    qsa('.ep-row[data-ep-kind="' + kind + '"]', root).forEach(function (row) {
      var protoEl = qs('.ep-proto', row);
      var addrEl = qs('.ep-addr', row);
      var proto = protoEl ? protoEl.value : 'tcp';
      var addr = addrEl ? String(addrEl.value || '').trim() : '';
      if (!addr) return;
      if (proto === 'port' && /^\d+$/.test(addr)) {
        out = out.concat(expandBarePortListener(parseInt(addr, 10)));
        return;
      }
      out.push(serializeEndpoint(proto, addr));
    });
    return out;
  }

  /** 收集子网代理行，还原为“源网段”或“源网段->目标网段”写法；空行丢弃。 */
  function collectProxies(root) {
    return qsa('.proxy-row', root)
      .map(function (row) {
        var cidrEl = qs('.proxy-cidr', row);
        var mappedEl = qs('.proxy-mapped', row);
        var cidr = cidrEl ? cidrEl.value.trim() : '';
        var mapped = mappedEl ? mappedEl.value.trim() : '';
        if (!cidr && !mapped) return '';
        return mapped ? cidr + '->' + mapped : cidr;
      })
      .filter(function (line) { return !!line; });
  }

  /** 把地址列表渲染为结构化行 HTML。 */
  function endpointRowsHtml(kind, lines) {
    return (lines || []).map(function (line) {
      var item = parseEndpointLine(line, kind);
      return item ? endpointRowHtml(kind, item.proto, item.addr) : '';
    }).join('');
  }

  function wgClientRowHtml(client) {
    var c = client || {};
    return (
      '<div class="wg-client-row">' +
      '<input class="input wg-client-name" type="text" placeholder="客户端名称，如 alice" aria-label="客户端名称" value="' +
      esc(c.name || '') +
      '" autocomplete="off" spellcheck="false" />' +
      '<input class="input wg-client-ip" type="text" placeholder="虚拟 IP，如 10.14.14.2/24" aria-label="客户端虚拟 IP" value="' +
      esc(c.virtualIp || '') +
      '" autocomplete="off" spellcheck="false" />' +
      '<input class="input wg-client-groups" type="text" placeholder="ACL 分组（可选，逗号分隔）" aria-label="客户端 ACL 分组" value="' +
      esc(Array.isArray(c.groups) ? c.groups.join(', ') : (c.groups || '')) +
      '" autocomplete="off" spellcheck="false" />' +
      '<button type="button" class="icon-btn" data-form-action="remove-client" aria-label="删除该客户端" data-tip="删除该客户端">' +
      icon('trash') +
      '</button>' +
      '</div>'
    );
  }

  function switchField(field, title, desc, checked) {
    return (
      '<div class="switch-row"><div class="switch-text"><div class="switch-title">' +
      esc(title) +
      '</div><div class="switch-desc">' +
      esc(desc) +
      '</div></div>' +
      '<label class="switch"><input type="checkbox" data-field="' +
      field +
      '" ' +
      (checked ? 'checked ' : '') +
      'aria-label="' +
      esc(title) +
      '" /><span class="slider"></span></label></div>'
    );
  }

  /** 文本输入字段。 */
  function textField(field, label, value, placeholder, hint) {
    return (
      '<label class="field"><span class="field-label">' + esc(label) + '</span>' +
      '<input class="input" data-field="' + field + '" type="text" value="' + esc(value || '') +
      '" placeholder="' + esc(placeholder || '') + '" autocomplete="off" spellcheck="false" />' +
      (hint ? '<span class="field-hint">' + esc(hint) + '</span>' : '') +
      '</label>'
    );
  }

  /** 多行文本字段（每行一个值）。 */
  function textareaField(field, label, lines, placeholder, hint, rows) {
    return (
      '<label class="field"><span class="field-label">' + esc(label) + '</span>' +
      '<textarea class="textarea" data-field="' + field + '" rows="' + (rows || 2) + '" placeholder="' +
      esc(placeholder || '') + '" spellcheck="false">' + esc((lines || []).join('\n')) + '</textarea>' +
      (hint ? '<span class="field-hint">' + esc(hint) + '</span>' : '') +
      '</label>'
    );
  }

  function detailsGroup(title, desc, inner, open) {
    return (
      '<details class="form-details"' + (open ? ' open' : '') + '>' +
      '<summary><span>' + esc(title) + '</span>' + (desc ? '<small>' + esc(desc) + '</small>' : '') + '</summary>' +
      '<div class="form-stack">' + inner + '</div>' +
      '</details>'
    );
  }

  /** 高级选项区：IPv6/DHCPv6 与常用 flags 开关。 */
  function advancedFormHtml(form) {
    var flags = form.flags || {};
    var flagGroupsHtml = FLAG_BOOL_GROUPS.map(function (group, index) {
      var inner = group.items.map(function (item) {
        return switchField('flags.' + item.key, item.label, item.desc, !!flags[item.key]);
      }).join('');
      return detailsGroup(group.title, '', inner, index === 0);
    }).join('');

    var ipv6Html =
      switchField('dhcpv6', '自动分配 IPv6（DHCPv6）', '自动分配虚拟 IPv6（默认 fd6b:8c2d:91e4::/64）；关闭后手动填写。', form.dhcpv6) +
      '<div class="form-grid" id="dhcpv6CidrField">' +
      textField('dhcpv6Cidr', 'DHCPv6 自定义网段（可选）', form.dhcpv6Cidr, '例如 fd00:1234::/64', '留空用默认网段；需在 fc00::/7 或 2000::/3 内，前缀不超过 /126') +
      '</div>' +
      '<div class="form-grid" id="ipv6Field">' +
      textField('ipv6', '虚拟 IPv6（可选）', form.ipv6, '例如 fd00::1/64', '如 fd00::1/64；留空不启用') +
      '</div>';

    return (
      flagGroupsHtml +
      detailsGroup('IPv6 与 DHCPv6', '虚拟 IPv6 与 DHCPv6 自动分配', ipv6Html, false)
    );
  }

  function configFormHtml(form) {
    var proxyRowsHtml = (form.proxyNetworks || []).map(proxyRowHtml).join('');
    var peerRowsHtml = endpointRowsHtml('peer', form.peers);
    var listenerRowsHtml = endpointRowsHtml('listener', form.listeners);
    var clientsHtml = (form.wg.clients || []).map(wgClientRowHtml).join('');
    var legacyAlert = form.wg.legacy
      ? '<div class="alert alert--warning" style="margin-bottom:12px">' +
        icon('alert') +
        '<span>检测到旧版 WireGuard 门户格式（client_cidr），v2.7 已不支持；保存会升级为新格式，请确认客户端列表与网络密钥。</span></div>'
      : '';
    return (
      '<section class="form-section"><h3 class="form-section-title">' +
      icon('sliders') +
      '<span>基础信息</span></h3>' +
      '<div class="form-grid">' +
      '<label class="field"><span class="field-label">主机名</span>' +
      '<input class="input" data-field="hostname" type="text" value="' +
      esc(form.hostname) +
      '" placeholder="留空由内核自动获取" autocomplete="off" spellcheck="false" /></label>' +
      '<label class="field"><span class="field-label">网络名称 <span class="req">*</span></span>' +
      '<input class="input" data-field="networkName" type="text" value="' +
      esc(form.networkName) +
      '" placeholder="例如 my-home-net" autocomplete="off" spellcheck="false" /></label>' +
      '<label class="field field--full"><span class="field-label">网络密钥</span>' +
      '<span class="input-row"><input class="input" data-field="networkSecret" type="password" value="' +
      esc(form.networkSecret) +
      '" placeholder="所有节点需一致" autocomplete="new-password" spellcheck="false" />' +
      '<button type="button" class="btn btn--secondary btn--icon" data-form-action="toggle-secret" data-target="networkSecret" aria-label="显示或隐藏网络密钥" data-tip="显示/隐藏">' +
      icon('eye') +
      '</button></span>' +
      '<span class="field-hint">同一网络需填写相同的网络名称与密钥。</span></label>' +
      '</div></section>' +

      '<section class="form-section"><h3 class="form-section-title">' +
      icon('globe') +
      '<span>网络连接</span></h3>' +
      '<div class="switch-row"><div class="switch-text"><div class="switch-title">自动分配虚拟 IP（DHCP）</div>' +
      '<div class="switch-desc">自动分配虚拟 IP（默认 10.126.126.0/24）；关闭后手动填写 IPv4。</div></div>' +
      '<label class="switch"><input type="checkbox" data-field="dhcp" ' +
      (form.dhcp ? 'checked ' : '') +
      'aria-label="自动分配虚拟 IP（DHCP）" /><span class="slider"></span></label></div>' +
      '<div class="form-grid" id="dhcpCidrField" style="margin-top:12px">' +
      textField('dhcpCidr', 'DHCP 自定义网段（可选）', form.dhcpCidr, '例如 10.126.126.0/24', '留空用默认网段；自定义需为网段地址，前缀不超过 /30') +
      '</div>' +
      '<div class="form-grid" id="ipv4Field" style="margin-top:12px">' +
      '<label class="field field--full"><span class="field-label">虚拟 IPv4 <span class="req">*</span></span>' +
      '<input class="input" data-field="ipv4" type="text" value="' +
      esc(form.ipv4) +
      '" placeholder="例如 10.126.126.1/24" autocomplete="off" spellcheck="false" />' +
      '<span class="field-hint">如 10.126.126.1/24（可省略前缀）；开启 DHCP 时自动分配。</span></label>' +
      '</div>' +
      '<div class="form-stack" style="margin-top:12px">' +
      '<div class="field"><div class="field-label-row"><label class="field-label">对端节点</label>' +
      '<button type="button" class="btn btn--ghost btn--sm" data-form-action="add-peer">' +
      icon('plus') +
      '<span>添加对端节点</span></button></div>' +
      '<div id="peerRows" class="ep-list">' + peerRowsHtml + '</div>' +
      '<span class="field-hint">使用 DERP 中继需网络名 3-64 字符、密钥至少 16 字节。</span></div>' +
      '<div class="field"><div class="field-label-row"><label class="field-label">监听地址</label>' +
      '<span class="ep-actions">' +
      '<button type="button" class="btn btn--ghost btn--sm" data-form-action="free-port">' +
      icon('refresh') +
      '<span>使用空闲端口</span></button>' +
      '<button type="button" class="btn btn--ghost btn--sm" data-form-action="add-listener">' +
      icon('plus') +
      '<span>添加监听地址</span></button></span></div>' +
      '<div id="listenerRows" class="ep-list">' + listenerRowsHtml + '</div>' +
      '<span class="field-hint">默认 tcp/udp 0.0.0.0:11010；支持协议:端口（如 wg:11011）或纯端口（如 11010，自动展开）；端口被占用可点“使用空闲端口”。</span></div>' +
      '<div class="field"><div class="field-label-row"><label class="field-label">子网代理</label>' +
      '<button type="button" class="btn btn--ghost btn--sm" data-form-action="add-proxy">' +
      icon('plus') +
      '<span>添加子网代理</span></button></div>' +
      '<div id="proxyRows">' + proxyRowsHtml + '</div>' +
      '<span class="field-hint">让其他节点访问本机局域网段；映射网段可选（如 10.0.0.0/24 映射为 10.8.0.0/24）。</span></div>' +
      '<div class="field"><div class="field-label-row"><label class="field-label">端口转发</label>' +
      '<button type="button" class="btn btn--ghost btn--sm" data-form-action="add-forward">' +
      icon('plus') +
      '<span>添加转发规则</span></button></div>' +
      '<div id="pfRows">' + (form.portForwards || []).map(portForwardRowHtml).join('') + '</div>' +
      '<span class="field-hint">把本机端口转发到虚拟网内设备；地址需为 IP:端口（不支持域名）；修改后需重启。</span></div>' +
      '</div></section>' +

      '<section class="form-section"><h3 class="form-section-title">' +
      icon('shield') +
      '<span>WireGuard 接入</span></h3>' +
      legacyAlert +
      '<div class="switch-row"><div class="switch-text"><div class="switch-title">启用 WireGuard 客户端接入</div>' +
      '<div class="switch-desc">让手机、电脑用 WireGuard 接入；需先填写网络密钥，保存时自动生成服务器私钥。</div></div>' +
      '<label class="switch"><input type="checkbox" data-field="wg.enabled" ' +
      (form.wg.enabled ? 'checked ' : '') +
      'aria-label="启用 WireGuard 客户端接入" /><span class="slider"></span></label></div>' +
      '<div id="wgFields" class="form-stack" style="margin-top:12px">' +
      '<div class="form-grid">' +
      '<label class="field"><span class="field-label">监听地址</span>' +
      '<input class="input" data-field="wg.listen" type="text" value="' +
      esc(form.wg.listen) +
      '" placeholder="0.0.0.0:11013" autocomplete="off" spellcheck="false" />' +
      '<span class="field-hint">监听地址（IP:端口），默认 UDP 11013。</span></label>' +
      '<div class="field"><span class="field-label">服务器私钥</span>' +
      '<span class="input-row">' +
      '<input class="input" data-field="wg.privateKey" type="password" value="' +
      esc(form.wg.privateKey) +
      '" placeholder="留空时保存自动生成" autocomplete="off" spellcheck="false" aria-label="WireGuard 服务器私钥" />' +
      '<button type="button" class="btn btn--secondary btn--icon" data-form-action="toggle-secret" data-target="wg.privateKey" aria-label="显示或隐藏私钥" data-tip="显示/隐藏">' +
      icon('eye') +
      '</button>' +
      '<button type="button" class="btn btn--secondary btn--icon" data-form-action="copy-key" aria-label="复制私钥" data-tip="复制私钥">' +
      icon('copy') +
      '</button>' +
      '<button type="button" class="btn btn--secondary btn--icon" data-form-action="regen-key" aria-label="重新生成私钥" data-tip="重新生成私钥">' +
      icon('refresh') +
      '</button></span>' +
      '<span class="field-hint">重新生成后，已导入的客户端需重新导出。</span></div>' +
      '</div>' +
      '<div class="field"><div class="field-label-row"><label class="field-label">客户端列表</label>' +
      '<button type="button" class="btn btn--ghost btn--sm" data-form-action="add-client">' +
      icon('plus') +
      '<span>添加客户端</span></button></div>' +
      '<div id="wgClientRows">' +
      clientsHtml +
      '</div>' +
      '<span class="field-hint">名称需唯一（字母、数字或 -，最长 63 字符，首尾为字母数字）；虚拟 IP 如 10.14.14.2/24。启动后在“WireGuard”页导出配置与二维码。</span></div>' +
      '</div></section>' +

      '<section class="form-section"><h3 class="form-section-title">' +
      icon('sliders') +
      '<span>高级选项</span></h3>' +
      advancedFormHtml(form) +
      '</section>'
    );
  }

  /** 收集表单值（name 从弹窗顶部的 #cfgName 读取）。 */
  function splitCsv(value) {
    return String(value || '')
      .split(/[,，\s]+/)
      .map(function (s) { return s.trim(); })
      .filter(function (s) { return s.length > 0; });
  }

  function collectForm(root) {
    function field(name) {
      return root.querySelector('[data-field="' + name + '"]');
    }
    function val(name) {
      var el = field(name);
      return el ? el.value : '';
    }
    function checked(name) {
      var el = field(name);
      return !!(el && el.checked);
    }
    var nameInput = document.getElementById('cfgName');
    var clients = qsa('.wg-client-row', root)
      .map(function (row) {
        var nameEl = qs('.wg-client-name', row);
        var ipEl = qs('.wg-client-ip', row);
        var groupsEl = qs('.wg-client-groups', row);
        return {
          name: nameEl ? nameEl.value.trim() : '',
          virtualIp: ipEl ? ipEl.value.trim() : '',
          groups: splitCsv(groupsEl ? groupsEl.value : '')
        };
      })
      .filter(function (c) {
        return c.name || c.virtualIp;
      });
    var flags = {};
    flagBoolKeys().forEach(function (key) { flags[key] = checked('flags.' + key); });
    return {
      name: nameInput ? nameInput.value.trim() : '',
      networkName: val('networkName').trim(),
      networkSecret: val('networkSecret'),
      hostname: val('hostname').trim(),
      dhcp: checked('dhcp'),
      dhcpCidr: checked('dhcp') ? val('dhcpCidr').trim() : '',
      // 开启 DHCP 时虚拟 IPv4 由内核分配，不提交隐藏输入框里的残留值（DOM 中保留，切回手动模式可继续用）
      ipv4: checked('dhcp') ? '' : val('ipv4').trim(),
      dhcpv6: checked('dhcpv6'),
      dhcpv6Cidr: checked('dhcpv6') ? val('dhcpv6Cidr').trim() : '',
      // 开启 DHCPv6 时虚拟 IPv6 由内核自动分配，同样不提交隐藏输入框里的残留值
      ipv6: checked('dhcpv6') ? '' : val('ipv6').trim(),
      peers: collectEndpoints(root, 'peer'),
      listeners: collectEndpoints(root, 'listener'),
      proxyNetworks: collectProxies(root),
      portForwards: qsa('.pf-row', root)
        .map(function (row) {
          return {
            proto: (qs('.pf-proto', row) && qs('.pf-proto', row).value) || 'tcp',
            bindAddr: (qs('.pf-bind', row) && qs('.pf-bind', row).value.trim()) || '',
            dstAddr: (qs('.pf-dst', row) && qs('.pf-dst', row).value.trim()) || '',
            comment: (qs('.pf-comment', row) && qs('.pf-comment', row).value.trim()) || ''
          };
        })
        .filter(function (pf) { return pf.bindAddr || pf.dstAddr; }),
      flags: flags,
      wg: {
        enabled: checked('wg.enabled'),
        listen: val('wg.listen').trim(),
        privateKey: val('wg.privateKey').trim(),
        clients: clients,
        legacy: false
      }
    };
  }

  function syncFormVisibility(root) {
    var dhcpEl = root.querySelector('[data-field="dhcp"]');
    var ipv4El = root.querySelector('[data-field="ipv4"]');
    if (dhcpEl && ipv4El) {
      // 开启 DHCP 时整块隐藏（由内核自动分配），关闭时显示并要求填写；隐藏不清空已填内容
      ipv4El.disabled = dhcpEl.checked;
      var ipv4Field = root.querySelector('#ipv4Field');
      if (ipv4Field) ipv4Field.hidden = dhcpEl.checked;
      var dhcpCidrField = root.querySelector('#dhcpCidrField');
      if (dhcpCidrField) dhcpCidrField.hidden = !dhcpEl.checked;
    }
    var dhcpv6El = root.querySelector('[data-field="dhcpv6"]');
    var ipv6El = root.querySelector('[data-field="ipv6"]');
    if (dhcpv6El && ipv6El) {
      // 开启 DHCPv6 时整块隐藏虚拟 IPv6（由内核自动分配），关闭时显示手动填写；隐藏不清空已填内容
      ipv6El.disabled = dhcpv6El.checked;
      var ipv6Field = root.querySelector('#ipv6Field');
      if (ipv6Field) ipv6Field.hidden = dhcpv6El.checked;
      var dhcpv6CidrField = root.querySelector('#dhcpv6CidrField');
      if (dhcpv6CidrField) dhcpv6CidrField.hidden = !dhcpv6El.checked;
    }
    var wgEnabled = root.querySelector('[data-field="wg.enabled"]');
    var wgFields = root.querySelector('#wgFields');
    if (wgEnabled && wgFields) {
      wgFields.hidden = !wgEnabled.checked;
    }
  }

  /* ---------- 确认弹窗（Promise 化） ---------- */
  function confirmDialog(options) {
    options = options || {};
    return new Promise(function (resolve) {
      var settled = false;
      function done(v) {
        if (settled) return;
        settled = true;
        ET.closeModal(true);
        resolve(v);
      }
      var footer = document.createElement('div');
      footer.innerHTML =
        '<button type="button" class="btn btn--ghost" data-act="cancel">' +
        esc(options.cancelText || '取消') +
        '</button>' +
        '<button type="button" class="btn ' +
        (options.danger ? 'btn--danger' : 'btn--primary') +
        '" data-act="ok">' +
        esc(options.confirmText || '确定') +
        '</button>';
      var body = document.createElement('p');
      body.className = 'confirm-msg';
      body.textContent = options.message || '';
      footer.querySelector('[data-act="cancel"]').addEventListener('click', function () {
        done(false);
      });
      footer.querySelector('[data-act="ok"]').addEventListener('click', function () {
        done(true);
      });
      ET.openModal({
        title: options.title || '请确认',
        body: body,
        footer: footer,
        onClose: function () {
          done(false);
        }
      });
      setTimeout(function () {
        var btn = footer.querySelector(options.danger ? '[data-act="cancel"]' : '[data-act="ok"]');
        if (btn) btn.focus();
      }, 0);
    });
  }

  /* ---------- 配置列表渲染 ---------- */
  function renderConfigs() {
    var root = document.getElementById('configsRoot');
    if (!root) return;
    // 页面副标题统一提示“点击卡片可预览”，卡片内不再放重复的预览按钮。
    var pageSub = '同一时刻只运行一个配置；点击卡片预览完整配置';
    if (!state.configsLoaded) {
      root.innerHTML =
        '<div class="page-head"><div><h1>配置</h1><p class="page-sub">' + pageSub + '</p></div></div>' +
        '<div class="config-grid">' +
        '<div class="card"><div class="skeleton skeleton-lg"></div></div>' +
        '<div class="card"><div class="skeleton skeleton-lg"></div></div>' +
        '<div class="card"><div class="skeleton skeleton-lg"></div></div>' +
        '</div>';
      return;
    }
    // 运行中的配置始终排在首位，其余按名称排序，启动/停止后卡片位置稳定可预期。
    var configs = (state.configs || []).slice().sort(function (a, b) {
      if (!!a.running !== !!b.running) return a.running ? -1 : 1;
      // 与后端排序保持一致（按 ASCII 名称排序），避免刷新前后顺序抖动。
      var an = String(a.name || '');
      var bn = String(b.name || '');
      return an < bn ? -1 : an > bn ? 1 : 0;
    });
    // 更换包名后需要逐份导入旧配置；不能在第一份导入成功后隐藏导入入口。
    var importButton = '<button type="button" class="btn btn--secondary" data-cfg-action="import-toml">' +
      icon('file') + '<span>从 TOML 导入</span></button>';
    var head =
      '<div class="page-head"><div><h1>配置</h1><p class="page-sub">' + pageSub + '</p></div>' +
      '<div class="config-toolbar">' + (configs.length ? importButton : '') +
      '<button type="button" class="btn btn--primary" data-cfg-action="new-config">' +
      icon('plus') +
      '<span>新建配置</span></button></div></div>';

    if (!configs.length) {
      root.innerHTML =
        head +
        '<section class="card"><div class="empty">' +
        ET.emptyArt('config') +
        '<div class="empty-title">还没有配置</div>' +
        '<div class="empty-desc">新建配置：填写网络名称与密钥，添加共享节点或对端地址即可组网；也可开启 WireGuard 接入让手机连回来。</div>' +
        '<div class="empty-actions"><button type="button" class="btn btn--primary" data-cfg-action="new-config">' +
        icon('plus') +
        '<span>新建第一个配置</span></button>' +
        importButton + '</div>' +
        '</div></section>';
      return;
    }

    var cards = configs
      .map(function (c) {
        var ipText = c.dhcp ? '自动分配（DHCP）' : c.ipv4 || '手动（未填写）';
        var wgText = c.wgEnabled ? '已启用（' + (c.wgListen || '监听未填') + '，' + (c.wgClients || 0) + ' 个客户端）' : '未启用';
        // WireGuard 接入从文字标签改为配置名后的盾牌符号，悬停和读屏可查看完整信息。
        var wgFlagHtml = c.wgEnabled
          ? '<span class="config-wg-flag" role="img" aria-label="已启用 WireGuard 接入" data-tip="' +
            esc('已启用 WireGuard 接入（' + (c.wgListen || '监听未填') + '，' + (c.wgClients || 0) + ' 个客户端）') +
            '">' + icon('shield') + '</span>'
          : '';
        // 运行中状态作为右上角角标，不占配置名和操作按钮的空间。
        var statusFlagHtml = c.running
          ? '<span class="config-status-flag"><span class="dot" aria-hidden="true"></span>运行中</span>'
          : '';
        // 整张卡片可点击预览（标题按钮的伸展热区承载），操作区只保留真实动作：
        // 运行中：停止、编辑（保存时走保存并重启）；未运行：重启、编辑、删除。
        var actions = '';
        if (c.running) {
          actions +=
            '<button type="button" class="btn btn--secondary btn--sm" data-cfg-action="stop">' +
            icon('stop') +
            '<span>停止</span></button>' +
            '<button type="button" class="btn btn--secondary btn--sm" data-cfg-action="edit">' +
            icon('edit') +
            '<span>编辑</span></button>';
        } else {
          actions +=
            '<button type="button" class="btn btn--primary btn--sm" data-cfg-action="start">' +
            icon('refresh') +
            '<span>重启</span></button>' +
            '<button type="button" class="btn btn--secondary btn--sm" data-cfg-action="edit">' +
            icon('edit') +
            '<span>编辑</span></button>' +
            '<button type="button" class="btn btn--danger-ghost btn--sm" data-cfg-action="delete">' +
            icon('trash') +
            '<span>删除</span></button>';
        }
        return (
          '<article class="card card-hover config-card' +
          (c.running ? ' is-running' : '') +
          '" data-config="' +
          esc(c.name) +
          '">' +
          statusFlagHtml +
          '<div class="config-card-head"><div class="config-name">' +
          '<span class="config-ic" aria-hidden="true">' +
          icon('server') +
          '</span>' +
          '<button type="button" class="config-open" data-cfg-action="preview" aria-label="' +
          esc('预览配置 ' + c.name) +
          '" data-tip="点击卡片预览完整配置"><span class="config-title-text">' +
          esc(c.name) +
          '</span></button>' +
          wgFlagHtml +
          '</div>' +
          '</div>' +
          (c.error
            ? '<div class="config-error">' + icon('alert') + '<span>' + esc(c.error) + '</span></div>'
            : '') +
          '<div class="config-meta">' +
          '<div class="meta-row"><span>网络名称</span><span>' +
          esc(c.networkName || '—') +
          '</span></div>' +
          '<div class="meta-row"><span>虚拟 IP</span><span>' +
          esc(ipText) +
          '</span></div>' +
          '<div class="meta-row"><span>对端节点</span><span>' +
          (c.peersCount || 0) +
          ' 个</span></div>' +
          '<div class="meta-row"><span>WireGuard</span><span>' +
          esc(wgText) +
          '</span></div>' +
          '<div class="meta-row"><span>更新时间</span><span>' +
          esc(ET.fmt.fmtDateTime(c.updatedAt)) +
          '</span></div>' +
          '</div>' +
          '<div class="config-actions">' +
          actions +
          '</div>' +
          '</article>'
        );
      })
      .join('');

    root.innerHTML = head + '<div class="config-grid">' + cards + '</div>';
  }

  /* ---------- 新建 / 编辑弹窗 ---------- */
  /** 配置当前是否正在运行：优先用配置列表里的运行标记，缺失时回退到全局运行状态。 */
  function isConfigRunning(name) {
    var item = (state.configs || []).filter(function (c) {
      return c && c.name === name;
    })[0];
    if (item) return !!item.running;
    var st = state.status;
    return !!(st && st.running && st.config === name);
  }

  async function openConfigModal(name) {
    var detail = null;
    if (name) {
      try {
        detail = await ET.api('api/configs/' + encodeURIComponent(name));
      } catch (e) {
        ET.toast(e.message || '读取配置失败', 'error');
        return;
      }
    }
    var isEdit = !!name;
    // 运行中的配置允许编辑，保存时走“校验 → 重启 → 失败自动回滚”。
    var running = isEdit && isConfigRunning(name);
    var meta = state.meta || {};
    var form = detail && detail.form ? ensureFormShape(JSON.parse(JSON.stringify(detail.form))) : ensureFormShape(defaultForm(meta.hostname || 'fnos'));
    if (isEdit) form.name = name;
    var initialToml = detail ? detail.toml || '' : '';
    // 损坏的配置只有原文可以修复，不能拿后端返回的空表单去生成预览。
    var mode = detail && detail.parseError ? 'toml' : 'form';
    var switching = false;

    var body = document.createElement('div');
    body.innerHTML =
      (running
        ? '<div class="alert alert--warning" style="margin-bottom:12px">' +
          icon('alert') +
          '<span>此配置正在运行：保存后会校验并重启网络（短暂中断）；失败时自动恢复原配置。</span></div>'
        : '') +
      '<div class="form-grid" style="margin-bottom:14px">' +
      '<label class="field field--full"><span class="field-label">配置名 <span class="req">*</span></span>' +
      '<input id="cfgName" class="input" type="text" value="' +
      esc(form.name || '') +
      '" placeholder="例如 home" autocomplete="off" spellcheck="false" ' +
      (isEdit ? 'disabled' : '') +
      ' />' +
      '<span class="field-hint">' +
      (isEdit ? '配置名不可修改' : '仅字母、数字及 . _ -，最长 64 个字符') +
      '</span></label></div>' +
      '<div class="modal-tabs-row"><div class="segmented" role="group" aria-label="编辑模式">' +
      '<button type="button" data-mode="form" aria-pressed="true">表单</button>' +
      '<button type="button" data-mode="toml" aria-pressed="false">高级 TOML</button>' +
      '</div><span class="field-hint">高级 TOML 可编辑 ACL、端口转发、魔法 DNS 等完整字段</span></div>' +
      '<div id="cfgFormPane" class="form-stack">' +
      configFormHtml(form) +
      '</div>' +
      '<div id="cfgTomlPane" hidden><textarea id="cfgToml" class="textarea toml-editor" spellcheck="false" aria-label="高级 TOML 配置"></textarea>' +
      '<p class="field-hint" style="margin-top:8px">直接编辑完整 TOML；切回表单会尝试解析当前内容。</p></div>';

    // 右上角 X 已可关闭弹窗，不再重复放“取消”按钮
    var footer = document.createElement('div');
    footer.innerHTML =
      '<span class="form-error" id="cfgFormError" role="alert"></span>' +
      '<button type="button" class="btn btn--primary" id="cfgSaveBtn">' +
      icon('check') +
      '<span>' +
      (running ? '保存并重启' : '保存') +
      '</span></button>';

    ET.openModal({
      title: isEdit ? '编辑配置 · ' + name : '新建配置',
      body: body,
      footer: footer,
      size: 'wide',
      closeOnBackdrop: false,
      onClose: function () {
        closeProtoMenu(false);
      },
      onMount: function (modal) {
        var formPane = body.querySelector('#cfgFormPane');
        var tomlPane = body.querySelector('#cfgTomlPane');
        var tomlInput = body.querySelector('#cfgToml');
        tomlInput.value = initialToml;
        // 未改表单时直接展示原文（包括注释）；新建配置第一次切换仍要生成预览。
        // 对比实际表单值，也能识别填入空闲端口、重新生成私钥等程序化修改。
        var formSnapshot = isEdit ? snapshot(collectForm(body)) : null;
        var draftToml;
        // 错误提示位于弹窗 footer 中（与保存按钮同排），不能在 body 里查找，否则为 null。
        var errEl = footer.querySelector('#cfgFormError');
        var saveBtn = footer.querySelector('#cfgSaveBtn');
        var origSaveHtml = saveBtn.innerHTML;
        var nameInput = body.querySelector('#cfgName');

        function setError(msg) {
          errEl.textContent = msg || '';
        }
        function updateModeButtons() {
          qsa('[data-mode]', body).forEach(function (btn) {
            btn.setAttribute('aria-pressed', btn.getAttribute('data-mode') === mode ? 'true' : 'false');
          });
          formPane.hidden = mode !== 'form';
          tomlPane.hidden = mode !== 'toml';
        }
        function syncVisibility() {
          syncFormVisibility(body);
        }
        /** 手动模式（未开 DHCP）必须填写虚拟 IPv4，避免保存时才报错。 */
        function manualIPv4Error(f) {
          if (!f.dhcp && !String(f.ipv4 || '').trim()) {
            return '未开启 DHCP 时，请填写虚拟 IPv4（例如 10.126.126.1/24）';
          }
          return '';
        }
        function snapshot(f) {
          // 配置名仅用于文件名，不属于 TOML。新建时补填名字不能导致原文被重写。
          return JSON.stringify(Object.assign({}, f, { name: '' }));
        }
        function formPayload(f) {
          // 编辑已有配置且没有高级草稿时，由后端读取磁盘原文。新建则显式用空
          // 底稿，避免预览时因临时输入同名配置而带入另一份文件的高级字段。
          // restart：目标配置正在运行时由后端执行“保存并重启”，未运行时该标记会被忽略。
          var payload = { name: f.name, form: f, restart: true };
          if (draftToml !== undefined) payload.baseToml = draftToml;
          else if (!isEdit) payload.baseToml = '';
          return payload;
        }
        async function switchMode(next) {
          if (next === mode || switching || modal.busy) return;
          setError('');
          switching = true;
          try {
            if (next === 'toml') {
              var f = collectForm(body);
              var ipv4Err = manualIPv4Error(f);
              if (ipv4Err) {
                setError(ipv4Err);
                var ipv4Input = body.querySelector('[data-field="ipv4"]');
                if (ipv4Input) ipv4Input.focus();
                return;
              }
              var submitted = snapshot(f);
              if (submitted !== formSnapshot) {
                var preview = await ET.api('api/configs/preview', {
                  method: 'POST',
                  body: formPayload(f)
                });
                // 网络请求期间仍可能继续输入；过期结果不能覆盖刚填的内容。
                if (submitted !== snapshot(collectForm(body))) return;
                tomlInput.value = preview.toml;
              }
            } else {
              var currentToml = tomlInput.value;
              var parsed = await ET.api('api/configs/parse', {
                method: 'POST',
                body: { toml: currentToml }
              });
              if (currentToml !== tomlInput.value) return;
              // 仅在解析成功后更新底稿；空字符串代表用户主动清空，也要保留。
              draftToml = currentToml;
              form = ensureFormShape(parsed && parsed.form ? parsed.form : {});
              if (isEdit) form.name = name;
              formPane.innerHTML = configFormHtml(form);
              syncVisibility();
              formSnapshot = snapshot(collectForm(body));
            }
            mode = next;
            updateModeButtons();
          } catch (e) {
            setError(e.message || '切换失败');
            ET.toast(e.message || '切换失败', 'error');
          } finally {
            switching = false;
          }
        }

        async function save() {
          if (modal.busy || switching) return;
          setError('');
          var saveName = isEdit ? name : (nameInput ? nameInput.value.trim() : '');
          if (!saveName) {
            setError('请填写配置名');
            if (nameInput) nameInput.focus();
            return;
          }
          if (!isEdit && !/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(saveName)) {
            setError('配置名不合法：需以字母或数字开头，仅允许字母数字及 . _ -，最长 64 个字符');
            if (nameInput) nameInput.focus();
            return;
          }
          var payload;
          if (mode === 'form') {
            var f = collectForm(body);
            var ipv4Msg = manualIPv4Error(f);
            if (ipv4Msg) {
              setError(ipv4Msg);
              var manualIpv4 = body.querySelector('[data-field="ipv4"]');
              if (manualIpv4) manualIpv4.focus();
              return;
            }
            f.name = saveName;
            payload = formPayload(f);
          } else {
            payload = { name: saveName, toml: tomlInput.value, restart: true };
          }
          modal.setBusy(true);
          saveBtn.disabled = true;
          saveBtn.innerHTML = icon('refresh') + '<span>' + (running ? '保存并重启中…' : '保存中…') + '</span>';
          try {
            var saved;
            if (isEdit) {
              saved = await ET.api('api/configs/' + encodeURIComponent(name), { method: 'PUT', body: payload });
            } else {
              saved = await ET.api('api/configs', { method: 'POST', body: payload });
            }
            modal.setBusy(false);
            var restarted = !!(saved && saved.restarted);
            ET.toast(isEdit ? (restarted ? '配置已保存并重启' : '配置已保存') : '配置已创建', 'success');
            modal.close();
            await ET.loadConfigs();
            await ET.refreshStatus(true);
          } catch (e) {
            modal.setBusy(false);
            saveBtn.disabled = false;
            saveBtn.innerHTML = origSaveHtml;
            setError(e.message || '保存失败');
            ET.toast(e.message || '保存失败', 'error');
            // 运行中保存失败时后端可能已回滚并重新拉起原网络，同步一次列表与运行态。
            if (isEdit) {
              ET.loadConfigs();
              ET.refreshStatus(true);
            }
          }
        }

        // 点击：模式切换与表单动作
        body.addEventListener('click', async function (e) {
          var target = e.target;
          if (!target || !target.closest) return;
          var modeBtn = target.closest('[data-mode]');
          if (modeBtn) {
            switchMode(modeBtn.getAttribute('data-mode'));
            return;
          }
          var protoBtn = target.closest('.ep-proto-btn');
          if (protoBtn) {
            openProtoMenu(protoBtn);
            return;
          }
          var actBtn = target.closest('[data-form-action]');
          if (!actBtn) return;
          var action = actBtn.getAttribute('data-form-action');
          if (action === 'free-port') {
            actBtn.disabled = true;
            try {
              var firstAddr = body.querySelector('#listenerRows .ep-addr');
              var fromPort = 11010;
              if (firstAddr) {
                var pm = firstAddr.value.match(/:(\d+)/);
                if (pm) fromPort = parseInt(pm[1], 10) || 11010;
              }
              var quota = await ET.api('api/ports/free?from=' + encodeURIComponent(fromPort));
              var listenerHost = body.querySelector('#listenerRows');
              if (listenerHost && quota && Array.isArray(quota.listeners)) {
                // 按服务端返回的 tcp/udp 地址重建结构化行（与旧版整体替换监听列表行为一致）。
                listenerHost.innerHTML = quota.listeners.map(function (url) {
                  var item = parseEndpointLine(url, 'listener');
                  return endpointRowHtml('listener', item ? item.proto : 'tcp', item ? item.addr : '');
                }).join('');
              }
              ET.toast('已填入空闲端口 ' + (quota && quota.port) + '（TCP/UDP）', 'success');
            } catch (e) {
              ET.toast(e.message || '获取空闲端口失败', 'error');
            } finally {
              actBtn.disabled = false;
            }
          } else if (action === 'toggle-secret') {
            var fieldName = actBtn.getAttribute('data-target');
            var input = body.querySelector('[data-field="' + fieldName + '"]');
            if (input) {
              var show = input.type === 'password';
              input.type = show ? 'text' : 'password';
              actBtn.innerHTML = icon(show ? 'eye-off' : 'eye');
              actBtn.setAttribute('aria-label', show ? '隐藏内容' : '显示内容');
            }
          } else if (action === 'add-client') {
            var rows = body.querySelector('#wgClientRows');
            rows.insertAdjacentHTML('beforeend', wgClientRowHtml({ name: '', virtualIp: '' }));
            var lastRow = rows.lastElementChild;
            if (lastRow) {
              var inp = lastRow.querySelector('.wg-client-name');
              if (inp) inp.focus();
            }
          } else if (action === 'remove-client') {
            var row = actBtn.closest('.wg-client-row');
            if (row) row.remove();
          } else if (action === 'add-forward') {
            var pfRows = body.querySelector('#pfRows');
            pfRows.insertAdjacentHTML('beforeend', portForwardRowHtml({ proto: 'tcp', bindAddr: '', dstAddr: '' }));
            var lastPf = pfRows.lastElementChild;
            if (lastPf) {
              var bindInp = lastPf.querySelector('.pf-bind');
              if (bindInp) bindInp.focus();
            }
          } else if (action === 'remove-forward') {
            var pfRow = actBtn.closest('.pf-row');
            if (pfRow) pfRow.remove();
          } else if (action === 'add-proxy') {
            var proxyRows = body.querySelector('#proxyRows');
            if (proxyRows) {
              proxyRows.insertAdjacentHTML('beforeend', proxyRowHtml(''));
              var lastProxy = proxyRows.lastElementChild;
              var cidrInput = lastProxy ? lastProxy.querySelector('.proxy-cidr') : null;
              if (cidrInput) cidrInput.focus();
            }
          } else if (action === 'remove-proxy') {
            var proxyRow = actBtn.closest('.proxy-row');
            if (proxyRow) proxyRow.remove();
          } else if (action === 'add-peer' || action === 'add-listener') {
            var epKind = action === 'add-peer' ? 'peer' : 'listener';
            var epHost = body.querySelector(epKind === 'peer' ? '#peerRows' : '#listenerRows');
            if (epHost) {
              epHost.insertAdjacentHTML('beforeend', endpointRowHtml(epKind, 'tcp', ''));
              var addedRow = epHost.lastElementChild;
              var addedInput = addedRow ? addedRow.querySelector('.ep-addr') : null;
              if (addedInput) addedInput.focus();
            }
          } else if (action === 'remove-peer' || action === 'remove-listener') {
            var endpointRow = actBtn.closest('.ep-row');
            if (endpointRow) endpointRow.remove();
          } else if (action === 'copy-key') {
            var keyInput = body.querySelector('[data-field="wg.privateKey"]');
            if (keyInput && keyInput.value.trim()) {
              ET.copyText(keyInput.value.trim(), '私钥已复制');
            } else {
              ET.toast('当前没有可复制的私钥', 'info');
            }
          } else if (action === 'regen-key') {
            actBtn.disabled = true;
            try {
              var data = await ET.api('api/wg/keygen', { method: 'POST' });
              var keyEl = body.querySelector('[data-field="wg.privateKey"]');
              if (keyEl) {
                keyEl.value = (data && data.privateKey) || '';
                keyEl.type = 'text';
              }
              var toggle = body.querySelector('[data-form-action="toggle-secret"][data-target="wg.privateKey"]');
              if (toggle) {
                toggle.innerHTML = icon('eye-off');
                toggle.setAttribute('aria-label', '隐藏内容');
              }
              ET.toast('已生成新私钥（保存后生效，客户端需重新导出）', 'success');
            } catch (e) {
              ET.toast(e.message || '生成密钥失败', 'error');
            } finally {
              actBtn.disabled = false;
            }
          }
        });

        // 变化：协议切换时更新地址占位提示；DHCP 与 WireGuard 区域显隐
        body.addEventListener('change', function (e) {
          var t = e.target;
          if (!t || !t.getAttribute) return;
          if (t.classList && t.classList.contains('ep-proto')) {
            var epRow = t.closest ? t.closest('.ep-row') : null;
            var addrInput = epRow && epRow.querySelector('.ep-addr');
            if (addrInput) addrInput.placeholder = endpointHint(epRow.getAttribute('data-ep-kind') || 'peer', t.value);
            return;
          }
          var f = t.getAttribute('data-field');
          if (f === 'dhcp' || f === 'wg.enabled' || f === 'dhcpv6') syncVisibility();
        });

        saveBtn.addEventListener('click', save);
        updateModeButtons();
        syncVisibility();
        if (detail && detail.parseError) setError(detail.parseError);
        if (!isEdit && nameInput) nameInput.focus();
      }
    });
  }

  /* ---------- 只读预览配置：运行中也可用，不会修改配置或重启网络 ---------- */
  async function openPreviewModal(name) {
    if (!name) return;
    var detail;
    try {
      detail = await ET.api('api/configs/' + encodeURIComponent(name));
    } catch (e) {
      ET.toast(e.message || '读取配置失败', 'error');
      return;
    }
    var toml = detail && typeof detail.toml === 'string' ? detail.toml : '';
    var body = document.createElement('div');
    body.innerHTML =
      '<p class="field-hint" style="margin-bottom:10px">只读预览，不会修改配置；如需修改请使用「编辑」。</p>' +
      '<pre class="toml-preview" tabindex="0" aria-label="配置 TOML 预览"></pre>';
    body.querySelector('.toml-preview').textContent = toml || '（空配置）';
    var footer = document.createElement('div');
    footer.innerHTML =
      '<button type="button" class="btn btn--secondary" data-preview-action="copy">' +
      icon('copy') +
      '<span>复制 TOML</span></button>';
    ET.openModal({
      title: '预览配置 · ' + name,
      body: body,
      footer: footer,
      size: 'wide',
      onMount: function () {
        footer.querySelector('[data-preview-action="copy"]').addEventListener('click', function () {
          ET.copyText(toml, '配置 TOML 已复制');
        });
      }
    });
  }

  /* ---------- 从 TOML 导入：快捷入口（新建空表单后切到 TOML 模式） ---------- */
  function openImportModal() {
    ET.openModal({
      title: '从 TOML 导入配置',
      body:
        '<label class="field"><span class="field-label">配置名 <span class="req">*</span></span>' +
        '<input id="importName" class="input" type="text" placeholder="例如 home" autocomplete="off" spellcheck="false" />' +
        '<span class="field-hint">仅字母、数字及 . _ -，最长 64 个字符</span></label>' +
        '<label class="field" style="margin-top:12px"><span class="field-label">TOML 内容</span>' +
        '<textarea id="importToml" class="textarea toml-editor" style="min-height:260px" placeholder="粘贴已有的 EasyTier 配置 TOML…" spellcheck="false"></textarea></label>' +
        '<div class="form-error" id="importError" role="alert" style="margin-top:10px"></div>',
      footer:
        '<button type="button" class="btn btn--primary" data-import-action="ok">' +
        icon('check') +
        '<span>导入</span></button>',
      onMount: function (modal) {
        var nameEl = document.getElementById('importName');
        var tomlEl = document.getElementById('importToml');
        var errEl = document.getElementById('importError');
        // 右上角 X 已可关闭弹窗，不再重复放“取消”按钮
        modal.footer.querySelector('[data-import-action="ok"]').addEventListener('click', async function () {
          if (modal.busy) return;
          var name = nameEl.value.trim();
          if (!name) {
            errEl.textContent = '请填写配置名';
            nameEl.focus();
            return;
          }
          if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(name)) {
            errEl.textContent = '配置名不合法：需以字母或数字开头，仅允许字母数字及 . _ -，最长 64 个字符';
            nameEl.focus();
            return;
          }
          errEl.textContent = '';
          modal.setBusy(true);
          try {
            await ET.api('api/configs', { method: 'POST', body: { name: name, toml: tomlEl.value } });
            modal.setBusy(false);
            modal.close();
            ET.toast('配置已导入', 'success');
            await ET.loadConfigs();
          } catch (e) {
            modal.setBusy(false);
            errEl.textContent = e.message || '导入失败';
          }
        });
        nameEl.focus();
      }
    });
  }

  ET.confirm = confirmDialog;
  ET.renderConfigs = renderConfigs;
  ET.openConfigModal = openConfigModal;
  ET.openPreviewModal = openPreviewModal;
  ET.openImportModal = openImportModal;
})();
