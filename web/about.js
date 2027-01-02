/* 关于页：品牌介绍、运行信息（应用与内核更新检测各自独立）与致谢许可。只读展示，不修改任何配置。 */
(function (ET) {
  'use strict';

  var REPO = 'https://github.com/cliii-one/TierDesk';
  var ISSUES = REPO + '/issues';
  var EASYTIER_REPO = 'https://github.com/EasyTier/EasyTier';

  // 两个目标的检测状态各自独立，点击一个按钮只检测对应的目标。
  var checking = { app: false, core: false };

  // 内存占用：由后端实时读取进程 RSS；进入关于页时获取，5 秒内复用结果避免重复请求。
  var memory = null;
  var memoryError = '';
  var memoryLoading = false;
  var memoryAt = 0;

  // 平台支持图标：已支持的亮色显示，未支持的置灰；悬停提示平台名称与状态。
  var PLATFORMS = [
    { icon: 'fnos', name: '飞牛 fnOS', status: '已支持', active: true },
    { icon: 'windows', name: 'Windows', status: '已支持', active: true },
    { icon: 'ios', name: 'iOS', status: '敬请期待', active: false },
    { icon: 'android', name: 'Android', status: '敬请期待', active: false },
    { icon: 'apple', name: 'macOS', status: '敬请期待', active: false }
  ];

  function platformIcon(p) {
    return (
      '<span class="about-platform-icon' + (p.active ? ' is-active' : ' is-soon') + '"' +
      ' data-tip="' + ET.esc(p.name + ' · ' + p.status) + '"' +
      ' role="img" aria-label="' + ET.esc(p.name + '：' + p.status) + '">' +
      ET.icon(p.icon) +
      '</span>'
    );
  }

  function platformIconsHtml() {
    var active = PLATFORMS.filter(function (p) { return p.active; }).map(platformIcon).join('');
    var soon = PLATFORMS.filter(function (p) { return !p.active; }).map(platformIcon).join('');
    return (
      '<div class="about-platform-icons" role="group" aria-label="支持平台">' +
        '<div class="about-platform-row">' + active + '</div>' +
        '<div class="about-platform-row about-platform-row--soon">' + soon + '</div>' +
      '</div>'
    );
  }

  function meta() {
    return ET.state.meta || {};
  }

  // 平台名称与架构分开显示，避免出现「飞牛 fnOS / Linux linux / arm64」这种重复。
  function platformInfo(m) {
    if (m.os === 'windows') return { name: 'Windows 桌面版', arch: archLabel(m.arch) };
    if (m.os === 'linux') return { name: '飞牛 fnOS', arch: archLabel(m.arch) };
    return { name: m.os ? String(m.os) : '—', arch: archLabel(m.arch) };
  }

  function archLabel(arch) {
    if (!arch) return '';
    if (arch === 'amd64' || arch === 'x86_64') return 'x64';
    if (arch === 'arm64' || arch === 'aarch64') return 'ARM64';
    return String(arch);
  }

  function infoRow(iconName, label, valueHtml) {
    return (
      '<div class="about-info-row">' +
      '<dt><span class="about-info-ic">' + ET.icon(iconName) + '</span><span>' + ET.esc(label) + '</span></dt>' +
      '<dd>' + valueHtml + '</dd>' +
      '</div>'
    );
  }

  function updateButton(kind) {
    var busy = !!checking[kind];
    return (
      '<button type="button" class="btn btn--ghost btn--sm about-update-btn" data-about-action="check-' + kind + '"' +
      (busy ? ' disabled' : '') + '>' +
      ET.icon('refresh') + '<span>' + (busy ? '检测中…' : '检测更新') + '</span></button>'
    );
  }

  // 把字节数格式化为易读的大小（B / KB / MB / GB）。
  function formatBytes(n) {
    n = Number(n) || 0;
    if (n >= 1024 * 1024 * 1024) return (n / 1024 / 1024 / 1024).toFixed(2) + ' GB';
    if (n >= 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + ' MB';
    if (n >= 1024) return (n / 1024).toFixed(1) + ' KB';
    return Math.round(n) + ' B';
  }

  // 内存占用展示：显示总占用，悬停提示管理器与内核各自的明细。
  function memoryValueHtml() {
    if (memoryError) return '<span class="about-muted">' + ET.esc(memoryError) + '</span>';
    if (!memory) return '<span class="about-muted">读取中…</span>';
    if (memory.error) return '<span class="about-muted">' + ET.esc(memory.error) + '</span>';
    var tip = '管理器 ' + formatBytes(memory.managerBytes || 0);
    if (memory.kernelPid) tip += ' · 内核 ' + formatBytes(memory.kernelBytes || 0);
    else tip += '（内核未运行）';
    return '<span class="about-mono" data-tip="' + ET.esc(tip) + '">' +
      ET.esc(formatBytes(memory.totalBytes || 0)) + '</span>';
  }

  // 获取当前 TierDesk 内存占用；短时间内复用上次结果，避免检测更新重渲染时重复请求。
  function loadMemory() {
    if (memoryLoading) return;
    if (memory && Date.now() - memoryAt < 5000) return;
    memoryLoading = true;
    ET.api('api/memory')
      .then(function (data) {
        memory = data || null;
        memoryError = '';
        memoryLoading = false;
        memoryAt = Date.now();
        if (ET.state.tab === 'about') render();
      })
      .catch(function (e) {
        memoryError = (e && e.message) || '读取内存占用失败';
        memoryLoading = false;
        memoryAt = Date.now();
        if (ET.state.tab === 'about') render();
      });
  }

  function render() {
    var root = document.getElementById('aboutRoot');
    if (!root) return;
    var m = meta();
    var version = m.version ? 'v' + m.version : '—';
    var core = m.coreVersion || '—';
    var platform = platformInfo(m);

    var platformHtml =
      '<span class="about-platform-name">' + ET.esc(platform.name) + '</span>' +
      (platform.arch ? '<span class="about-arch-tag">' + ET.esc(platform.arch) + '</span>' : '');

    var html =
      '<div class="bento about-bento">' +
        '<section class="about-hero card span-12">' +
          '<div class="about-hero-main">' +
          '<div class="about-hero-top">' +
            '<span class="about-logo">' + ET.icon('logo') + '</span>' +
            '<div class="about-hero-text">' +
              '<div class="about-eyebrow">EasyTier 异地组网管理应用</div>' +
              '<h2 class="about-title">TierDesk</h2>' +
              '<p class="about-tagline">让异地组网，回归简单</p>' +
            '</div>' +
          '</div>' +
          '<div class="about-prose">' +
            '<p>TierDesk 为 EasyTier 而生。它把网络配置、节点发现、子网代理与实时观测，收拢进一个克制而清晰的界面：不必背诵命令，也无需翻查文档，填好网络名称与密钥，剩下的交给它。启动之后，流量走向、连接拓扑、对端延迟与 NAT 类型尽收眼底——NAS 在书房，设备在千里之外，都像连在同一个局域网里。</p>' +
            '<p>飞牛 fnOS 与 Windows 已经就绪，iOS、Android 与 macOS 正在路上。TierDesk 想做的，不只是把组网搬到某个平台，而是让每一块屏幕都能平等地接入同一张网——无论你坐在 NAS 前，还是拿着手机走在路上，体验始终如一。</p>' +
          '</div>' +
          '<div class="about-action-links">' +
            '<a class="about-action-link" href="' + REPO + '" target="_blank" rel="noopener noreferrer">' +
              ET.icon('github') + '<span>GitHub 仓库</span>' +
            '</a>' +
            '<a class="about-action-link" href="' + ISSUES + '" target="_blank" rel="noopener noreferrer">' +
              ET.icon('feedback') + '<span>问题反馈</span>' +
            '</a>' +
          '</div>' +
          '</div>' +
          platformIconsHtml() +
        '</section>' +

        '<article class="card about-info-card span-7">' +
          '<div class="card-head about-card-head">' +
            '<div class="about-card-heading">' +
              '<span class="about-card-icon">' + ET.icon('cpu') + '</span>' +
              '<div><h2 class="about-card-title">运行信息</h2><p class="about-card-sub">当前版本与运行环境</p></div>' +
            '</div>' +
          '</div>' +
          '<dl class="about-info">' +
            infoRow('refresh', '应用版本',
              '<div class="about-version-line"><span class="about-mono">' + ET.esc(version) + '</span>' + updateButton('app') + '</div>') +
            infoRow('server', 'EasyTier 内核',
              '<div class="about-version-line"><span class="about-mono" title="' + ET.esc(core) + '">' + ET.esc(core) + '</span>' + updateButton('core') + '</div>') +
            infoRow('grid', '运行平台', platformHtml) +
            infoRow('activity', '内存占用', memoryValueHtml()) +
          '</dl>' +
        '</article>' +

        '<article class="card about-credits span-5">' +
          '<div class="card-head about-card-head">' +
            '<div class="about-card-heading">' +
              '<span class="about-card-icon about-card-icon--accent">' + ET.icon('check') + '</span>' +
              '<div><h2 class="about-card-title">致谢与许可</h2><p class="about-card-sub">开源项目与许可证说明</p></div>' +
            '</div>' +
          '</div>' +
          '<p class="about-credits-text">TierDesk 的组网能力来自开源项目 <a href="' + EASYTIER_REPO + '" target="_blank" rel="noopener noreferrer">EasyTier</a>：随包分发的 easytier-core / easytier-cli 负责虚拟网络建立、节点发现、路由与数据转发，TierDesk 负责提供图形化管理界面与配置管理。</p>' +
          '<p class="about-credits-text">感谢 EasyTier 项目及其贡献者持续维护这一优秀的去中心化组网工具。</p>' +
          '<div class="about-license-row">' +
            '<span class="badge badge--neutral">MIT License</span>' +
            '<span class="about-license-text">TierDesk 基于 MIT 许可证开源；EasyTier 内核遵循其原项目许可证（LGPL-3.0）。</span>' +
          '</div>' +
        '</article>' +
      '</div>';

    root.innerHTML = html;
    // 渲染后按需刷新内存占用（5 秒内复用缓存，不会循环请求）。
    loadMemory();
  }

  // 弹窗展示检测结果：已是最新 / 发现新版本 / 检测失败。
  // 关闭统一使用右上角 X（不再重复放“知道了”按钮）；应用有新版本时提供“前往下载”。
  function showUpdateResult(kind, st, requestError) {
    var isApp = kind === 'app';
    var title = '检测更新';
    var bodyHtml = '';
    var footer = null;
    var modal = null;

    if (requestError || !st || st.error) {
      title = '检测更新失败';
      var errMsg = requestError || (st && st.error) || '未获取到版本信息，请稍后重试';
      bodyHtml = '<p class="about-modal-text">' + ET.esc(errMsg) + '</p>';
    } else if (st.hasUpdate) {
      var currentText = isApp
        ? '当前版本 v' + (meta().version || '—')
        : '当前内核 ' + (meta().coreVersion || '—');
      if (isApp) {
        bodyHtml = '<p class="about-modal-text">发现新版本 <strong>v' + ET.esc(st.latest) + '</strong>（' + ET.esc(currentText) + '）。</p>';
        if (st.url) {
          footer = document.createElement('div');
          var link = document.createElement('a');
          link.className = 'btn btn--primary';
          link.href = st.url;
          link.target = '_blank';
          link.rel = 'noopener noreferrer';
          link.textContent = '前往下载';
          footer.appendChild(link);
        }
      } else {
        bodyHtml = '<p class="about-modal-text">发现新版本 <strong>v' + ET.esc(st.latest) + '</strong>（' + ET.esc(currentText) + '）。</p>' +
          '<p class="about-modal-text about-muted">内核升级将在后续版本支持，当前仅提示新版本。</p>';
      }
    } else {
      var currentRaw = isApp ? (meta().version || '') : (meta().coreVersion || '');
      var current = isApp
        ? '当前版本 v' + (meta().version || '—')
        : '当前内核 ' + (meta().coreVersion || '—');
      // 仅在版本号与当前一致时补充展示；本地版本比线上更新（如开发版）时不显示旧版本号。
      var latest = st.latest && currentRaw === st.latest ? '（v' + ET.esc(st.latest) + '）' : '';
      bodyHtml = '<p class="about-modal-text">当前已是最新版本' + latest + '，' + ET.esc(current) + '。</p>';
    }

    modal = ET.openModal({ title: title, body: bodyHtml, footer: footer });
  }

  // 只检测指定目标（app 或 core），两个按钮互不影响。
  function checkOne(kind) {
    if (checking[kind]) return;
    checking[kind] = true;
    render();
    ET.api('api/updates?target=' + kind + '&force=1')
      .then(function (data) {
        checking[kind] = false;
        render();
        var st = data && data[kind] ? data[kind] : null;
        showUpdateResult(kind, st, '');
      })
      .catch(function (e) {
        checking[kind] = false;
        render();
        showUpdateResult(kind, null, (e && e.message) || '检测更新失败');
      });
  }

  function init(root) {
    if (!root) return;
    root.addEventListener('click', function (e) {
      var target = e.target && e.target.closest ? e.target.closest('[data-about-action]') : null;
      if (!target) return;
      var action = target.getAttribute('data-about-action');
      if (action === 'check-app') {
        checkOne('app');
      } else if (action === 'check-core') {
        checkOne('core');
      }
    });
    render();
  }

  window.About = { init: init, render: render };
})(window.ET);
