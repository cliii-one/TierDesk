/* 关于页：项目介绍、运行信息（含应用与内核更新检测）与致谢许可。只读展示，不修改任何配置。 */
(function (ET) {
  'use strict';

  var EASYTIER_REPO = 'https://github.com/EasyTier/EasyTier';

  // 更新检测状态：updates 为 /api/updates 返回结果，checking 表示请求进行中。
  var updates = null;
  var checking = false;
  var autoStarted = false;
  var requestError = '';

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

  function updateButton(action) {
    return (
      '<button type="button" class="btn btn--ghost btn--sm about-update-btn" data-about-action="' + action + '"' +
      (checking ? ' disabled' : '') + '>' +
      ET.icon('refresh') + '<span>' + (checking ? '检测中…' : '检测更新') + '</span></button>'
    );
  }

  // 渲染单个版本项的检测结果：检测中 / 请求失败 / 单项失败 / 有新版本 / 已是最新。
  function updateResult(kind) {
    if (checking) {
      return '<div class="about-update-result">正在检测更新…</div>';
    }
    if (requestError) {
      return '<div class="about-update-result about-update-result--error">' + ET.esc(requestError) + '</div>';
    }
    var st = updates ? updates[kind] : null;
    if (!st) return '';
    if (st.error) {
      return '<div class="about-update-result about-update-result--error">' + ET.esc(st.error) + '</div>';
    }
    if (st.hasUpdate) {
      if (kind === 'app') {
        var text = '发现新版本 v' + ET.esc(st.latest);
        if (st.url) {
          return (
            '<div class="about-update-result about-update-result--new">' +
            '<a class="about-update-link" href="' + ET.esc(st.url) + '" target="_blank" rel="noopener noreferrer">' +
            text + '，前往下载</a></div>'
          );
        }
        return '<div class="about-update-result about-update-result--new">' + text + '</div>';
      }
      // 内核升级暂未支持，仅提示存在新版本。
      return '<div class="about-update-result about-update-result--new">发现新版本 v' + ET.esc(st.latest) + '（内核升级后续支持）</div>';
    }
    if (st.latest) {
      return '<div class="about-update-result about-update-result--ok">已是最新版本</div>';
    }
    return '';
  }

  function versionValue(currentHtml, action, kind, title) {
    return (
      '<div class="about-version-line">' +
      '<span class="about-mono"' + (title ? ' title="' + ET.esc(title) + '"' : '') + '>' + currentHtml + '</span>' +
      updateButton(action) +
      '</div>' +
      updateResult(kind)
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
        '<p class="about-desc">把 EasyTier 的组网能力做成开箱即用的图形界面：填写网络名称、密钥、对端节点和子网代理即可完成组网，启动后可查看实时流量、连接拓扑、对端状态与 NAT 类型，支持 WireGuard 手机扫码接入和临时凭证。</p>' +
        '<div class="about-platforms">' +
          '<span class="about-platform">' + ET.icon('server') + '<span><strong>飞牛 fnOS</strong> ARM64 / x86_64 · .fpk 安装</span></span>' +
          '<span class="about-platform">' + ET.icon('grid') + '<span><strong>Windows</strong> x64 / ARM64 · 安装程序 + 原生窗口</span></span>' +
        '</div>' +
      '</section>' +

      '<section class="about-section">' +
        '<div class="about-two-col">' +
          '<article class="card about-info-card">' +
            '<div class="card-head"><h2 class="card-title">' + ET.icon('cpu') + '<span>运行信息</span></h2></div>' +
            '<dl class="about-info">' +
              infoRow('应用版本', versionValue(ET.esc(version), 'check-app', 'app', '')) +
              infoRow('EasyTier 内核', versionValue(ET.esc(core), 'check-core', 'core', core)) +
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

    // 首次进入关于页自动检测一次（后端有缓存，不会频繁请求 GitHub）。
    if (!autoStarted) {
      autoStarted = true;
      checkUpdates(false);
    }
  }

  function checkUpdates(force) {
    if (checking) return;
    checking = true;
    requestError = '';
    render();
    var path = 'api/updates' + (force ? '?force=1' : '');
    ET.api(path)
      .then(function (data) {
        updates = data || null;
        checking = false;
        render();
      })
      .catch(function (e) {
        requestError = (e && e.message) || '检测更新失败';
        checking = false;
        render();
      });
  }

  function init(root) {
    if (!root) return;
    root.addEventListener('click', function (e) {
      var target = e.target && e.target.closest ? e.target.closest('[data-about-action]') : null;
      if (!target) return;
      var action = target.getAttribute('data-about-action');
      if (action === 'check-app' || action === 'check-core') {
        checkUpdates(true);
      } else if (action === 'copy-datadir') {
        var dir = meta().dataDir || '';
        if (dir) ET.copyText(dir, '数据目录已复制');
      }
    });
    render();
  }

  window.About = { init: init, render: render };
})(window.ET);
