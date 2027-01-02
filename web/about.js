/* 关于页：品牌介绍、运行信息（应用与内核更新检测各自独立）与致谢许可。只读展示，不修改任何配置。 */
(function (ET) {
  'use strict';

  var REPO = 'https://github.com/cliii-one/TierDesk';
  var ISSUES = REPO + '/issues';
  var EASYTIER_REPO = 'https://github.com/EasyTier/EasyTier';

  // 两个目标的检测状态各自独立，点击一个按钮只检测对应的目标。
  var checking = { app: false, core: false };

  // 平台支持列表：已支持的亮图标，未支持的置灰并标注“敬请期待”。
  var PLATFORMS = [
    { icon: 'fnos', name: '飞牛 fnOS', desc: '原生 .fpk 应用', status: '已支持', active: true },
    { icon: 'windows', name: 'Windows', desc: '安装程序 · 原生窗口', status: '已支持', active: true },
    { icon: 'ios', name: 'iOS', desc: '移动端', status: '敬请期待', active: false },
    { icon: 'android', name: 'Android', desc: '移动端', status: '敬请期待', active: false },
    { icon: 'apple', name: 'macOS', desc: '桌面端', status: '敬请期待', active: false }
  ];

  function platformItem(p) {
    return (
      '<li class="about-platform-item' + (p.active ? ' is-active' : ' is-soon') + '" data-tip="' + ET.esc(p.name + ' · ' + p.status) + '">' +
      '<span class="about-platform-ic">' + ET.icon(p.icon) + '</span>' +
      '<span class="about-platform-text">' +
        '<span class="about-platform-name">' + ET.esc(p.name) + '</span>' +
        '<span class="about-platform-desc">' + ET.esc(p.desc) + '</span>' +
      '</span>' +
      '<span class="about-platform-status">' + ET.esc(p.status) + '</span>' +
      '</li>'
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

  function render() {
    var root = document.getElementById('aboutRoot');
    if (!root) return;
    var m = meta();
    var version = m.version ? 'v' + m.version : '—';
    var core = m.coreVersion || '—';
    var platform = platformInfo(m);
    var dataDir = m.dataDir || '';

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
            '<p>飞牛 fnOS 与 Windows 双端可用：NAS 上原生集成，桌面上即装即用。组网这件事，交给 TierDesk 就好。</p>' +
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
          '<aside class="about-platforms" aria-label="支持平台">' +
            '<div class="about-platforms-head">' +
              '<span class="about-platforms-title">支持平台</span>' +
              '<span class="about-platforms-sub">更多终端，敬请期待</span>' +
            '</div>' +
            '<ul class="about-platform-list">' + PLATFORMS.map(platformItem).join('') + '</ul>' +
          '</aside>' +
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
            infoRow('globe', '主机名', '<span class="about-mono">' + ET.esc(m.hostname || '—') + '</span>') +
            infoRow('grid', '运行平台', platformHtml) +
            infoRow('file', '数据目录', dataDir
              ? '<span class="about-datadir"><code class="about-mono">' + ET.esc(dataDir) + '</code>' +
                '<button type="button" class="icon-btn about-copy" data-about-action="copy-datadir" aria-label="复制数据目录" data-tip="复制数据目录">' + ET.icon('copy') + '</button></span>'
              : '<span class="about-muted">—</span>') +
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
  }

  // 弹窗展示检测结果：已是最新 / 发现新版本 / 检测失败。
  function showUpdateResult(kind, st, requestError) {
    var isApp = kind === 'app';
    var title = '检测更新';
    var bodyHtml = '';
    var footer = document.createElement('div');
    var modal = null;

    function closeButton() {
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'btn btn--secondary';
      btn.textContent = '知道了';
      btn.addEventListener('click', function () {
        if (modal) modal.close();
      });
      return btn;
    }

    if (requestError || !st || st.error) {
      title = '检测更新失败';
      var errMsg = requestError || (st && st.error) || '未获取到版本信息，请稍后重试';
      bodyHtml = '<p class="about-modal-text">' + ET.esc(errMsg) + '</p>';
      footer.appendChild(closeButton());
    } else if (st.hasUpdate) {
      var currentText = isApp
        ? '当前版本 v' + (meta().version || '—')
        : '当前内核 ' + (meta().coreVersion || '—');
      if (isApp) {
        bodyHtml = '<p class="about-modal-text">发现新版本 <strong>v' + ET.esc(st.latest) + '</strong>（' + ET.esc(currentText) + '）。</p>';
        footer.appendChild(closeButton());
        if (st.url) {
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
        footer.appendChild(closeButton());
      }
    } else {
      var currentRaw = isApp ? (meta().version || '') : (meta().coreVersion || '');
      var current = isApp
        ? '当前版本 v' + (meta().version || '—')
        : '当前内核 ' + (meta().coreVersion || '—');
      // 仅在版本号与当前一致时补充展示；本地版本比线上更新（如开发版）时不显示旧版本号。
      var latest = st.latest && currentRaw === st.latest ? '（v' + ET.esc(st.latest) + '）' : '';
      bodyHtml = '<p class="about-modal-text">当前已是最新版本' + latest + '，' + ET.esc(current) + '。</p>';
      footer.appendChild(closeButton());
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
      } else if (action === 'copy-datadir') {
        var dir = meta().dataDir || '';
        if (dir) ET.copyText(dir, '数据目录已复制');
      }
    });
    render();
  }

  window.About = { init: init, render: render };
})(window.ET);
