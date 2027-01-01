/* 日志页只整理接口返回的内容，不改写磁盘日志。简明模式按事件查看，原文保持原顺序。 */
(function (ET) {
  'use strict';
  var $ = function (id) { return document.getElementById(id); };
  var esc = ET.esc;
  var levelNames = { all: '全部', error: '错误', warn: '警告', info: '信息', debug: '调试', other: '记录' };
  var rawMode = false;
  var level = 'all';
  var events = [];
  var original = '';
  var copyText = '';
  var requestId = 0;
  var loading = false;
  var updated = '';

  // 只解释有明确含义的内核消息，不根据 WARN 字样推断整张网络已断开。
  var messages = [
    [/vpn portal client disconnected/i, 'WireGuard 客户端已断开'],
    [/vpn portal client connected/i, 'WireGuard 客户端已连接'],
    [/vpn portal started/i, 'WireGuard 接入服务已启动'],
    [/address already in use|os error 98\b/i, '端口已被占用，请检查监听端口'],
    [/dhcp apply failed/i, '虚拟 IP 分配后未能生效'],
    [/tun device error|rust tun error/i, '虚拟网卡发生错误，请检查 TUN 设备和权限'],
    [/no peer in graph/i, '暂未发现对端，正在等待可用路由'],
    [/session id mismatch, clear saved info/i, '路由会话已变化，正在重新同步'],
    [/stop ospf sync session/i, '与对端的路由同步已停止'],
    [/peer connection removed/i, '一条对端连接已断开'],
    [/peer connection added|new peer connection/i, '已建立新的对端连接'],
    [/report peers to center server got error/i, '向中心节点上报连接信息失败'],
    [/peer rpc transport read aborted/i, '管理查询连接已结束'],
    [/lookup host for stun failed|txt record failed when resolve stun/i, '地址探测服务的域名解析失败'],
    [/system dns lookup timed out/i, '系统域名解析超时，正在尝试备用解析方式'],
    [/failed to send close event/i, '连接关闭通知未能送达'],
    [/terminate signal received|stopping easytier/i, '正在停止 EasyTier 内核'],
    [/port-forward adapter stopping/i, '正在停止端口转发'],
    [/socket closed/i, '网络套接字已关闭'],
    [/connection refused/i, '对方拒绝了连接'],
    [/network (?:is )?unreachable/i, '当前网络无法到达目标地址'],
    [/permission denied|operation not permitted/i, '系统拒绝了操作，请检查运行权限'],
    [/timed out|deadline exceeded/i, '操作超时，未在规定时间内收到响应']
  ];

  // 常见 Rust 输出为「UTC 时间 级别 模块: 消息」。保留未识别事件与多行原因，避免只看见一堆模块路径。
  var header = /^(?:(\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)?)\s+)?(WARN(?:ING)?|ERROR|FATAL|PANIC|INFO|DEBUG|TRACE)\b\s*(.*)$/i;
  function severity(name) {
    if (/^(ERROR|FATAL|PANIC)$/i.test(name)) return 'error';
    if (/^WARN/i.test(name)) return 'warn';
    return /^INFO$/i.test(name) ? 'info' : 'debug';
  }

  function explain(body) {
    // 先限制解析长度，避免大段调试转储拖慢滚动。完整内容只在展开时阅读。
    var text = body.slice(0, 512).replace(/^[\w.-]+(?:::[\w.-]+)*:\s+/, '').replace(/^\[[\da-f-]{32,}\]\s*/i, '');
    var rule = messages.find(function (item) { return item[0].test(text); });
    if (rule) return rule[1];
    // 未匹配的消息只截取短句；配置内容、长串参数与地址不应出现在默认摘要或复制摘要中。
    if (/secret|private.?key|password|token|authorization|[A-Za-z0-9+/]{43}=/i.test(body)) return '包含敏感字段，展开查看原文';
    var brief = text.replace(/\s+\w+=.*$/, '').replace(/\b(?:\d{1,3}\.){3}\d{1,3}\b/g, '〔地址〕')
      .replace(/[\da-f]{0,4}:[\da-f:]*:[\da-f:]*/ig, '〔地址〕').trim();
    return brief ? brief.slice(0, 96) + (brief.length > 96 ? '…' : '') : '其他内核记录';
  }

  function localTime(timestamp) {
    if (!timestamp) return '—';
    var date = new Date(timestamp);
    if (!isFinite(date.getTime())) return '—';
    function two(n) { return String(n).padStart(2, '0'); }
    return two(date.getMonth() + 1) + '-' + two(date.getDate()) + ' ' + ET.fmt.fmtTime(date.getTime() / 1000);
  }

  function parse(text) {
    var records = [];
    text.split('\n').forEach(function (line) {
      var clean = line.replace(/\x1b\[[\d;]*m/g, '');
      var match = clean.match(header);
      var previous = records[records.length - 1];
      if (!match && previous && (/^\s|^Caused by:|^$/.test(clean))) {
        previous.raw += '\n' + line;
        previous.body += '\n' + clean;
      } else if (clean.trim()) {
        records.push({ time: match && match[1], level: match ? severity(match[2]) : 'other', body: match ? match[3] : clean, raw: line });
      }
    });
    // 从最新事件向前合并。仅忽略时间戳，绝不因中文标题相同就合并不同设备的报错。
    var groups = [];
    records.reverse().forEach(function (entry) {
      var last = groups[groups.length - 1];
      if (last && last.level === entry.level && last.body === entry.body) {
        last.lines.push(entry.raw);
        return;
      }
      entry.lines = [entry.raw];
      entry.label = explain(entry.body.split('\n')[0]);
      entry.when = localTime(entry.time);
      groups.push(entry);
    });
    return groups;
  }

  function eventHtml(entry) {
    var count = entry.lines.length;
    return '<details class="log-event"><summary><time>' + entry.when + '</time>' +
      '<span class="log-level log-level--' + entry.level + '">' + levelNames[entry.level] + '</span>' +
      '<span class="log-title">' + esc(entry.label) + '</span>' +
      (count > 1 ? '<span class="log-count">' + count + ' 次</span>' : '') + '</summary>' +
      '<pre class="log-original">' + esc(entry.lines.slice().reverse().join('\n')) + '</pre></details>';
  }

  function draw() {
    var visible = events.filter(function (entry) { return level === 'all' || entry.level === level; });
    $('logFilters').hidden = rawMode;
    $('logSimple').setAttribute('aria-pressed', String(!rawMode));
    $('logRaw').setAttribute('aria-pressed', String(rawMode));
    $('logCopy').querySelector('span').textContent = rawMode ? '复制原文' : '复制摘要';
    $('logFilters').querySelectorAll('button').forEach(function (button) {
      var key = button.dataset.level;
      var total = events.reduce(function (sum, e) { return sum + (key === 'all' || key === e.level ? e.lines.length : 0); }, 0);
      button.textContent = levelNames[key] + ' ' + total;
      button.setAttribute('aria-pressed', String(key === level));
    });
    copyText = rawMode ? original : visible.map(function (e) {
      return [e.when, levelNames[e.level], e.label, e.lines.length > 1 ? '×' + e.lines.length : ''].join(' ').trim();
    }).join('\n');
    $('logCopy').disabled = !copyText;
    var html = rawMode && original ? '<pre class="log-original">' + esc(original) + '</pre>' : visible.map(eventHtml).join('');
    $('logText').innerHTML = html || '<div class="log-empty">' + (events.length ? '当前没有这一级别的事件' : '暂无运行记录') + '</div>';
    $('logView').scrollTop = rawMode ? $('logView').scrollHeight : 0;
    showHint();
  }

  function showHint() {
    var note = rawMode ? '按原顺序显示，分享前请检查敏感信息' : '最新在前，点击事件查看原文';
    $('logHint').textContent = (updated ? '更新于 ' + updated + ' · ' : '') + note;
  }

  function reading(view) {
    var selection = window.getSelection();
    if (selection && !selection.isCollapsed && view.contains(selection.anchorNode)) return true;
    if (view.querySelector('details[open]') || view.contains(document.activeElement)) return true;
    return rawMode ? view.scrollHeight - view.scrollTop - view.clientHeight > 30 : view.scrollTop > 30;
  }

  /** 轮询时不打断展开阅读、选中文本或滚动。主动切换文件时旧请求不能覆盖新内容。 */
  async function load(refreshFiles, manual) {
    var view = $('logView');
    if (!manual && (loading || reading(view))) return;
    var id = ++requestId;
    loading = true;
    var select = $('logFile');
    try {
      if (refreshFiles || !select.value) {
        var data = await ET.api('api/logs');
        if (id !== requestId) return;
        var files = data.files || [];
        var current = select.value;
        select.replaceChildren();
        files.forEach(function (f) { select.add(new Option(f.name + ' · ' + ET.fmt.fmtSize(f.size), f.name)); });
        select.disabled = !files.length;
        if (!files.length) select.add(new Option('暂无日志文件', ''));
        else select.value = files.some(function (f) { return f.name === current; }) ? current : (files.find(function (f) { return f.size; }) || files[0]).name;
      }
      var result = select.value ? await ET.api('api/logs/' + encodeURIComponent(select.value) + '?lines=' + $('logLines').value) : {};
      if (id !== requestId || (!manual && reading(view))) return;
      updated = ET.fmt.fmtTime(Date.now() / 1000);
      var text = result.text || '';
      if (text !== original || manual) {
        original = text;
        events = parse(text);
        draw();
      } else showHint();
    } catch (err) {
      if (id !== requestId) return;
      if (manual) { original = ''; events = []; updated = ''; draw(); }
      $('logHint').textContent = '读取失败 · ' + (err.message || '请刷新重试');
    } finally {
      if (id === requestId) loading = false;
    }
  }

  function init() {
    $('logFile').onchange = $('logLines').onchange = function () { load(false, true); };
    $('logRefresh').onclick = function () { load(true, true); };
    $('logCopy').onclick = function () { if (copyText) ET.copyText(copyText, '日志已复制'); };
    $('logRaw').onclick = $('logSimple').onclick = function () { rawMode = this.id === 'logRaw'; draw(); };
    $('logFilters').onclick = function (event) {
      if (event.target.dataset.level) { level = event.target.dataset.level; draw(); }
    };
  }
  ET.logs = { init: init, load: load };
})(window.ET);
