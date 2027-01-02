/* 关于页：项目介绍、运行信息（应用与内核更新检测各自独立）与致谢许可。只读展示，不修改任何配置。 */
(function (ET) {
  'use strict';

  var REPO = 'https://github.com/cliii-one/TierDesk';
  var ISSUES = REPO + '/issues';
  var EASYTIER_REPO = 'https://github.com/EasyTier/EasyTier';

  // 两个目标的检测状态各自独立，点击一个按钮只检测对应的目标。
  var checking = { app: false, core: false };

  function meta() {
    return ET.state.meta || {};
  }

  function platformLabel(m) {
    if (m.os === 'windows') return 'Windows 桌面版';
    if (m.os === 'linux') return '飞牛 fnOS / Linux';
    return m.os ? String(m.os) : '—';
  }

  function infoRow(label, valueHtml) {
    return '<div class="about-info-row"><dt>' + ET.esc(label) + '</dt><dd>' + valueHtml + '</dd></div>';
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
    var coreShort = core !== '—' ? ET.fmt.shortCore(core) : '—';
    var osArch = [m.os, m.arch].filter(Boolean).join(' / ') || '—';
    var dataDir = m.dataDir || '';

    var html =
      '<section class="about-hero card">' +
        '<div class="about-hero-top">' +
          '<span class="about-logo">' + ET.icon('logo') + '</span>' +
          '<div class="about-hero-text">' +
            '<div class="about-title-row">' +
              '<h1 class="about-title">TierDesk</h1>' +
              '<span class="badge badge--info">' + ET.esc(version) + '</span>' +
              '<span class="badge badge--neutral">EasyTier ' + ET.esc(coreShort) + '</span>' +
            '</div>' +
            '<p class="about-tagline">EasyTier 异地组网管理应用 · 一套代码同时支持飞牛 fnOS 与 Windows</p>' +
          '</div>' +
        '</div>' +
        '<p class="about-desc">TierDesk 把 EasyTier 的组网能力做成开箱即用的图形界面：通过可视化表单配置网络、对端节点、子网代理与端口转发，实时查看流量曲线、连接拓扑、对端状态与 NAT 类型，并支持 WireGuard 手机扫码接入与临时凭证，让异地组网像使用普通软件一样简单。</p>' +
        '<div class="about-inline-links">' +
          '<a class="about-inline-link" href="' + REPO + '" target="_blank" rel="noopener noreferrer">' +
            '<span class="about-inline-ic">' + ET.icon('github') + '</span>' +
            '<span class="about-inline-text"><span class="about-inline-label">GitHub 仓库</span>' +
            '<span class="about-inline-value">github.com/cliii-one/TierDesk</span></span>' +
          '</a>' +
          '<a class="about-inline-link" href="' + ISSUES + '" target="_blank" rel="noopener noreferrer">' +
            '<span class="about-inline-ic">' + ET.icon('feedback') + '</span>' +
            '<span class="about-inline-text"><span class="about-inline-label">问题反馈</span>' +
            '<span class="about-inline-value">github.com/cliii-one/TierDesk/issues</span></span>' +
          '</a>' +
        '</div>' +
      '</section>' +

      '<section class="about-section">' +
        '<div class="about-two-col">' +
          '<article class="card about-info-card">' +
            '<div class="card-head"><h2 class="card-title">' + ET.icon('cpu') + '<span>运行信息</span></h2></div>' +
            '<dl class="about-info">' +
              infoRow('应用版本',
                '<div class="about-version-line"><span class="about-mono">' + ET.esc(version) + '</span>' + updateButton('app') + '</div>') +
              infoRow('EasyTier 内核',
                '<div class="about-version-line"><span class="about-mono" title="' + ET.esc(core) + '">' + ET.esc(core) + '</span>' + updateButton('core') + '</div>') +
              infoRow('主机名', '<span class="about-mono">' + ET.esc(m.hostname || '—') + '</span>') +
              infoRow('运行平台', '<span>' + ET.esc(platformLabel(m)) + '</span>' + (osArch !== '—' ? ' <span class="about-mono about-muted">' + ET.esc(osArch) + '</span>' : '')) +
              infoRow('数据目录', dataDir
                ? '<span class="about-datadir"><code class="about-mono">' + ET.esc(dataDir) + '</code>' +
                  '<button type="button" class="icon-btn about-copy" data-about-action="copy-datadir" aria-label="复制数据目录" data-tip="复制数据目录">' + ET.icon('copy') + '</button></span>'
                : '<span class="about-muted">—</span>') +
            '</dl>' +
          '</article>' +
          '<article class="card about-credits">' +
            '<div class="card-head"><h2 class="card-title">' + ET.icon('check') + '<span>致谢与许可</span></h2></div>' +
            '<p class="about-credits-text">TierDesk 的组网能力来自开源项目 <a href="' + EASYTIER_REPO + '" target="_blank" rel="noopener noreferrer">EasyTier</a>：随包分发的 easytier-core / easytier-cli 负责虚拟网络建立、节点发现、路由与数据转发，TierDesk 负责提供图形化管理界面与配置管理。</p>' +
            '<p class="about-credits-text">感谢 EasyTier 项目及其贡献者持续维护这一优秀的去中心化组网工具。</p>' +
            '<div class="about-license-row">' +
              '<span class="badge badge--neutral">MIT License</span>' +
              '<span class="about-license-text">TierDesk 基于 MIT 许可证开源；EasyTier 内核遵循其原项目许可证（LGPL-3.0）。</span>' +
            '</div>' +
          '</article>' +
        '</div>' +
      '</section>';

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
      var current = isApp
        ? '当前版本 v' + (meta().version || '—')
        : '当前内核 ' + (meta().coreVersion || '—');
      var latest = st.latest ? '（最新 v' + ET.esc(st.latest) + '）' : '';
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
