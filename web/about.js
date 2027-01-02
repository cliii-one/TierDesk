/* 关于页：项目介绍、项目特色、运行信息与相关链接。只读展示，不修改任何配置。 */
(function (ET) {
  'use strict';

  var REPO = 'https://github.com/cliii-one/TierDesk';
  var RELEASES = REPO + '/releases/latest';
  var ISSUES = REPO + '/issues';
  var EASYTIER_SITE = 'https://easytier.cn';
  var EASYTIER_REPO = 'https://github.com/EasyTier/EasyTier';
  var LIGHTTIER_REPO = 'https://github.com/BeafJerky/LightTier';

  // 项目特色卡片：图标名对应 index.html 中的 SVG symbol。
  var FEATURES = [
    {
      icon: 'globe',
      title: '双平台，同一套代码',
      desc: '飞牛 fnOS 与 Windows 共用同一份后端、前端与配置模型，功能同步、同版本发布，平台差异只做少量适配。'
    },
    {
      icon: 'grid',
      title: 'Windows 原生桌面体验',
      desc: '标准安装程序一键安装，自动创建桌面与开始菜单快捷方式；WebView2 原生窗口，无需浏览器；系统托盘常驻，单实例自动聚焦已有窗口。'
    },
    {
      icon: 'server',
      title: '飞牛原生应用',
      desc: '原生 .fpk 安装，通过飞牛统一网关访问并复用系统登录态；应用中心启停、数据目录与重启自动恢复由系统统一管理。'
    },
    {
      icon: 'sliders',
      title: '开箱即用',
      desc: '常用配置全部表单化，正向优化开关默认开启；表单与「高级 TOML」随时切换，未展示字段保存时原样保留。'
    },
    {
      icon: 'activity',
      title: '状态一目了然',
      desc: '实时流量曲线、连接拓扑、对端节点表（直连/中继、跳数、路径延迟）与 NAT 类型。'
    },
    {
      icon: 'qr',
      title: '手机扫码接入',
      desc: '内置 WireGuard 门户，管理客户端并导出 .conf 或二维码，自动推导连接地址（IPv6 优先）。'
    },
    {
      icon: 'shield',
      title: '可靠与安全',
      desc: '保存前校验并调用内核预检，启动失败自动回滚；飞牛版仅监听网关 Unix Socket，Windows 版仅监听本机回环。'
    },
    {
      icon: 'refresh',
      title: '多配置与自动恢复',
      desc: '可保存多套配置，同一时间运行一个；启动过的配置在应用或 NAS 重启后自动恢复。'
    }
  ];

  // 相关链接：标题、副标题与地址。
  var LINKS = [
    { icon: 'link', title: 'GitHub 仓库', sub: 'github.com/cliii-one/TierDesk', href: REPO },
    { icon: 'download', title: '下载最新版本', sub: 'Releases：飞牛 fpk / Windows 安装程序', href: RELEASES },
    { icon: 'info', title: '问题反馈', sub: 'GitHub Issues', href: ISSUES },
    { icon: 'globe', title: 'EasyTier 官网', sub: 'easytier.cn', href: EASYTIER_SITE },
    { icon: 'server', title: 'EasyTier 源码', sub: 'github.com/EasyTier/EasyTier', href: EASYTIER_REPO }
  ];

  function meta() {
    return ET.state.meta || {};
  }

  function platformLabel(m) {
    if (m.os === 'windows') return 'Windows 桌面版';
    if (m.os === 'linux') return '飞牛 fnOS / Linux';
    return m.os ? String(m.os) : '—';
  }

  function featureCard(item) {
    return (
      '<article class="about-feature card card-hover">' +
      '<span class="about-feature-ic">' + ET.icon(item.icon) + '</span>' +
      '<h3 class="about-feature-title">' + ET.esc(item.title) + '</h3>' +
      '<p class="about-feature-desc">' + ET.esc(item.desc) + '</p>' +
      '</article>'
    );
  }

  function linkRow(item) {
    return (
      '<a class="about-link" href="' + ET.esc(item.href) + '" target="_blank" rel="noopener noreferrer">' +
      '<span class="about-link-ic">' + ET.icon(item.icon) + '</span>' +
      '<span class="about-link-text">' +
      '<span class="about-link-title">' + ET.esc(item.title) + '</span>' +
      '<span class="about-link-sub">' + ET.esc(item.sub) + '</span>' +
      '</span>' +
      '<span class="about-link-arrow">' + ET.icon('chevron') + '</span>' +
      '</a>'
    );
  }

  function infoRow(label, valueHtml) {
    return '<div class="about-info-row"><dt>' + ET.esc(label) + '</dt><dd>' + valueHtml + '</dd></div>';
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
        '<div class="about-actions">' +
          '<a class="btn btn--primary" href="' + REPO + '" target="_blank" rel="noopener noreferrer">' + ET.icon('link') + '<span>GitHub 仓库</span></a>' +
          '<a class="btn btn--secondary" href="' + RELEASES + '" target="_blank" rel="noopener noreferrer">' + ET.icon('download') + '<span>下载最新版本</span></a>' +
          '<a class="btn btn--ghost" href="' + ISSUES + '" target="_blank" rel="noopener noreferrer">' + ET.icon('info') + '<span>问题反馈</span></a>' +
        '</div>' +
        '<div class="about-platforms">' +
          '<span class="about-platform">' + ET.icon('server') + '<span><strong>飞牛 fnOS</strong> ARM64 / x86_64 · .fpk 安装</span></span>' +
          '<span class="about-platform">' + ET.icon('grid') + '<span><strong>Windows</strong> x64 / ARM64 · 安装程序 + 原生窗口</span></span>' +
        '</div>' +
      '</section>' +

      '<section class="about-section">' +
        '<div class="about-section-head"><h2 class="about-section-title">项目特色</h2><span class="about-section-sub">为什么选择 TierDesk</span></div>' +
        '<div class="about-grid">' + FEATURES.map(featureCard).join('') + '</div>' +
      '</section>' +

      '<section class="about-section">' +
        '<div class="about-two-col">' +
          '<article class="card about-info-card">' +
            '<div class="card-head"><h2 class="card-title">' + ET.icon('cpu') + '<span>运行信息</span></h2></div>' +
            '<dl class="about-info">' +
              infoRow('应用版本', '<span class="about-mono">' + ET.esc(version) + '</span>') +
              infoRow('EasyTier 内核', '<span class="about-mono" title="' + ET.esc(core) + '">' + ET.esc(core) + '</span>') +
              infoRow('主机名', '<span class="about-mono">' + ET.esc(m.hostname || '—') + '</span>') +
              infoRow('运行平台', '<span>' + ET.esc(platformLabel(m)) + '</span>' + (osArch !== '—' ? ' <span class="about-mono about-muted">' + ET.esc(osArch) + '</span>' : '')) +
              infoRow('数据目录', dataDir
                ? '<span class="about-datadir"><code class="about-mono">' + ET.esc(dataDir) + '</code>' +
                  '<button type="button" class="icon-btn about-copy" data-about-action="copy-datadir" aria-label="复制数据目录" data-tip="复制数据目录">' + ET.icon('copy') + '</button></span>'
                : '<span class="about-muted">—</span>') +
            '</dl>' +
          '</article>' +
          '<article class="card about-links-card">' +
            '<div class="card-head"><h2 class="card-title">' + ET.icon('link') + '<span>相关链接</span></h2></div>' +
            '<div class="about-links">' + LINKS.map(linkRow).join('') + '</div>' +
          '</article>' +
        '</div>' +
      '</section>' +

      '<section class="about-section">' +
        '<article class="card about-credits">' +
          '<div class="card-head"><h2 class="card-title">' + ET.icon('check') + '<span>致谢与许可</span></h2></div>' +
          '<p class="about-credits-text">感谢 <a href="' + EASYTIER_REPO + '" target="_blank" rel="noopener noreferrer">EasyTier</a> 提供组网内核与 CLI，<a href="' + LIGHTTIER_REPO + '" target="_blank" rel="noopener noreferrer">LightTier</a> 提供交互与安全设计参考，飞牛 fnOS 应用开发文档与 fnpack 提供平台支持，UI 设计参考 ui-ux-pro-max。</p>' +
          '<div class="about-license-row">' +
            '<span class="badge badge--neutral">MIT License</span>' +
            '<span class="about-license-text">本项目基于 MIT 许可证开源，欢迎提交问题与建议。</span>' +
          '</div>' +
        '</article>' +
      '</section>';

    root.innerHTML = html;
  }

  function init(root) {
    if (!root) return;
    root.addEventListener('click', function (e) {
      var target = e.target && e.target.closest ? e.target.closest('[data-about-action]') : null;
      if (!target) return;
      if (target.getAttribute('data-about-action') === 'copy-datadir') {
        var dir = meta().dataDir || '';
        if (dir) ET.copyText(dir, '数据目录已复制');
      }
    });
    render();
  }

  window.About = { init: init, render: render };
})(window.ET);
