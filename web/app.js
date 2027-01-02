/* ==========================================================================
   TierDesk 页面主逻辑：概览仪表盘（状态/节点/拓扑/Peer 表格）、日志页、
   页签切换、轮询节流与启动装配。配置编辑在 config.js，WireGuard 页在 wg.js。
   ========================================================================== */
(function () {
  'use strict';

  var ET = window.ET;
  var state = ET.state;
  var esc = ET.esc;
  var icon = ET.icon;
  var fmt = ET.fmt;

  function $(id) {
    return document.getElementById(id);
  }

  /* ================= 运行态与配置列表 ================= */

  // 列表和状态都带有运行标记。按发起顺序比较，避免旧轮询较晚返回时覆盖新列表。
  var requestOrder = 0;
  var latestList = 0;
  var statusRequest = 0;
  var lastGoodStatus = 0;

  /** 根据当前运行状态同步配置卡片上的 running 标记；返回是否有变化。 */
  function syncConfigRunning() {
    var st = state.status;
    var changed = false;
    (state.configs || []).forEach(function (c) {
      var running = !!(st && st.running && st.config === c.name);
      if (c.running !== running) {
        c.running = running;
        changed = true;
      }
    });
    return changed;
  }

  async function loadConfigs() {
    var order = ++requestOrder;
    try {
      var data = await ET.api('api/configs');
      if (order < latestList) return;
      latestList = order;
      state.configs = data && Array.isArray(data.items) ? data.items : [];
      state.configsLoaded = true;
    } catch (e) {
      if (order < latestList) return;
      state.configsLoaded = true;
      if (state.tab === 'configs') {
        $('configsRoot').innerHTML = errorCard('无法读取配置列表', e.message || '请稍后重试', true);
      }
      return;
    }
    // 只有已成功返回的新状态才能纠正列表，未完成或失败的请求不能代表当前运行态。
    if (lastGoodStatus > order) syncConfigRunning();
    if (state.tab === 'configs') ET.renderConfigs();
    if (state.tab === 'overview' && (!state.status || !state.status.running)) renderOverview();
  }

  /** 按当前页签裁剪状态查询：概览不需要门户，WireGuard 页不需要对端/路由/流量。 */
  function statusView() {
    if (state.tab === 'overview') return 'overview';
    if (state.tab === 'wg') return 'wg';
    return 'min';
  }

  async function refreshStatus(silent, force) {
    if (state.refreshing && !force) return;
    // 启动前必须重新查询，不能复用点击之前已在途的旧快照。
    var order = ++requestOrder;
    statusRequest = order;
    state.refreshing = true;
    try {
      var st = await ET.api('api/status?view=' + statusView());
      if (order !== statusRequest) return;
      if (typeof st.running !== 'boolean' || (st.running && !st.config)) {
        throw new Error('无法确认当前运行状态，请刷新后重试');
      }
      lastGoodStatus = order;
      state.status = st;
      syncTrafficPoll();
      state.statusLoaded = true;
      state.pollFailures = 0;
      var changed = order > latestList && syncConfigRunning();
      renderHeader();
      if (state.tab === 'overview') renderOverview();
      if (state.tab === 'wg' && window.WG) window.WG.render();
      if (state.tab === 'credentials' && window.Credentials) window.Credentials.refresh();
      if (state.tab === 'configs' && changed) ET.renderConfigs();
      return st;
    } catch (e) {
      if (order !== statusRequest) return;
      state.pollFailures++;
      if (!trafficSession) refreshMeters(null);
      state.statusLoaded = true;
      renderHeader();
      if (state.tab === 'overview') {
        $('overviewRoot').classList.add('topo-stale');
        renderOverviewError(e.message);
      }
      if (state.tab === 'wg' && window.WG) window.WG.render();
      if (state.tab === 'credentials' && window.Credentials) window.Credentials.refresh();
      if (!silent) ET.toast(e.message || '获取状态失败', 'error');
    } finally {
      if (order === statusRequest) state.refreshing = false;
    }
  }

  function renderHeader() {
    var pill = $('statusPill');
    if (pill) {
      var st = state.status;
      var cls = 'status-pill status-pill--stopped';
      var text = '加载中';
      if (st && state.pollFailures) {
        cls = 'status-pill status-pill--error';
        text = '状态待更新';
      } else if (st) {
        if (st.running) {
          cls = 'status-pill status-pill--running';
          text = '运行中';
        } else if (st.lastError) {
          cls = 'status-pill status-pill--error';
          text = '已停止';
        } else {
          cls = 'status-pill status-pill--stopped';
          text = '已停止';
        }
      } else if (state.statusLoaded) {
        cls = 'status-pill status-pill--error';
        text = '离线';
      }
      pill.className = cls;
      pill.innerHTML = '<span class="dot"></span><span class="status-text"></span>';
      pill.querySelector('.status-text').textContent = text;
    }
    if (state.meta) {
      var cv = $('coreVer');
      if (cv) {
        var fullVer = state.meta.coreVersion || '';
        var verEl = cv.querySelector('.core-badge-ver');
        if (verEl) verEl.textContent = fullVer ? fmt.shortCore(fullVer) : '—';
        cv.setAttribute('data-tip', fullVer ? 'EasyTier 内核版本：' + fullVer : 'EasyTier 内核版本');
      }
    }
  }

  /* ================= 启停 / 删除动作 ================= */

  // 停止网络会清除服务端自动恢复标记。仅在当前浏览器记住配置名，方便重启，
  // 不改变手动停止后 NAS 重启也不自动拉起网络的约定。
  var lastConfig = '';
  try { lastConfig = localStorage.getItem('tierdesk.lastConfig') || ''; } catch (e) { /* 隐私模式 */ }

  function rememberConfig(name) {
    if (!name || lastConfig === name) return;
    lastConfig = name;
    try { localStorage.setItem('tierdesk.lastConfig', name); } catch (e) { /* 回退到内存 */ }
  }

  async function startConfig(name) {
    if (!name || state.busy) return;
    // 查询、确认、提交共用一把忙碌锁，双击不会重复发起切网操作。
    state.busy = true;
    if (state.tab === 'overview') renderOverview();
    var submitted = false;
    try {
      var st = await refreshStatus(false, true);
      if (!st) return;
      if (st.running) {
        var ok = await ET.confirm({
          title: st.config === name ? '重启网络' : '切换网络',
          message: '当前正在运行“' + st.config + '”，启动“' + name + '”会先停止它。继续吗？',
          confirmText: '停止并启动'
        });
        if (!ok) return;
      }
      submitted = true;
      await ET.api('api/configs/' + encodeURIComponent(name) + '/start', { method: 'POST' });
      rememberConfig(name);
      ET.toast('网络已启动', 'success');
    } catch (e) {
      ET.toast(e.message || '启动失败', 'error');
    } finally {
      state.busy = false;
      if (submitted) {
        await loadConfigs();
        await refreshStatus(true, true);
      } else if (state.tab === 'overview' && state.status) {
        renderOverview();
      }
    }
  }

  async function stopNetwork() {
    if (state.busy) return;
    var ok = await ET.confirm({
      title: '停止网络',
      message: '停止后虚拟网络将断开连接，确定要停止吗？',
      confirmText: '停止',
      danger: true
    });
    if (!ok) return;
    state.busy = true;
    if (state.status) rememberConfig(state.status.config);
    if (state.tab === 'overview') renderOverview();
    try {
      await ET.api('api/stop', { method: 'POST' });
      ET.toast('网络已停止', 'success');
    } catch (e) {
      ET.toast(e.message || '停止失败', 'error');
    } finally {
      state.busy = false;
      await loadConfigs();
      await refreshStatus(true, true);
    }
  }

  async function deleteConfig(name) {
    if (!name || state.busy) return;
    var ok = await ET.confirm({
      title: '删除配置',
      message: '确定删除配置“' + name + '”吗？删除后无法恢复。',
      confirmText: '删除',
      danger: true
    });
    if (!ok) return;
    state.busy = true;
    try {
      await ET.api('api/configs/' + encodeURIComponent(name), { method: 'DELETE' });
      ET.toast('配置已删除', 'success');
    } catch (e) {
      ET.toast(e.message || '删除失败', 'error');
    } finally {
      state.busy = false;
      await loadConfigs();
      await refreshStatus(true);
    }
  }

  /* ================= 概览仪表盘 ================= */

  function latencyOf(peer) {
    return parseFloat(String(peer && peer.lat_ms !== undefined && peer.lat_ms !== null ? peer.lat_ms : ''));
  }

  function costLabel(cost) {
    if (cost === 'Local') return '本机';
    if (cost === 'p2p') return 'P2P';
    return '中继';
  }

  function costBadge(cost) {
    var tone = cost === 'Local' ? 'neutral' : cost === 'p2p' ? 'success' : 'warning';
    return '<span class="badge badge--' + tone + '"><span class="dot"></span>' + esc(costLabel(cost)) + '</span>';
  }

  /**
   * 把对端分为本机、普通设备与公共共享节点（EasyTier 公共服务器）。
   * 公共共享节点只是帮助穿透/中继的基础设施，不应被误当成用户自己的设备。
   */
  function classifyPeers(peers) {
    var remote = peers.filter(function (p) { return p.cost !== 'Local'; });
    var publicPeers = remote.filter(function (p) { return fmt.isPublicServer(p.hostname); });
    var devices = remote.filter(function (p) { return !fmt.isPublicServer(p.hostname); });
    return { devices: devices, publicPeers: publicPeers };
  }

  /** 生成对端数量摘要：2 个对端设备 · 1 个公共中继（没有公共节点时只显示设备数）。 */
  function peerSummary(counts) {
    var parts = [];
    if (counts.devices.length || !counts.publicPeers.length) parts.push(counts.devices.length + ' 个对端设备');
    if (counts.publicPeers.length) parts.push(counts.publicPeers.length + ' 个公共中继');
    return parts.join(' · ');
  }

  /** 公共共享节点在拓扑中的无障碍/提示名称：带实例 ID，便于排查连接的是哪个公共节点。 */
  function publicServerTitle(hostname) {
    var id = fmt.serverId(hostname);
    return id ? '公共共享节点（' + id + '）' : '公共共享节点';
  }

  function kpi(ic, label, value, mono, title) {
    return (
      '<div class="card kpi"><div class="kpi-label">' +
      icon(ic) +
      '<span>' +
      esc(label) +
      '</span></div><div class="kpi-value' +
      (mono ? ' kpi-value--mono' : '') +
      '"' +
      (title ? ' data-tip="' + esc(title) + '"' : '') +
      '>' +
      esc(value) +
      '</div></div>'
    );
  }

  /** 渲染对端节点表格行（NAT 中文化；公共共享节点用友好名称与“公共服务器”地址）。 */
  function peerRowHtml(peer) {
    var lat = latencyOf(peer);
    var tone = fmt.latencyTone(lat);
    var latText = isFinite(lat) ? lat.toFixed(1) + ' ms' : '—';
    var barWidth = isFinite(lat) ? Math.max(8, Math.min(100, (lat / 400) * 100)) : 6;
    // 路径：直连显示“直连”，中继显示经由谁及跳数；本机不显示
    var route = peer._route;
    var via = route && route.nextHop && route.nextHop !== 'DIRECT' ? route.nextHop : '';
    if (fmt.isPublicServer(via)) via = '公共共享节点';
    var pathCell = peer.cost === 'Local' ? '<td>—</td>' :
      via ? '<td><span class="path-chip path-chip--relay" data-tip="路径延迟 ' + (route.pathLatency > 0 ? fmt.fmtLatency(route.pathLatency) : '未知') + '">' +
        esc('经由 ' + via) + '<small>' + route.pathLen + ' 跳</small></span></td>' :
      '<td><span class="path-chip">直连</span></td>';
    var rawIpv4 = String(peer.ipv4 || '').trim();
    var ipv4 = rawIpv4 ? rawIpv4.split('/')[0] : '—';
    var lossRaw = peer.loss_rate !== undefined && peer.loss_rate !== null && peer.loss_rate !== '' ? String(peer.loss_rate) : '';
    var loss = lossRaw ? lossRaw.replace(/%$/, '') + '%' : '—';
    var isPublic = fmt.isPublicServer(peer.hostname);
    var rawName = String(peer.hostname || '—');
    // 公共共享节点：主机名显示为「公共共享节点」，原始实例名与地址放入悬停提示
    var nameCell = isPublic
      ? '<span class="peer-host peer-host--public" data-tip="' + esc(publicServerTitle(peer.hostname)) + '">' +
        icon('globe', 'ic--sm') + '<span>公共共享节点</span></span>'
      : '<span class="peer-host">' + icon('server', 'ic--sm') + '<span>' + esc(rawName) + '</span></span>';
    var ipCell = isPublic
      ? '<td class="peer-server-cell" data-tip="' + esc(rawIpv4 ? '公共服务器地址：' + rawIpv4 : '公共共享节点') + '">公共服务器</td>'
      : '<td class="mono">' + esc(ipv4) + '</td>';
    var rowClass = peer.cost === 'Local' ? ' class="peer-row--local"' : (isPublic ? ' class="peer-row--public"' : '');
    return (
      '<tr' + rowClass + '>' +
      '<td class="wrap">' + nameCell + '</td>' +
      ipCell +
      '<td>' + costBadge(peer.cost) + '</td>' +
      pathCell +
      '<td><span class="latency-chip latency-chip--' + tone + '"><span class="bar"><i style="width:' + barWidth + '%"></i></span>' + esc(latText) + '</span></td>' +
      '<td class="num">' + esc(loss) + '</td>' +
      '<td class="num">' + esc(fmt.fmtBytes(peer.tx_bytes)) + '</td>' +
      '<td class="num">' + esc(fmt.fmtBytes(peer.rx_bytes)) + '</td>' +
      '<td>' + esc(peer.tunnel_proto || '—') + '</td>' +
      '<td' +
      (fmt.natOfficial(peer.nat_type) ? ' data-tip="' + esc(fmt.natOfficial(peer.nat_type)) + '"' : '') +
      '>' +
      esc(fmt.natType(peer.nat_type)) +
      '</td>' +
      '</tr>'
    );
  }

  /* 仅在拿到新的内核样本时更新速率。重复渲染、命中缓存都不能产生假的 0 B/s。 */
  var trafficBase = null;
  // 只在内存里保留实时图需要的点，画满后逐点滚动，不再维护多档历史窗口。
  var rateSamples = [];
  var maxRatePoints = 20;
  var selectedTime = null;
  var trafficSession = null;

  /** 只在概览可见时读取轻量计数。整页刷新只负责启停采样，不将旧缓存倒灌到曲线。 */
  function syncTrafficPoll() {
    var st = state.status;
    var active = state.tab === 'overview' && document.visibilityState === 'visible' && st && st.running;
    if (active && trafficSession && trafficSession.pid === st.pid && trafficSession.startedAt === st.startedAt) return;
    if (trafficSession) clearTimeout(trafficSession.timer);
    trafficSession = null;
    updateTraffic(null);
    if (!active) return;
    var session = { pid: st.pid, startedAt: st.startedAt, timer: null };
    trafficSession = session;
    updateTraffic(st.traffic);
    // 首屏已有累计值时下一秒计算速率，缺少基线时立即补查。
    session.timer = setTimeout(function () { pollTraffic(session); }, trafficBase ? 1000 : 0);
  }

  async function pollTraffic(session) {
    if (session !== trafficSession) return;
    var start = performance.now();
    try {
      var data = await ET.api('api/traffic');
      if (session !== trafficSession) return;
      if (!data.running || data.pid !== session.pid || data.startedAt !== session.startedAt) {
        refreshMeters(null);
        refreshStatus(true);
      } else {
        refreshMeters(data.traffic);
      }
    } catch (e) {
      if (session === trafficSession) refreshMeters(null);
    } finally {
      // 等前一请求结束再安排下一次，扣除查询时间；失败时退回较慢重试。
      if (session === trafficSession) {
        var delay = trafficBase ? Math.max(100, 1000 - (performance.now() - start)) : 3000;
        session.timer = setTimeout(function () { pollTraffic(session); }, delay);
      }
    }
  }

  /** 局部重绘，避免每秒重置拓扑动画或中断键盘查看采样点。 */
  function refreshMeters(sample) {
    if (sample && trafficBase && sample.sampledAt === trafficBase.time) return;
    updateTraffic(sample);
    var panel = document.querySelector('.traffic-card');
    if (!panel) return;
    var focused = document.activeElement.id === 'ratePicker';
    var time = selectedTime;
    panel.outerHTML = trafficPanel();
    selectedTime = time;
    bindRateChart();
    // 每次局部重绘后重新按刻度文字宽度收紧纵轴留白
    fitRateAxis();
    if (focused && $('ratePicker')) $('ratePicker').focus({ preventScroll: true });
  }

  function updateTraffic(sample) {
    if (!sample || ![sample.txBytes, sample.rxBytes, sample.sampledAt].every(Number.isFinite)) {
      trafficBase = null;
      rateSamples = [];
      selectedTime = null;
      return;
    }
    var prev = trafficBase;
    var elapsed = prev ? (sample.sampledAt - prev.time) / 1000 : 0;
    // 切换实例由 syncTrafficPoll 清空基线。长时间中断或计数器回退时不计算跨段速率。
    if (!prev || elapsed <= 0 || elapsed > 12 || sample.txBytes < prev.tx || sample.rxBytes < prev.rx) {
      rateSamples = [];
      selectedTime = null;
    } else {
      rateSamples.push({ time: sample.sampledAt, tx: (sample.txBytes - prev.tx) / elapsed, rx: (sample.rxBytes - prev.rx) / elapsed });
      if (rateSamples.length > maxRatePoints) rateSamples.shift();
    }
    trafficBase = { time: sample.sampledAt, tx: sample.txBytes, rx: sample.rxBytes };
  }

  function rateText(value) {
    return fmt.fmtBytes(Math.round(value)) + '/s';
  }

  function trafficMeter(key, label) {
    var latest = rateSamples[rateSamples.length - 1];
    var total = trafficBase ? fmt.fmtBytes(trafficBase[key]) : '—';
    return '<div class="traffic-meter traffic-' + key + '">' +
      '<span class="traffic-label">' + icon('arrow-up') + label + '</span>' +
      '<span class="traffic-rate">' + (latest ? rateText(latest[key]) : '—') + '</span>' +
      '<span class="traffic-total">累计 ' + total + '</span></div>';
  }

  /** 双线用同一纵轴，依据当前窗口的较大峰值取整，刻度按 1、2、2.5、5、10 倍递进。 */
  function rateScale(points) {
    var peak = points.reduce(function (max, p) { return Math.max(max, p.tx, p.rx); }, 0);
    var unit = Math.min(4, Math.floor(Math.log(Math.max(1, peak)) / Math.log(1024)));
    var size = Math.pow(1024, unit);
    var raw = Math.max(unit ? 0.1 : 1, peak / size / 4);
    var base = Math.pow(10, Math.floor(Math.log10(raw)));
    var step = [1, 2, 2.5, 5, 10].find(function (n) { return n * base >= raw; }) * base;
    return { max: 4 * step * size, step: step, unit: ['B', 'KB', 'MB', 'GB', 'TB'][unit] + '/s' };
  }

  /** 用相邻线段中较缓的斜率连接采样点。峰谷和平台处切线水平，
   * 使每一段的控制点都落在两端数值之间，不会画出负速率或虚假的峰值。 */
  function smoothRatePath(points, key) {
    function slope(a, b) { return (b[key] - a[key]) / (b.x - a.x); }
    var tangents = points.map(function (point, i) {
      if (i === 0) return slope(point, points[1]);
      if (i === points.length - 1) return slope(points[i - 1], point);
      var left = slope(points[i - 1], point);
      var right = slope(point, points[i + 1]);
      return left * right <= 0 ? 0 : Math.sign(left) * Math.min(Math.abs(left), Math.abs(right));
    });
    var path = 'M' + points[0].x + ' ' + points[0][key];
    for (var i = 1; i < points.length; i++) {
      var a = points[i - 1];
      var b = points[i];
      var dx = (b.x - a.x) / 3;
      path += ' C' + [a.x + dx, a[key] + tangents[i - 1] * dx,
        b.x - dx, b[key] - tangents[i] * dx, b.x, b[key]].join(' ');
    }
    return path;
  }

  // 描边和渐变共用同一条曲线路径，避免圆滑后的线条与下方填充错位。
  function seriesHtml(points, key) {
    var path = smoothRatePath(points, key);
    return '<g class="traffic-' + key + '"><defs><linearGradient id="rate-' + key + '" x2="0" y2="1">' +
      '<stop stop-color="currentColor" stop-opacity=".15"/><stop offset="1" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs>' +
      '<path d="' + path + ' V200 H0 Z" fill="url(#rate-' + key + ')"/>' +
      '<path class="rate-line" d="' + path + '" vector-effect="non-scaling-stroke"/></g>';
  }

  /** 折线、刻度和游标都按同一组真实采样时间定位，不假定轮询严格等间隔。 */
  function ratePosition(time) {
    if (rateSamples.length === 1) return 1;
    var first = rateSamples[0].time;
    return (time - first) / (trafficBase.time - first);
  }

  function rateChart() {
    var start = rateSamples.length ? rateSamples[0].time : trafficBase.time;
    var scale = rateScale(rateSamples);
    var points = rateSamples.map(function (p) {
      return { x: 1000 * ratePosition(p.time), tx: 200 * (1 - p.tx / scale.max), rx: 200 * (1 - p.rx / scale.max) };
    });
    var grid = [4, 3, 2, 1, 0].map(function (i) {
      var label = Number((scale.step * i).toFixed(3)) + (i ? ' ' + scale.unit : '');
      return '<span class="rate-grid" style="bottom:' + i * 25 + '%"><span>' + label + '</span></span>';
    }).join('');
    // 首次只有累计量时先显示坐标；第一个速率点由游标绘制，第二个点起连线。
    var intervals = Math.min(6, Math.floor((trafficBase.time - start) / 1000));
    var ticks = Array.from({ length: intervals + 1 }, function (_, i) {
      var fraction = intervals ? i / intervals : 1;
      var stamp = start + (trafficBase.time - start) * fraction;
      return '<time style="left:' + (fraction * 100) + '%">' + fmt.fmtTime(stamp / 1000) + '</time>';
    }).join('');
    return '<div class="rate-plot" id="ratePlot" data-max="' + scale.max + '">' + grid +
      '<svg class="rate-chart" viewBox="0 0 1000 200" preserveAspectRatio="none" aria-hidden="true">' +
      (points.length > 1 ? seriesHtml(points, 'tx') + seriesHtml(points, 'rx') : '') + '</svg><div class="rate-times">' + ticks + '</div>' +
      '<div class="rate-cursor" hidden><i class="traffic-tx"></i><i class="traffic-rx"></i></div>' +
      '<div class="rate-tip" hidden></div>' +
      (points.length ? '<input id="ratePicker" type="range" min="0" max="' + (points.length - 1) + '" value="' + (points.length - 1) +
      '" aria-label="查看分时速率，左右方向键切换采样点">' : '') + '</div>';
  }

  /** 按当前最宽刻度文字收缩纵轴留白：写入 --axis-w，CSS 用它计算左边距。 */
  function fitRateAxis() {
    var plot = $('ratePlot');
    if (!plot) return;
    var max = 0;
    Array.prototype.forEach.call(plot.querySelectorAll('.rate-grid span'), function (el) {
      var w = el.getBoundingClientRect().width;
      if (w > max) max = w;
    });
    if (max > 0) plot.style.setProperty('--axis-w', Math.ceil(max) + 'px');
  }

  function trafficPanel() {
    return '<section class="card span-12 traffic-card" aria-label="本机网络状态"><div class="card-head">' +
      '<h2 class="card-title">' + icon('activity') + '网络状态</h2>' +
      '<div class="traffic-meters">' + trafficMeter('tx', '上传') + trafficMeter('rx', '下载') + '</div></div>' +
      (trafficBase ? rateChart() : '<div class="rate-wait">统计暂不可用</div>') + '</section>';
  }

  /** 指针按时间选最近的真实样本；键盘使用原生范围控件逐点移动，不对缺失数据做插值。 */
  function inspectRate(time) {
    var plot = $('ratePlot');
    if (!plot || !trafficBase) return;
    var cursor = plot.querySelector('.rate-cursor');
    var tip = plot.querySelector('.rate-tip');
    var picker = $('ratePicker');
    var points = rateSamples;
    var point = points[points.length - 1];
    if (!point) return;
    if (time != null && time >= points[0].time) {
      point = points.reduce(function (best, p) { return Math.abs(p.time - time) < Math.abs(best.time - time) ? p : best; });
    } else time = null;
    selectedTime = time == null ? null : point.time;
    var stamp = fmt.fmtTime(point.time / 1000);
    picker.value = points.indexOf(point);
    picker.setAttribute('aria-valuetext', stamp + '，上传 ' + rateText(point.tx) + '，下载 ' + rateText(point.rx));
    var x = ratePosition(point.time);
    cursor.hidden = false;
    cursor.classList.toggle('is-latest', selectedTime == null);
    cursor.style.left = 100 * x + '%';
    ['tx', 'rx'].forEach(function (key) {
      cursor.querySelector('.traffic-' + key).style.bottom = (100 * point[key] / Number(plot.dataset.max)) + '%';
    });
    tip.hidden = selectedTime == null;
    if (tip.hidden) return;
    tip.innerHTML = '<time>' + stamp + '</time><span class="traffic-tx">上传 ' + rateText(point.tx) + '</span>' +
      '<span class="traffic-rx">下载 ' + rateText(point.rx) + '</span>';
    var offset = x * plot.clientWidth + (x > 0.5 ? -tip.offsetWidth - 12 : 12);
    tip.style.left = Math.max(0, Math.min(plot.clientWidth - tip.offsetWidth, offset)) + 'px';
  }

  function bindRateChart() {
    var picker = $('ratePicker');
    if (!picker) return;
    function pointAt(e) {
      if (!rateSamples.length) return;
      var box = picker.getBoundingClientRect();
      var x = Math.max(0, Math.min(1, (e.clientX - box.left) / box.width));
      var start = rateSamples[0].time;
      inspectRate(start + x * (trafficBase.time - start));
    }
    picker.onpointerdown = function (e) {
      // 原生滑块会把样本均匀摊开，指针操作需要按实际时间定位。
      e.preventDefault();
      pointAt(e);
    };
    picker.onpointermove = pointAt;
    picker.onpointerleave = function (e) { if (e.pointerType === 'mouse') inspectRate(null); };
    picker.oninput = function () {
      var point = rateSamples[Number(picker.value)];
      if (point) inspectRate(point.time);
    };
    picker.onfocus = function () { if (trafficBase) inspectRate(selectedTime || trafficBase.time); };
    picker.onblur = function () { inspectRate(null); };
    picker.onkeydown = function (e) { if (e.key === 'Escape') inspectRate(null); };
    inspectRate(selectedTime);
  }

  /** 节点名称、链路类型和延迟固定在同一块内，长名称截断后仍可悬停查看。 */
  /** 取本机对外代理的子网网段：优先路由表本机条目，其次 node 返回的 proxy_cidrs。 */
  function localProxyCidrs(node, routes) {
    var host = node && node.hostname;
    var list = (Array.isArray(routes) ? routes : []).filter(function (r) {
      return r && r.hostname === host && Array.isArray(r.proxyCidrs);
    })[0];
    if (list && list.proxyCidrs.length) return list.proxyCidrs;
    return node && Array.isArray(node.proxy_cidrs) ? node.proxy_cidrs : [];
  }

  /** 把路由表按主机名索引，供拓扑查找下一跳、跳数与代理网段。 */
  function indexRoutes(routes) {
    var map = {};
    (Array.isArray(routes) ? routes : []).forEach(function (r) {
      if (r && r.hostname) map[r.hostname] = r;
    });
    return map;
  }

  function topologyPeer(peer, route) {
    var publicNode = fmt.isPublicServer(peer.hostname);
    var name = publicNode ? '公共共享节点' : String(peer.hostname || '未命名设备');
    var latency = latencyOf(peer);
    // 下一跳：DIRECT 或本机为空表示直连；否则是经由该节点的中继链路
    var via = route && route.nextHop && route.nextHop !== 'DIRECT' ? route.nextHop : '';
    if (fmt.isPublicServer(via)) via = '公共共享节点';
    var hops = route && route.pathLen > 1 ? ' · ' + route.pathLen + ' 跳' : '';
    var pathLat = route && route.pathLatency > 0 ? ' · 路径 ' + fmt.fmtLatency(route.pathLatency) : '';
    var detail = (via ? '经由 ' + via + hops : costLabel(peer.cost)) +
      ' · ' + (isFinite(latency) ? fmt.fmtLatency(latency) : '延迟未知') + pathLat;
    var title = (publicNode ? publicServerTitle(peer.hostname) : name) + '，' + detail;
    return '<div class="topo-peer tone-' + fmt.latencyTone(latency) + '" tabindex="0" role="img" aria-label="' + esc(title) +
      '" data-tip="' + esc(title) + '" data-relay="' + (peer.cost !== 'p2p') + '">' +
      '<span class="topo-symbol' + (publicNode ? ' is-public' : '') + '">' + icon(publicNode ? 'globe' : 'server') + '</span>' +
      '<div class="topo-copy"><span class="topo-name">' + esc(name) + '</span><span class="topo-detail">' + esc(detail) + '</span></div></div>';
  }

  /** 桌面左右分流、手机单侧树形；每列等距排列，设备优先，完整明细保留在表格。 */
  function topologyMap(node, counts, routes) {
    var peers = counts.devices.concat(counts.publicPeers);
    if (!peers.length) return '<div class="topology-empty">' + ET.emptyArt('network', 'sm') + '<div>等待其他节点接入</div></div>';
    var byHost = indexRoutes(routes);
    var shown = peers.slice(0, 8);
    var split = Math.floor(shown.length / 2);
    var host = node.hostname || '本机';
    var ip = String(node.ipv4_addr || '').split('/')[0];
    var render = function (p) { return topologyPeer(p, byHost[p.hostname]); };
    var relayCount = shown.filter(function (p) { return p.cost !== 'p2p'; }).length;
    return '<div class="topology-wrap' + (split ? '' : ' topo-pair') + '">' +
      '<svg class="topology-svg" aria-hidden="true"></svg>' +
      '<div class="topo-side topo-left">' + shown.slice(0, split).map(render).join('') + '</div>' +
      '<div class="topo-hub"><span class="topo-core">' + icon('logo') + '</span>' +
      '<span class="topo-name" data-tip="' + esc(host) + '">' + esc(host) + '</span>' +
      '<span class="topo-detail">本机' + (ip ? ' · ' + esc(ip) : '') + '</span></div>' +
      '<div class="topo-side topo-right">' + shown.slice(split).map(render).join('') + '</div></div>' +
      (peers.length > shown.length ? '<div class="topo-more">另有 ' + (peers.length - shown.length) + ' 个对端，见下方表格</div>' : '');
  }

  /** 按实际卡片坐标画连接线，避免宽屏变形与手机端标签遮挡。曲线仅表示路径，不表示传输速率。 */
  function topologyLine(peer, index, bounds, hub) {
    var rect = peer.getBoundingClientRect();
    var left = rect.left < hub.left;
    var x = hub.left + hub.width / 2 - bounds.left;
    var y = hub.top + hub.height / 2 - bounds.top;
    var toX = (left ? rect.right : rect.left) - bounds.left;
    var toY = rect.top + rect.height / 2 - bounds.top;
    var mid = (x + toX) / 2;
    var d = 'M' + x + ' ' + y + ' C' + mid + ' ' + y + ' ' + mid + ' ' + toY + ' ' + toX + ' ' + toY;
    var dash = peer.dataset.relay === 'true' ? ' stroke-dasharray="6 6"' : '';
    var color = getComputedStyle(peer).getPropertyValue('--line-color');
    return '<g fill="none" stroke="' + color + '" stroke-linecap="round"><path d="' + d + '" stroke-width="7" opacity=".08"/>' +
      '<path d="' + d + '" stroke-width="1.8" opacity=".68"' + dash + '/>' +
      (peer.classList.contains('tone-none') ? '' : '<path class="topo-flow" pathLength="100" d="' + d + '" stroke-width="5" stroke-dasharray="0.15 109.85" style="animation-delay:-' + index * 0.47 + 's"/>') +
      '<circle cx="' + toX + '" cy="' + toY + '" r="3" fill="' + color + '"/></g>';
  }

  /** 概览页统一头部（与其他页保持一致的标题层级 + 状态更新时间）。 */
  function overviewPageHead() {
    var st = state.status;
    var meta = '';
    if (st && st.checkedAt) meta = (state.pollFailures ? '上次更新 ' : '更新于 ') + fmt.fmtTime(st.checkedAt);
    else if (!state.statusLoaded) meta = '正在获取状态…';
    return (
      '<div class="page-head"><div><h1>概览</h1>' +
      '<p class="page-sub">查看网络运行状态、连接拓扑与对端节点</p></div>' +
      (meta
        ? '<button type="button" class="page-head-meta" data-ov-action="refresh" data-tip="刷新状态">' + icon('refresh', 'ic--sm') + '<span>' + esc(meta) + '</span></button>'
        : '') +
      '</div>'
    );
  }

  /** 概览只保留一个网络操作入口，按真实运行状态切换动作和样式。 */
  function networkButton(running) {
    var style = running ? 'btn--danger-ghost btn--sm' : 'btn--primary';
    return '<button type="button" class="btn ' + style + '" data-ov-action="toggle-network"' +
      (state.busy ? ' disabled' : '') + '>' + icon(running ? 'stop' : 'refresh') +
      '<span>' + (running ? '停止' : '重启') + '</span></button>';
  }

  function overviewStoppedHtml(st) {
    var configs = state.configs || [];
    // 轮询时保留用户刚选的配置，不要每三秒自动切回第一项。
    var current = $('ovStartSelect');
    var selected = [current && current.value, st.desiredConfig, lastConfig].find(function (name) {
      return configs.some(function (c) { return c.name === name; });
    });
    var options = configs.map(function (c) {
      return '<option value="' + esc(c.name) + '"' + (c.name === selected ? ' selected' : '') + '>' +
        esc(c.name) + (c.networkName ? ' · ' + esc(c.networkName) : '') + '</option>';
    }).join('');
    var selectHtml = configs.length
      ? '<span class="select-wrap"><select id="ovStartSelect" class="select" aria-label="选择要启动的配置">' + options +
        '</select><svg class="ic select-arrow" aria-hidden="true"><use href="#i-sliders"></use></svg></span>'
      : '';
    var alertHtml = st.lastError
      ? '<div class="alert alert--danger" style="margin-top:16px;text-align:left">' + icon('alert') +
        '<span>' + esc(st.lastError) + '</span></div>'
      : '';
    var loading = !state.configsLoaded;
    return (
      overviewPageHead() +
      '<div class="bento"><section class="card span-12"><div class="empty">' +
      ET.emptyArt('network') +
      '<div class="empty-title">' + (loading ? '正在加载配置…' : 'EasyTier 网络未运行') + '</div>' +
      '<div class="empty-desc">选择已有配置或新建网络。启动后可查看本机网速、连接拓扑与对端状态。</div>' +
      alertHtml +
      '<div class="start-row">' + selectHtml +
      (configs.length ? networkButton(false) : '') +
      '<button type="button" class="btn btn--secondary" data-ov-action="new-config">' + icon('plus') + '<span>新建配置</span></button>' +
      '</div>' +
      (!configs.length && state.configsLoaded ? '<div class="field-hint" style="margin-top:10px">还没有配置，先新建一个吧。</div>' : '') +
      (configs.length
        ? '<div class="field-hint overview-hint">启动一次后会自动记住，应用或 NAS 重启时自动恢复（点击“停止”后不再自动启动）。</div>'
        : '') +
      '</div></section></div>'
    );
  }

  function overviewRunningHtml(st) {
    var node = st.node && typeof st.node === 'object' ? st.node : {};
    var peers = (Array.isArray(st.peers) ? st.peers : []).filter(function (p) {
      return p && typeof p === 'object';
    });
    var counts = classifyPeers(peers);
    var summary = peerSummary(counts);
    var hostname = node.hostname || '—';
    // 开启 DHCP 但内核尚未分配到地址时，明确显示“自动分配中”，不再只显示一个破折号
    var ipv4 = node.ipv4_addr || (node._dhcp ? '自动分配中' : '—');
    var networkName = node._network_name || node.network_name || '—';
    var natRaw = node.stun_info && (node.stun_info._udp_nat_type || node.stun_info.udp_nat_type);
    var nat = fmt.natType(natRaw);
    var natOfficial = fmt.natOfficial(natRaw);
    var uptime = st.startedAt ? fmt.fmtDuration(st.startedAt) : '—';
    var alerts = [];
    if (st.stale) {
      alerts.push(
        '<div class="alert alert--warning">' + icon('alert') + '<span>状态数据可能不是最新：' +
          esc(st.error || 'CLI 查询失败') + '</span></div>'
      );
    }
    if (st.lastError) {
      alerts.push('<div class="alert alert--danger">' + icon('alert') + '<span>' + esc(st.lastError) + '</span></div>');
    }
    // 排序：本机第一，其次自己的设备（按延迟），公共共享节点统一排在最后
    var sorted = peers.slice().sort(function (a, b) {
      function rank(p) {
        if (p.cost === 'Local') return 0;
        return fmt.isPublicServer(p.hostname) ? 2 : 1;
      }
      var ra = rank(a);
      var rb = rank(b);
      if (ra !== rb) return ra - rb;
      var la = latencyOf(a);
      var lb = latencyOf(b);
      if (!isFinite(la) && !isFinite(lb)) return String(a.hostname || '').localeCompare(String(b.hostname || ''));
      if (!isFinite(la)) return 1;
      if (!isFinite(lb)) return -1;
      return la - lb;
    });
    // 把路由信息挂到对端上，供表格显示“经由谁、几跳”
    var routeByHost = indexRoutes(st.routes);
    sorted.forEach(function (p) { p._route = routeByHost[p.hostname] || null; });
    var tableHtml = sorted.length
      ? '<div class="table-wrap"><table class="peers-table"><caption class="sr-only">对端节点列表</caption>' +
        '<thead><tr><th>主机名</th><th>虚拟 IP</th><th>链路</th><th>路径</th><th>延迟</th><th class="num">丢包</th><th class="num">发送</th><th class="num">接收</th><th>协议</th><th>NAT</th></tr></thead>' +
        '<tbody>' + sorted.map(peerRowHtml).join('') + '</tbody></table></div>'
      : '<div class="empty" style="padding:28px 12px">' + ET.emptyArt('network', 'sm') +
        '<div class="empty-title">暂无对端节点</div>' +
        '<div class="empty-desc">确认其他设备使用相同的网络名称与密钥，并连接到同一共享节点或对端。</div></div>';

    return (
      overviewPageHead() +
      '<div class="bento">' +
      '<section class="card hero-card span-5">' +
      // 运行状态由右上角全局状态标签展示；停止按钮并入网络名称行右侧，避免顶部空出一整行
      '<div class="hero-ident">' +
      '<span class="hero-mark" aria-hidden="true">' + icon('logo') + '</span>' +
      '<div class="hero-ident-text"><div class="hero-eyebrow">当前网络</div>' +
      '<div class="hero-config">' + esc(st.config || '—') + '</div></div>' +
      '<div class="hero-action">' + networkButton(true) + '</div>' +
      '</div>' +
      '<div class="hero-chips">' +
      '<span class="hero-chip">' + icon('clock') + '<span>已运行 ' + esc(uptime) + '</span></span>' +
      (counts.devices.length || !counts.publicPeers.length
        ? '<span class="hero-chip">' + icon('server') + '<span>' + counts.devices.length + ' 个对端设备</span></span>'
        : '') +
      (counts.publicPeers.length
        ? '<span class="hero-chip hero-chip--public">' + icon('globe') + '<span>' + counts.publicPeers.length + ' 个公共中继</span></span>'
        : '') +
      (localProxyCidrs(st.node, st.routes).length
        ? '<span class="hero-chip hero-chip--cidr">' + icon('link', 'ic--sm') + '<span>代理 ' + localProxyCidrs(st.node, st.routes).length + ' 个子网</span></span>'
        : '') +
      '</div>' +
      (alerts.length ? '<div class="hero-alerts">' + alerts.join('') + '</div>' : '') +
      '</section>' +
      '<div class="span-7 kpi-grid">' +
      kpi('server', '主机名', hostname) +
      kpi('wifi', '虚拟 IP', ipv4, true) +
      kpi('link', '网络名称', networkName) +
      kpi('globe', 'NAT 类型', nat, false, natOfficial) +
      '</div>' +
      trafficPanel() +
      '<section class="card span-12 topology-card">' +
      '<div class="card-head"><h2 class="card-title">' + icon('wifi') + '连接拓扑</h2>' +
      '<div class="topology-legend"><span><i class="tone-good"></i>≤80 ms</span>' +
      '<span><i class="tone-warn"></i>80–200 ms</span><span><i class="tone-bad"></i>&gt;200 ms</span>' +
      '<span><i class="relay-line"></i>中继链路</span></div></div>' +
      topologyMap(node, counts, st.routes) + '</section>' +
      '<section class="card span-12">' +
      '<div class="card-head"><h2 class="card-title">' + icon('link') + '<span>对端节点</span></h2>' +
      '<span class="card-sub">' + esc(summary) + '</span></div>' +
      tableHtml +
      '</section>' +
      '</div>'
    );
  }

  function skeletonOverview() {
    var kpiSkeleton = '<div class="card kpi"><div class="skeleton" style="width:45%;height:12px"></div>' +
      '<div class="skeleton" style="width:65%;height:20px;margin-top:10px"></div></div>';
    return (
      overviewPageHead() +
      '<div class="bento">' +
      '<div class="card span-5"><div class="skeleton" style="width:35%;height:12px"></div>' +
      '<div class="skeleton" style="width:65%;height:28px;margin-top:12px"></div>' +
      '<div class="skeleton" style="width:50%;height:12px;margin-top:14px"></div>' +
      '<div class="skeleton" style="width:150px;height:40px;margin-top:20px"></div></div>' +
      '<div class="span-7 kpi-grid">' + kpiSkeleton + kpiSkeleton + kpiSkeleton + kpiSkeleton + '</div>' +
      '<div class="card span-12"><div class="skeleton skeleton-lg"></div></div>' +
      '</div>'
    );
  }

  /** 在布局确定后一次性绘制整层 SVG。轮询更新沿用同一动画时间轴，避免光点反复跳回起点。 */
  function syncTopology() {
    var root = $('overviewRoot');
    var svg = root.querySelector('.topology-svg');
    if (!svg || !svg.clientWidth) return;
    var bounds = svg.getBoundingClientRect();
    var hub = root.querySelector('.topo-core').getBoundingClientRect();
    var lines = Array.from(root.querySelectorAll('.topo-peer')).map(function (peer, index) {
      return topologyLine(peer, index, bounds, hub);
    });
    svg.innerHTML = lines.join('');
    root.classList.toggle('topo-stale', !!state.status.stale || !!state.pollFailures);
    var wrap = svg.parentElement;
    if (wrap.getAnimations) {
      wrap.getAnimations({ subtree: true }).forEach(function (animation) {
        if (animation.animationName === 'trace-link' || animation.animationName === 'hub-ring') animation.startTime = 0;
      });
    }
  }

  function renderOverview() {
    var root = $('overviewRoot');
    if (!root) return;
    if (!state.status) {
      root.innerHTML = skeletonOverview();
      return;
    }
    var focused = document.activeElement;
    var chartFocus = root.contains(focused) && focused.closest('.traffic-card') && focused.id;
    // 轮询替换 DOM 会触发旧滑块的 blur，保留的是采样时间而非会随窗口滚动的下标。
    var chartTime = selectedTime;
    var action = root.contains(focused) && focused.getAttribute('data-ov-action');
    var peerIndex = Array.prototype.indexOf.call(root.querySelectorAll('.topo-peer'), focused);
    root.innerHTML = state.status.running ? overviewRunningHtml(state.status) : overviewStoppedHtml(state.status);
    selectedTime = chartTime;
    bindRateChart();
    fitRateAxis();
    syncTopology();
    var next = chartFocus ? $(chartFocus) : action ? root.querySelector('[data-ov-action="' + action + '"]') : root.querySelectorAll('.topo-peer')[peerIndex];
    if (next) next.focus({ preventScroll: true });
  }

  function renderOverviewError(message) {
    var root = $('overviewRoot');
    if (!root) return;
    if (state.status) {
      // 保留上次成功的数据，只在首次失败时更新提示，连续重试不重复重建页面。
      if (state.pollFailures === 1) renderOverview();
      return;
    }
    root.innerHTML =
      overviewPageHead() +
      '<div class="bento"><section class="card span-12"><div class="empty">' +
      ET.emptyArt('alert') +
      '<div class="empty-title">无法获取运行状态</div>' +
      '<div class="empty-desc">' + esc(message || '请确认应用正在运行') + '</div>' +
      '<div class="empty-actions"><button type="button" class="btn btn--primary" data-ov-action="refresh">' +
      icon('refresh') + '<span>重试</span></button></div>' +
      '</div></section></div>';
  }

  function errorCard(title, message, forConfigs) {
    var action = forConfigs
      ? '<button type="button" class="btn btn--primary" data-cfg-action="retry">' + icon('refresh') + '<span>重试</span></button>'
      : '<button type="button" class="btn btn--primary" data-ov-action="refresh">' + icon('refresh') + '<span>重试</span></button>';
    return (
      '<section class="card"><div class="empty">' + ET.emptyArt('alert') +
      '<div class="empty-title">' + esc(title) + '</div>' +
      '<div class="empty-desc">' + esc(message || '') + '</div>' +
      '<div class="empty-actions">' + action + '</div></div></section>'
    );
  }

  /* ================= 页签与事件 ================= */

  function parseHash() {
    var h = String(location.hash || '').replace(/^#/, '');
    return ['overview', 'configs', 'wg', 'credentials', 'logs', 'about'].indexOf(h) >= 0 ? h : 'overview';
  }

  function switchTab(tab, initial) {
    if (['overview', 'configs', 'wg', 'credentials', 'logs', 'about'].indexOf(tab) < 0) tab = 'overview';
    if (state.tab === 'wg' && tab !== 'wg') window.WG.hideAddress();
    state.tab = tab;
    if (tab !== 'overview') syncTrafficPoll();
    Array.prototype.forEach.call(document.querySelectorAll('.tab'), function (btn) {
      var on = btn.getAttribute('data-tab') === tab;
      btn.setAttribute('aria-selected', on ? 'true' : 'false');
      btn.tabIndex = on ? 0 : -1;
    });
    Array.prototype.forEach.call(document.querySelectorAll('.page'), function (p) {
      p.classList.toggle('is-active', p.id === 'page-' + tab);
    });
    if (!initial) {
      try {
        history.replaceState(null, '', '#' + tab);
      } catch (e) {
        /* 忽略 */
      }
    }
    if (tab === 'overview') {
      renderOverview();
      refreshStatus(true);
    } else if (tab === 'configs') {
      ET.renderConfigs();
      loadConfigs();
    } else if (tab === 'wg') {
      if (window.WG) window.WG.render();
      refreshStatus(true);
    } else if (tab === 'credentials') {
      if (window.Credentials) window.Credentials.render();
      refreshStatus(true);
    } else if (tab === 'logs') {
      ET.logs.load(true, true);
    } else if (tab === 'about') {
      if (window.About) window.About.render();
    }
  }

  function onOverviewClick(e) {
    if (e.target.id !== 'ratePicker' && selectedTime != null) inspectRate(null);
    var target = e.target && e.target.closest ? e.target.closest('[data-ov-action]') : null;
    if (!target) return;
    var action = target.getAttribute('data-ov-action');
    var st = state.status || {};
    if (action === 'toggle-network') {
      if (st.running) stopNetwork();
      else if ($('ovStartSelect')) startConfig($('ovStartSelect').value);
    } else if (action === 'new-config') {
      ET.openConfigModal(null);
    } else if (action === 'refresh') {
      refreshStatus(false);
    }
  }

  function onConfigsClick(e) {
    var target = e.target && e.target.closest ? e.target.closest('[data-cfg-action]') : null;
    if (!target) return;
    var action = target.getAttribute('data-cfg-action');
    var card = target.closest('.config-card');
    var name = card ? card.getAttribute('data-config') : '';
    if (action === 'new-config') ET.openConfigModal(null);
    else if (action === 'import-toml') ET.openImportModal();
    else if (action === 'retry') loadConfigs();
    else if (action === 'start') startConfig(name);
    else if (action === 'stop') stopNetwork();
    else if (action === 'preview') ET.openPreviewModal(name);
    else if (action === 'edit') ET.openConfigModal(name);
    else if (action === 'delete') deleteConfig(name);
  }

  var pollTimer = null;

  function schedulePoll() {
    if (pollTimer) clearTimeout(pollTimer);
    var delay = state.pollFailures >= 3 ? 10000 : 3000;
    pollTimer = setTimeout(pollTick, delay);
  }

  async function pollTick() {
    try {
      if (document.visibilityState === 'visible') {
        if (state.tab === 'overview' || state.tab === 'wg') await refreshStatus(true);
        else if (state.tab === 'logs') await ET.logs.load(false, false);
      }
    } finally {
      schedulePoll();
    }
  }

  function refreshCurrentTab() {
    if (document.visibilityState !== 'visible') return;
    if (state.tab === 'overview' || state.tab === 'wg' || state.tab === 'credentials') refreshStatus(true);
    else if (state.tab === 'logs') ET.logs.load(false, false);
    else if (state.tab === 'configs') loadConfigs();
    schedulePoll();
  }

  function bindGlobals() {
    Array.prototype.forEach.call(document.querySelectorAll('.tab'), function (btn) {
      btn.addEventListener('click', function () {
        switchTab(btn.getAttribute('data-tab'));
      });
    });
    var tabsEl = document.querySelector('.tabs');
    if (tabsEl) {
      tabsEl.addEventListener('keydown', function (e) {
        var tabs = Array.prototype.slice.call(document.querySelectorAll('.tab'));
        var idx = tabs.indexOf(document.activeElement);
        if (idx < 0) return;
        var next = -1;
        if (e.key === 'ArrowRight') next = (idx + 1) % tabs.length;
        else if (e.key === 'ArrowLeft') next = (idx - 1 + tabs.length) % tabs.length;
        else if (e.key === 'Home') next = 0;
        else if (e.key === 'End') next = tabs.length - 1;
        if (next >= 0) {
          e.preventDefault();
          tabs[next].focus();
          switchTab(tabs[next].getAttribute('data-tab'));
        }
      });
    }
    $('overviewRoot').addEventListener('click', onOverviewClick);
    var lastWidth = 0;
    if (window.ResizeObserver) new ResizeObserver(function (entries) {
      var width = entries[0].contentRect.width;
      if (width && width !== lastWidth) {
        fitRateAxis();
        syncTopology();
        inspectRate(selectedTime);
      }
      lastWidth = width;
    }).observe($('overviewRoot'));
    else window.addEventListener('resize', syncTopology);
    $('configsRoot').addEventListener('click', onConfigsClick);
    ET.logs.init();
    document.addEventListener('visibilitychange', function () {
      if (document.visibilityState === 'visible') refreshCurrentTab();
      else syncTrafficPoll();
    });
    window.addEventListener('hashchange', function () {
      var t = parseHash();
      if (t !== state.tab) switchTab(t);
    });
  }

  // 重新读取应用/内核元信息并刷新顶栏与关于页（内核在线更新后可立即更新右上角版本号）。
  async function refreshMeta() {
    try {
      state.meta = await ET.api('api/meta');
    } catch (e) {
      return;
    }
    renderHeader();
    if (window.About) window.About.render();
  }

  /* ================= 启动装配 ================= */

  async function boot() {
    bindGlobals();
    if (window.WG && window.WG.init) window.WG.init($('wgRoot'));
    if (window.Credentials && window.Credentials.init) window.Credentials.init($('credentialsRoot'));
    if (window.About && window.About.init) window.About.init($('aboutRoot'));
    try {
      state.meta = await ET.api('api/meta');
    } catch (e) {
      ET.toast(e.message || '读取应用信息失败', 'error');
    }
    renderHeader();
    var initial = parseHash();
    switchTab(initial, true);
    await loadConfigs();
    await refreshStatus(true);
    schedulePoll();
  }

  // 暴露给 wg.js / config.js 使用的动作
  ET.switchTab = switchTab;
  ET.refreshMeta = refreshMeta;
  ET.refreshStatus = refreshStatus;
  ET.loadConfigs = loadConfigs;
  ET.startConfig = startConfig;
  ET.stopConfig = stopNetwork;

  boot();
})();
