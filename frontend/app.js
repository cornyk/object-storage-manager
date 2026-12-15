// UI logic (Alpine.js component). Backend methods are called through
// window.go.main.App (injected by Wails, returning Promises); events and file
// drops come through window.runtime. There is no build step.
// Depends on i18n.js (translate, LANGS, systemLang) and icons.js (icon, fileKind).

const api = new Proxy({}, {
  get: (_, name) => (...args) => window.go.main.App[name](...args),
});

function waitForWails(timeoutMs = 5000) {
  return new Promise((resolve, reject) => {
    const start = Date.now();
    (function check() {
      if (window.go?.main?.App && window.runtime) return resolve();
      if (Date.now() - start > timeoutMs) return reject(new Error('runtime'));
      setTimeout(check, 20);
    })();
  });
}

const errText = (e) => (typeof e === 'string' ? e : e?.message || String(e));
const store = {
  get(k) { try { return localStorage.getItem(k); } catch (e) { return null; } },
  set(k, v) { try { localStorage.setItem(k, v); } catch (e) { /* ignore */ } },
};
// Pane widths the user dragged, in pixels; null keeps the default. The limits
// are the min-width and max-width in style.css.
function loadWidths() {
  const w = { side: null, preview: null };
  try {
    const saved = JSON.parse(store.get('osm.widths') || '{}');
    for (const k of Object.keys(w)) if (Number.isFinite(saved?.[k]) && saved[k] > 0) w[k] = saved[k];
  } catch (e) { /* defaults */ }
  return w;
}
const emptyModal = () => ({
  type: '', value: '', key: '', error: '', busy: false, result: '', check: null, paths: null, target: null,
  form: null, advanced: false, test: null, testing: false, // connection editor
});
const CONN_TYPES = ['s3', 'r2', 'oss', 'cos', 'minio', 'other'];
const ENDPOINT_EXAMPLES = {
  r2: 'https://<account_id>.r2.cloudflarestorage.com',
  oss: 'https://oss-cn-hangzhou.aliyuncs.com',
  cos: 'https://cos.ap-guangzhou.myqcloud.com',
  minio: 'http://127.0.0.1:9000',
  other: 'https://s3.example.com',
};
const emptyPreview = () => ({ key: '', name: '', loading: false, error: '', data: null });

