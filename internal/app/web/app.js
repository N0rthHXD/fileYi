(() => {
  'use strict';

  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));

  const els = {
    connBanner: $('#connBanner'),
    selfChip: $('#selfChip'),
    selfName: $('#selfName'),
    selfIp: $('#selfIp'),
    openSettingsBtn: $('#openSettingsBtn'),
    footerInbox: $('#footerInbox'),
    footerVersion: $('#footerVersion'),
    peerCount: $('#peerCount'),
    peerList: $('#peerList'),
    scanIndicator: $('#scanIndicator'),
    scanText: $('#scanText'),
    manualToggle: $('#manualToggle'),
    manualForm: $('#manualForm'),
    manualAddress: $('#manualAddress'),
    manualSubmit: $('#manualSubmit'),
    manualError: $('#manualError'),
    quickTarget: $('#quickTarget'),
    quickText: $('#quickText'),
    quickSendBtn: $('#quickSendBtn'),
    dropzone: $('#dropzone'),
    dropTargetName: $('#dropTargetName'),
    dropTitle: $('#dropTitle'),
    dropSubtitle: $('#dropSubtitle'),
    pickFilesBtn: $('#pickFilesBtn'),
    pickFolderBtn: $('#pickFolderBtn'),
    fileInput: $('#fileInput'),
    folderInput: $('#folderInput'),
    transferCount: $('#transferCount'),
    clearTransfersBtn: $('#clearTransfersBtn'),
    transferList: $('#transferList'),
    tabFiles: $('#tabFiles'),
    tabTexts: $('#tabTexts'),
    filesBadge: $('#filesBadge'),
    textsBadge: $('#textsBadge'),
    openInboxBtn: $('#openInboxBtn'),
    clearInboxBtn: $('#clearInboxBtn'),
    inboxBody: $('#inboxBody'),
    settingsModal: $('#settingsModal'),
    settingsForm: $('#settingsForm'),
    settingsName: $('#settingsName'),
    settingsInbox: $('#settingsInbox'),
    settingsUrls: $('#settingsUrls'),
    manualListField: $('#manualListField'),
    settingsManualList: $('#settingsManualList'),
    settingsError: $('#settingsError'),
    settingsSave: $('#settingsSave'),
    settingsCancel: $('#settingsCancel'),
    settingsClose: $('#settingsClose'),
    toasts: $('#toasts'),
  };

  const MAX_CONCURRENT = 3;
  const MAX_FINISHED_KEEP = 60;

  const EXT_KINDS = {
    image: ['jpg', 'jpeg', 'png', 'gif', 'webp', 'bmp', 'svg', 'heic', 'heif', 'avif', 'tif', 'tiff', 'ico'],
    pdf: ['pdf'],
    doc: ['doc', 'docx', 'txt', 'md', 'rtf', 'odt', 'pages', 'tex', 'log'],
    sheet: ['xls', 'xlsx', 'csv', 'ods', 'numbers'],
    archive: ['zip', 'rar', '7z', 'tar', 'gz', 'bz2', 'xz', 'tgz'],
    media: ['mp4', 'mov', 'mkv', 'avi', 'webm', 'mp3', 'wav', 'flac', 'm4a', 'ogg', 'aac'],
    code: ['js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx', 'go', 'py', 'rs', 'java', 'c', 'h', 'cpp', 'hpp', 'cs', 'php', 'rb', 'sh', 'html', 'css', 'json', 'yaml', 'yml', 'xml', 'sql', 'toml', 'vue'],
  };
  const KIND_BY_EXT = new Map();
  for (const [kind, exts] of Object.entries(EXT_KINDS)) {
    for (const ext of exts) KIND_BY_EXT.set(ext, kind);
  }

  function readStoredPeer() {
    try {
      return window.localStorage.getItem('fileyi:selectedPeer') || null;
    } catch (_) {
      return null;
    }
  }

  function persistSelectedPeer() {
    try {
      if (state.selectedPeerId) window.localStorage.setItem('fileyi:selectedPeer', state.selectedPeerId);
      else window.localStorage.removeItem('fileyi:selectedPeer');
    } catch (_) {
      // storage may be unavailable in private mode
    }
  }

  const state = {
    self: null,
    peers: [],
    activeIncoming: [],
    inbox: [],
    messages: [],
    manualPeers: [],
    selectedPeerId: readStoredPeer(),
    selectionInitialized: false,
    inboxTab: 'files',
    transfers: [],
    batches: new Map(),
    transferSeq: 0,
    batchSeq: 0,
    quickSending: false,
    serverLoaded: false,
    knownInboxIds: new Set(),
    knownMessageIds: new Set(),
    unseenInbox: 0,
    unseenTexts: 0,
    selfKey: '',
    peersKey: '',
  };

  let uuidCounter = 0;

  function newId() {
    if (window.crypto && typeof window.crypto.randomUUID === 'function') {
      try {
        return window.crypto.randomUUID();
      } catch (_) {
        // fall through to the non-secure-context fallback
      }
    }
    uuidCounter += 1;
    return `${Date.now().toString(36)}_${uuidCounter.toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
  }

  function escapeHtml(value) {
    return String(value == null ? '' : value)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function svgIcon(name) {
    return `<svg class="ic" aria-hidden="true"><use href="#i-${name}"></use></svg>`;
  }

  function formatBytes(bytes) {
    const n = Number(bytes) || 0;
    if (n < 1024) return `${Math.max(0, Math.round(n))} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = n;
    let idx = -1;
    do {
      value /= 1024;
      idx += 1;
    } while (value >= 1024 && idx < units.length - 1);
    const decimals = value >= 100 ? 0 : value >= 10 ? 1 : 2;
    const text = value.toFixed(decimals).replace(/\.0+$/, '').replace(/(\.\d*?)0+$/, '$1');
    return `${text} ${units[idx]}`;
  }

  function formatSpeed(bytesPerSecond) {
    const n = Number(bytesPerSecond) || 0;
    if (n <= 0) return '—';
    return `${formatBytes(n)}/s`;
  }

  function formatDuration(seconds) {
    const s = Math.max(0, Number(seconds) || 0);
    if (s < 1) return `${Math.max(1, Math.round(s * 1000))} 毫秒`;
    if (s < 60) return `${s.toFixed(s < 10 ? 1 : 0)} 秒`;
    const m = Math.floor(s / 60);
    const rest = Math.round(s % 60);
    return `${m} 分 ${rest} 秒`;
  }

  function formatEta(seconds) {
    const s = Math.max(0, Number(seconds) || 0);
    if (s < 1) return '不到 1 秒';
    if (s < 60) return `${Math.ceil(s)} 秒`;
    return `${Math.floor(s / 60)} 分 ${Math.ceil(s % 60)} 秒`;
  }

  function pad2(n) {
    return String(n).padStart(2, '0');
  }

  function formatTime(iso) {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    const now = new Date();
    const sameDay = date.getFullYear() === now.getFullYear() && date.getMonth() === now.getMonth() && date.getDate() === now.getDate();
    const hm = `${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
    if (sameDay) return hm;
    if (date.getFullYear() === now.getFullYear()) return `${date.getMonth() + 1}月${date.getDate()}日 ${hm}`;
    return `${date.getFullYear()}年${date.getMonth() + 1}月${date.getDate()}日 ${hm}`;
  }

  function shortText(value, max) {
    const s = String(value == null ? '' : value);
    if (s.length <= max) return s;
    return `${s.slice(0, Math.max(1, max - 1))}…`;
  }

  function normalizeRelPath(path, fallback) {
    let p = String(path || '').replace(/\\/g, '/').replace(/^\/+/, '').replace(/\/{2,}/g, '/');
    if (!p) p = String(fallback || '');
    return p;
  }

  function basename(path) {
    const parts = String(path || '').split('/');
    return parts[parts.length - 1] || String(path || '');
  }

  function osLabel(os) {
    switch (String(os || '').toLowerCase()) {
      case 'linux': return 'Linux';
      case 'darwin': return 'macOS';
      case 'windows': return 'Windows';
      case 'freebsd': return 'FreeBSD';
      default: return os ? String(os) : '未知系统';
    }
  }

  function fileKind(name) {
    const base = basename(name);
    const idx = base.lastIndexOf('.');
    const ext = idx > 0 ? base.slice(idx + 1).toLowerCase() : '';
    if (!ext) return { kind: 'generic', label: 'FILE' };
    return {
      kind: KIND_BY_EXT.get(ext) || 'generic',
      label: ext.slice(0, 4).toUpperCase(),
    };
  }

  function fileBadgeHtml(name) {
    const info = fileKind(name);
    return `<div class="file-badge" data-kind="${info.kind}" aria-hidden="true">${escapeHtml(info.label)}</div>`;
  }

  function emptyHtml(icon, title, desc) {
    return `<div class="empty-state"><div class="empty-icon">${svgIcon(icon)}</div><strong>${escapeHtml(title)}</strong><p>${escapeHtml(desc)}</p></div>`;
  }

  function toast(message, type = 'info') {
    while (els.toasts.children.length >= 4) {
      els.toasts.firstElementChild.remove();
    }
    const iconName = type === 'success' ? 'check' : type === 'error' ? 'alert' : 'message';
    const node = document.createElement('div');
    node.className = `toast ${type}`;
    node.setAttribute('role', type === 'error' ? 'alert' : 'status');
    const icon = document.createElement('span');
    icon.className = 'toast-icon';
    icon.innerHTML = svgIcon(iconName);
    const text = document.createElement('span');
    text.textContent = message;
    node.append(icon, text);
    els.toasts.appendChild(node);
    window.setTimeout(() => {
      node.classList.add('leaving');
      window.setTimeout(() => node.remove(), 220);
    }, 3600);
  }

  async function copyText(text) {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
        return true;
      }
    } catch (_) {
      // fall back to execCommand below
    }
    try {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.top = '-2000px';
      ta.style.left = '-2000px';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.focus();
      ta.select();
      ta.setSelectionRange(0, ta.value.length);
      const ok = document.execCommand('copy');
      ta.remove();
      return ok;
    } catch (_) {
      return false;
    }
  }

  function selectedPeer() {
    if (!state.selectedPeerId) return null;
    return state.peers.find((p) => p.id === state.selectedPeerId) || null;
  }

  function ensureSelectedPeer() {
    const peer = selectedPeer();
    if (!peer) {
      toast('请先选择要发送到的设备', 'error');
      return null;
    }
    return peer;
  }

  function selectPeer(id) {
    if (!state.peers.some((p) => p.id === id)) return;
    if (state.selectedPeerId === id) return;
    state.selectionInitialized = true;
    state.selectedPeerId = id;
    persistSelectedPeer();
    state.peersKey = peersSignature();
    renderPeers();
    renderHeroTarget();
    renderQuickTarget();
  }

  function peersSignature() {
    return JSON.stringify(state.peers.map((p) => [p.id, p.name, p.os, p.ip, p.address, p.manual])) + '|' + (state.selectedPeerId || '');
  }

  function sortPeersLocal() {
    state.peers.sort((a, b) => {
      const an = String(a.name || '').toLowerCase();
      const bn = String(b.name || '').toLowerCase();
      if (an !== bn) return an.localeCompare(bn);
      return String(a.address || '').localeCompare(String(b.address || ''));
    });
  }

  // ---------- Server state ----------

  function connectServer() {
    fetch('/api/state', { cache: 'no-store' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        if (data && data.self) applyServerState(data);
      })
      .catch(() => {});

    if (typeof window.EventSource !== 'function') {
      setConnected(false);
      return;
    }
    const es = new EventSource('/api/events');
    es.addEventListener('state', (event) => {
      try {
        applyServerState(JSON.parse(event.data));
      } catch (err) {
        console.error('failed to parse state', err);
      }
    });
    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
  }

  function setConnected(connected) {
    els.connBanner.hidden = connected;
    els.selfChip.classList.toggle('is-offline', !connected);
  }

  function applyServerState(next) {
    if (!next || !next.self) return;
    const first = !state.serverLoaded;
    const nextInbox = Array.isArray(next.inbox) ? next.inbox : [];
    const nextMessages = Array.isArray(next.messages) ? next.messages : [];
    const nextPeers = Array.isArray(next.peers) ? next.peers : [];
    const nextActive = Array.isArray(next.activeIncoming) ? next.activeIncoming : [];
    const nextManual = Array.isArray(next.manualPeers) ? next.manualPeers : [];

    const newInbox = [];
    const newMessages = [];
    if (!first) {
      for (const rec of nextInbox) {
        if (!state.knownInboxIds.has(rec.id)) newInbox.push(rec);
      }
      for (const msg of nextMessages) {
        if (!state.knownMessageIds.has(msg.id)) newMessages.push(msg);
      }
      if (newInbox.length && state.inboxTab !== 'files') state.unseenInbox += newInbox.length;
      if (newMessages.length && state.inboxTab !== 'texts') state.unseenTexts += newMessages.length;
    }

    const prevSelfKey = state.selfKey;
    const prevPeersKey = state.peersKey;
    state.serverLoaded = true;
    state.self = next.self;
    state.peers = nextPeers;
    state.activeIncoming = nextActive;
    state.inbox = nextInbox;
    state.messages = nextMessages;
    state.manualPeers = nextManual;
    state.knownInboxIds = new Set(nextInbox.map((r) => r.id));
    state.knownMessageIds = new Set(nextMessages.map((m) => m.id));

    const peerIds = new Set(state.peers.map((p) => p.id));
    if (!state.selectionInitialized) {
      state.selectionInitialized = true;
      if (!state.selectedPeerId || !peerIds.has(state.selectedPeerId)) {
        state.selectedPeerId = state.peers.length ? state.peers[0].id : null;
      }
      persistSelectedPeer();
    } else if (state.selectedPeerId && !peerIds.has(state.selectedPeerId)) {
      state.selectedPeerId = state.peers.length ? state.peers[0].id : null;
      persistSelectedPeer();
    } else if (!state.selectedPeerId && state.peers.length) {
      state.selectedPeerId = state.peers[0].id;
      persistSelectedPeer();
    }

    const selfKey = JSON.stringify([state.self.name, state.self.inboxDisplay, state.self.version, state.self.addresses, state.self.urls, state.self.discoveryEnabled]);
    const peersKey = peersSignature();
    state.selfKey = selfKey;
    state.peersKey = peersKey;

    if (first || selfKey !== prevSelfKey) renderHeader();
    if (first || peersKey !== prevPeersKey) {
      renderPeers();
      renderHeroTarget();
      renderQuickTarget();
    }
    updateInboxTabs();
    renderInbox();
    if (!els.settingsModal.hidden) renderSettingsManualList();

    if (!first) {
      for (const rec of newInbox) {
        toast(`已收到「${shortText(rec.relPath || rec.name, 28)}」`, 'success');
      }
      for (const msg of newMessages) {
        toast(`收到来自「${msg.sender}」的文字`, 'info');
      }
      if (newInbox.length || newMessages.length) updateInboxTabs();
    }
  }

  function renderHeader() {
    const self = state.self;
    if (!self) return;
    els.selfName.textContent = self.name;
    const primaryAddress = (self.addresses && self.addresses[0]) || '';
    els.selfIp.textContent = primaryAddress;
    els.selfIp.style.display = primaryAddress ? '' : 'none';
    const url = self.urls && self.urls[0] ? self.urls[0] : '';
    els.selfChip.title = `本机「${self.name}」${url ? ' · ' + url : ''} · 点击打开设置`;
    els.footerInbox.textContent = self.inboxDisplay || self.inbox || '';
    els.footerInbox.title = self.inbox || '';
    els.footerVersion.textContent = `fileYi v${self.version}`;
    const discoveryOn = Boolean(self.discoveryEnabled);
    els.scanText.textContent = discoveryOn ? '发现中' : '手动模式';
    els.scanIndicator.classList.toggle('is-off', !discoveryOn);
  }

  function renderPeers() {
    els.peerCount.textContent = String(state.peers.length);
    if (!state.peers.length) {
      const discoveryOn = !state.self || state.self.discoveryEnabled;
      els.peerList.innerHTML = `
        <div class="peers-empty">
          <div class="radar${discoveryOn ? '' : ' radar-idle'}" aria-hidden="true">
            <span></span><span></span><span></span>
            <div class="radar-core">${svgIcon('monitor')}</div>
          </div>
          <strong>${discoveryOn ? '正在寻找附近设备' : '还没有添加设备'}</strong>
          <p>${discoveryOn ? '请在另一台电脑上也打开 fileYi，并确保连接同一个局域网。' : '自动发现已关闭，请在下方手动填写对方设备设置里的 IP 和端口。'}</p>
        </div>`;
      return;
    }

    els.peerList.innerHTML = state.peers.map((peer) => {
      const selected = peer.id === state.selectedPeerId;
      return `
        <div class="peer-card${selected ? ' selected' : ''}" role="button" tabindex="0" data-peer-id="${escapeHtml(peer.id)}" aria-pressed="${selected ? 'true' : 'false'}" title="${escapeHtml(peer.address || peer.ip || '')}">
          <span class="peer-avatar" aria-hidden="true">${svgIcon('monitor')}</span>
          <span class="peer-copy">
            <span class="peer-name">${escapeHtml(peer.name)}</span>
            <span class="peer-meta"><span class="mono">${escapeHtml(peer.ip || peer.address || '')}</span><i aria-hidden="true"></i><span>${escapeHtml(osLabel(peer.os))}</span></span>
          </span>
          <span class="peer-check" aria-hidden="true">${svgIcon('check')}</span>
          <span class="peer-drop-overlay" aria-hidden="true">${svgIcon('arrow-down')}松手发送到此设备</span>
        </div>`;
    }).join('');

    $$('.peer-card', els.peerList).forEach((card) => {
      const id = card.dataset.peerId;
      card.addEventListener('click', () => selectPeer(id));
      card.addEventListener('keydown', (event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          selectPeer(id);
        }
      });
      card.addEventListener('dragenter', (event) => {
        if (!isFileDrag(event)) return;
        event.preventDefault();
        event.stopPropagation();
        card.classList.add('is-dragover');
      });
      card.addEventListener('dragover', (event) => {
        if (!isFileDrag(event)) return;
        event.preventDefault();
        event.stopPropagation();
        try { event.dataTransfer.dropEffect = 'copy'; } catch (_) {}
        card.classList.add('is-dragover');
      });
      card.addEventListener('dragleave', (event) => {
        if (event.relatedTarget && card.contains(event.relatedTarget)) return;
        card.classList.remove('is-dragover');
      });
      card.addEventListener('drop', (event) => {
        if (!isFileDrag(event)) return;
        event.preventDefault();
        event.stopPropagation();
        card.classList.remove('is-dragover');
        handlePeerDrop(id, event.dataTransfer);
      });
    });
  }

  function renderHeroTarget() {
    const peer = selectedPeer();
    els.dropzone.classList.toggle('no-target', !peer);
    els.dropTargetName.textContent = peer ? peer.name : '未选择设备';
    if (!els.dropzone.classList.contains('is-dragover')) updateDropCopy(false);
  }

  function updateDropCopy(dragging) {
    const peer = selectedPeer();
    if (dragging) {
      if (peer) {
        els.dropTitle.textContent = '松手，立即发送';
        els.dropSubtitle.textContent = `文件将直接发送到「${peer.name}」`;
      } else {
        els.dropTitle.textContent = '还没有选择设备';
        els.dropSubtitle.textContent = '请把文件拖到左侧的设备卡片上，或先手动添加一台设备';
      }
      return;
    }
    els.dropTitle.textContent = '把文件拖到这里';
    if (peer) {
      els.dropSubtitle.textContent = '支持多文件与文件夹，松开鼠标即刻发送';
    } else {
      els.dropSubtitle.textContent = '先在左侧选择或手动添加一台设备，再拖入文件';
    }
  }

  function renderQuickTarget() {
    const peer = selectedPeer();
    els.quickTarget.textContent = peer ? peer.name : '未选择设备';
    els.quickText.placeholder = peer ? `粘贴文字或链接，发送到「${peer.name}」…` : '先在左侧选择一台设备…';
    updateQuickButton();
  }

  function updateQuickButton() {
    els.quickSendBtn.disabled = state.quickSending || !selectedPeer();
    const label = els.quickSendBtn.querySelector('span');
    if (label) label.textContent = state.quickSending ? '发送中…' : '发送文字';
  }

  // ---------- Inbox ----------

  function updateInboxTabs() {
    const filesCount = state.inbox.length + state.activeIncoming.length;
    const textsCount = state.messages.length;
    els.filesBadge.textContent = filesCount > 99 ? '99+' : String(filesCount);
    els.textsBadge.textContent = textsCount > 99 ? '99+' : String(textsCount);
    const isFiles = state.inboxTab === 'files';
    els.tabFiles.classList.toggle('active', isFiles);
    els.tabTexts.classList.toggle('active', !isFiles);
    els.tabFiles.setAttribute('aria-selected', isFiles ? 'true' : 'false');
    els.tabTexts.setAttribute('aria-selected', isFiles ? 'false' : 'true');
    els.tabFiles.classList.toggle('has-new', !isFiles && state.unseenInbox > 0);
    els.tabTexts.classList.toggle('has-new', isFiles && state.unseenTexts > 0);
    const clearable = isFiles ? state.inbox.length : state.messages.length;
    els.clearInboxBtn.hidden = clearable === 0;
    els.clearInboxBtn.title = isFiles ? '清除所有收到的文件记录（不删除文件）' : '清除所有文字记录';
  }

  function switchInboxTab(tab) {
    if (tab !== 'files' && tab !== 'texts') return;
    state.inboxTab = tab;
    if (tab === 'files') state.unseenInbox = 0;
    else state.unseenTexts = 0;
    updateInboxTabs();
    renderInbox();
  }

  function renderInbox() {
    if (state.inboxTab === 'texts') {
      if (!state.messages.length) {
        els.inboxBody.innerHTML = emptyHtml('message', '还没有收到文字', '其他设备从“文字速传”发来的文字或链接会显示在这里。');
        return;
      }
      els.inboxBody.innerHTML = `<div class="message-list">${state.messages.map(messageHtml).join('')}</div>`;
      return;
    }

    const blocks = [];
    if (state.activeIncoming.length) {
      blocks.push(state.activeIncoming.map(activeIncomingHtml).join(''));
    }
    if (state.inbox.length) {
      blocks.push(`<div class="inbox-list">${state.inbox.map(inboxItemHtml).join('')}</div>`);
    }
    if (!blocks.length) {
      els.inboxBody.innerHTML = emptyHtml('inbox', '还没有收到文件', '其他设备发送给你的文件会自动保存在接收文件夹里。');
      return;
    }
    els.inboxBody.innerHTML = blocks.join('');
  }

  function displayPath(relPath, name) {
    return relPath || name || '';
  }

  function activeIncomingHtml(act) {
    const size = Number(act.size) || 0;
    const received = Math.min(size, Number(act.received) || 0);
    const fraction = size > 0 ? Math.min(1, received / size) : 0;
    const pct = size > 0 ? Math.floor(fraction * 100) : 0;
    const speed = Number(act.speed) > 0 ? ` · ${formatSpeed(act.speed)}` : '';
    const display = displayPath(act.relPath, act.name);
    return `
      <div class="inbox-item incoming-item" data-incoming-id="${escapeHtml(act.id)}">
        ${fileBadgeHtml(act.name)}
        <div class="inbox-main">
          <div class="incoming-top">
            <span class="inbox-name" title="${escapeHtml(display)}">${escapeHtml(display)}</span>
            <span class="incoming-pct">${pct}%</span>
          </div>
          <div class="inbox-meta">来自 <span class="sender">${escapeHtml(act.sender)}</span> · 正在接收${speed}</div>
          <div class="progress"><span class="progress-bar" style="transform:scaleX(${fraction})"></span></div>
        </div>
      </div>`;
  }

  function inboxItemHtml(rec) {
    const display = displayPath(rec.relPath, rec.name);
    const title = rec.savedPath ? `保存在：${rec.savedPath}` : display;
    return `
      <div class="inbox-item" title="${escapeHtml(title)}">
        ${fileBadgeHtml(rec.name)}
        <div class="inbox-main">
          <div class="inbox-name" title="${escapeHtml(display)}">${escapeHtml(display)}</div>
          <div class="inbox-meta">来自 <span class="sender">${escapeHtml(rec.sender)}</span> · ${escapeHtml(formatBytes(rec.size))} · ${escapeHtml(formatTime(rec.receivedAt))}</div>
        </div>
        <div class="inbox-actions">
          <a class="icon-btn icon-btn-sm" href="/api/inbox/${encodeURIComponent(rec.id)}" download="${escapeHtml(rec.name)}" title="下载文件" aria-label="下载 ${escapeHtml(rec.name)}">${svgIcon('download')}</a>
          <button type="button" class="icon-btn icon-btn-sm danger-btn" data-remove-inbox="${escapeHtml(rec.id)}" title="移除记录（不删除文件）" aria-label="移除 ${escapeHtml(rec.name)} 的记录">${svgIcon('x')}</button>
        </div>
      </div>`;
  }

  function messageHtml(msg) {
    return `
      <article class="message-item" data-message-id="${escapeHtml(msg.id)}">
        <p class="message-text">${escapeHtml(msg.text)}</p>
        <div class="message-foot">
          <span>来自 <span class="sender">${escapeHtml(msg.sender)}</span> · ${escapeHtml(formatTime(msg.receivedAt))}</span>
          <div class="message-actions">
            <button type="button" class="copy-btn" data-copy-id="${escapeHtml(msg.id)}">${svgIcon('copy')}复制</button>
            <button type="button" class="row-btn danger" data-remove-message="${escapeHtml(msg.id)}" title="移除记录" aria-label="移除该文字记录">${svgIcon('x')}</button>
          </div>
        </div>
      </article>`;
  }

  async function removeInboxRecord(id) {
    if (!id) return;
    try {
      const res = await fetch('/api/inbox/remove', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id }),
      });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        toast(data.error || '移除记录失败', 'error');
        return;
      }
      state.inbox = state.inbox.filter((rec) => rec.id !== id);
      state.knownInboxIds.delete(id);
      renderInbox();
      updateInboxTabs();
      toast('已移除接收记录', 'success');
    } catch (_) {
      toast('无法连接到本机服务，请稍后重试', 'error');
    }
  }

  async function removeMessage(id) {
    if (!id) return;
    try {
      const res = await fetch('/api/messages/remove', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id }),
      });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        toast(data.error || '移除记录失败', 'error');
        return;
      }
      state.messages = state.messages.filter((msg) => msg.id !== id);
      state.knownMessageIds.delete(id);
      renderInbox();
      updateInboxTabs();
      toast('已移除文字记录', 'success');
    } catch (_) {
      toast('无法连接到本机服务，请稍后重试', 'error');
    }
  }

  async function clearInboxRecords(tab) {
    const isFiles = tab === 'files';
    const count = isFiles ? state.inbox.length : state.messages.length;
    if (!count) return;
    const prompt = isFiles
      ? `确定清除全部 ${count} 条收到的文件记录吗？文件本身不会被删除。`
      : `确定清除全部 ${count} 条文字记录吗？`;
    if (!window.confirm(prompt)) return;
    try {
      const res = await fetch(isFiles ? '/api/inbox/clear' : '/api/messages/clear', { method: 'POST' });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        toast(data.error || '清除记录失败', 'error');
        return;
      }
      if (isFiles) {
        state.inbox = [];
        state.knownInboxIds.clear();
        state.unseenInbox = 0;
      } else {
        state.messages = [];
        state.knownMessageIds.clear();
        state.unseenTexts = 0;
      }
      renderInbox();
      updateInboxTabs();
      toast(isFiles ? '已清除收到的文件记录' : '已清除文字记录', 'success');
    } catch (_) {
      toast('无法连接到本机服务，请稍后重试', 'error');
    }
  }

  // ---------- Transfers ----------

  function enqueueFiles(items, targetId) {
    const peer = state.peers.find((p) => p.id === targetId);
    if (!peer) {
      toast('目标设备已离线，请重新选择设备', 'error');
      return;
    }
    const valid = Array.from(items || []).filter((it) => it && it.file);
    if (!valid.length) {
      toast('没有发现可发送的文件（空文件夹会被忽略）', 'info');
      return;
    }

    const batch = {
      id: ++state.batchSeq,
      total: valid.length,
      settled: 0,
      ok: 0,
      failed: 0,
      targetId: peer.id,
      targetName: peer.name,
      singleName: valid.length === 1 ? (valid[0].path || valid[0].file.name) : '',
    };
    state.batches.set(batch.id, batch);

    const created = valid.map((item) => {
      const file = item.file;
      return {
        id: newId(),
        seq: ++state.transferSeq,
        batchId: batch.id,
        file,
        path: normalizeRelPath(item.path || file.name, file.name),
        name: file.name || basename(item.path || ''),
        size: Number(file.size) || 0,
        targetId: peer.id,
        targetName: peer.name,
        status: 'queued',
        loaded: 0,
        progress: 0,
        speed: 0,
        error: '',
        startedAt: 0,
        elapsed: 0,
        _xhr: null,
        _speed: 0,
        _sampleAt: 0,
        _sampleBytes: 0,
        _lastRowUpdate: 0,
        _batchSettled: false,
      };
    });
    for (let i = created.length - 1; i >= 0; i -= 1) {
      state.transfers.unshift(created[i]);
    }
    trimFinishedTransfers();
    renderTransfers();
    pumpQueue();
  }

  function trimFinishedTransfers() {
    let finishedSlots = MAX_FINISHED_KEEP;
    state.transfers = state.transfers.filter((t) => {
      if (t.status === 'queued' || t.status === 'uploading') return true;
      if (finishedSlots > 0) {
        finishedSlots -= 1;
        return true;
      }
      return false;
    });
  }

  function pumpQueue() {
    const activeCount = state.transfers.filter((t) => t.status === 'uploading').length;
    let slots = MAX_CONCURRENT - activeCount;
    if (slots <= 0) return;
    const queued = state.transfers
      .filter((t) => t.status === 'queued')
      .sort((a, b) => a.seq - b.seq);
    for (const transfer of queued) {
      if (slots <= 0) break;
      startTransfer(transfer);
      slots -= 1;
    }
  }

  function startTransfer(transfer) {
    const peer = state.peers.find((p) => p.id === transfer.targetId);
    if (!peer) {
      transfer.status = 'error';
      transfer.error = '目标设备已离线';
      settleBatch(transfer, 'error');
      renderTransfers();
      pumpQueue();
      return;
    }

    transfer.status = 'uploading';
    transfer.targetName = peer.name;
    transfer.loaded = 0;
    transfer.progress = 0;
    transfer.speed = 0;
    transfer.error = '';
    transfer.startedAt = performance.now();
    transfer.elapsed = 0;
    transfer._speed = 0;
    transfer._sampleAt = transfer.startedAt;
    transfer._sampleBytes = 0;
    transfer._lastRowUpdate = 0;

    const xhr = new XMLHttpRequest();
    transfer._xhr = xhr;
    xhr.open('POST', `/api/send?to=${encodeURIComponent(transfer.targetId)}`, true);
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.setRequestHeader('X-Fileyi-Path', encodeURIComponent(transfer.path));
    xhr.setRequestHeader('X-Fileyi-Size', String(transfer.size));

    xhr.upload.onprogress = (event) => {
      if (transfer._xhr !== xhr) return;
      const total = transfer.size;
      if (event.lengthComputable) {
        transfer.loaded = Math.max(0, Math.min(total, event.loaded));
      } else {
        transfer.loaded = total;
      }
      const now = performance.now();
      const dt = (now - transfer._sampleAt) / 1000;
      if (dt >= 0.25) {
        const instant = Math.max(0, (transfer.loaded - transfer._sampleBytes) / dt);
        transfer._speed = transfer._speed > 0 ? transfer._speed * 0.55 + instant * 0.45 : instant;
        transfer._sampleAt = now;
        transfer._sampleBytes = transfer.loaded;
        transfer.speed = transfer._speed;
      }
      transfer.progress = total > 0 ? Math.min(1, transfer.loaded / total) : 0;
      if (transfer.loaded >= total) transfer.progress = 1;
      if (now - transfer._lastRowUpdate >= 80) {
        transfer._lastRowUpdate = now;
        updateTransferRow(transfer);
      }
    };

    xhr.onload = () => {
      if (transfer._xhr !== xhr) return;
      transfer._xhr = null;
      let data = {};
      try { data = JSON.parse(xhr.responseText || '{}'); } catch (_) {}
      if (xhr.status >= 200 && xhr.status < 300) {
        transfer.status = 'done';
        transfer.loaded = transfer.size;
        transfer.progress = 1;
        transfer.speed = 0;
        transfer.elapsed = (performance.now() - transfer.startedAt) / 1000;
        transfer.error = '';
        settleBatch(transfer, 'done');
      } else {
        transfer.status = 'error';
        transfer.speed = 0;
        transfer.error = data.error || `发送失败（HTTP ${xhr.status}）`;
        settleBatch(transfer, 'error');
      }
      renderTransfers();
      pumpQueue();
    };

    xhr.onerror = () => {
      if (transfer._xhr !== xhr) return;
      transfer._xhr = null;
      transfer.status = 'error';
      transfer.speed = 0;
      transfer.error = '无法连接到本机服务或网络中断';
      settleBatch(transfer, 'error');
      renderTransfers();
      pumpQueue();
    };

    xhr.onabort = () => {
      if (transfer._xhr !== xhr) return;
      transfer._xhr = null;
      transfer.status = 'canceled';
      transfer.speed = 0;
      transfer.elapsed = (performance.now() - transfer.startedAt) / 1000;
      settleBatch(transfer, 'canceled');
      renderTransfers();
      pumpQueue();
    };

    renderTransfers();
    try {
      xhr.send(transfer.file);
    } catch (_) {
      if (transfer._xhr === xhr) {
        transfer._xhr = null;
        transfer.status = 'error';
        transfer.speed = 0;
        transfer.error = '无法读取文件';
        settleBatch(transfer, 'error');
        renderTransfers();
        pumpQueue();
      }
    }
  }

  function settleBatch(transfer, status) {
    if (transfer._batchSettled) return;
    transfer._batchSettled = true;
    const batch = state.batches.get(transfer.batchId);
    if (!batch) return;
    batch.settled += 1;
    if (status === 'done') batch.ok += 1;
    else if (status === 'error') batch.failed += 1;
    if (batch.settled < batch.total) return;
    state.batches.delete(batch.id);
    if (batch.failed > 0) {
      toast(`${batch.failed} 个文件发送失败，可在队列中重试`, 'error');
    } else if (batch.ok > 0) {
      if (batch.total === 1) {
        toast(`「${shortText(batch.singleName, 26)}」已送达「${batch.targetName}」`, 'success');
      } else {
        toast(`${batch.ok} 个文件已送达「${batch.targetName}」`, 'success');
      }
    }
  }

  function transferProgress(transfer) {
    if (transfer.status === 'done') return 1;
    const size = transfer.size;
    if (!size) return transfer.status === 'uploading' ? 0 : 0;
    return Math.max(0, Math.min(1, transfer.loaded / size));
  }

  function transferStatusLabel(transfer) {
    switch (transfer.status) {
      case 'queued': return '等待中';
      case 'uploading':
        return transfer.size > 0 && transfer.loaded >= transfer.size ? '正在写入…' : '传输中';
      case 'done': return '已送达';
      case 'error': return '发送失败';
      case 'canceled': return '已取消';
      default: return '';
    }
  }

  function transferStatsText(transfer) {
    switch (transfer.status) {
      case 'queued':
        return `${formatBytes(transfer.size)} · 等待发送`;
      case 'uploading': {
        if (transfer.size > 0 && transfer.loaded >= transfer.size) {
          return `${formatBytes(transfer.size)} · 正在写入对方磁盘`;
        }
        const parts = [`${formatBytes(transfer.loaded)} / ${formatBytes(transfer.size)}`, formatSpeed(transfer.speed)];
        if (transfer.speed > 0) {
          parts.push(`剩 ${formatEta((transfer.size - transfer.loaded) / transfer.speed)}`);
        }
        return parts.join(' · ');
      }
      case 'done':
        return `${formatBytes(transfer.size)} · 用时 ${formatDuration(transfer.elapsed)}`;
      case 'error':
        return transfer.error || '发送失败';
      case 'canceled':
        return `${formatBytes(transfer.size)} · 已取消`;
      default:
        return '';
    }
  }

  function transferRowHtml(transfer) {
    const display = transfer.path || transfer.name;
    const actions = [];
    if (transfer.status === 'queued' || transfer.status === 'uploading') {
      actions.push(`<button type="button" class="row-btn danger" data-action="cancel" data-id="${escapeHtml(transfer.id)}" title="取消发送" aria-label="取消发送">${svgIcon('x')}</button>`);
    }
    if (transfer.status === 'error') {
      actions.push(`<button type="button" class="row-btn" data-action="retry" data-id="${escapeHtml(transfer.id)}" title="重试" aria-label="重试">${svgIcon('refresh')}</button>`);
    }
    if (transfer.status === 'done' || transfer.status === 'error' || transfer.status === 'canceled') {
      actions.push(`<button type="button" class="row-btn" data-action="remove" data-id="${escapeHtml(transfer.id)}" title="移除记录" aria-label="移除记录">${svgIcon('x')}</button>`);
    }
    const stats = transferStatsText(transfer);
    const progress = transferProgress(transfer);
    return `
      <div class="transfer-item" data-id="${escapeHtml(transfer.id)}" data-status="${transfer.status}">
        ${fileBadgeHtml(transfer.name)}
        <div class="transfer-main">
          <div class="transfer-top">
            <span class="transfer-name" title="${escapeHtml(display)}">${escapeHtml(display)}</span>
            <span class="t-state">${escapeHtml(transferStatusLabel(transfer))}</span>
          </div>
          <div class="transfer-sub">
            <span class="t-target" title="发送到「${escapeHtml(transfer.targetName)}」">${svgIcon('monitor')}${escapeHtml(transfer.targetName)}</span>
            <span class="t-stats" title="${escapeHtml(stats)}">${escapeHtml(stats)}</span>
          </div>
          <div class="progress"><span class="progress-bar" style="transform:scaleX(${progress})"></span></div>
        </div>
        <div class="transfer-actions">${actions.join('')}</div>
      </div>`;
  }

  function updateTransferHeader() {
    const active = state.transfers.filter((t) => t.status === 'queued' || t.status === 'uploading').length;
    const done = state.transfers.filter((t) => t.status === 'done').length;
    const finished = state.transfers.filter((t) => t.status === 'done' || t.status === 'error' || t.status === 'canceled').length;
    if (active > 0) els.transferCount.textContent = `${active} 个进行中`;
    else if (done > 0) els.transferCount.textContent = `已完成 ${done}`;
    else if (state.transfers.length > 0) els.transferCount.textContent = `共 ${state.transfers.length} 条`;
    else els.transferCount.textContent = '空闲';
    els.clearTransfersBtn.hidden = finished === 0;
  }

  function renderTransfers() {
    updateTransferHeader();
    if (!state.transfers.length) {
      els.transferList.innerHTML = emptyHtml('upload', '队列是空的', '拖入文件或点击“选择文件”，发送进度会显示在这里。');
      return;
    }
    els.transferList.innerHTML = state.transfers.map(transferRowHtml).join('');
  }

  function updateTransferRow(transfer) {
    const row = els.transferList.querySelector(`.transfer-item[data-id="${transfer.id}"]`);
    if (!row) return;
    row.dataset.status = transfer.status;
    const bar = row.querySelector('.progress-bar');
    if (bar) bar.style.transform = `scaleX(${transferProgress(transfer)})`;
    const stateEl = row.querySelector('.t-state');
    if (stateEl) stateEl.textContent = transferStatusLabel(transfer);
    const statsEl = row.querySelector('.t-stats');
    if (statsEl) {
      const stats = transferStatsText(transfer);
      statsEl.textContent = stats;
      statsEl.title = stats;
    }
  }

  function cancelTransfer(transfer) {
    if (transfer.status === 'queued') {
      transfer.status = 'canceled';
      settleBatch(transfer, 'canceled');
      renderTransfers();
      return;
    }
    if (transfer.status === 'uploading' && transfer._xhr) {
      const xhr = transfer._xhr;
      try {
        xhr.abort();
      } catch (_) {
        if (transfer._xhr === xhr) {
          transfer._xhr = null;
          transfer.status = 'canceled';
          settleBatch(transfer, 'canceled');
          renderTransfers();
          pumpQueue();
        }
      }
    }
  }

  function retryTransfer(transfer) {
    if (transfer.status !== 'error') return;
    const peer = state.peers.find((p) => p.id === transfer.targetId);
    if (!peer) {
      toast('原目标设备已离线，请重新拖入文件并选择其他设备', 'error');
      return;
    }
    transfer.status = 'queued';
    transfer.error = '';
    transfer.loaded = 0;
    transfer.progress = 0;
    transfer.speed = 0;
    transfer.elapsed = 0;
    transfer.targetName = peer.name;
    transfer._speed = 0;
    transfer._sampleAt = 0;
    transfer._sampleBytes = 0;
    transfer._lastRowUpdate = 0;
    transfer._batchSettled = true;
    transfer.seq = ++state.transferSeq;
    renderTransfers();
    pumpQueue();
  }

  function removeTransfer(transfer) {
    if (transfer.status === 'queued' || transfer.status === 'uploading') return;
    state.transfers = state.transfers.filter((t) => t.id !== transfer.id);
    renderTransfers();
  }

  // ---------- Drag & drop ----------

  function isFileDrag(event) {
    const dt = event.dataTransfer;
    if (!dt) return false;
    const types = Array.from(dt.types || []);
    return types.includes('Files');
  }

  async function walkEntry(entry, parent, out) {
    if (entry.isFile) {
      const file = await new Promise((resolve, reject) => entry.file(resolve, reject));
      const path = parent ? `${parent}/${entry.name}` : entry.name;
      out.push({ file, path });
      return;
    }
    if (entry.isDirectory) {
      const dirPath = parent ? `${parent}/${entry.name}` : entry.name;
      const reader = entry.createReader();
      while (true) {
        const batch = await new Promise((resolve, reject) => reader.readEntries(resolve, reject));
        if (!batch || !batch.length) break;
        for (const child of batch) {
          await walkEntry(child, dirPath, out);
        }
      }
    }
  }

  async function collectDroppedFiles(dataTransfer) {
    const items = dataTransfer.items ? Array.from(dataTransfer.items) : [];
    const entries = [];
    for (const item of items) {
      if (item.kind !== 'file') continue;
      let entry = null;
      if (typeof item.webkitGetAsEntry === 'function') {
        try { entry = item.webkitGetAsEntry(); } catch (_) { entry = null; }
      }
      let fallbackFile = null;
      if (!entry && typeof item.getAsFile === 'function') {
        try { fallbackFile = item.getAsFile(); } catch (_) { fallbackFile = null; }
      }
      entries.push({ entry, fallbackFile });
    }

    const out = [];
    if (entries.some((item) => item.entry)) {
      for (const item of entries) {
        if (item.entry) await walkEntry(item.entry, '', out);
        else if (item.fallbackFile) out.push({ file: item.fallbackFile, path: item.fallbackFile.name });
      }
      return out;
    }
    const files = dataTransfer.files ? Array.from(dataTransfer.files) : [];
    for (const file of files) {
      out.push({ file, path: normalizeRelPath(file.webkitRelativePath || file.name, file.name) });
    }
    return out;
  }

  function clearDropzoneDrag() {
    els.dropzone.classList.remove('is-dragover');
    updateDropCopy(false);
  }

  function clearAllDragVisuals() {
    clearDropzoneDrag();
    $$('.peer-card.is-dragover').forEach((card) => card.classList.remove('is-dragover'));
  }

  async function handlePeerDrop(peerId, dataTransfer) {
    const collectPromise = collectDroppedFiles(dataTransfer);
    const peer = state.peers.find((p) => p.id === peerId);
    if (!peer) {
      toast('设备已离线，无法发送', 'error');
      return;
    }
    selectPeer(peerId);
    try {
      const items = await collectPromise;
      enqueueFiles(items, peerId);
    } catch (_) {
      toast('读取拖入的文件失败，请尝试点击“选择文件”', 'error');
    }
  }

  async function handleDropzoneDrop(dataTransfer) {
    const peer = selectedPeer();
    if (!peer) {
      toast('请先把文件拖到左侧的设备卡片上，或先选择一台设备', 'error');
      return;
    }
    const collectPromise = collectDroppedFiles(dataTransfer);
    try {
      const items = await collectPromise;
      enqueueFiles(items, peer.id);
    } catch (_) {
      toast('读取拖入的文件失败，请尝试点击“选择文件”', 'error');
    }
  }

  function bindDropTargets() {
    els.dropzone.addEventListener('dragenter', (event) => {
      if (!isFileDrag(event)) return;
      event.preventDefault();
      event.stopPropagation();
      els.dropzone.classList.add('is-dragover');
      updateDropCopy(true);
    });
    els.dropzone.addEventListener('dragover', (event) => {
      if (!isFileDrag(event)) return;
      event.preventDefault();
      event.stopPropagation();
      try { event.dataTransfer.dropEffect = 'copy'; } catch (_) {}
      els.dropzone.classList.add('is-dragover');
      updateDropCopy(true);
    });
    els.dropzone.addEventListener('dragleave', (event) => {
      if (event.relatedTarget && els.dropzone.contains(event.relatedTarget)) return;
      clearDropzoneDrag();
    });
    els.dropzone.addEventListener('drop', (event) => {
      if (!isFileDrag(event)) return;
      event.preventDefault();
      event.stopPropagation();
      clearDropzoneDrag();
      handleDropzoneDrop(event.dataTransfer);
    });

    window.addEventListener('dragover', (event) => {
      if (isFileDrag(event)) event.preventDefault();
    });
    window.addEventListener('drop', (event) => {
      if (!isFileDrag(event)) return;
      event.preventDefault();
      clearAllDragVisuals();
      toast('把文件拖到发送区域或左侧设备卡片上即可发送', 'info');
    });
    window.addEventListener('dragend', clearAllDragVisuals);
    window.addEventListener('blur', clearAllDragVisuals);
  }

  // ---------- Actions ----------

  function bindEvents() {
    bindDropTargets();

    els.selfChip.addEventListener('click', () => openSettings(els.selfChip));
    els.openSettingsBtn.addEventListener('click', () => openSettings(els.openSettingsBtn));

    els.manualToggle.addEventListener('click', () => {
      const show = els.manualForm.hidden;
      els.manualForm.hidden = !show;
      els.manualToggle.setAttribute('aria-expanded', show ? 'true' : 'false');
      els.manualToggle.classList.toggle('is-open', show);
      els.manualError.hidden = true;
      els.manualAddress.removeAttribute('aria-invalid');
      if (show) els.manualAddress.focus();
    });

    els.manualAddress.addEventListener('input', () => {
      els.manualError.hidden = true;
      els.manualAddress.removeAttribute('aria-invalid');
    });

    els.manualForm.addEventListener('submit', async (event) => {
      event.preventDefault();
      if (els.manualSubmit.disabled) return;
      const address = els.manualAddress.value.trim();
      if (!address) {
        showManualError('请输入设备 IP 或 IP:端口');
        return;
      }
      setManualBusy(true);
      try {
        const res = await fetch('/api/peers', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ address }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          showManualError(data.error || '连接失败，请检查地址');
          return;
        }
        if (data.peer) {
          const idx = state.peers.findIndex((p) => p.id === data.peer.id);
          if (idx >= 0) state.peers[idx] = data.peer;
          else state.peers.push(data.peer);
          sortPeersLocal();
          state.selectionInitialized = true;
          state.selectedPeerId = data.peer.id;
          persistSelectedPeer();
          renderPeers();
          renderHeroTarget();
          renderQuickTarget();
        }
        els.manualAddress.value = '';
        els.manualForm.hidden = true;
        els.manualToggle.setAttribute('aria-expanded', 'false');
        els.manualToggle.classList.remove('is-open');
        els.manualError.hidden = true;
        toast(`已连接「${data.peer ? data.peer.name : address}」`, 'success');
      } catch (_) {
        showManualError('无法连接到本机服务，请稍后重试');
      } finally {
        setManualBusy(false);
      }
    });

    els.pickFilesBtn.addEventListener('click', () => {
      if (!ensureSelectedPeer()) return;
      els.fileInput.click();
    });
    els.pickFolderBtn.addEventListener('click', () => {
      if (!ensureSelectedPeer()) return;
      els.folderInput.click();
    });

    els.fileInput.addEventListener('change', () => {
      const files = Array.from(els.fileInput.files || []);
      els.fileInput.value = '';
      if (!files.length) return;
      const peer = ensureSelectedPeer();
      if (!peer) return;
      enqueueFiles(files.map((file) => ({ file, path: file.name })), peer.id);
    });

    els.folderInput.addEventListener('change', () => {
      const files = Array.from(els.folderInput.files || []);
      els.folderInput.value = '';
      if (!files.length) {
        toast('文件夹是空的，没有可发送的文件', 'info');
        return;
      }
      const peer = ensureSelectedPeer();
      if (!peer) return;
      enqueueFiles(files.map((file) => ({
        file,
        path: normalizeRelPath(file.webkitRelativePath || file.name, file.name),
      })), peer.id);
    });

    els.transferList.addEventListener('click', (event) => {
      const btn = event.target.closest('button[data-action]');
      if (!btn) return;
      const transfer = state.transfers.find((t) => t.id === btn.dataset.id);
      if (!transfer) return;
      if (btn.dataset.action === 'cancel') cancelTransfer(transfer);
      else if (btn.dataset.action === 'retry') retryTransfer(transfer);
      else if (btn.dataset.action === 'remove') removeTransfer(transfer);
    });

    els.clearTransfersBtn.addEventListener('click', () => {
      state.transfers = state.transfers.filter((t) => t.status === 'queued' || t.status === 'uploading');
      renderTransfers();
    });

    els.tabFiles.addEventListener('click', () => switchInboxTab('files'));
    els.tabTexts.addEventListener('click', () => switchInboxTab('texts'));
    els.clearInboxBtn.addEventListener('click', () => clearInboxRecords(state.inboxTab));

    els.inboxBody.addEventListener('click', async (event) => {
      const removeInboxBtn = event.target.closest('[data-remove-inbox]');
      if (removeInboxBtn) {
        removeInboxBtn.disabled = true;
        await removeInboxRecord(removeInboxBtn.dataset.removeInbox);
        return;
      }
      const removeMsgBtn = event.target.closest('[data-remove-message]');
      if (removeMsgBtn) {
        removeMsgBtn.disabled = true;
        await removeMessage(removeMsgBtn.dataset.removeMessage);
        return;
      }
      const btn = event.target.closest('[data-copy-id]');
      if (!btn) return;
      const msg = state.messages.find((m) => m.id === btn.dataset.copyId);
      if (!msg) return;
      const ok = await copyText(msg.text);
      if (ok) toast('已复制文字', 'success');
      else toast('复制失败，请手动选择文字复制', 'error');
    });

    els.openInboxBtn.addEventListener('click', async () => {
      try {
        const res = await fetch('/api/open-inbox', { method: 'POST' });
        if (!res.ok) {
          const data = await res.json().catch(() => ({}));
          toast(data.error || '无法打开接收文件夹', 'error');
        }
      } catch (_) {
        toast('无法连接到本机服务，请稍后重试', 'error');
      }
    });

    els.quickText.addEventListener('input', updateQuickButton);
    els.quickText.addEventListener('keydown', (event) => {
      if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
        event.preventDefault();
        sendQuickText();
      }
    });
    els.quickSendBtn.addEventListener('click', sendQuickText);

    els.settingsClose.addEventListener('click', closeSettings);
    els.settingsCancel.addEventListener('click', closeSettings);
    els.settingsModal.addEventListener('click', (event) => {
      if (event.target === els.settingsModal) closeSettings();
    });
    els.settingsName.addEventListener('input', () => {
      els.settingsError.hidden = true;
    });
    els.settingsInbox.addEventListener('input', () => {
      els.settingsError.hidden = true;
    });
    els.settingsForm.addEventListener('submit', submitSettings);
    els.settingsUrls.addEventListener('click', async (event) => {
      const btn = event.target.closest('[data-copy-url]');
      if (!btn) return;
      const ok = await copyText(btn.dataset.copyUrl);
      if (ok) toast('已复制地址', 'success');
      else toast('复制失败，请手动选择地址复制', 'error');
    });
    els.settingsManualList.addEventListener('click', async (event) => {
      const btn = event.target.closest('[data-remove-addr]');
      if (!btn) return;
      const address = btn.dataset.removeAddr;
      btn.disabled = true;
      try {
        const res = await fetch('/api/peers/remove', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ address }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          toast(data.error || '移除失败', 'error');
          btn.disabled = false;
          return;
        }
        state.manualPeers = state.manualPeers.filter((addr) => addr !== address);
        renderSettingsManualList();
        toast('已移除手动设备', 'success');
      } catch (_) {
        toast('无法连接到本机服务，请稍后重试', 'error');
        btn.disabled = false;
      }
    });

    document.addEventListener('keydown', (event) => {
      if (event.key === 'Escape') {
        if (!els.settingsModal.hidden) {
          closeSettings();
          return;
        }
        if (!els.manualForm.hidden) {
          els.manualForm.hidden = true;
          els.manualToggle.setAttribute('aria-expanded', 'false');
          els.manualToggle.classList.remove('is-open');
          els.manualToggle.focus();
        }
      }
      if (event.key === 'Tab' && !els.settingsModal.hidden) {
        trapSettingsFocus(event);
      }
    });
  }

  function showManualError(message) {
    els.manualError.textContent = message;
    els.manualError.hidden = false;
    els.manualAddress.setAttribute('aria-invalid', 'true');
    els.manualAddress.focus();
  }

  function setManualBusy(busy) {
    els.manualSubmit.disabled = busy;
    els.manualSubmit.textContent = busy ? '连接中…' : '连接';
  }

  async function sendQuickText() {
    const peer = selectedPeer();
    if (!peer) {
      toast('请先选择要发送到的设备', 'error');
      return;
    }
    const text = els.quickText.value.trim();
    if (!text) {
      toast('请输入要发送的文字', 'info');
      els.quickText.focus();
      return;
    }
    if (state.quickSending) return;
    state.quickSending = true;
    updateQuickButton();
    try {
      const res = await fetch('/api/text', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ to: peer.id, text }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        toast(data.error || '文字发送失败', 'error');
        return;
      }
      els.quickText.value = '';
      toast(`文字已送达「${peer.name}」`, 'success');
    } catch (_) {
      toast('无法连接到本机服务，请稍后重试', 'error');
    } finally {
      state.quickSending = false;
      updateQuickButton();
    }
  }

  // ---------- Settings ----------

  let settingsOpener = null;

  function openSettings(opener) {
    if (!state.self) return;
    settingsOpener = opener || document.activeElement;
    els.settingsName.value = state.self.name;
    els.settingsInbox.value = state.self.inbox;
    els.settingsError.hidden = true;
    renderSettingsUrls();
    renderSettingsManualList();
    els.toasts.replaceChildren();
    els.settingsModal.hidden = false;
    document.body.classList.add('modal-open');
    els.settingsName.focus();
    els.settingsName.select();
  }

  function closeSettings() {
    els.settingsModal.hidden = true;
    document.body.classList.remove('modal-open');
    if (settingsOpener && typeof settingsOpener.focus === 'function') {
      settingsOpener.focus();
    }
    settingsOpener = null;
  }

  function renderSettingsUrls() {
    const urls = (state.self && state.self.urls) || [];
    if (!urls.length) {
      els.settingsUrls.innerHTML = '<div class="url-empty">暂无可用地址</div>';
      return;
    }
    els.settingsUrls.innerHTML = urls.map((url) => `
      <div class="url-row">
        <code>${escapeHtml(url)}</code>
        <button type="button" class="icon-btn icon-btn-sm" data-copy-url="${escapeHtml(url)}" title="复制地址" aria-label="复制 ${escapeHtml(url)}">${svgIcon('copy')}</button>
      </div>`).join('');
  }

  function renderSettingsManualList() {
    const list = state.manualPeers || [];
    if (!list.length) {
      els.manualListField.hidden = true;
      els.settingsManualList.innerHTML = '';
      return;
    }
    els.manualListField.hidden = false;
    els.settingsManualList.innerHTML = list.map((addr) => `
      <div class="url-row">
        <code>${escapeHtml(addr)}</code>
        <button type="button" class="icon-btn icon-btn-sm danger-btn" data-remove-addr="${escapeHtml(addr)}" title="移除该手动设备" aria-label="移除 ${escapeHtml(addr)}">${svgIcon('x')}</button>
      </div>`).join('');
  }

  async function submitSettings(event) {
    event.preventDefault();
    if (els.settingsSave.disabled) return;
    els.settingsError.hidden = true;
    const name = els.settingsName.value.trim();
    const inbox = els.settingsInbox.value.trim();
    if (!name) {
      showSettingsError('设备名称不能为空');
      return;
    }
    if (!inbox) {
      showSettingsError('接收文件夹不能为空');
      return;
    }
    if (state.self && name === state.self.name && inbox === state.self.inbox) {
      closeSettings();
      return;
    }
    setSettingsBusy(true);
    try {
      const res = await fetch('/api/settings', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, inbox }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        showSettingsError(data.error || '保存失败');
        return;
      }
      closeSettings();
      toast('设置已保存', 'success');
    } catch (_) {
      showSettingsError('无法连接到本机服务，请稍后重试');
    } finally {
      setSettingsBusy(false);
    }
  }

  function showSettingsError(message) {
    els.settingsError.textContent = message;
    els.settingsError.hidden = false;
  }

  function setSettingsBusy(busy) {
    els.settingsSave.disabled = busy;
    els.settingsSave.textContent = busy ? '保存中…' : '保存设置';
  }

  function trapSettingsFocus(event) {
    const focusables = $$('button, input, textarea, [href]', els.settingsModal)
      .filter((el) => !el.disabled && el.offsetParent !== null);
    if (!focusables.length) return;
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  }

  function init() {
    bindEvents();
    renderTransfers();
    connectServer();
  }

  init();
})();
