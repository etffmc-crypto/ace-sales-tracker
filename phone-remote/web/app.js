'use strict';
/* Phone Remote: phone app. Plain JavaScript, no build step. */

const $ = id => document.getElementById(id);
const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
const now = () => performance.now();
const standalone = matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;
const isIOS = /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);

// ---------- saved state ----------
const store = {
  get(k, d) { try { const v = localStorage.getItem('pr.' + k); return v == null ? d : JSON.parse(v); } catch { return d; } },
  set(k, v) { try { localStorage.setItem('pr.' + k, JSON.stringify(v)); } catch {} },
};
let pcs = store.get('pcs', []);            // [{name, url, token}]
const settings = Object.assign({ quality: 'bal', speed: 1, natural: true, mode: 'trackpad', auto: true, lock: false, cred: null, faceAsked: false, last: null }, store.get('settings', {}));
const saveSettings = () => store.set('settings', settings);
const savePcs = () => store.set('pcs', pcs);
const QUALITY = { fast: { maxw: 1152, q: 45 }, bal: { maxw: 1600, q: 62 }, sharp: { maxw: 2560, q: 78 } };

// ---------- icons ----------
const IC = {
  kb: '<rect x="2.5" y="6" width="19" height="12" rx="2.5"/><path d="M6.5 10h.01M10 10h.01M14 10h.01M17.5 10h.01M6.5 14h.01M17.5 14h.01M9.5 14h5"/>',
  pad: '<rect x="4" y="3.5" width="16" height="17" rx="3"/><path d="M4 14.5h16M12 14.5v6"/>',
  touch: '<path d="M9 11V5.5a1.5 1.5 0 0 1 3 0V11m0-1.5a1.5 1.5 0 0 1 3 0V11m0-.5a1.5 1.5 0 0 1 3 0V15a6 6 0 0 1-6 6h-.6a5 5 0 0 1-4-2l-3-4.2a1.5 1.5 0 0 1 2.3-1.9L9 14.5"/>',
  zoom: '<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4.5 4.5M11 8.5v5M8.5 11h5"/>',
  mon: '<rect x="3" y="4.5" width="18" height="12" rx="2"/><path d="M9 20h6M12 16.5V20"/>',
  clip: '<rect x="6" y="5" width="12" height="16" rx="2"/><path d="M9.5 5V4a1 1 0 0 1 1-1h3a1 1 0 0 1 1 1v1M9.5 11h5M9.5 15h5"/>',
  more: '<circle cx="5.5" cy="12" r="1.2"/><circle cx="12" cy="12" r="1.2"/><circle cx="18.5" cy="12" r="1.2"/>',
  back: '<path d="M14.5 5.5L8 12l6.5 6.5"/>',
  gear: '<circle cx="12" cy="12" r="3"/><path d="M12 3v2.5M12 18.5V21M3 12h2.5M18.5 12H21M5.6 5.6l1.8 1.8M16.6 16.6l1.8 1.8M5.6 18.4l1.8-1.8M16.6 7.4l1.8-1.8"/>',
  chev: '<path d="M9.5 5.5L16 12l-6.5 6.5"/>',
};
const svg = n => `<svg class="ic" viewBox="0 0 24 24">${IC[n]}</svg>`;
document.querySelectorAll('i[data-ic]').forEach(i => { i.innerHTML = svg(i.dataset.ic); });
$('backBtn').innerHTML = svg('back');
$('homeSettings').innerHTML = svg('gear');

const CURSORS = {
  arrow: ['<path d="M3 2l0 16 4.5-4 3 7 3-1.3-3-6.7 6 0z" fill="#fff" stroke="#000" stroke-width="1.3" stroke-linejoin="round"/>', 3, 2],
  text: ['<path d="M8 3h2.5M13.5 3H11v16h2.5M8 19h3" fill="none" stroke="#000" stroke-width="3.2" stroke-linecap="round"/><path d="M8 3h2.5M13.5 3H11v16h2.5M8 19h3" fill="none" stroke="#fff" stroke-width="1.4" stroke-linecap="round"/>', 11, 11],
  hand: ['<path d="M8 10V3.8a1.6 1.6 0 0 1 3.2 0V9l5.5 1.2a2 2 0 0 1 1.5 2.3l-.9 5a3 3 0 0 1-3 2.5H10a3 3 0 0 1-2.5-1.3L4 13.500a1.5 1.5 0 0 1 2.300-1.900L8 13z" fill="#fff" stroke="#000" stroke-width="1.3" stroke-linejoin="round"/>', 9, 3],
  ew: ['<path d="M2 11l5-4v3h8V7l5 4-5 4v-3H7v3z" fill="#fff" stroke="#000" stroke-width="1.2" stroke-linejoin="round"/>', 11, 11],
  ns: ['<path d="M11 2l4 5h-3v8h3l-4 5-4-5h3V7H7z" fill="#fff" stroke="#000" stroke-width="1.2" stroke-linejoin="round"/>', 11, 11],
  move: ['<path d="M11 1l3 4h-2v5h5V8l4 3-4 3v-2h-5v5h2l-3 4-3-4h2v-5H5v2l-4-3 4-3v2h5V5H8z" fill="#fff" stroke="#000" stroke-width="1.1" stroke-linejoin="round"/>', 11, 11],
};
CURSORS.nwse = ['<g transform="rotate(45 11 11)">' + CURSORS.ew[0] + '</g>', 11, 11];
CURSORS.nesw = ['<g transform="rotate(-45 11 11)">' + CURSORS.ew[0] + '</g>', 11, 11];
CURSORS.wait = CURSORS.arrow; CURSORS.cross = CURSORS.move; CURSORS.no = CURSORS.arrow;

// ---------- small UI helpers ----------
let toastTimer;
function toast(msg, ms = 2600) {
  const t = $('toast');
  t.textContent = msg; t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, ms);
}
const buzz = n => { try { navigator.vibrate && navigator.vibrate(n); } catch {} };

