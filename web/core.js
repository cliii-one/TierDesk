/* ==========================================================================
   TierDesk 前端公共基础：状态容器、API 请求、转义、图标、Toast、模态框、
   复制与格式化工具。页面渲染与交互在 app.js / wg.js 中实现。
   ========================================================================== */
(function () {
  'use strict';

  /* ---------- 页面状态 ---------- */
  var state = {
    tab: 'overview',
    meta: null,
    status: null,
    statusLoaded: false,
    configs: [],
    configsLoaded: false,
    refreshing: false,
    pollFailures: 0,
    busy: false
  };

  /* ---------- HTML 转义（所有动态文本插入 DOM 前必须经过它） ---------- */
  function esc(value) {
    return String(value === null || value === undefined ? '' : value).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  /** 内联 SVG 图标（配合 index.html 中的 symbol 精灵）。 */
  function icon(name, cls) {
    return '<svg class="ic' + (cls ? ' ' + cls : '') + '" aria-hidden="true"><use href="#i-' + name + '"></use></svg>';
  }

  /** 空状态插画（内联 SVG，装饰性 aria-hidden）。 */
  function emptyArt(kind, size) {
    var c = size === 'sm' ? 'empty-art empty-art--sm' : 'empty-art';
    var shapes = '';
    if (kind === 'shield') {
      shapes =
        '<path d="M48 14l22 9v18c0 14-9 23-22 27-13-4-22-13-22-27V23l22-9z" fill="var(--primary-soft)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<path d="M38 47l7 7 13-15" fill="none" stroke="var(--primary)" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round"/>';
    } else if (kind === 'alert') {
      shapes =
        '<path d="M48 16l30 54H18L48 16z" fill="var(--warning-bg)" stroke="var(--warning-dot)" stroke-width="2.5" stroke-linejoin="round"/>' +
        '<path d="M48 38v16" stroke="var(--warning-dot)" stroke-width="4" stroke-linecap="round"/>' +
        '<circle cx="48" cy="62" r="2.8" fill="var(--warning-dot)"/>';
    } else if (kind === 'config') {
      shapes =
        '<rect x="18" y="18" width="60" height="60" rx="14" fill="var(--primary-soft)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<path d="M30 36h36M30 48h36M30 60h24" stroke="var(--primary)" stroke-width="3" stroke-linecap="round"/>' +
        '<circle cx="40" cy="36" r="5" fill="var(--surface)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<circle cx="58" cy="48" r="5" fill="var(--surface)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<circle cx="46" cy="60" r="5" fill="var(--surface)" stroke="var(--primary)" stroke-width="2.5"/>';
    } else if (kind === 'logs') {
      shapes =
        '<rect x="24" y="14" width="48" height="68" rx="8" fill="var(--primary-soft)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<path d="M34 32h28M34 44h28M34 56h18" stroke="var(--primary)" stroke-width="3" stroke-linecap="round"/>';
    } else {
      // network：本机 + 两个对端节点的连线
      shapes =
        '<circle cx="48" cy="48" r="34" fill="var(--primary-soft)" opacity="0.55"/>' +
        '<path d="M48 28 28 63M48 28l20 35M34 63h28" stroke="var(--primary)" stroke-width="2.5" stroke-linecap="round" opacity="0.8"/>' +
        '<circle cx="48" cy="28" r="10" fill="var(--surface)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<circle cx="28" cy="63" r="10" fill="var(--surface)" stroke="var(--primary)" stroke-width="2.5"/>' +
        '<circle cx="68" cy="63" r="10" fill="var(--surface)" stroke="var(--primary)" stroke-width="2.5"/>';
    }
    return (
      '<svg class="' +
      c +
      '" viewBox="0 0 96 96" aria-hidden="true" focusable="false">' +
      shapes +
      '</svg>'
    );
  }

  /* ---------- 自定义悬浮提示（替代浏览器原生 title） ---------- */
  var tipEl = null;
  var tipTarget = null;

  function tipElement() {
    if (!tipEl) {
      tipEl = document.createElement('div');
      tipEl.className = 'ui-tip';
      tipEl.setAttribute('role', 'tooltip');
      tipEl.hidden = true;
      document.body.appendChild(tipEl);
    }
    return tipEl;
  }

  function hideTip() {
    tipTarget = null;
    if (tipEl) {
      tipEl.hidden = true;
      tipEl.textContent = '';
    }
  }

  function positionTip(target, tip) {
    var gap = 8;
    var rect = target.getBoundingClientRect();
    var width = tip.offsetWidth;
    var height = tip.offsetHeight;
    var maxLeft = Math.max(gap, window.innerWidth - width - gap);
    var left = Math.min(Math.max(gap, rect.left + rect.width / 2 - width / 2), maxLeft);
    // 优先显示在元素下方；下方空间不够时翻到上方。
    var top = rect.bottom + gap;
    if (top + height > window.innerHeight - gap) {
      top = rect.top - height - gap;
    }
    if (top < gap) top = gap;
    tip.style.left = Math.round(left) + 'px';
    tip.style.top = Math.round(top) + 'px';
  }

  function showTip(target) {
    var text = target.getAttribute('data-tip');
    if (!text) {
      hideTip();
      return;
    }
    if (tipTarget === target && tipEl && !tipEl.hidden) return;
    tipTarget = target;
    var tip = tipElement();
    tip.textContent = text;
    tip.hidden = false;
    positionTip(target, tip);
  }

  function tipClosest(node) {
    return node && node.closest ? node.closest('[data-tip]') : null;
  }

  document.addEventListener('mouseover', function (e) {
    var target = tipClosest(e.target);
    if (target) showTip(target);
  });
  document.addEventListener('mouseout', function (e) {
    var target = tipClosest(e.target);
    if (!target || tipTarget !== target) return;
    // 在同一个提示目标内部移动时不闪烁。
    if (e.relatedTarget && target.contains(e.relatedTarget)) return;
    hideTip();
  });
  document.addEventListener('focusin', function (e) {
    var target = tipClosest(e.target);
    if (!target) return;
    // 只在键盘聚焦时显示，避免鼠标点击按钮后弹出一个提示。
    try {
      if (target.matches(':focus-visible')) showTip(target);
    } catch (err) {
      /* 旧浏览器不支持 :focus-visible 时忽略 */
    }
  });
  document.addEventListener('focusout', function (e) {
    var target = tipClosest(e.target);
    if (target && tipTarget === target) hideTip();
  });
  document.addEventListener('pointerdown', hideTip, true);
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') hideTip();
  }, true);
  window.addEventListener('scroll', hideTip, true);
  window.addEventListener('resize', hideTip);
  // 页面轮询会整体替换局部 DOM；目标被移除后同步收起提示，避免残留在屏幕上。
  if (window.MutationObserver) {
    new MutationObserver(function () {
      if (tipTarget && !document.contains(tipTarget)) hideTip();
    }).observe(document.body, { childList: true, subtree: true });
  }

  /* ---------- API 请求 ---------- */
  function api(path, opts) {
    opts = opts || {};
    var init = {
      method: opts.method || 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' }
    };
    if (opts.body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
    return fetch(path, init).then(
      function (res) {
        var ct = res.headers.get('content-type') || '';
        var parsed = Promise.resolve(null);
        if (ct.split(';')[0].trim().toLowerCase() === 'application/json') {
          parsed = res
            .json()
            .catch(function () {
              return null;
            });
        }
        return parsed.then(function (data) {
          if (!res.ok) {
            var info = data && data.error ? data.error : null;
            var err = new Error((info && info.message) || '请求失败（HTTP ' + res.status + '）');
            err.code = info ? info.code : '';
            err.status = res.status;
            throw err;
          }
          // 当前所有 ET.api 接口都返回 JSON 对象。代理提示页或截断的正文即使是 2xx，
          // 也不能视为保存成功；交给调用方保留草稿，不自动重试有副作用的操作。
          if (!data || typeof data !== 'object' || Array.isArray(data)) {
            throw new Error('服务器响应异常，无法确认操作结果，请刷新核实');
          }
          return data;
        });
      },
      function () {
        var err = new Error('无法连接到管理器，请确认 TierDesk 应用正在运行');
        err.network = true;
        throw err;
      }
    );
  }

  /* ---------- Toast（单一 live region） ---------- */
  function toast(message, type) {
    var host = document.getElementById('toastHost');
    if (!host) return;
    type = type || 'success';
    var el = document.createElement('div');
    el.className = 'toast toast--' + (type === 'warn' ? 'error' : type);
    var iconName = type === 'success' ? 'check' : type === 'info' ? 'info' : 'alert';
    el.innerHTML =
      '<span class="toast-ic">' +
      icon(iconName) +
      '</span><span class="toast-msg"></span>' +
      '<button type="button" class="toast-x" aria-label="关闭提示">' +
      icon('x') +
      '</button>';
    el.querySelector('.toast-msg').textContent = String(message || '');
    function dismiss() {
      if (el.classList.contains('toast--out')) return;
      el.classList.add('toast--out');
      setTimeout(function () {
        el.remove();
      }, 190);
    }
    el.querySelector('.toast-x').addEventListener('click', dismiss);
    host.appendChild(el);
    while (host.children.length > 3) {
      host.removeChild(host.firstChild);
    }
    setTimeout(dismiss, type === 'error' ? 5000 : 3200);
  }

  /* ---------- 复制文本（兼容 http 非安全上下文） ---------- */
  function copyText(text, okMessage) {
    text = String(text === null || text === undefined ? '' : text);
    function fallback() {
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.left = '-9999px';
      ta.style.top = '0';
      document.body.appendChild(ta);
      ta.focus();
      ta.select();
      var ok = false;
      try {
        ok = document.execCommand('copy');
      } catch (e) {
        ok = false;
      }
      ta.remove();
      return ok;
    }
    var promise;
    if (navigator.clipboard && window.isSecureContext) {
      promise = navigator.clipboard.writeText(text).catch(function () {
        if (!fallback()) throw new Error('copy failed');
      });
    } else {
      promise = new Promise(function (resolve, reject) {
        if (fallback()) resolve();
        else reject(new Error('copy failed'));
      });
    }
    return promise.then(
      function () {
        toast(okMessage || '已复制到剪贴板', 'success');
      },
      function () {
        toast('复制失败，请手动选择文本复制', 'error');
      }
    );
  }

  /* ---------- 模态框（焦点陷阱、Esc 关闭、焦点归还） ---------- */
  var activeModal = null;
  var FOCUSABLE =
    'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

  function focusables(root) {
    var list = Array.prototype.slice.call(root.querySelectorAll(FOCUSABLE));
    return list.filter(function (el) {
      return el.offsetParent !== null || el === document.activeElement;
    });
  }

  function closeModal(force) {
    if (!activeModal) return;
    if (activeModal.busy && !force) return;
    var m = activeModal;
    activeModal = null;
    document.removeEventListener('keydown', m.keyHandler, true);
    m.overlay.remove();
    document.body.classList.remove('modal-open');
    if (m.prevFocus && typeof m.prevFocus.focus === 'function') {
      try {
        m.prevFocus.focus();
      } catch (e) {
        /* 原焦点元素可能已不在 DOM 中，忽略 */
      }
    }
    if (typeof m.onClose === 'function') {
      try {
        m.onClose();
      } catch (e) {
        /* 忽略回调异常 */
      }
    }
  }

  function openModal(options) {
    options = options || {};
    closeModal(true);
    var prevFocus = document.activeElement;
    var overlay = document.createElement('div');
    overlay.className = 'modal-overlay';
    overlay.innerHTML =
      '<div class="modal' +
      (options.size === 'wide' ? ' modal--wide' : '') +
      '" role="dialog" aria-modal="true" aria-labelledby="modalTitle" tabindex="-1">' +
      '<div class="modal-head"><h2 id="modalTitle" class="modal-title"></h2>' +
      '<button type="button" class="icon-btn modal-close" aria-label="关闭对话框">' +
      icon('x') +
      '</button></div>' +
      '<div class="modal-body"></div><div class="modal-foot"></div></div>';
    var modal = overlay.querySelector('.modal');
    modal.querySelector('.modal-title').textContent = options.title || '';
    var bodyEl = overlay.querySelector('.modal-body');
    var footEl = overlay.querySelector('.modal-foot');
    if (options.body !== undefined && options.body !== null) {
      if (typeof options.body === 'string') bodyEl.innerHTML = options.body;
      else bodyEl.appendChild(options.body);
    }
    if (options.footer !== undefined && options.footer !== null) {
      if (typeof options.footer === 'string') footEl.innerHTML = options.footer;
      else footEl.appendChild(options.footer);
    } else {
      footEl.remove();
    }
    var modalApi = {
      overlay: overlay,
      modal: modal,
      body: bodyEl,
      footer: footEl,
      busy: false,
      setBusy: function (busy) {
        modalApi.busy = !!busy;
        var btn = overlay.querySelector('.modal-close');
        if (btn) btn.disabled = !!busy;
      },
      close: function () {
        closeModal();
      }
    };

    function onKeydown(e) {
      if (!activeModal) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        closeModal();
        return;
      }
      if (e.key === 'Tab') {
        var items = focusables(modal);
        if (!items.length) {
          e.preventDefault();
          modal.focus();
          return;
        }
        var first = items[0];
        var last = items[items.length - 1];
        var current = document.activeElement;
        if (e.shiftKey) {
          if (current === first || current === modal || !modal.contains(current)) {
            e.preventDefault();
            last.focus();
          }
        } else if (current === last) {
          e.preventDefault();
          first.focus();
        }
      }
    }

    function onOverlayClick(e) {
      if (e.target === overlay && options.closeOnBackdrop !== false) {
        closeModal();
      }
    }

    overlay.querySelector('.modal-close').addEventListener('click', function () {
      closeModal();
    });
    overlay.addEventListener('mousedown', onOverlayClick);
    document.getElementById('modalRoot').appendChild(overlay);
    document.body.classList.add('modal-open');
    document.addEventListener('keydown', onKeydown, true);

    activeModal = {
      overlay: overlay,
      api: modalApi,
      busy: false,
      prevFocus: prevFocus,
      onClose: options.onClose,
      keyHandler: onKeydown
    };
    // 把 busy 状态同步到全局 activeModal
    Object.defineProperty(modalApi, 'busy', {
      get: function () {
        return activeModal ? activeModal.busy : false;
      },
      set: function (v) {
        if (activeModal) activeModal.busy = !!v;
      }
    });

    if (typeof options.onMount === 'function') {
      try {
        options.onMount(modalApi);
      } catch (e) {
        /* 回调异常不阻断弹窗打开 */
        console.error(e);
      }
    }
    if (!modal.contains(document.activeElement)) {
      modal.focus();
    }
    return modalApi;
  }

  /**
   * 解析 NAT 类型，返回界面显示用的常用别名与鼠标悬停提示用的官方名称。
   * 对应关系来自 EasyTier 官方文档「关于 P2P → 类型对照速查」：
   *   OpenInternet→公网直连、NoPat→Basic NAT、FullCone→NAT1、Restricted→NAT2、
   *   PortRestricted→NAT3、Symmetric→NAT4、SymmetricEasyInc/Dec→NAT4E。
   * 同时兼容内核英文枚举名与数字枚举（v2.7.2：0-9）。
   */
  function natInfo(value) {
    if (value === null || value === undefined) return { label: '—', official: '' };
    var raw = String(value).trim();
    if (raw === '' || raw === '-' || raw === 'null') return { label: '—', official: '' };
    var table = {
      unknown: ['未知', '未知'],
      openinternet: ['公网直连', '开放型互联网'],
      nopat: ['Basic NAT', '基础 NAT'],
      fullcone: ['NAT1', '完全圆锥型 NAT'],
      restricted: ['NAT2', '受限圆锥型 NAT'],
      portrestricted: ['NAT3', '端口受限圆锥型 NAT'],
      symmetric: ['NAT4', '对称型 NAT'],
      // 官方文档称 SymmetricFirewall，v2.7.2 proto 枚举名为 SymUdpFirewall，两者兼容。
      symudpfirewall: ['对称型防火墙', '对称型防火墙'],
      symmetricfirewall: ['对称型防火墙', '对称型防火墙'],
      symmetriceasyinc: ['NAT4E', '对称型递增/递减 NAT'],
      symmetriceasydec: ['NAT4E', '对称型递增/递减 NAT'],
      blocked: ['阻止型', '阻止型'],
      '0': ['未知', '未知'],
      '1': ['公网直连', '开放型互联网'],
      '2': ['Basic NAT', '基础 NAT'],
      '3': ['NAT1', '完全圆锥型 NAT'],
      '4': ['NAT2', '受限圆锥型 NAT'],
      '5': ['NAT3', '端口受限圆锥型 NAT'],
      '6': ['NAT4', '对称型 NAT'],
      '7': ['对称型防火墙', '对称型防火墙'],
      '8': ['NAT4E', '对称型递增/递减 NAT'],
      '9': ['NAT4E', '对称型递增/递减 NAT']
    };
    var key = raw.toLowerCase().replace(/[^a-z0-9]/g, '');
    if (Object.prototype.hasOwnProperty.call(table, key)) {
      return { label: table[key][0], official: table[key][1] };
    }
    if (/[\u4e00-\u9fff]/.test(raw)) return { label: raw, official: raw };
    return { label: '未知', official: '未知' };
  }

  /* ---------- 格式化工具 ---------- */
  var fmt = {
    fmtBytes: function (input) {
      if (input === null || input === undefined || input === '' || input === '-' || input === 'null') return '—';
      var value;
      if (typeof input === 'number') {
        value = input;
      } else {
        var s = String(input).trim();
        var m = s.match(/^([\d.]+)\s*(B|kB|KB|MB|GB|TB)?$/i);
        if (m) {
          var units = ['B', 'KB', 'MB', 'GB', 'TB'];
          var idx = m[2] ? units.indexOf(m[2].toUpperCase().replace('KB', 'KB')) : 0;
          if (m[2] && m[2].toLowerCase() === 'kb') idx = 1;
          value = parseFloat(m[1]) * Math.pow(1024, idx < 0 ? 0 : idx);
        } else {
          value = Number(s);
        }
      }
      if (!isFinite(value) || value < 0) return '—';
      if (value === 0) return '0 B';
      var unitIndex = Math.min(Math.floor(Math.log(value) / Math.log(1024)), 4);
      return (value / Math.pow(1024, unitIndex)).toFixed(1) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][unitIndex];
    },
    fmtSize: function (bytes) {
      var v = Number(bytes) || 0;
      if (v < 1024) return v + ' B';
      if (v < 1024 * 1024) return (v / 1024).toFixed(1) + ' KB';
      return (v / 1024 / 1024).toFixed(1) + ' MB';
    },
    fmtLatency: function (value) {
      if (value === null || value === undefined || value === '' || value === '-') return '—';
      var n = parseFloat(String(value));
      if (!isFinite(n)) return '—';
      return n.toFixed(1) + ' ms';
    },
    latencyTone: function (value) {
      var n = parseFloat(String(value));
      if (!isFinite(n)) return 'none';
      if (n <= 80) return 'good';
      if (n <= 200) return 'warn';
      return 'bad';
    },
    fmtDuration: function (startedAt) {
      if (!startedAt) return '—';
      var sec = Math.max(0, Math.floor(Date.now() / 1000 - Number(startedAt)));
      if (sec < 60) return sec + ' 秒';
      var min = Math.floor(sec / 60);
      if (min < 60) return min + ' 分钟 ' + (sec % 60) + ' 秒';
      var hours = Math.floor(min / 60);
      if (hours < 24) return hours + ' 小时 ' + (min % 60) + ' 分钟';
      var days = Math.floor(hours / 24);
      return days + ' 天 ' + (hours % 24) + ' 小时';
    },
    fmtTime: function (unixSec) {
      if (!unixSec) return '—';
      var d = new Date(Number(unixSec) * 1000);
      function pad(n) {
        return n < 10 ? '0' + n : String(n);
      }
      return pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
    },
    fmtDateTime: function (unixSec) {
      if (!unixSec) return '—';
      var d = new Date(Number(unixSec) * 1000);
      function pad(n) {
        return n < 10 ? '0' + n : String(n);
      }
      return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
    },
    /** 内核大版本号（顶栏右上角展示，如 2.7.2-2d5d1c9e-20261223 → 2.7.2）。 */
    shortCore: function (value) {
      var m = String(value === null || value === undefined ? '' : value).match(/(\d+\.\d+\.\d+)/);
      return m ? m[1] : String(value || '');
    },
    /** 内核精简版本（关于页展示，如 2.7.2-2d5d1c9e-20261223 → 2.7.2-20261223，去掉中间提交哈希）。 */
    coreVersionCompact: function (value) {
      var s = String(value === null || value === undefined ? '' : value).trim();
      if (!s) return '';
      var parts = s.split('-');
      if (parts.length >= 3 && /^\d{8}$/.test(parts[parts.length - 1])) {
        return parts[0] + '-' + parts[parts.length - 1];
      }
      var m = s.match(/(\d+\.\d+\.\d+)/);
      return m ? m[1] : s;
    },
    /**
     * 是否为 EasyTier 公共共享节点（主机名以 PublicServer_ 开头）。
     * 这类节点是公共服务器的实例，不是用户自己的设备，展示时需单独标注。
     */
    isPublicServer: function (hostname) {
      return /^PublicServer_/i.test(String(hostname === null || hostname === undefined ? '' : hostname));
    },
    /** 提取公共共享节点的实例 ID（去掉 PublicServer_ 前缀，用于提示信息）。 */
    serverId: function (hostname) {
      return String(hostname === null || hostname === undefined ? '' : hostname).replace(/^PublicServer_/i, '');
    },
    /** NAT 类型显示文本：常用别名（如 公网直连、NAT1、NAT4E）。 */
    natType: function (value) {
      return natInfo(value).label;
    },
    /** NAT 类型官方名称，供鼠标悬停时显示。 */
    natOfficial: function (value) {
      return natInfo(value).official;
    },
    splitLines: function (text) {
      return String(text || '')
        .split(/\r?\n/)
        .map(function (s) {
          return s.trim();
        })
        .filter(function (s) {
          return s.length > 0;
        });
    }
  };

  /** 从 node 对象分别提取公网 IPv4 与 IPv6（兼容 stun_info.public_ip 数组与方括号写法）。 */
  function nodePublicIps(node) {
    var result = { ipv4: '', ipv6: '' };
    if (!node || typeof node !== 'object') return result;
    function collect(v) {
      if (typeof v === 'string') {
        var t = v.trim();
        if (!t || t === '-' || t === 'unknown') return;
        var host = t.replace(/^\[|\]$/g, '');
        if (/^\d{1,3}(\.\d{1,3}){3}$/.test(host)) {
          if (!result.ipv4) result.ipv4 = host;
        } else if (host.indexOf(':') >= 0 && /^[0-9a-fA-F:.]+$/.test(host)) {
          if (!result.ipv6) result.ipv6 = host;
        }
        return;
      }
      if (Array.isArray(v)) {
        for (var i = 0; i < v.length; i++) collect(v[i]);
      }
    }
    var stun = node.stun_info || node.stunInfo || {};
    collect(node.public_ip);
    collect(node.publicIp);
    collect(stun.public_ip);
    collect(stun.publicIp);
    return result;
  }

  /**
   * 公网地址打码：IPv4 隐藏前两段（117.152.157.60 → **.**.157.60），
   * IPv6 只保留首段与末段（2409:8a4c:1410:c1d0::1000 → 2409:…:1000）。
   * 公网 IP 不是密钥，但完整暴露会让扫描更容易定位到 NAS，默认打码、按需显示。
   */
  function maskPublicIp(ip) {
    var s = String(ip || '').trim().replace(/^\[|\]$/g, '');
    if (!s) return '';
    if (s.indexOf(':') >= 0) {
      var parts = s.split(':');
      if (parts.length <= 2) return s;
      return parts[0] + ':…:' + parts[parts.length - 1];
    }
    var seg = s.split('.');
    if (seg.length !== 4) return s;
    return '**.**.' + seg[2] + '.' + seg[3];
  }

  /* ---------- 对外的全局命名空间 ---------- */
  window.ET = {
    state: state,
    api: api,
    esc: esc,
    icon: icon,
    emptyArt: emptyArt,
    toast: toast,
    copyText: copyText,
    openModal: openModal,
    closeModal: closeModal,
    fmt: fmt,
    nodePublicIps: nodePublicIps,
    maskPublicIp: maskPublicIp,
    getStatus: function () {
      return state.status;
    },
    getMeta: function () {
      return state.meta;
    },
    getConfigs: function () {
      return state.configs;
    }
  };
})();