document.addEventListener('alpine:init', () => {
  Alpine.data('osm', () => ({
    // Preferences
    settings: { theme: store.get('osm.theme') || 'auto', language: '' },
    lang: systemLang(),
    langs: LANGS,
    // Config
    configPath: '', configError: '', configCreated: false, connections: [],
    // Location
    // A connection opens one bucket at its start folder (rootPrefix, "" or ending
    // in "/"); navigation stays inside that folder.
    conn: '', bucket: '', rootPrefix: '', prefix: '',
    connTypes: CONN_TYPES,
    // Listing
    entries: [], nextToken: '', loading: false, listError: '', listSeq: 0,
    filter: '', sortKey: 'name', sortAsc: true,
    selected: [], lastClicked: null,
    // Preview, modal, tasks, toasts
    preview: emptyPreview(),
    modal: emptyModal(),
    tasks: {}, tasksOpen: true,
    toasts: [], toastSeq: 0,
    dropHint: false,
    // Pane widths; drag is the pane being resized.
    widths: loadWidths(), drag: '',

    icon, fileKind,
    t(key, vars) { return translate(this.lang, key, vars); },

    async init() {
      this.applyTheme();
      // Items hidden by the filter must not stay selected: Delete would remove
      // objects the user can no longer see.
      this.$watch('filter', () => {
        const visible = new Set(this.visibleEntries.map((e) => e.key));
        this.selected = this.selected.filter((k) => visible.has(k));
      });
      try {
        await waitForWails();
      } catch (e) {
        this.configError = this.t('err.runtime');
        return;
      }
      // Settle the language before loading the config: a first start writes the
      // config template in that language.
      try {
        const s = await api.GetSettings();
        this.settings = { theme: s.theme, language: s.language };
      } catch (e) { /* keep defaults */ }
      this.applyTheme();
      this.applyLanguage();
      await api.ApplyLanguage(this.lang);

      window.runtime.EventsOn('task', (tk) => this.onTask(tk));
      window.runtime.OnFileDrop((x, y, paths) => {
        this.dropHint = false;
        if (!this.modal.type) this.uploadPaths(paths); // never replace an open dialog
      }, false);
      // OnFileDrop has no enter/leave events; use the HTML drag events for the overlay.
      let depth = 0;
      window.addEventListener('dragenter', (e) => {
        if (e.dataTransfer?.types?.includes('Files')) { depth++; this.dropHint = !!this.bucket && !this.modal.type; }
      });
      window.addEventListener('dragleave', () => { if (--depth <= 0) { depth = 0; this.dropHint = false; } });
      window.addEventListener('drop', () => { depth = 0; this.dropHint = false; });
      await this.reloadConfig(false);
    },

    // ---------- Preferences ----------
    applyTheme() {
      const th = this.settings.theme;
      const root = document.documentElement;
      if (th === 'light' || th === 'dark') root.dataset.theme = th;
      else delete root.dataset.theme;
      store.set('osm.theme', th);
    },
    applyLanguage() {
      this.lang = this.settings.language || systemLang();
      document.documentElement.lang = this.lang;
      document.title = this.t('app.title');
    },
    async saveSettings() {
      try {
        const s = await api.SaveSettings(this.settings, systemLang());
        this.settings = { theme: s.theme, language: s.language };
      } catch (e) {
        this.toast(errText(e), 'err');
      }
    },
    setTheme(th) {
      this.settings.theme = th;
      this.applyTheme();
      this.saveSettings();
    },
    setLanguage(l) {
      this.settings.language = l;
      this.applyLanguage();
      this.saveSettings();
    },

    // ---------- Layout ----------
    startDrag(which, ev) {
      if (ev.button !== 0 || this.drag) return;
      const el = this.$refs[which];
      const css = getComputedStyle(el); // min/max-width resolve to pixels
      const lo = parseFloat(css.minWidth), hi = parseFloat(css.maxWidth);
      const startX = ev.clientX, startW = el.getBoundingClientRect().width;
      const dir = which === 'preview' ? -1 : 1; // the preview grows to the left
      this.drag = which;
      const move = (e) => {
        if (!(e.buttons & 1)) return up(); // released outside the window
        if (e.clientX === startX && !this.widths[which]) return;
        this.widths[which] = Math.round(Math.min(hi, Math.max(lo, startW + dir * (e.clientX - startX))));
      };
      const up = () => {
        window.removeEventListener('mousemove', move);
        window.removeEventListener('mouseup', up);
        this.drag = '';
        store.set('osm.widths', JSON.stringify(this.widths));
      };
      window.addEventListener('mousemove', move);
      window.addEventListener('mouseup', up);
    },
    resetWidth(which) {
      this.widths[which] = null;
      store.set('osm.widths', JSON.stringify(this.widths));
    },

    // ---------- Config ----------
    async reloadConfig(manual = true) {
      await this.applyState(await api.LoadConfig());
      if (!this.configError && manual) this.toast(this.t('cfg.reloaded'), 'ok');
    },
    // applyState shows a (re)loaded config. The open connection stays open, at
    // the same folder, unless it was removed or now points somewhere else.
    async applyState(st) {
      this.configPath = st.configPath;
      this.configError = st.error;
      this.configCreated = st.created;
      this.connections = st.connections || [];
      const c = this.connInfo;
      if (c && c.bucket === this.bucket && c.prefix === this.rootPrefix) {
        await this.go(this.prefix);
      } else if (c) {
        await this.selectConn(c.name);
      } else {
        this.leaveConn();
      }
    },
    async openConfig() {
      try { await api.OpenConfig(); } catch (e) { this.toast(errText(e), 'err'); }
    },
    get connInfo() { return this.connections.find((c) => c.name === this.conn); },
    connLocation(c) { return c.bucket + (c.prefix ? '/' + c.prefix.slice(0, -1) : ''); },
    get rootLabel() { return this.connInfo ? this.connLocation(this.connInfo) : this.bucket; },
    endpointPlaceholder(type) { return ENDPOINT_EXAMPLES[type] || this.t('conn.endpointOptional'); },

    // ---------- Connection editor ----------
    async openConnEditor(name = '') {
      let form = {
        name: '', type: 's3', endpoint: '', region: '', bucket: '', prefix: '', accessKeyId: '',
        secretAccessKey: '', sessionToken: '', pathStyle: '', hasSecret: false, hasToken: false, secretsFrom: '',
      };
      if (name) {
        try {
          const f = await api.GetConnection(name);
          // Stored secrets never come back from the backend; empty fields keep them.
          form = { ...f, secretAccessKey: '', sessionToken: '', secretsFrom: name };
        } catch (e) { this.toast(errText(e), 'err'); return; }
      }
      this.openModal('conn', name);
      Object.assign(this.modal, { form, advanced: !!(form.region || form.pathStyle || form.hasToken) });
    },
    duplicateConn() {
      const m = this.modal;
      m.form = { ...m.form, name: this.t('conn.copyOf', { name: m.key }) };
      m.key = ''; m.test = null; m.error = '';
    },
    async testConn() {
      const m = this.modal;
      m.testing = true; m.test = null; m.error = '';
      try {
        await api.TestConnection(m.form);
        const prefix = m.form.prefix.trim().replace(/^\/+|\/+$/g, '');
        m.test = { ok: true, text: this.t('conn.testOk', { loc: m.form.bucket.trim() + (prefix ? '/' + prefix : '') }) };
      } catch (e) {
        m.test = { ok: false, text: errText(e) };
      } finally {
        m.testing = false;
      }
    },
    askDeleteConn(name) { this.openModal('connDelete', name); },

    // ---------- Navigation ----------
    async selectConn(name) {
      const c = this.connections.find((x) => x.name === name);
      if (!c) return;
      this.conn = name; this.bucket = c.bucket; this.rootPrefix = c.prefix;
      this.closePreview();
      await this.go(c.prefix);
    },
    // leaveConn goes back to the choice of a connection. Every request to the
    // storage stands alone, so there is nothing to close; running tasks go on.
    leaveConn() {
      this.listSeq++; // ignore a listing still running
      this.conn = ''; this.bucket = ''; this.rootPrefix = ''; this.prefix = '';
      this.entries = []; this.nextToken = ''; this.loading = false; this.listError = '';
      this.selected = []; this.filter = ''; this.lastClicked = null;
      this.closePreview();
    },
    disconnect(name) {
      this.leaveConn();
      this.toast(this.t('conn.disconnected', { name }), 'ok');
    },
    // Breadcrumbs below the start folder (the root crumb shows bucket/start folder).
    get crumbs() {
      const parts = this.prefix.slice(this.rootPrefix.length).split('/');
      parts.pop(); // prefix ends with "/"
      return parts.map((name, i) => ({ name: name || '(empty)', prefix: this.rootPrefix + parts.slice(0, i + 1).join('/') + '/' }));
    },
    async go(prefix) {
      if (!prefix.startsWith(this.rootPrefix)) prefix = this.rootPrefix; // never above the start folder
      this.prefix = prefix;
      this.selected = []; this.filter = ''; this.lastClicked = null;
      await this.load(false);
      this.$refs.tableWrap?.scrollTo?.(0, 0);
    },
    up() {
      if (this.prefix === this.rootPrefix) return;
      const parts = this.prefix.split('/');
      parts.pop(); parts.pop();
      this.go(parts.length ? parts.join('/') + '/' : '');
    },
    refresh() { if (this.bucket) this.load(false); },
    loadMore() { this.load(true); },
    async load(more) {
      const seq = ++this.listSeq;
      const { conn, bucket, prefix } = this;
      const token = more ? this.nextToken : '';
      this.loading = true; this.listError = '';
      if (!more) { this.nextToken = ''; }
      try {
        const page = await api.List(conn, bucket, prefix, token);
        if (seq !== this.listSeq) return; // navigated elsewhere meanwhile
        this.entries = more ? this.entries.concat(page.entries) : page.entries;
        this.nextToken = page.nextToken;
        const keys = new Set(this.entries.map((e) => e.key));
        this.selected = this.selected.filter((k) => keys.has(k));
      } catch (e) {
        if (seq === this.listSeq) { this.listError = errText(e); if (!more) this.entries = []; }
      } finally {
        if (seq === this.listSeq) this.loading = false;
      }
    },

    // ---------- Listing ----------
    get visibleEntries() {
      const f = this.filter.trim().toLowerCase();
      const list = f ? this.entries.filter((e) => e.name.toLowerCase().includes(f)) : this.entries.slice();
      const k = this.sortKey, dir = this.sortAsc ? 1 : -1;
      return list.sort((a, b) => {
        if (a.isDir !== b.isDir) return a.isDir ? -1 : 1; // folders first
        if (k === 'size') return ((a.size || 0) - (b.size || 0)) * dir;
        return String(a[k] || '').localeCompare(String(b[k] || ''), undefined, { numeric: true }) * dir;
      });
    },
    sortBy(k) {
      if (this.sortKey === k) this.sortAsc = !this.sortAsc;
      else { this.sortKey = k; this.sortAsc = true; }
    },
    sortMark(k) { return this.sortKey === k ? (this.sortAsc ? '↑' : '↓') : ''; },

    // ---------- Selection ----------
    isSelected(key) { return this.selected.includes(key); },
    toggle(key) {
      this.selected = this.isSelected(key) ? this.selected.filter((k) => k !== key) : this.selected.concat(key);
      this.lastClicked = key;
    },
    get allChecked() { const v = this.visibleEntries; return v.length > 0 && v.every((e) => this.isSelected(e.key)); },
    get someChecked() { return this.selected.length > 0 && !this.allChecked; },
    toggleAll(on) { this.selected = on ? this.visibleEntries.map((e) => e.key) : []; },
    get selectedFiles() { return this.selected.filter((k) => !k.endsWith('/')); },
    clickRow(e, ev) {
      if (ev.metaKey || ev.ctrlKey) return this.toggle(e.key);
      if (ev.shiftKey && this.lastClicked) {
        const keys = this.visibleEntries.map((x) => x.key);
        const a = keys.indexOf(this.lastClicked), b = keys.indexOf(e.key);
        if (a >= 0 && b >= 0) {
          const range = keys.slice(Math.min(a, b), Math.max(a, b) + 1);
          this.selected = Array.from(new Set(this.selected.concat(range)));
          return;
        }
      }
      this.selected = [e.key];
      this.lastClicked = e.key;
      if (!e.isDir && this.preview.key && this.preview.key !== e.key) this.showPreview(e);
    },
    openEntry(e) {
      if (e.isDir) this.go(e.key);
      else this.showPreview(e);
    },
    onKey(ev) {
      const tag = ev.target.tagName;
      // Only text fields swallow shortcuts; a focused checkbox or button must not.
      const typing = tag === 'TEXTAREA' || tag === 'SELECT' || (tag === 'INPUT' && !['checkbox', 'radio', 'button'].includes(ev.target.type));
      const mod = ev.metaKey || ev.ctrlKey;
      if (ev.key === 'Enter' && this.modal.type && !['TEXTAREA', 'SELECT', 'BUTTON'].includes(tag)) { ev.preventDefault(); this.confirmModal(); return; }
      if (ev.key === 'Escape') {
        if (this.modal.type) this.closeModal();
        else if (this.preview.key) this.closePreview();
        else if (typing && this.filter) this.filter = '';
        else this.selected = [];
        return;
      }
      if (ev.key === 'F5' || (mod && ev.key === 'r')) { ev.preventDefault(); this.refresh(); return; }
      if (typing || this.modal.type || !this.bucket) return;
      if (mod && ev.key === 'f') { ev.preventDefault(); this.$refs.filter?.focus(); }
      else if ((ev.key === 'Delete' || (ev.metaKey && ev.key === 'Backspace')) && this.selected.length) this.openModal('delete');
      else if (ev.key === 'Backspace' && this.prefix !== this.rootPrefix) this.up();
      else if (mod && ev.key === 'a') { ev.preventDefault(); this.toggleAll(true); }
    },

    // ---------- Preview ----------
    async showPreview(e) {
      this.preview = { key: e.key, name: e.name, loading: true, error: '', data: null };
      const p = this.preview; // an answer for a preview closed meanwhile goes nowhere
      try {
        p.data = await api.Preview(this.conn, this.bucket, p.key);
      } catch (err) {
        p.error = errText(err);
      } finally {
        p.loading = false;
      }
    },
    closePreview() { this.preview = emptyPreview(); },

    // ---------- Upload (check for overwrites first) ----------
    async pickUpload(folder) {
      try {
        const paths = await api.PickPaths(folder);
        if (paths?.length) await this.uploadPaths(paths);
      } catch (e) { this.toast(errText(e), 'err'); }
    },
    async uploadPaths(paths) {
      if (!this.bucket) { this.toast(this.t('toast.needBucket'), 'err'); return; }
      if (!paths?.length) return;
      const { conn, bucket, prefix } = this;
      try {
        const check = await api.CheckUpload(conn, bucket, prefix, paths);
        if (check.conflicts.length || check.incomplete) {
          this.openModal('overwrite');
          Object.assign(this.modal, { check, paths, target: { conn, bucket, prefix } });
          return;
        }
        await api.UploadPaths(conn, bucket, prefix, paths, 'overwrite'); // nothing to overwrite
      } catch (e) { this.toast(errText(e), 'err'); }
    },

    async download(keys) {
      if (!keys.length) return;
      try { await api.Download(this.conn, this.bucket, keys); } catch (e) { this.toast(errText(e), 'err'); }
    },

    // ---------- Modals ----------
    openModal(type, key = '') {
      if (!type) return;
      document.activeElement?.blur?.(); // so Enter does not re-trigger the button that opened the modal
      this.modal = { ...emptyModal(), type, key, value: type === 'link' ? 3600 : '' };
    },
    closeModal() { this.modal = emptyModal(); },
    // choice is used by the overwrite dialog: 'skip' (the default, also on Enter) or 'overwrite'.
    async confirmModal(choice = 'skip') {
      const m = this.modal;
      if (m.busy || m.result) return;
      m.busy = true; m.error = '';
      try {
        if (m.type === 'mkdir') {
          await api.CreateFolder(this.conn, this.bucket, this.prefix, m.value);
          this.closeModal();
          this.toast(this.t('toast.folderCreated'), 'ok');
          this.refresh();
        } else if (m.type === 'delete') {
          const keys = this.selected.slice();
          await api.Delete(this.conn, this.bucket, this.prefix, keys);
          if (keys.includes(this.preview.key)) this.closePreview();
          this.selected = [];
          this.closeModal();
        } else if (m.type === 'link') {
          const r = await api.CopyLink(this.conn, this.bucket, m.key, Number(m.value));
          m.result = r.url;
          if (r.copied) this.toast(this.t('toast.linkCopied'), 'ok');
          else m.error = this.t('link.clipFail');
        } else if (m.type === 'conn') {
          const st = await api.SaveConnection(m.key, m.form);
          const name = m.form.name.trim();
          const open = m.key === this.conn && m.key !== name; // the open one was renamed
          this.closeModal();
          await this.applyState(st);
          // Open a new connection; editing another one does not leave this page.
          if (!m.key || open) await this.selectConn(name);
          this.toast(this.t('conn.saved'), 'ok');
        } else if (m.type === 'connDelete') {
          const st = await api.DeleteConnection(m.key);
          this.closeModal();
          await this.applyState(st);
          this.toast(this.t('conn.deleted'), 'ok');
        } else if (m.type === 'overwrite') {
          const { conn, bucket, prefix } = m.target;
          await api.UploadPaths(conn, bucket, prefix, m.paths, choice === 'overwrite' ? 'overwrite' : 'skip');
          this.closeModal();
        }
      } catch (e) {
        m.error = errText(e);
      } finally {
        m.busy = false;
      }
    },

    // ---------- Tasks ----------
    onTask(tk) {
      const prev = this.tasks[tk.id];
      this.tasks = { ...this.tasks, [tk.id]: tk };
      if (tk.status === 'running' || prev?.status === tk.status) return;
      // Task finished: notify, and refresh the listing if it changed.
      const here = tk.conn === this.conn && tk.bucket === this.bucket;
      if (tk.status === 'done') {
        this.toast(this.t({ upload: 'toast.uploadDone', download: 'toast.downloadDone', delete: 'toast.deleteDone' }[tk.kind], { t: tk.title }), 'ok');
      } else if (tk.status === 'error') {
        this.toast(this.t('toast.failed', { kind: this.t('task.' + tk.kind), err: tk.error }), 'err');
      }
      if (here && tk.kind !== 'download') this.refresh();
    },
    get taskList() { return Object.values(this.tasks).sort((a, b) => Number(b.id.slice(1)) - Number(a.id.slice(1))); },
    get runningCount() { return this.taskList.filter((x) => x.status === 'running').length; },
    cancelTask(id) { api.CancelTask(id); },
    clearTasks() {
      const keep = {};
      for (const x of this.taskList) if (x.status === 'running') keep[x.id] = x;
      this.tasks = keep;
    },
    pct(tk) { return tk.total > 0 ? Math.min(100, (tk.done / tk.total) * 100) : (tk.status === 'running' ? 0 : 100); },
    taskText(tk) {
      const files = tk.files > 1 ? ' · ' + this.t('task.files', { n: tk.files }) : '';
      const skipped = tk.skipped ? ' · ' + this.t('task.skipped', { n: tk.skipped }) : '';
      if (tk.status !== 'running') return this.t('task.' + tk.status) + files + skipped;
      const progress = tk.unit === 'bytes'
        ? `${this.fmtSize(tk.done)} / ${this.fmtSize(tk.total)}`
        : (tk.total ? `${tk.done} / ${tk.total}` : this.t('task.counting'));
      return progress + (tk.unit === 'bytes' ? files + skipped : '');
    },

    // ---------- Helpers ----------
    toast(text, kind = 'info') {
      const id = ++this.toastSeq;
      this.toasts = this.toasts.concat({ id, text, kind }).slice(-4);
      setTimeout(() => { this.toasts = this.toasts.filter((x) => x.id !== id); }, kind === 'err' ? 8000 : 3000);
    },
    fmtSize(n) {
      if (n == null || isNaN(n)) return '';
      const u = ['B', 'KB', 'MB', 'GB', 'TB'];
      let i = 0;
      while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
      return (i === 0 ? n : n.toFixed(n < 10 ? 2 : 1)) + ' ' + u[i];
    },
  }));
});