let openSheet = null;
function sheet(name) {
  if (openSheet) $('sheet-' + openSheet).hidden = true;
  openSheet = name;
  $('scrim').hidden = !name;
  if (name) $('sheet-' + name).hidden = false;
}
$('scrim').addEventListener('click', () => sheet(null));

function show(screen) {
  for (const s of ['home', 'remote']) $(s).hidden = s !== screen;
}

// keep the app sized to the part of the screen the keyboard leaves visible
function fitViewport() {
  const vv = window.visualViewport;
  const h = vv ? vv.height : innerHeight;
  document.documentElement.style.setProperty('--vh', h + 'px');
  document.documentElement.style.setProperty('--vtop', (vv ? vv.offsetTop : 0) + 'px');
  if (document.scrollingElement) document.scrollingElement.scrollTop = 0;
  layoutView();
}
if (window.visualViewport) {
  visualViewport.addEventListener('resize', fitViewport);
  visualViewport.addEventListener('scroll', fitViewport);
}
addEventListener('resize', fitViewport);
addEventListener('orientationchange', () => setTimeout(fitViewport, 250));
document.addEventListener('touchmove', e => { if (!e.target.closest('.sheet, #home, #kbRow')) e.preventDefault(); }, { passive: false });
document.addEventListener('contextmenu', e => e.preventDefault());
document.addEventListener('gesturestart', e => e.preventDefault());

// ---------- API ----------
async function api(base, path, opts = {}, timeout = 4000) {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), timeout);
  try {
    const r = await fetch(base + path, { ...opts, signal: ctl.signal, cache: 'no-store' });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status));
    return j;
  } finally { clearTimeout(t); }
}
const auth = pc => ({ headers: { Authorization: 'Bearer ' + pc.token } });
function deviceName() {
  const ua = navigator.userAgent;
  if (/iPhone/.test(ua)) return 'iPhone';
  if (/iPad/.test(ua) || (isIOS && !/iPhone/.test(ua))) return 'iPad';
  if (/Android/.test(ua)) return /Mobile/.test(ua) ? 'Android phone' : 'Android tablet';
  return 'Browser';
}
function upsertPc(pc) {
  pcs = pcs.filter(p => p.url !== pc.url);
  pcs.push(pc);
  savePcs();
}
function setManifest() {
  const mine = pcs.find(p => p.url === location.origin);
  let l = document.querySelector('link[rel=manifest]');
  if (!l) { l = document.createElement('link'); l.rel = 'manifest'; document.head.appendChild(l); }
  l.href = '/manifest.webmanifest' + (mine ? '?t=' + encodeURIComponent(mine.token) : '');
}

// ---------- app lock (Face ID / fingerprint through a passkey) ----------
const lockSupported = !!(window.PublicKeyCredential && navigator.credentials && isSecureContext);
const b64 = buf => btoa(String.fromCharCode(...new Uint8Array(buf)));
const unb64 = s => Uint8Array.from(atob(s), c => c.charCodeAt(0));
async function lockEnroll() {
  const cred = await navigator.credentials.create({ publicKey: {
    rp: { name: 'Phone Remote' },
    user: { id: crypto.getRandomValues(new Uint8Array(16)), name: 'Phone Remote', displayName: 'Phone Remote' },
    challenge: crypto.getRandomValues(new Uint8Array(32)),
    pubKeyCredParams: [{ type: 'public-key', alg: -7 }, { type: 'public-key', alg: -257 }],
    authenticatorSelection: { authenticatorAttachment: 'platform', userVerification: 'required', residentKey: 'discouraged' },
    timeout: 60000,
  } });
  settings.cred = b64(cred.rawId); settings.lock = true; saveSettings();
}
async function lockVerify() {
  await navigator.credentials.get({ publicKey: {
    challenge: crypto.getRandomValues(new Uint8Array(32)),
    allowCredentials: [{ type: 'public-key', id: unb64(settings.cred), transports: ['internal'] }],
    userVerification: 'required', timeout: 60000,
  } });
}
let locked = false, afterUnlock = null;
function lockNow(then) {
  if (!settings.lock || !settings.cred || !lockSupported) { then && then(); return; }
  locked = true; afterUnlock = then || afterUnlock;
  $('lock').hidden = false; $('lock').style.zIndex = 50;
  tryUnlock();
}
async function tryUnlock() {
  try {
    await lockVerify();
    locked = false; $('lock').hidden = true;
    const f = afterUnlock; afterUnlock = null; f && f();
  } catch { /* stay locked; the button retries */ }
}
$('unlockBtn').addEventListener('click', tryUnlock);
let hiddenAt = 0;
document.addEventListener('visibilitychange', () => {
  if (document.hidden) { hiddenAt = Date.now(); return; }
  if (settings.lock && !locked && hiddenAt && Date.now() - hiddenAt > 60000) lockNow();
  if (conn && conn.dead) conn.retry(true);
  requestWake();
});
async function setLock(on) {
  if (!lockSupported) { toast('This needs the secure (https) address. See the Pair page on the PC.'); return false; }
  if (on) {
    try { await lockEnroll(); toast('App lock is on'); return true; } catch { toast('Could not turn on the lock'); return false; }
  }
  settings.lock = false; settings.cred = null; saveSettings(); return false;
}
for (const id of ['lockSw', 'lockSw2']) {
  $(id).addEventListener('change', async e => {
    const on = await setLock(e.target.checked);
    $('lockSw').checked = $('lockSw2').checked = on;
  });
}

