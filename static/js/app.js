const API = {
  async get(url) { const r = await fetch(url, { credentials:'same-origin' }); return this._parse(r); },
  async post(url, body) { const r = await fetch(url, { method:'POST', credentials:'same-origin', headers:{'Content-Type':'application/json'}, body:JSON.stringify(body||{}) }); return this._parse(r); },
  async put(url, body) { const r = await fetch(url, { method:'PUT', credentials:'same-origin', headers:{'Content-Type':'application/json'}, body:JSON.stringify(body||{}) }); return this._parse(r); },
  async del(url) { const r = await fetch(url, { method:'DELETE', credentials:'same-origin' }); return this._parse(r); },
  async _parse(r) { let data; try { data = await r.json(); } catch(e) { data = { error:r.statusText }; } if (!r.ok) throw new Error(data.error || ('HTTP ' + r.status)); return data; }
};

const TZ = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai';
const TZ_OFFSET = -new Date().getTimezoneOffset() * 60000;

function toLocal(utcStr) {
  const d = new Date(utcStr);
  return new Date(d.getTime() + TZ_OFFSET * 0 + 0);
}

function fmtDT(utcStr) {
  if (!utcStr) return '';
  const d = new Date(utcStr);
  const y = d.getFullYear(), m = String(d.getMonth()+1).padStart(2,'0'), da = String(d.getDate()).padStart(2,'0');
  const h = String(d.getHours()).padStart(2,'0'), mi = String(d.getMinutes()).padStart(2,'0');
  return `${y}-${m}-${da} ${h}:${mi}`;
}

function fmtDate(utcStr) {
  if (!utcStr) return '';
  const d = new Date(utcStr);
  return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}-${String(d.getDate()).padStart(2,'0')}`;
}

function fmtTime(utcStr) {
  if (!utcStr) return '';
  const d = new Date(utcStr);
  return `${String(d.getHours()).padStart(2,'0')}:${String(d.getMinutes()).padStart(2,'0')}`;
}

function toUTCStrLocalInput(dStr) {
  const d = new Date(dStr);
  return new Date(d.getTime() - d.getTimezoneOffset()*60000).toISOString().slice(0,16);
}

function fromInputToUTC(val) {
  if (!val) return '';
  const d = new Date(val);
  return d.toISOString();
}

function statusLabel(s) {
  return {booked:'已预定',ongoing:'进行中',completed:'已完成',canceled:'已取消',timeout:'超时未到'}[s] || s;
}

function showToast(msg, type='info') {
  const c = document.getElementById('toast-container') || (() => {
    const el = document.createElement('div');
    el.id = 'toast-container';
    el.className = 'toast-container';
    document.body.appendChild(el);
    return el;
  })();
  const t = document.createElement('div');
  t.className = 'toast ' + type;
  t.textContent = msg;
  c.appendChild(t);
  setTimeout(() => { t.style.opacity = '0'; t.style.transform = 'translateX(400px)'; t.style.transition = '.3s'; setTimeout(()=>t.remove(), 300); }, 3500);
}

function Modal(content, opts={}) {
  return new Promise(resolve => {
    const backdrop = document.createElement('div');
    backdrop.className = 'modal-backdrop';
    const modal = document.createElement('div');
    modal.className = 'modal';
    modal.innerHTML = content;
    backdrop.appendChild(modal);
    document.body.appendChild(backdrop);
    backdrop.addEventListener('click', e => { if (e.target === backdrop) { backdrop.remove(); resolve(null); } });
    modal.querySelectorAll('[data-action]').forEach(b => {
      b.addEventListener('click', () => {
        const val = b.dataset.action;
        let formData = null;
        const form = modal.querySelector('form');
        if (form) {
          formData = {};
          new FormData(form).forEach((v,k) => formData[k] = v);
        }
        backdrop.remove();
        resolve(val === 'cancel' ? null : { action:val, form:formData });
      });
    });
    const firstInput = modal.querySelector('input,select,textarea');
    if (firstInput) setTimeout(()=>firstInput.focus(), 50);
  });
}

let sse = null;
function initSSE() {
  if (sse) return;
  try {
    sse = new EventSource('/api/sse', { withCredentials:true });
    sse.addEventListener('connected', e => { console.log('SSE connected', e.data); });
    sse.addEventListener('notification', e => {
      try { const d = JSON.parse(e.data); showToast(d.message, d.type === 'timeout' || d.type === 'canceled' ? 'error' : 'success'); } catch {}
    });
    sse.addEventListener('booking.created', () => { if (window.onBookingChange) window.onBookingChange(); });
    sse.addEventListener('booking.updated', () => { if (window.onBookingChange) window.onBookingChange(); });
    sse.addEventListener('booking.canceled', () => { if (window.onBookingChange) window.onBookingChange(); });
    sse.addEventListener('booking.deleted', () => { if (window.onBookingChange) window.onBookingChange(); });
    sse.addEventListener('booking.status', () => { if (window.onBookingChange) window.onBookingChange(); });
    sse.addEventListener('booking.checkedin', () => { if (window.onBookingChange) window.onBookingChange(); });
    sse.onerror = () => { setTimeout(() => { sse = null; initSSE(); }, 5000); };
  } catch(e) { console.warn('SSE init failed', e); }
}
