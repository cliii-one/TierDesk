/* 关于页：品牌介绍、运行信息（应用与内核更新检测各自独立）与致谢许可。只读展示，不修改任何配置。 */
(function (ET) {
  'use strict';

  var REPO = 'https://github.com/cliii-one/TierDesk';
  var ISSUES = REPO + '/issues';
  var EASYTIER_REPO = 'https://github.com/EasyTier/EasyTier';

  // 两个目标的检测状态各自独立，点击一个按钮只检测对应的目标。
  var checking = { app: false, core: false };

  // 内存占用：由后端实时读取进程 RSS；停留关于页期间每 2 秒刷新一次，直接更新数值不重绘整页。
  var memory = null;
  var memoryError = '';
  var memoryLoading = false;
  var memoryAt = 0;
  var memoryTimer = null;
  var MEMORY_POLL_MS = 2000;

  // 应用内更新轮询定时器；同一时间只允许一个更新流程。
  var installPollTimer = null;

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

  // 检测更新按钮：仅显示图标，悬停与读屏说明用途；检测中图标旋转并禁用。
  function updateButton(kind) {
    var busy = !!checking[kind];
    var label = kind === 'core' ? '检测内核更新' : '检测应用更新';
    return (
      '<button type="button" class="icon-btn about-update-btn' + (busy ? ' is-busy' : '') + '"' +
      ' data-about-action="check-' + kind + '"' +
      ' aria-label="' + label + '"' +
      ' data-tip="' + (busy ? '正在检测更新…' : label) + '"' +
      (busy ? ' disabled' : '') + '>' +
      ET.icon('refresh') + '</button>'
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

  // 精简内核版本展示：2.7.2-2d5d1c9e-20261223 → 2.7.2-20261223（关于页带日期，顶栏右上角只显示大版本号）。
  function shortCoreVersion(v) {
    var s = String(v || '').trim();
    if (!s) return '—';
    return ET.fmt && ET.fmt.coreVersionCompact ? ET.fmt.coreVersionCompact(s) : s;
  }

  // 当前环境是否支持应用内更新（飞牛 fnOS 与 Windows 为 true）。
  function canSelfUpdate() {
    return String(meta().canSelfUpdate) === 'true';
  }

  // 当前环境是否支持 EasyTier 内核在线更新。
  function canUpdateCore() {
    return String(meta().canUpdateCore) === 'true';
  }

  function setModalTitle(modal, text) {
    var titleEl = modal && modal.modal ? modal.modal.querySelector('.modal-title') : null;
    if (titleEl) titleEl.textContent = text;
  }

  // 更新进度视图：版本号、阶段文字、进度条、已下载大小与提示。
  function installProgressHtml(latest, isCore) {
    var hint = isCore
      ? '更新内核时若网络正在运行会短暂断开并自动恢复，完成后页面会自动刷新。'
      : '安装过程中 TierDesk 会短暂重启，页面会自动重新加载，请保持打开。';
    return (
      '<div class="about-update-progress">' +
        '<div class="about-update-head">' +
          '<span class="about-update-version">v' + ET.esc(latest) + '</span>' +
          '<span class="about-update-stage" data-update-stage>' + (isCore ? '正在获取最新稳定版内核…' : '正在获取最新版本…') + '</span>' +
        '</div>' +
        '<div class="about-update-bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0"><span data-update-bar></span></div>' +
        '<div class="about-update-meta"><span data-update-detail>准备中</span><span data-update-size></span></div>' +
        '<p class="about-update-hint" data-update-hint>' + hint + '</p>' +
      '</div>'
    );
  }

  function installStageText(stage) {
    switch (stage) {
      case 'checking': return '正在获取最新版本…';
      case 'downloading': return '正在下载安装包…';
      case 'verifying': return '正在校验安装包完整性…';
      case 'installing': return '正在安装更新，TierDesk 将自动重启…';
      case 'done': return '安装完成，正在重新加载…';
      default: return '正在更新…';
    }
  }

  // 按后端状态刷新弹窗中的进度条与文字。
  function renderInstallProgress(modal, st, latest, isCore) {
    var body = modal && modal.body;
    if (!body) return;
    var stageEl = body.querySelector('[data-update-stage]');
    if (!stageEl) return;
    var stage = st.stage || 'checking';
    var percent = Math.max(0, Math.min(100, Number(st.percent) || 0));
    var detail = '';
    var size = '';
    if (stage === 'checking') {
      percent = 0;
      detail = '准备中';
    } else if (stage === 'downloading') {
      detail = '下载中 ' + percent + '%';
      if (st.total > 0) size = formatBytes(st.downloaded || 0) + ' / ' + formatBytes(st.total);
    } else if (stage === 'verifying') {
      percent = 100;
      detail = '校验 SHA-256…';
      if (st.total > 0) size = formatBytes(st.total);
    } else if (stage === 'installing') {
      percent = 100;
      detail = '正在安装…';
    } else if (stage === 'done') {
      percent = 100;
      detail = '安装完成';
    }
    stageEl.textContent = st.message || installStageText(stage);
    var barEl = body.querySelector('[data-update-bar]');
    if (barEl) barEl.style.width = percent + '%';
    var barWrap = body.querySelector('.about-update-bar');
    if (barWrap) barWrap.setAttribute('aria-valuenow', String(percent));
    var detailEl = body.querySelector('[data-update-detail]');
    if (detailEl) detailEl.textContent = detail;
    var sizeEl = body.querySelector('[data-update-size]');
    if (sizeEl) sizeEl.textContent = size;
    var hintEl = body.querySelector('[data-update-hint]');
    if (hintEl && stage === 'installing') {
      hintEl.textContent = isCore
        ? '正在替换内核并重启网络，完成后页面会自动刷新，请稍候…'
        : '正在安装并重启 TierDesk，页面会自动重新加载，请稍候…';
    }
  }

  // 安装更新（应用或内核）：启动后端任务、轮询进度，完成后刷新页面。
  function startInstall(modal, kind, latest, downloadUrl) {
    if (!modal || installPollTimer) return;
    var isCore = kind === 'core';
    var target = latest;
    var startedAt = Date.now();
    var lastOkAt = Date.now();

    setModalTitle(modal, isCore ? '正在更新内核' : '正在更新');
    if (modal.footer) modal.footer.innerHTML = '';
    modal.body.innerHTML = installProgressHtml(target, isCore);

    function stopPoll() {
      if (installPollTimer) {
        clearInterval(installPollTimer);
        installPollTimer = null;
      }
    }

    // 失败提示：弹窗打开时展示重试/下载按钮；弹窗已关闭时用轻提示告知。
    function fail(msg) {
      stopPoll();
      if (!document.body.contains(modal.overlay)) {
        if (ET.toast) ET.toast('更新失败：' + msg, 'error');
        return;
      }
      setModalTitle(modal, '更新失败');
      modal.body.innerHTML =
        '<p class="about-modal-text">更新失败：' + ET.esc(msg) + '</p>' +
        '<p class="about-modal-text about-muted">可以重试，或点击「前往下载」手动安装新版本；如使用代理，请确认代理可正常访问 GitHub。</p>';
      if (modal.footer) {
        modal.footer.innerHTML = '';
        var retry = document.createElement('button');
        retry.type = 'button';
        retry.className = 'btn btn--primary';
        retry.textContent = '重试';
        retry.addEventListener('click', function () { startInstall(modal, kind, target, downloadUrl); });
        modal.footer.appendChild(retry);
        if (downloadUrl) {
          var link = document.createElement('a');
          link.className = 'btn btn--ghost';
          link.href = downloadUrl;
          link.target = '_blank';
          link.rel = 'noopener noreferrer';
          link.textContent = '前往下载';
          modal.footer.appendChild(link);
        }
      }
    }

    // 成功：展示完成状态并刷新页面（应用重启或内核更新后重新加载都会拿到最新版本）。
    function succeed() {
      stopPoll();
      if (!document.body.contains(modal.overlay)) {
        if (ET.toast) ET.toast((isCore ? '内核已更新到 v' : '已更新到 v') + target + '，正在重新加载…', 'success');
        setTimeout(function () { location.reload(); }, 600);
        return;
      }
      setModalTitle(modal, isCore ? '内核更新完成' : '更新完成');
      modal.body.innerHTML =
        '<div class="about-update-progress">' +
          '<div class="about-update-head">' +
            '<span class="about-update-version">v' + ET.esc(target) + '</span>' +
            '<span class="about-update-stage">' + (isCore ? '内核已更新，正在刷新页面…' : '更新完成，正在重新加载…') + '</span>' +
          '</div>' +
          '<div class="about-update-bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="100"><span style="width:100%"></span></div>' +
        '</div>';
      if (modal.footer) modal.footer.innerHTML = '';
      setTimeout(function () { location.reload(); }, 900);
    }

    // 查询当前服务版本，判断应用是否已重启为新版本。
    function checkVersion() {
      return fetch('api/meta', { credentials: 'same-origin', cache: 'no-store' })
        .then(function (res) {
          if (!res.ok) throw new Error('bad status');
          return res.json();
        })
        .then(function (data) {
          return !!(data && data.version === target);
        })
        .catch(function () { return false; });
    }

    function pollStatus(isNewApp) {
      if (isNewApp) {
        succeed();
        return;
      }
      if (Date.now() - startedAt > 180000) {
        fail('更新超时，请重新打开 TierDesk 或前往下载页面手动安装。');
        return;
      }
      ET.api('api/updates/install/status')
        .then(function (st) {
          lastOkAt = Date.now();
          if (!st || st.stage === 'idle') return; // 服务重启中或新实例尚未写出结果，继续等待
          if (st.stage === 'failed') {
            fail(st.error || '安装失败');
            return;
          }
          if (st.stage === 'done') {
            // 内核更新不重启管理器，直接以 done 作为完成信号；应用更新则由 checkVersion 确认重启成功
            if (isCore) {
              // 先更新内存中的内核版本并刷新顶栏/关于页，再展示完成并刷新页面
              if (st.currentVersion && ET.state.meta) ET.state.meta.coreVersion = st.currentVersion;
              if (ET.refreshMeta) ET.refreshMeta();
              succeed();
              return;
            }
          }
          if (document.body.contains(modal.overlay)) renderInstallProgress(modal, st, target, isCore);
        })
        .catch(function () {
          // 安装期间服务停止与重启会短暂连不上，继续等待；持续连不上 45 秒才判定失败
          if (Date.now() - lastOkAt > 45000) {
            fail('无法连接更新服务，请检查应用状态后重试。');
          }
        });
    }

    function tick() {
      if (isCore) {
        pollStatus(false);
        return;
      }
      checkVersion().then(pollStatus);
    }

    ET.api('api/updates/install?target=' + encodeURIComponent(kind), { method: 'POST' })
      .then(function (st) {
        if (document.body.contains(modal.overlay)) renderInstallProgress(modal, st || {}, target, isCore);
        installPollTimer = setInterval(tick, 700);
        tick();
      })
      .catch(function (e) {
        fail((e && e.message) || '启动更新失败');
      });
  }

  // 汇总当前内存占用的展示文本与悬停明细。
  function memorySnapshot() {
    if (memoryError) return { text: memoryError, tip: '', muted: true };
    if (!memory) return { text: '读取中…', tip: '', muted: true };
    if (memory.error) return { text: memory.error, tip: '', muted: true };
    var tip = '管理器 ' + formatBytes(memory.managerBytes || 0);
    if (memory.kernelPid) tip += ' · 内核 ' + formatBytes(memory.kernelBytes || 0);
    else tip += '（内核未运行）';
    return { text: formatBytes(memory.totalBytes || 0), tip: tip, muted: false };
  }

  // 内存占用展示：显示总占用，悬停提示管理器与内核各自的明细。
  function memoryValueHtml() {
    var view = memorySnapshot();
    if (view.muted) {
      return '<span class="about-muted" data-about-memory>' + ET.esc(view.text) + '</span>';
    }
    return '<span class="about-mono" data-about-memory data-tip="' + ET.esc(view.tip) + '">' +
      ET.esc(view.text) + '</span>';
  }

  // 仅更新内存占用这一行的数值与悬停提示，不重绘整页，避免闪烁并保留滚动与弹窗状态。
  function updateMemoryDom() {
    var el = document.querySelector('#aboutRoot [data-about-memory]');
    if (!el) return;
    var view = memorySnapshot();
    el.textContent = view.text;
    el.className = view.muted ? 'about-muted' : 'about-mono';
    if (view.muted) el.removeAttribute('data-tip');
    else el.setAttribute('data-tip', view.tip);
  }

  function isAboutActive() {
    return ET.state.tab === 'about';
  }

  // 请求一次内存占用并原地刷新数值；失败时显示原因，下一轮轮询会自动恢复。
  function fetchMemory() {
    if (memoryLoading) return;
    memoryLoading = true;
    ET.api('api/memory')
      .then(function (data) {
        memory = data || null;
        memoryError = '';
        memoryLoading = false;
        memoryAt = Date.now();
        if (isAboutActive()) updateMemoryDom();
      })
      .catch(function (e) {
        memoryError = (e && e.message) || '读取内存占用失败';
        memoryLoading = false;
        memoryAt = Date.now();
        if (isAboutActive()) updateMemoryDom();
      });
  }

  // 进入关于页时获取内存占用；5 秒内复用上次结果，避免检测更新重渲染时重复请求。
  function loadMemory() {
    if (memory && Date.now() - memoryAt < 5000) {
      updateMemoryDom();
      return;
    }
    fetchMemory();
  }

  function stopMemoryPoll() {
    if (memoryTimer) {
      clearInterval(memoryTimer);
      memoryTimer = null;
    }
  }

  // 停留关于页期间定时刷新内存占用；切到其他页签时自动停止，回到关于页重新启动。
  function startMemoryPoll() {
    if (memoryTimer) return;
    memoryTimer = setInterval(function () {
      if (!isAboutActive()) {
        stopMemoryPoll();
        return;
      }
      if (document.hidden) return;
      fetchMemory();
    }, MEMORY_POLL_MS);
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
              '<div class="about-version-line"><span class="about-mono" title="' + ET.esc(core) + '">' + ET.esc(shortCoreVersion(core)) + '</span>' +
              '<span class="about-channel-tag">稳定版</span>' + updateButton('core') + '</div>') +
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
    // 渲染后按需刷新内存占用，并启动停留期间的定时刷新。
    loadMemory();
    startMemoryPoll();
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
        : '当前内核 ' + shortCoreVersion(meta().coreVersion || '—');
      var online = isApp ? canSelfUpdate() : canUpdateCore();
      var hint = isApp
        ? (online
          ? '将自动下载安装包、校验 SHA-256 并完成安装，安装完成后 TierDesk 会自动重启。'
          : '当前环境不支持应用内自动安装，请前往下载页面手动安装。')
        : (online
          ? '将自动下载官方稳定版内核、校验 SHA-256 后替换并重启内核；如网络正在运行会短暂断开并自动恢复。'
          : '当前环境不支持内核在线更新，请前往下载页面手动选择对应架构的内核包。');
      bodyHtml = '<p class="about-modal-text">发现新版本 <strong>v' + ET.esc(st.latest) + '</strong>（' + ET.esc(currentText) + '）。</p>' +
        '<p class="about-modal-text about-muted">' + hint + '</p>';
      footer = document.createElement('div');
      if (online) {
        var updateBtn = document.createElement('button');
        updateBtn.type = 'button';
        updateBtn.className = 'btn btn--primary';
        updateBtn.textContent = '立即更新';
        updateBtn.addEventListener('click', function () {
          startInstall(modal, kind, st.latest, st.url);
        });
        footer.appendChild(updateBtn);
      }
      if (st.url) {
        var link = document.createElement('a');
        link.className = online ? 'btn btn--ghost' : 'btn btn--primary';
        link.href = st.url;
        link.target = '_blank';
        link.rel = 'noopener noreferrer';
        link.textContent = '前往下载';
        footer.appendChild(link);
      }
    } else {
      var currentRaw = isApp ? (meta().version || '') : (meta().coreVersion || '');
      // 内核完整版本带提交哈希与日期，取第一段主版本与线上比较。
      var currentBase = String(currentRaw || '').split('-')[0];
      var current = isApp
        ? '当前版本 v' + (meta().version || '—')
        : '当前内核 ' + shortCoreVersion(meta().coreVersion || '—');
      // 仅在主版本与线上一致时补充展示；本地版本比线上更新（如开发版）时不显示旧版本号。
      var latest = st.latest && currentBase === st.latest ? '（v' + ET.esc(st.latest) + '）' : '';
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
    // 从后台切回前台时立即刷新一次，避免等待下一个轮询周期。
    document.addEventListener('visibilitychange', function () {
      if (!document.hidden && isAboutActive()) fetchMemory();
    });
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