// ---------- home: PC picker ----------
const online = new Map(); // url -> info | null
let homeTimer = null, autoTried = false;
function renderHome() {
  $('pcList').innerHTML = '';
  $('homeEmpty').hidden = pcs.length > 0;
  for (const pc of pcs) {
    const info = online.get(pc.url);
    const b = document.createElement('button');
    b.className = 'pc' + (info ? ' on' : '');
    const state = info === undefined ? 'Checking…' : info ? (info.paired === false ? 'Needs pairing again' : 'Ready · tap to connect') : 'Not started · ask Jarvis to open Phone Remote';
    b.innerHTML = `<div class="mon">${svg('mon')}</div><div class="t"><div class="n"></div><div class="s"><span class="dot ${info ? 'on' : ''}"></span><span></span></div></div><div class="go">${svg('chev')}</div>`;
    b.querySelector('.n').textContent = pc.name;
    b.querySelector('.s span:last-child').textContent = state;
    b.addEventListener('click', () => {
      if (online.get(pc.url)) connect(pc); else { toast('That PC is not answering yet'); probe(); }
    });
    $('pcList').appendChild(b);
  }
  $('homeFoot').textContent = standalone || !pcs.length ? '' : 'Tip: add this page to your home screen for a full-screen app.';
}
async function probe() {
  await Promise.all(pcs.map(async pc => {
    try { online.set(pc.url, await api(pc.url, '/api/info', auth(pc), 2500)); }
    catch { online.set(pc.url, null); }
  }));
  if (!$('home').hidden) renderHome();
  if (!autoTried && settings.auto && !locked && !openSheet && !$('home').hidden) {
    autoTried = true;
    const last = pcs.find(p => p.url === settings.last && online.get(p.url)) || (pcs.length === 1 && online.get(pcs[0].url) ? pcs[0] : null);
    if (last && online.get(last.url).paired !== false) connect(last);
  }
}
function goHome(msg) {
  if (conn) { conn.stop(); conn = null; }
  setKb(false);
  sheet(null);
  show('home');
  renderHome();
  probe();
  clearInterval(homeTimer);
  homeTimer = setInterval(() => { if (!$('home').hidden && !document.hidden) probe(); }, 3000);
  if (msg) toast(msg, 4000);
  releaseWake();
}
$('homeSettings').addEventListener('click', () => {
  $('lockSw2').checked = settings.lock; $('autoSw').checked = settings.auto;
  $('lockRow2').hidden = !lockSupported;
  const fl = $('forgetList'); fl.innerHTML = '';
  for (const pc of pcs) {
    const b = document.createElement('button');
    b.className = 'opt';
    b.innerHTML = '<div class="t"><div class="n"></div><div class="s">Tap to forget this PC</div></div>';
    b.querySelector('.n').textContent = pc.name;
    b.addEventListener('click', () => {
      if (!confirm('Forget ' + pc.name + '? You would need to pair again.')) return;
      pcs = pcs.filter(p => p !== pc); savePcs(); setManifest(); sheet(null); renderHome();
    });
    fl.appendChild(b);
  }
  $('about').textContent = 'Phone Remote · ' + location.host;
  sheet('settings');
});
$('autoSw').addEventListener('change', e => { settings.auto = e.target.checked; saveSettings(); });

// ---------- add a PC ----------
let addSel = null;
$('addPc').addEventListener('click', async () => {
  addSel = null; $('addErr').textContent = ''; $('addCode').value = ''; $('addUrl').value = '';
  $('peerList').innerHTML = '<p class="muted small">Looking for your other PCs…</p>';
  sheet('add');
  let peers = [];
  for (const pc of pcs) {
    try { peers = (await api(pc.url, '/api/peers', auth(pc), 6000)).peers || []; break; } catch {}
  }
  peers = peers.filter(p => !pcs.some(x => x.url === p.url));
  const box = $('peerList'); box.innerHTML = '';
  if (!peers.length) box.innerHTML = '<p class="muted small">' + (pcs.length ? 'No other Windows PCs found on your Tailscale network.' : 'Scan the QR code on the PC, or type its address below.') + '</p>';
  for (const p of peers) {
    const b = document.createElement('button');
    b.className = 'opt';
    b.innerHTML = '<div class="t"><div class="n"></div><div class="s">Checking…</div></div>';
    b.querySelector('.n').textContent = p.name;
    b.addEventListener('click', () => {
      addSel = p.url;
      box.querySelectorAll('.opt').forEach(o => o.classList.toggle('sel', o === b));
      $('addCode').focus();
    });
    box.appendChild(b);
    api(p.url, '/api/info', {}, 3000)
      .then(() => { b.querySelector('.s').textContent = 'Phone Remote is running'; })
      .catch(() => { b.querySelector('.s').textContent = 'Phone Remote is not started there yet'; });
  }
});
$('addGo').addEventListener('click', async () => {
  let url = ($('addUrl').value.trim() || addSel || '').replace(/\/+$/, '');
  const code = $('addCode').value.trim();
  if (url && !/^https?:\/\//.test(url)) url = 'https://' + url;
  if (!url) { $('addErr').textContent = 'Pick a PC first.'; return; }
  if (!/^\d{6}$/.test(code)) { $('addErr').textContent = 'Type the 6-digit code shown on that PC.'; return; }
  $('addErr').textContent = '';
  try {
    const r = await api(url, '/api/pair', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code, device: deviceName() }) }, 8000);
    upsertPc({ name: r.name, url, token: r.token });
    sheet(null); renderHome(); probe(); toast(r.name + ' added');
  } catch (e) {
    $('addErr').textContent = e.name === 'AbortError' || /fetch/i.test(e.message) ? 'Could not reach that PC. Is Phone Remote started there?' : e.message;
  }
});

// ---------- first run: pairing link and install ----------
let installEvt = null;
addEventListener('beforeinstallprompt', e => { e.preventDefault(); installEvt = e; $('installBtn').hidden = false; });
$('installBtn').addEventListener('click', async () => { if (installEvt) { installEvt.prompt(); installEvt = null; sheet(null); maybeAskFace(); } });
$('installSkip').addEventListener('click', () => { sheet(null); maybeAskFace(); });
function showInstall() {
  const steps = $('installSteps');
  if (isIOS) {
    steps.innerHTML = '<li>Tap the <b>Share</b> button in Safari (the square with an arrow).</li><li>Choose <b>Add to Home Screen</b>, then <b>Add</b>.</li><li>Open <b>Remote</b> from your home screen. It is already paired.</li>';
  } else {
    steps.innerHTML = '<li>Tap <b>Install app</b> below, or open the browser menu (⋮) and choose <b>Install app</b> / <b>Add to Home screen</b>.</li><li>Open <b>Remote</b> from your home screen.</li>';
  }
  if (!isSecureContext) {
    $('installLead').textContent = 'Paired. This PC is using the basic (http) address, so the app cannot be installed with Face ID yet. The Pair page on the PC shows the one-time fix. You can still use it in the browser now.';
    steps.innerHTML = '';
  }
  sheet('install');
}
function maybeAskFace() {
  if (lockSupported && !settings.lock && !settings.faceAsked && (standalone || !isIOS)) {
    settings.faceAsked = true; saveSettings();
    sheet('face');
  }
}
$('faceYes').addEventListener('click', async () => { sheet(null); const on = await setLock(true); $('lockSw').checked = $('lockSw2').checked = on; });
$('faceNo').addEventListener('click', () => sheet(null));

async function boot() {
  fitViewport();
  const q = new URLSearchParams(location.search);
  const code = q.get('pair'), tok = q.get('t');
  let justPaired = false;
  if (tok && !pcs.some(p => p.url === location.origin && p.token === tok)) {
    try {
      const info = await api(location.origin, '/api/info', { headers: { Authorization: 'Bearer ' + tok } });
      if (info.paired) upsertPc({ name: info.name, url: location.origin, token: tok });
    } catch { upsertPc({ name: location.hostname.split('.')[0], url: location.origin, token: tok }); }
  }
  if (code) {
    try {
      const r = await api(location.origin, '/api/pair', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code, device: deviceName() }) }, 8000);
      upsertPc({ name: r.name, url: location.origin, token: r.token });
      justPaired = true;
    } catch (e) {
      if (!pcs.some(p => p.url === location.origin)) setTimeout(() => toast('Pairing did not work: ' + e.message, 6000), 300);
    }
  }
  setManifest();
  const mine = pcs.find(p => p.url === location.origin);
  // keep the token in the address so "Add to Home Screen" carries the pairing into the installed app
  history.replaceState(null, '', standalone || !mine ? '/' : '/?t=' + encodeURIComponent(mine.token));
  if ('serviceWorker' in navigator && isSecureContext) navigator.serviceWorker.register('/sw.js').catch(() => {});

  if (justPaired && !standalone) { autoTried = true; goHome(); showInstall(); return; }
  lockNow(() => { goHome(); if (standalone) maybeAskFace(); });
  if (locked) { show('home'); renderHome(); }
}

// ---------- wake lock ----------
let wake = null;
async function requestWake() {
  if (!conn || document.hidden || !navigator.wakeLock) return;
  try { wake = await navigator.wakeLock.request('screen'); } catch {}
}
function releaseWake() { try { wake && wake.release(); } catch {} wake = null; }

// ---------- the remote session ----------
let conn = null;
const cv = $('cv'), ctx = cv.getContext('2d', { alpha: false });
const view = $('view'), stage = $('stage'), cursorEl = $('cursor');

const S = {             // session state
  mons: [], mon: null, monIdx: -1, wantMon: -1,
  sw: 16, sh: 9,        // stream size
  cx: 0, cy: 0,         // cursor in PC pixels
  shape: '', lastLocal: 0, dirty: false,
  z: 1, ox: 0, oy: 0,   // view zoom and offset
  held: new Set(),
};

function overlay(text, btn) {
  $('overlay').hidden = !text;
  if (text) $('overlayText').textContent = text;
  $('overlayBtn').hidden = !btn;
}
$('overlayBtn').addEventListener('click', () => goHome());

class Conn {
  constructor(pc) { this.pc = pc; this.tries = 0; this.dead = false; this.stopped = false; this.chain = Promise.resolve(); this.open(); }
  open() {
    if (this.stopped) return;
    this.dead = false;
    const ws = this.ws = new WebSocket(this.pc.url.replace(/^http/, 'ws') + '/ws');
    ws.binaryType = 'arraybuffer';
    ws.onopen = () => ws.send(JSON.stringify({ t: 'auth', token: this.pc.token }));
    ws.onmessage = e => { if (typeof e.data === 'string') this.onText(JSON.parse(e.data)); else this.onFrame(e.data); };
    ws.onclose = () => { if (this.ws === ws) this.lost(); };
    clearInterval(this.pinger);
    this.pinger = setInterval(() => this.send({ t: 'ping', ts: now() }), 2000);
  }
  send(m) { if (this.ws && this.ws.readyState === 1) this.ws.send(JSON.stringify(m)); }
  stop() { this.stopped = true; clearInterval(this.pinger); clearTimeout(this.timer); try { this.ws.close(); } catch {} }
  lost() {
    if (this.stopped) return;
    this.ready = false;
    $('dot').className = 'dot off';
    this.tries++;
    if (this.tries > 12) { this.dead = true; overlay('Lost the connection to ' + this.pc.name + '.', true); return; }
    overlay(this.tries > 1 ? 'Reconnecting…' : 'Connecting…', this.tries > 4);
    this.timer = setTimeout(() => this.open(), Math.min(400 * this.tries, 2500));
  }
  retry(force) { if (force) { this.tries = 0; clearTimeout(this.timer); this.open(); } }
  sendCfg() {
    const q = QUALITY[settings.quality];
    this.send({ t: 'cfg', maxw: q.maxw, q: q.q, mon: S.wantMon });
  }
  onText(m) {
    switch (m.t) {
      case 'hello':
        this.ready = true; this.tries = 0;
        $('pcName').textContent = m.name;
        if (m.name && m.name !== this.pc.name) { this.pc.name = m.name; savePcs(); }
        this.full = m.full;
        this.sendCfg();
        $('dot').className = 'dot on';
        break;
      case 'geo': {
        S.mons = m.monitors; S.monIdx = m.mon; S.mon = m.monitors[m.mon];
        S.sw = m.w; S.sh = m.h;
        this.chain = this.chain.then(() => { cv.width = m.w; cv.height = m.h; });
        $('monBtn').hidden = S.mons.length < 2;
        $('monLabel').textContent = 'Screen ' + (m.mon + 1);
        S.cx = clamp(S.cx, S.mon.x, S.mon.x + S.mon.w - 1); S.cy = clamp(S.cy, S.mon.y, S.mon.y + S.mon.h - 1);
        S.z = 1; layoutView();
        break;
      }
      case 'cur':
        if (now() - S.lastLocal > 300 && S.mon) {
          S.cx = m.x; S.cy = m.y; drawCursor();
        }
        if (m.s !== S.shape) { S.shape = m.s; setCursorShape(m.s); }
        break;
      case 'desk':
        $('chip').hidden = !(m.ok && m.secure);
        $('banner').hidden = m.ok;
        if (!m.ok) $('banner').textContent = 'Windows is showing a protected screen (lock screen or an admin prompt). Run Install on the PC once to control these from your phone.';
        break;
      case 'pong': {
        const ms = Math.round(now() - m.ts);
        $('ms').textContent = ms + ' ms';
        $('dot').className = 'dot ' + (ms < 120 ? 'on' : ms < 300 ? 'mid' : 'off');
        break;
      }
      case 'clip':
        $('clipText').value = m.s; $('copyPhone').hidden = !m.s;
        toast(m.s ? 'Got the PC clipboard' : 'The PC clipboard has no text');
        break;
      case 'note': toast(m.s, 4000); break;
      case 'bye':
        this.stopped = true;
        if (m.why === 'unpaired') {
          goHome('This phone is no longer paired with ' + this.pc.name + '. Pair it again from the PC.');
        } else if (m.why === 'replaced') goHome('Another device took over this PC.');
        else goHome('Session ended. Phone Remote is closed on the PC.');
        break;
    }
  }
  onFrame(buf) {
    const dv = new DataView(buf);
    if (dv.getUint8(0) !== 1) return;
    const seq = dv.getUint32(1, true), n = dv.getUint16(5, true);
    let o = 7;
    const jobs = [];
    for (let i = 0; i < n; i++) {
      const x = dv.getUint16(o, true), y = dv.getUint16(o + 2, true), len = dv.getUint32(o + 8, true);
      o += 12;
      jobs.push(createImageBitmap(new Blob([new Uint8Array(buf, o, len)], { type: 'image/jpeg' })).then(bm => ({ x, y, bm })).catch(() => null));
      o += len;
    }
    const all = Promise.all(jobs);
    this.chain = this.chain.then(() => all).then(parts => {
      for (const p of parts) if (p) { ctx.drawImage(p.bm, p.x, p.y); p.bm.close && p.bm.close(); }
      this.send({ t: 'ack', seq });
      if (!$('overlay').hidden && this.ready) overlay(null);
    });
  }
}

function connect(pc) {
  clearInterval(homeTimer);
  if (conn) conn.stop();
  settings.last = pc.url; saveSettings();
  S.z = 1; S.wantMon = -1; S.mon = null; S.shape = ''; setCursorShape('arrow');
  $('pcName').textContent = pc.name; $('ms').textContent = ''; $('dot').className = 'dot';
  $('banner').hidden = true; $('chip').hidden = true;
  show('remote');
  overlay('Connecting to ' + pc.name + '…');
  syncModeUI();
  layoutView();
  conn = new Conn(pc);
  requestWake();
}
const send = m => conn && conn.send(m);

// ---------- view: zoom, pan, cursor ----------
function fitScale() {
  if (!S.mon) return 1;
  return Math.min(view.clientWidth / S.mon.w, view.clientHeight / S.mon.h) || 1;
}
function layoutView() {
  if (!S.mon || $('remote').hidden) return;
  const k = fitScale() * S.z, dw = S.mon.w * k, dh = S.mon.h * k, vw = view.clientWidth, vh = view.clientHeight;
  S.ox = dw <= vw ? (vw - dw) / 2 : clamp(S.ox, vw - dw, 0);
  S.oy = dh <= vh ? (vh - dh) / 2 : clamp(S.oy, vh - dh, 0);
  cv.style.width = dw + 'px'; cv.style.height = dh + 'px';
  stage.style.transform = `translate3d(${S.ox}px,${S.oy}px,0)`;
  $('zoomLabel').textContent = S.z > 1.02 ? S.z.toFixed(1) + '×' : 'Fit';
  drawCursor();
}
const toView = (sx, sy) => { const k = fitScale() * S.z; return [S.ox + (sx - S.mon.x) * k, S.oy + (sy - S.mon.y) * k]; };
const toScreen = (vx, vy) => { const k = fitScale() * S.z; return [S.mon.x + (vx - S.ox) / k, S.mon.y + (vy - S.oy) / k]; };
let zoomTagTimer;
function zoomAt(vx, vy, factor) {
  if (!S.mon) return;
  const [sx, sy] = toScreen(vx, vy);
  S.z = clamp(S.z * factor, 1, 8);
  const k = fitScale() * S.z;
  S.ox = vx - (sx - S.mon.x) * k; S.oy = vy - (sy - S.mon.y) * k;
  layoutView();
  const tag = $('zoomTag'); tag.textContent = S.z.toFixed(1) + '×'; tag.hidden = false;
  clearTimeout(zoomTagTimer); zoomTagTimer = setTimeout(() => { tag.hidden = true; }, 700);
}
function followCursor() {
  if (!S.mon || S.z <= 1.02) return;
  const [vx, vy] = toView(S.cx, S.cy), vw = view.clientWidth, vh = view.clientHeight, mx = vw * 0.14, my = vh * 0.14;
  let dx = 0, dy = 0;
  if (vx < mx) dx = mx - vx; else if (vx > vw - mx) dx = vw - mx - vx;
  if (vy < my) dy = my - vy; else if (vy > vh - my) dy = vh - my - vy;
  if (dx || dy) { S.ox += dx; S.oy += dy; layoutView(); }
}
let curHot = [3, 2];
function setCursorShape(s) {
  const c = CURSORS[s] || CURSORS.arrow;
  cursorEl.innerHTML = `<svg viewBox="0 0 22 22">${c[0]}</svg>`;
  curHot = [c[1], c[2]];
  drawCursor();
}
function drawCursor() {
  if (!S.mon) return;
  const k = fitScale() * S.z;
  const inside = S.cx >= S.mon.x && S.cx < S.mon.x + S.mon.w && S.cy >= S.mon.y && S.cy < S.mon.y + S.mon.h;
  cursorEl.style.display = inside ? '' : 'none';
  cursorEl.style.transform = `translate3d(${(S.cx - S.mon.x) * k - curHot[0]}px,${(S.cy - S.mon.y) * k - curHot[1]}px,0)`;
}

// ---------- pointer output ----------
function setPos(x, y) {
  if (!S.mon) return;
  S.cx = clamp(x, S.mon.x, S.mon.x + S.mon.w - 1); S.cy = clamp(y, S.mon.y, S.mon.y + S.mon.h - 1);
  S.lastLocal = now(); S.dirty = true;
  drawCursor();
}
function flushPos() {
  if (S.dirty) { S.dirty = false; send({ t: 'abs', x: Math.round(S.cx), y: Math.round(S.cy) }); }
}
(function loop() { flushPos(); requestAnimationFrame(loop); })();
setInterval(flushPos, 50); // keeps moving when the browser throttles animation frames
function button(b, down) { flushPos(); S.lastLocal = now(); send({ t: 'btn', b, d: down ? 1 : 0 }); }
function click(b) { button(b, true); button(b, false); }
let whAcc = [0, 0];
function wheel(dx, dy) {
  const dir = settings.natural ? 1 : -1;
  whAcc[0] += -dx * 3 * dir; whAcc[1] += dy * 3 * dir;
  const ix = Math.trunc(whAcc[0]), iy = Math.trunc(whAcc[1]);
  if (ix || iy) { whAcc[0] -= ix; whAcc[1] -= iy; flushPos(); send({ t: 'wh', x: ix, y: iy }); }
}
function moveRel(dx, dy, dt) {
  if (!S.mon) return;
  const speed = Math.hypot(dx, dy) / Math.max(dt, 4);              // css px per ms
  const accel = 0.6 + Math.min(2.6, speed * 2.2);
  const base = settings.speed * (S.mon.w / 1400) / Math.sqrt(S.z);
  setPos(S.cx + dx * base * accel, S.cy + dy * base * accel);
  followCursor();
}

// ---------- gestures ----------
// kind 'pad': always a laptop-style trackpad.
// kind 'view': follows the Trackpad / Touch switch, and also handles pinch zoom.
class Surface {
  constructor(el, kind) {
    this.el = el; this.kind = kind; this.pts = new Map(); this.reset();
    this.lastTapT = 0; this.lastTapPos = null; this.lastTapScreen = null;
    el.addEventListener('pointerdown', e => this.down(e));
    el.addEventListener('pointermove', e => this.move(e));
    el.addEventListener('pointerup', e => this.up(e));
    el.addEventListener('pointercancel', e => this.up(e, true));
  }
  get touchMode() { return this.kind === 'view' && settings.mode === 'touch'; }
  reset() { this.maxPts = 0; this.moved = false; this.g2 = null; this.dragging = false; this.consumed = false; this.pendingDrag = false; clearTimeout(this.lp); }
  local(e) { const r = this.el.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; }
  two() {
    const [a, b] = [...this.pts.values()];
    return { cx: (a.x + b.x) / 2, cy: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) };
  }
  down(e) {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    e.preventDefault();
    try { this.el.setPointerCapture(e.pointerId); } catch {}
    const [x, y] = this.local(e);
    if (this.pts.size === 0) this.reset();
    this.pts.set(e.pointerId, { x, y, sx: x, sy: y, t: now() });
    this.maxPts = Math.max(this.maxPts, this.pts.size);
    if (this.pts.size === 1) {
      this.t0 = now(); this.start = [x, y];
      this.pendingDrag = !!this.lastTapPos && now() - this.lastTapT < 320 && Math.hypot(x - this.lastTapPos[0], y - this.lastTapPos[1]) < 44;
      this.lp = setTimeout(() => {
        if (this.pts.size !== 1 || this.moved || this.maxPts > 1 || this.dragging) return;
        this.consumed = true;
        if (this.touchMode) setPos(...toScreen(x, y));
        click(1); buzz(15);
      }, 560);
    } else {
      clearTimeout(this.lp);
      if (this.pts.size === 2) { this.base2 = this.two(); this.prev2 = this.base2; }
    }
  }
  move(e) {
    const p = this.pts.get(e.pointerId);
    if (!p) return;
    e.preventDefault();
    const [x, y] = this.local(e);
    const dx = x - p.x, dy = y - p.y, t = now(), dt = t - p.t;
    p.x = x; p.y = y; p.t = t;
    if (this.pts.size === 1 && this.maxPts === 1 && !this.consumed) {
      if (!this.moved) {
        if (Math.hypot(x - p.sx, y - p.sy) < (this.touchMode ? 9 : 5)) return;
        this.moved = true; clearTimeout(this.lp);
        if (this.pendingDrag) {
          if (this.touchMode) setPos(...toScreen(p.sx, p.sy));
          button(0, true); this.dragging = true;
        } else if (this.touchMode) {
          setPos(...toScreen(p.sx, p.sy)); // scroll what is under the finger
        }
        return;
      }
      if (this.touchMode) {
        if (this.dragging) setPos(...toScreen(x, y)); else wheel(dx, dy);
      } else moveRel(dx, dy, dt);
    } else if (this.pts.size === 2) {
      const c = this.two(), b = this.base2;
      if (!this.g2) {
        const dd = Math.abs(c.d - b.d), dc = Math.hypot(c.cx - b.cx, c.cy - b.cy);
        if (this.kind === 'view' && (this.touchMode ? (dd > 10 || dc > 8) : dd > Math.max(26, b.d * 0.16))) this.g2 = 'pinch';
        else if (!this.touchMode && dc > 8) this.g2 = 'scroll';
        if (this.g2) { this.moved = true; this.prev2 = c; }
        return;
      }
      if (this.g2 === 'scroll') wheel(c.cx - this.prev2.cx, c.cy - this.prev2.cy);
      else {
        S.ox += c.cx - this.prev2.cx; S.oy += c.cy - this.prev2.cy;
        zoomAt(c.cx, c.cy, c.d / Math.max(this.prev2.d, 1));
      }
      this.prev2 = c;
    }
  }
  up(e, cancelled) {
    const p = this.pts.get(e.pointerId);
    if (!p) return;
    this.pts.delete(e.pointerId);
    if (this.pts.size > 0) return;
    clearTimeout(this.lp);
    const quick = now() - this.t0 < 300;
    if (this.dragging) { button(0, false); this.lastTapT = 0; }
    else if (!cancelled && !this.consumed && !this.moved && quick) {
      if (this.maxPts === 1) {
        if (this.touchMode) {
          // a second tap close to the first lands on the same pixel so Windows sees a double-click
          const again = this.pendingDrag && this.lastTapScreen;
          const pos = again ? this.lastTapScreen : toScreen(p.sx, p.sy);
          setPos(...pos); this.lastTapScreen = [S.cx, S.cy];
        }
        click(0);
        this.lastTapT = now(); this.lastTapPos = [p.sx, p.sy];
      } else if (this.maxPts === 2) { click(1); buzz(10); }
      else if (this.maxPts === 3) click(2);
    }
    this.reset();
  }
}
new Surface(view, 'view');
new Surface($('padArea'), 'pad');
for (const [id, b] of [['padL', 0], ['padR', 1]]) {
  const el = $(id);
  const set = (e, d) => { e.preventDefault(); if (d) { try { el.setPointerCapture(e.pointerId); } catch {} } el.classList.toggle('down', d); button(b, d); if (d) buzz(8); };
  el.addEventListener('pointerdown', e => set(e, true));
  el.addEventListener('pointerup', e => set(e, false));
  el.addEventListener('pointercancel', e => set(e, false));
}
// mouse wheel, for when the app is used from a computer or with a mouse attached
view.addEventListener('wheel', e => { e.preventDefault(); if (e.ctrlKey) zoomAt(e.offsetX, e.offsetY, e.deltaY < 0 ? 1.15 : 0.87); else send({ t: 'wh', x: Math.round(e.deltaX), y: Math.round(-e.deltaY) }); }, { passive: false });

// ---------- keyboard ----------
const VK = { Esc: 27, Tab: 9, Ctrl: 17, Alt: 18, Shift: 16, Win: 91, Left: 37, Up: 38, Right: 39, Down: 40, Del: 46, Home: 36, End: 35, PgUp: 33, PgDn: 34, Ins: 45, Enter: 13, Bksp: 8 };
const MODS = ['Ctrl', 'Alt', 'Shift', 'Win'];
const KEYS = ['Esc', 'Tab', 'Ctrl', 'Alt', 'Shift', 'Win', ['←', 37], ['↑', 38], ['↓', 40], ['→', 39], 'Del', 'Home', 'End', 'PgUp', 'PgDn', 'Ins',
  ...Array.from({ length: 12 }, (_, i) => ['F' + (i + 1), 112 + i])];
const COMBOS = [['Copy', [17, 67]], ['Paste', [17, 86]], ['Cut', [17, 88]], ['Undo', [17, 90]], ['Redo', [17, 89]], ['Select all', [17, 65]], ['Save', [17, 83]], ['Find', [17, 70]],
  ['Alt+Tab', [18, 9]], ['Desktop', [91, 68]], ['Task Manager', [17, 16, 27]], ['Close window', [18, 115]], ['Start', [91]], ['Run', [91, 82]], ['Files', [91, 69]],
  ['Snip', [91, 16, 83]], ['New tab', [17, 84]], ['Close tab', [17, 87]], ['Refresh', [116]], ['Ctrl+Alt+Del', 'sas']];
const armed = new Set();
let kbPage = 0, kbOpen = false;
const kbin = $('kbin'), SENT = '        ';
let kbPrev = SENT, composing = false;

function keyCombo(vks) { send({ t: 'combo', keys: vks }); }
function pressKey(vk) {
  keyCombo([...[...armed].map(m => VK[m]), vk]);
  if (armed.size) { armed.clear(); renderKb(); }
}
function renderKb() {
  const row = $('kbRow'); row.innerHTML = '';
  const add = (label, cls, fn) => {
    const b = document.createElement('button');
    b.textContent = label; if (cls) b.className = cls;
    b.addEventListener('pointerdown', e => e.preventDefault()); // keep the phone keyboard open
    b.addEventListener('mousedown', e => e.preventDefault());
    b.addEventListener('click', e => { e.preventDefault(); fn(); buzz(6); });
    row.appendChild(b);
  };
  add(kbPage ? 'Keys' : 'Shortcuts', 'alt', () => { kbPage ^= 1; renderKb(); row.scrollLeft = 0; });
  if (kbPage === 0) {
    for (const k of KEYS) {
      const [label, vk] = Array.isArray(k) ? k : [k, VK[k]];
      if (MODS.includes(label)) {
        add(label, armed.has(label) ? 'armed' : '', () => {
          if (armed.has(label)) { armed.delete(label); keyCombo([...[...armed].map(m => VK[m]), vk]); armed.clear(); } // second tap: the key on its own
          else armed.add(label);
          renderKb();
        });
      } else add(label, '', () => pressKey(vk));
    }
  } else {
    for (const [label, keys] of COMBOS) add(label, '', () => keys === 'sas' ? send({ t: 'sas' }) : keyCombo(keys));
  }
  add('Hide', 'alt', () => setKb(false));
}
function setKb(on) {
  kbOpen = on;
  $('kb').hidden = !on;
  $('remote').classList.toggle('kbOpen', on);
  document.querySelector('#dock [data-act=kb]').classList.toggle('on', on);
  if (on) {
    kbPage = 0; renderKb(); $('kbRow').scrollLeft = 0;
    kbin.value = kbPrev = SENT;
    kbin.focus({ preventScroll: true });
    try { kbin.setSelectionRange(SENT.length, SENT.length); } catch {}
  } else { armed.clear(); kbin.blur(); }
  setTimeout(fitViewport, 60); setTimeout(fitViewport, 400);
}
const CHAR_VK = { ' ': 32, '\n': 13, '`': 192, '-': 189, '=': 187, '[': 219, ']': 221, '\\': 220, ';': 186, "'": 222, ',': 188, '.': 190, '/': 191 };
function charVk(ch) {
  const c = ch.toUpperCase();
  if (c.length === 1 && ((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'))) return c.charCodeAt(0);
  return CHAR_VK[ch];
}
function typed(text) {
  if (!text) return;
  if (armed.size && [...text].length === 1 && charVk(text)) { pressKey(charVk(text)); return; }
  send({ t: 'text', s: text });
}
kbin.addEventListener('compositionstart', () => { composing = true; });
kbin.addEventListener('compositionend', () => { composing = false; kbSync(); });
kbin.addEventListener('input', kbSync);
function kbSync() {
  const v = kbin.value;
  let p = 0;
  const n = Math.min(v.length, kbPrev.length);
  while (p < n && v.charCodeAt(p) === kbPrev.charCodeAt(p)) p++;
  const removed = [...kbPrev.slice(p)].length;
  for (let i = 0; i < removed; i++) keyCombo([8]);
  typed(v.slice(p));
  kbPrev = v;
  if (!composing && (v.length < 4 || v.length > 160)) {
    kbin.value = kbPrev = SENT;
    try { kbin.setSelectionRange(SENT.length, SENT.length); } catch {}
  }
}
// hardware keyboards (and desktop browsers): send special keys and shortcuts straight through
kbin.addEventListener('keydown', e => {
  const k = e.keyCode;
  if (k === 229 || k === 8 || k === 13 || !k) return;
  const special = e.key.length > 1 || e.ctrlKey || e.altKey || e.metaKey;
  if (!special || [16, 17, 18, 91, 93].includes(k)) return;
  e.preventDefault();
  const mods = [];
  if (e.ctrlKey) mods.push(17); if (e.altKey) mods.push(18); if (e.shiftKey) mods.push(16); if (e.metaKey) mods.push(91);
  keyCombo([...mods, k]);
});
kbin.addEventListener('blur', () => setTimeout(() => { if (kbOpen && document.activeElement !== kbin && !openSheet) setKb(false); }, 250));

// ---------- dock and sheets ----------
function syncModeUI() {
  const t = settings.mode === 'touch';
  $('modeLabel').textContent = t ? 'Touch' : 'Trackpad';
  $('modeIc').innerHTML = svg(t ? 'touch' : 'pad');
  document.querySelectorAll('#segQuality button').forEach(b => b.classList.toggle('on', b.dataset.v === settings.quality));
  $('speed').value = settings.speed; $('natural').checked = settings.natural; $('lockSw').checked = settings.lock;
  $('lockRow').hidden = !lockSupported;
}
$('dock').addEventListener('click', e => {
  const b = e.target.closest('button'); if (!b) return;
  switch (b.dataset.act) {
    case 'kb': setKb(!kbOpen); break;
    case 'mode':
      settings.mode = settings.mode === 'touch' ? 'trackpad' : 'touch'; saveSettings(); syncModeUI();
      toast(settings.mode === 'touch' ? 'Touch: tap the screen where you want to click. Drag scrolls, hold = right-click.' : 'Trackpad: slide anywhere to move the pointer. Tap = click.', 3400);
      break;
    case 'zoom':
      if (S.z > 1.02) { S.z = 1; layoutView(); }
      else if (S.mon) { const [vx, vy] = toView(S.cx, S.cy); zoomAt(vx, vy, 2.5); followCursor(); }
      break;
    case 'mon': {
      const box = $('monList'); box.innerHTML = '';
      S.mons.forEach((m, i) => {
        const o = document.createElement('button');
        o.className = 'opt' + (i === S.monIdx ? ' sel' : '');
        o.innerHTML = `<div class="mon">${svg('mon')}</div><div class="t"><div class="n">Screen ${i + 1}${m.primary ? ' · main' : ''}</div><div class="s">${m.w} × ${m.h}</div></div>`;
        o.addEventListener('click', () => { S.wantMon = i; conn.sendCfg(); setPos(m.x + m.w / 2, m.y + m.h / 2); sheet(null); });
        box.appendChild(o);
      });
      sheet('mon'); break;
    }
    case 'clip': $('copyPhone').hidden = true; sheet('clip'); break;
    case 'more': syncModeUI(); sheet('more'); break;
  }
});
$('backBtn').addEventListener('click', () => { autoTried = true; goHome(); });
$('segQuality').addEventListener('click', e => {
  const b = e.target.closest('button'); if (!b) return;
  settings.quality = b.dataset.v; saveSettings(); syncModeUI(); conn && conn.sendCfg();
});
$('speed').addEventListener('input', e => { settings.speed = +e.target.value; saveSettings(); });
$('natural').addEventListener('change', e => { settings.natural = e.target.checked; saveSettings(); });
document.addEventListener('click', async e => {
  const b = e.target.closest('[data-do]'); if (!b) return;
  const text = $('clipText').value;
  switch (b.dataset.do) {
    case 'cad': send({ t: 'sas' }); sheet(null); break;
    case 'lockpc': send({ t: 'lock' }); sheet(null); toast('Locking the PC'); break;
    case 'switch': autoTried = true; goHome(); break;
    case 'refresh': send({ t: 'full' }); sheet(null); break;
    case 'end':
      if (confirm('Close Phone Remote on the PC? You will need Jarvis (or the PC) to start it again.')) { send({ t: 'end' }); }
      break;
    case 'typeText': if (text) { send({ t: 'text', s: text }); sheet(null); toast('Typed on the PC'); } break;
    case 'setClip': if (text) send({ t: 'clipset', s: text }); break;
    case 'getClip': send({ t: 'clipget' }); break;
    case 'pastePhone':
      try { $('clipText').value = await navigator.clipboard.readText(); } catch { toast('Tap in the box and paste instead'); $('clipText').focus(); }
      break;
    case 'copyPhone':
      try { await navigator.clipboard.writeText(text); toast('Copied to this phone'); } catch { $('clipText').select(); toast('Select and copy the text'); }
      break;
  }
});

boot();
