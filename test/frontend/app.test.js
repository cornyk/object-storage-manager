// The UI logic in app.js: what each action asks of the backend, and what the
// page shows when answers come late, fail, or belong to another page.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { load, plain, settle, deferred, element, key } = require('./harness.js');

const CONNS = [
  { name: 'a', type: 's3', bucket: 'photos', prefix: 'me/', endpoint: '' },
  { name: 'b', type: 'r2', bucket: 'docs', prefix: '', endpoint: '' },
];
const state = (connections = CONNS, more = {}) => ({ configPath: '/c.yaml', error: '', created: false, connections, ...more });
const file = (name, size = 1, prefix = 'me/') => ({ key: prefix + name, name, size, isDir: false, modified: '2026-01-01' });
const dir = (name, prefix = 'me/') => ({ key: prefix + name + '/', name, isDir: true });
const PAGE = { entries: [file('b10.txt', 5), file('b2.txt', 9), dir('zoo')], nextToken: '' };

// start loads the page up to the list of connections.
async function start(backend = {}, options = {}) {
  const p = load({
    ...options,
    backend: {
      GetSettings: () => ({ theme: 'dark', language: 'en' }), ApplyLanguage: () => null, LoadConfig: () => state(),
      SaveSettings: (s) => s, List: () => PAGE, ...backend,
    },
  });
  const ready = p.ui.init();
  await p.advance(100);
  await ready;
  return p;
}
async function open(backend, options) {
  const p = await start(backend, options);
  await p.ui.selectConn('a');
  return p;
}

test('start: settings, language before the config, no connection opened', async () => {
  const p = await start({ LoadConfig: () => state([CONNS[0]]) });
  assert.deepEqual(p.calls.map((c) => c[0]), ['GetSettings', 'ApplyLanguage', 'LoadConfig']);
  assert.deepEqual(p.called('ApplyLanguage'), [['en']]);
  assert.equal(p.ui.conn, '', 'a single connection must not open by itself');
  assert.equal(p.root.dataset.theme, 'dark');
  assert.equal(p.root.lang, 'en');
  assert.equal(p.document.title, p.ui.t('app.title'));
  assert.deepEqual(p.toasts(), []);
});

test('start without the Wails runtime, and with a slow one', async () => {
  const p = load({ runtime: false });
  const ready = p.ui.init();
  await p.advance(6000);
  await ready;
  assert.equal(p.ui.configError, p.ui.t('err.runtime'));

  const q = load({ runtime: false, backend: { GetSettings: () => Promise.reject('x'), ApplyLanguage: () => null, LoadConfig: () => state() } });
  const later = q.ui.init();
  await q.advance(500);
  q.connectRuntime();
  await q.advance(100);
  await later;
  assert.equal(q.ui.connections.length, 2, 'unreadable settings must not stop the start');
});

test('preferences are applied, stored and saved', async () => {
  const p = await start();
  p.ui.setTheme('auto');
  assert.equal('theme' in p.root.dataset, false);
  assert.equal(p.storage['osm.theme'], 'auto');
  p.ui.setLanguage('zh-TW');
  await settle();
  assert.equal(p.ui.lang, 'zh-TW');
  assert.deepEqual(p.called('SaveSettings').at(-1), [{ theme: 'auto', language: 'zh-TW' }, 'en']);
  p.backend.SaveSettings = () => Promise.reject('read-only disk');
  p.ui.setTheme('light');
  await settle();
  assert.deepEqual(p.toasts(), ['err: read-only disk']);
  assert.equal(p.root.dataset.theme, 'light');
});

test('navigation stays inside the start folder', async () => {
  const p = await open();
  const { ui } = p;
  assert.deepEqual(p.called('List'), [['a', 'photos', 'me/', '']]);
  assert.deepEqual([ui.rootLabel, plain(ui.crumbs)], ['photos/me', []]);
  await ui.go('me/x/y/');
  assert.deepEqual(plain(ui.crumbs), [{ name: 'x', prefix: 'me/x/' }, { name: 'y', prefix: 'me/x/y/' }]);
  ui.up();
  assert.equal(ui.prefix, 'me/x/');
  ui.up();
  ui.up();
  await settle();
  assert.equal(ui.prefix, 'me/', 'up must stop at the start folder');
  await ui.go('other/');
  assert.equal(ui.prefix, 'me/');
  await ui.selectConn('gone');
  assert.equal(ui.conn, 'a');
});

test('listing: an answer for a folder that was left is ignored', async () => {
  const p = await open();
  const slow = deferred();
  p.backend.List = (c, b, prefix) => (prefix === 'me/slow/' ? slow.promise : { entries: [file('new')], nextToken: 't1' });
  p.ui.go('me/slow/');
  await p.ui.go('me/x/');
  slow.resolve({ entries: [file('old')], nextToken: '' });
  await settle();
  assert.deepEqual(p.ui.entries.map((e) => e.name), ['new']);
  assert.equal(p.ui.loading, false);

  p.backend.List = (c, b, prefix, token) => ({ entries: [file('more' + token)], nextToken: '' });
  p.ui.loadMore();
  await settle();
  assert.deepEqual(p.ui.entries.map((e) => e.name), ['new', 'moret1']);

  p.backend.List = () => Promise.reject('denied');
  p.ui.refresh();
  await settle();
  assert.deepEqual([p.ui.listError, p.ui.entries.length, p.ui.loading], ['denied', 0, false]);
});

test('disconnect: back to the choice, a listing still running is ignored', async () => {
  const p = await open();
  const slow = deferred();
  p.backend.List = () => slow.promise;
  p.ui.refresh();
  p.ui.disconnect('a');
  slow.resolve(PAGE);
  await settle();
  assert.deepEqual([p.ui.conn, p.ui.bucket, p.ui.entries.length, p.ui.loading], ['', '', 0, false]);
  assert.deepEqual(p.toasts(), ['ok: ' + p.ui.t('conn.disconnected', { name: 'a' })]);
  const n = p.calls.length;
  p.ui.refresh();
  assert.equal(p.calls.length, n, 'nothing to refresh');
});

test('reloading the config keeps the folder, follows changes, leaves what is gone', async () => {
  const p = await open();
  const { ui } = p;
  await ui.go('me/x/');
  await ui.reloadConfig();
  assert.deepEqual([ui.conn, ui.prefix, p.toasts()], ['a', 'me/x/', ['ok: ' + ui.t('cfg.reloaded')]]);
  await ui.applyState(state([{ ...CONNS[0], bucket: 'other' }]));
  assert.deepEqual([ui.bucket, ui.prefix], ['other', 'me/']);
  await ui.applyState(state([CONNS[1]]));
  assert.deepEqual([ui.conn, ui.bucket], ['', '']);
  p.backend.LoadConfig = () => state(null, { error: 'line 3: bad' });
  const toasts = p.toasts().length;
  await ui.reloadConfig();
  assert.deepEqual([ui.configError, ui.connections.length, p.toasts().length], ['line 3: bad', 0, toasts]);
  p.backend.OpenConfig = () => Promise.reject(new Error('no editor'));
  await ui.openConfig();
  assert.equal(p.toasts().at(-1), 'err: no editor');
});

test('sorting and filtering; what the filter hides is not selected', async () => {
  const p = await open();
  const { ui } = p;
  const names = () => ui.visibleEntries.map((e) => e.name);
  assert.deepEqual(names(), ['zoo', 'b2.txt', 'b10.txt'], 'folders first, numbers by value');
  ui.sortBy('size');
  assert.deepEqual([names(), ui.sortMark('size'), ui.sortMark('name')], [['zoo', 'b10.txt', 'b2.txt'], '↑', '']);
  ui.sortBy('size');
  assert.deepEqual([names(), ui.sortMark('size')], [['zoo', 'b2.txt', 'b10.txt'], '↓']);
  ui.toggleAll(true);
  assert.equal(ui.allChecked, true);
  ui.filter = ' B10';
  p.watchers.filter();
  assert.deepEqual([names(), plain(ui.selected)], [['b10.txt'], ['me/b10.txt']]);
});

test('selection with the mouse', async () => {
  const p = await open();
  const { ui } = p;
  const [zoo, b2, b10] = ui.visibleEntries;
  ui.clickRow(zoo, {});
  ui.clickRow(b10, { shiftKey: true });
  assert.equal(ui.selected.length, 3);
  assert.deepEqual(plain(ui.selectedFiles), ['me/b2.txt', 'me/b10.txt']);
  ui.clickRow(b2, { ctrlKey: true });
  assert.deepEqual([ui.isSelected(b2.key), ui.someChecked, ui.allChecked], [false, true, false]);
  ui.toggleAll(false);
  ui.clickRow(b2, {});
  assert.deepEqual(plain(ui.selected), ['me/b2.txt']);
});

test('preview: an answer for a closed or replaced preview goes nowhere', async () => {
  const p = await open();
  const answers = { 'me/b2.txt': deferred(), 'me/b10.txt': deferred() };
  p.backend.Preview = (c, b, k) => answers[k].promise;
  const [zoo, b2, b10] = p.ui.visibleEntries;
  p.ui.openEntry(b2);
  p.ui.clickRow(b10, {}); // the open preview follows the selection
  answers['me/b2.txt'].resolve({ kind: 'text', text: 'two' });
  await settle();
  assert.deepEqual([p.ui.preview.name, p.ui.preview.data, p.ui.preview.loading], ['b10.txt', null, true]);
  answers['me/b10.txt'].reject('too big');
  await settle();
  assert.deepEqual([p.ui.preview.error, p.ui.preview.loading], ['too big', false]);
  p.ui.closePreview();
  p.ui.openEntry(zoo);
  assert.deepEqual([p.ui.prefix, p.ui.preview.key], ['me/zoo/', '']);
});

test('upload: asks before overwriting and keeps the folder it was for', async () => {
  const p = await open({ CheckUpload: () => ({ conflicts: [], incomplete: false }), UploadPaths: () => null });
  const { ui } = p;
  await ui.uploadPaths(['/x']);
  assert.deepEqual(p.called('UploadPaths'), [['a', 'photos', 'me/', ['/x'], 'overwrite']]);
  for (const [check, choice, want] of [
    [{ conflicts: ['x'], incomplete: false }, undefined, 'skip'],
    [{ conflicts: [], incomplete: true }, 'overwrite', 'overwrite'],
  ]) {
    p.backend.CheckUpload = () => check;
    await ui.uploadPaths(['/y']);
    assert.equal(ui.modal.type, 'overwrite');
    ui.prefix = 'me/elsewhere/';
    await ui.confirmModal(choice);
    assert.deepEqual(p.called('UploadPaths').at(-1), ['a', 'photos', 'me/', ['/y'], want]);
    assert.equal(ui.modal.type, '');
    ui.prefix = 'me/';
  }
  p.backend.CheckUpload = () => Promise.reject('offline');
  p.backend.PickPaths = () => ['/z'];
  await ui.pickUpload(true);
  assert.deepEqual([p.called('PickPaths'), p.toasts().at(-1)], [[[true]], 'err: offline']);
  p.backend.PickPaths = () => null; // cancelled
  const n = p.calls.length;
  await ui.pickUpload(false);
  assert.equal(p.calls.length, n + 1);
  p.backend.PickPaths = () => Promise.reject('no dialog');
  await ui.pickUpload(false);
  assert.equal(p.toasts().at(-1), 'err: no dialog');
  ui.disconnect('a');
  await ui.uploadPaths(['/x']);
  assert.equal(p.toasts().at(-1), 'err: ' + ui.t('toast.needBucket'));
});

test('dropping files: the overlay, and never over an open dialog', async () => {
  const p = await open({ CheckUpload: () => ({ conflicts: [], incomplete: false }), UploadPaths: () => null });
  const files = { dataTransfer: { types: ['Files'] } };
  p.fire('dragenter', { dataTransfer: { types: ['text/plain'] } });
  assert.equal(p.ui.dropHint, false);
  p.fire('dragenter', files);
  p.fire('dragenter', files);
  p.fire('dragleave');
  assert.equal(p.ui.dropHint, true, 'still over a child element');
  p.fire('dragleave');
  assert.equal(p.ui.dropHint, false);
  p.fire('dragenter', files);
  p.fire('drop');
  p.drop(['/f']);
  await settle();
  assert.deepEqual([p.ui.dropHint, p.called('UploadPaths').length], [false, 1]);
  p.ui.openModal('mkdir');
  p.drop(['/f']);
  await settle();
  assert.equal(p.called('CheckUpload').length, 1);
});

test('dialogs: new folder, delete, link', async () => {
  const p = await open({ CreateFolder: () => null, Delete: () => null });
  const { ui } = p;
  ui.openModal('');
  assert.equal(ui.modal.type, '');
  ui.openModal('mkdir');
  ui.modal.value = 'new';
  await ui.confirmModal();
  assert.deepEqual(p.called('CreateFolder'), [['a', 'photos', 'me/', 'new']]);
  p.backend.CreateFolder = () => Promise.reject('exists');
  ui.openModal('mkdir');
  await ui.confirmModal();
  assert.deepEqual([ui.modal.type, ui.modal.error, ui.modal.busy], ['mkdir', 'exists', false]);

  p.backend.Preview = () => ({});
  await ui.showPreview(ui.entries[0]);
  ui.selected = ['me/b10.txt'];
  ui.openModal('delete');
  await ui.confirmModal();
  assert.deepEqual(p.called('Delete'), [['a', 'photos', 'me/', ['me/b10.txt']]]);
  assert.deepEqual([ui.preview.key, ui.selected.length, ui.modal.type], ['', 0, '']);

  p.backend.CopyLink = () => ({ url: 'https://x', copied: false });
  ui.openModal('link', 'me/b2.txt');
  await ui.confirmModal();
  await ui.confirmModal(); // Enter again: the link is already there
  assert.deepEqual(p.called('CopyLink'), [['a', 'photos', 'me/b2.txt', 3600]]);
  assert.deepEqual([ui.modal.result, ui.modal.error], ['https://x', ui.t('link.clipFail')]);
  p.backend.CopyLink = () => ({ url: 'https://x', copied: true });
  ui.openModal('link', 'me/b2.txt');
  await ui.confirmModal();
  assert.equal(p.toasts().at(-1), 'ok: ' + ui.t('toast.linkCopied'));
});

test('a dialog that is working does not start twice', async () => {
  const answer = deferred();
  const p = await open({ CreateFolder: () => answer.promise });
  p.ui.openModal('mkdir');
  p.ui.confirmModal();
  p.ui.confirmModal();
  answer.resolve(null);
  await settle();
  assert.equal(p.called('CreateFolder').length, 1);
});

test('connection editor: secrets stay in the backend, copy, test', async () => {
  const p = await start({ GetConnection: () => ({ name: 'a', type: 's3', bucket: ' photos ', prefix: '/me/', region: 'eu', pathStyle: '', hasSecret: true, hasToken: false }) });
  const { ui } = p;
  await ui.openConnEditor();
  assert.deepEqual([ui.modal.type, ui.modal.key, ui.modal.advanced], ['conn', '', false]);
  await ui.openConnEditor('a');
  assert.deepEqual([ui.modal.form.secretsFrom, ui.modal.form.secretAccessKey, ui.modal.advanced], ['a', '', true]);
  ui.duplicateConn();
  assert.deepEqual([ui.modal.key, ui.modal.form.name, ui.modal.form.secretsFrom], ['', ui.t('conn.copyOf', { name: 'a' }), 'a']);
  p.backend.TestConnection = () => null;
  await ui.testConn();
  assert.deepEqual(plain(ui.modal.test), { ok: true, text: ui.t('conn.testOk', { loc: 'photos/me' }) });
  p.backend.TestConnection = () => Promise.reject('no such bucket');
  await ui.testConn();
  assert.deepEqual([plain(ui.modal.test), ui.modal.testing], [{ ok: false, text: 'no such bucket' }, false]);
  ui.closeModal();
  p.backend.GetConnection = () => Promise.reject('gone');
  await ui.openConnEditor('a');
  assert.deepEqual([ui.modal.type, p.toasts().at(-1)], ['', 'err: gone']);
  assert.notEqual(ui.endpointPlaceholder('r2'), ui.endpointPlaceholder('s3'));
});

test('saving connections: new ones open, edited ones only if they were open', async () => {
  const p = await open({ GetConnection: (name) => ({ name, bucket: '', prefix: '' }), SaveConnection: () => state() });
  const { ui } = p;
  await ui.openConnEditor('b');
  await ui.confirmModal();
  assert.equal(ui.conn, 'a', 'editing b must not open it');
  await ui.openConnEditor();
  ui.modal.form.name = ' b ';
  await ui.confirmModal();
  assert.equal(ui.conn, 'b');
  p.backend.SaveConnection = () => state([CONNS[0], { ...CONNS[1], name: 'b2' }]);
  await ui.openConnEditor('b');
  ui.modal.form.name = 'b2';
  await ui.confirmModal();
  assert.equal(ui.conn, 'b2', 'a renamed connection stays open');
  p.backend.DeleteConnection = () => state([CONNS[0]]);
  ui.askDeleteConn('b2');
  await ui.confirmModal();
  assert.deepEqual([p.called('DeleteConnection'), ui.conn], [[['b2']], '']);
});

test('tasks: one message when it ends, and a refresh where it changed something', async () => {
  const p = await open();
  const { ui } = p;
  const task = (more) => ({ id: 't1', kind: 'upload', title: 'x', status: 'running', conn: 'a', bucket: 'photos', done: 512, total: 2048, unit: 'bytes', files: 2, skipped: 1, ...more });
  const lists = () => p.called('List').length;
  const n = lists();
  p.emit('task', task());
  assert.deepEqual([ui.runningCount, ui.pct(ui.taskList[0]), p.toasts().length, lists()], [1, 25, 0, n]);
  assert.equal(ui.taskText(ui.taskList[0]), `512 B / 2.00 KB · ${ui.t('task.files', { n: 2 })} · ${ui.t('task.skipped', { n: 1 })}`);
  p.emit('task', task({ status: 'done' }));
  p.emit('task', task({ status: 'done' }));
  assert.deepEqual([p.toasts().length, lists()], [1, n + 1]);
  assert.ok(ui.taskText(ui.taskList[0]).startsWith(ui.t('task.done')));
  p.emit('task', task({ id: 't10', status: 'done', kind: 'download' }));
  p.emit('task', task({ id: 't9', status: 'error', conn: 'b', error: 'disk full' }));
  p.emit('task', task({ id: 't8', status: 'cancelled' }));
  assert.ok(ui.taskText(ui.tasks.t8).startsWith('Cancelled'));
  assert.equal(lists(), n + 2, 'only the cancelled upload changed this folder');
  assert.equal(p.toasts().at(-1), 'err: ' + ui.t('toast.failed', { kind: ui.t('task.upload'), err: 'disk full' }));
  assert.deepEqual(plain(ui.taskList.map((t) => t.id)), ['t10', 't9', 't8', 't1']);
  p.emit('task', task({ id: 't11', kind: 'delete', unit: 'objects', total: 0 }));
  assert.deepEqual([ui.taskText(ui.taskList[0]), ui.pct(ui.taskList[0])], [ui.t('task.counting'), 0]);
  p.emit('task', task({ id: 't11', kind: 'delete', unit: 'objects', done: 3, total: 4 }));
  assert.equal(ui.taskText(ui.taskList[0]), '3 / 4');
  assert.equal(ui.pct({ total: 0, status: 'done' }), 100);
  ui.clearTasks();
  assert.deepEqual(plain(Object.keys(ui.tasks)), ['t11']);
  p.backend.CancelTask = () => null;
  ui.cancelTask('t11');
  assert.deepEqual(p.called('CancelTask'), [['t11']]);
});

test('download', async () => {
  const p = await open({ Download: () => null });
  await p.ui.download([]);
  await p.ui.download(['me/b2.txt']);
  assert.deepEqual(p.called('Download'), [['a', 'photos', ['me/b2.txt']]]);
  p.backend.Download = () => Promise.reject('no folder');
  await p.ui.download(['me/b2.txt']);
  assert.deepEqual(p.toasts(), ['err: no folder']);
});

test('keyboard', async () => {
  const p = await open();
  const { ui } = p;
  const press = (k, props) => { const ev = key(k, props); ui.onKey(ev); return ev; };
  p.refs.filter = element();
  press('f', { ctrlKey: true });
  assert.equal(p.refs.filter.focused, 1);
  press('a', { metaKey: true });
  assert.equal(ui.selected.length, 3);
  press('a', { metaKey: true, target: { tagName: 'INPUT', type: 'text' } });
  press('Delete', { target: { tagName: 'INPUT', type: 'text' } });
  assert.equal(ui.modal.type, '', 'Delete in a text field edits the text');
  press('Delete', { target: { tagName: 'INPUT', type: 'checkbox' } });
  assert.equal(ui.modal.type, 'delete');
  press('Backspace');
  press('Escape');
  assert.deepEqual([ui.modal.type, ui.selected.length], ['', 3]);
  press('a', { metaKey: true });
  assert.equal(ui.modal.type, '', 'only Cmd+Backspace deletes');
  press('Backspace', { metaKey: true });
  assert.deepEqual([ui.modal.type, ui.prefix], ['delete', 'me/']);
  press('Escape');
  press('Escape');
  assert.equal(ui.selected.length, 0);
  press('Delete');
  assert.equal(ui.modal.type, '', 'nothing selected');
  ui.filter = 'x';
  press('Escape', { target: { tagName: 'INPUT', type: 'text' } });
  assert.equal(ui.filter, '');
  ui.preview.key = 'k';
  press('Escape');
  assert.equal(ui.preview.key, '');
  await ui.go('me/x/');
  press('Backspace');
  await settle();
  assert.equal(ui.prefix, 'me/');
  const n = p.called('List').length;
  assert.equal(press('F5').prevented, 1);
  press('r', { metaKey: true });
  assert.equal(p.called('List').length, n + 2);
  p.backend.CreateFolder = () => null;
  ui.openModal('mkdir');
  press('Enter', { target: { tagName: 'BUTTON' } });
  press('Enter', { target: { tagName: 'INPUT', type: 'text' } });
  await settle();
  assert.equal(p.called('CreateFolder').length, 1);
});

test('dragging a pane edge: limits, direction, reset, stored widths', async () => {
  const p = await start({}, { storage: { 'osm.widths': '{"side":250,"preview":-3,"x":1}' } });
  const { ui } = p;
  assert.deepEqual(plain(ui.widths), { side: 250, preview: null });
  const css = { minWidth: '180px', maxWidth: '400px' };
  p.refs.side = element({ width: 250, css });
  p.refs.preview = element({ width: 300, css });
  ui.startDrag('side', { button: 2, clientX: 0 });
  assert.equal(ui.drag, '', 'only the left button drags');
  ui.startDrag('side', { button: 0, clientX: 100 });
  ui.startDrag('preview', { button: 0, clientX: 100 });
  assert.equal(ui.drag, 'side');
  p.fire('mousemove', { buttons: 1, clientX: 130 });
  assert.equal(ui.widths.side, 280);
  p.fire('mousemove', { buttons: 1, clientX: 900 });
  assert.equal(ui.widths.side, 400);
  p.fire('mousemove', { buttons: 1, clientX: -900 });
  assert.equal(ui.widths.side, 180);
  p.fire('mouseup');
  assert.deepEqual([ui.drag, p.storage['osm.widths'], p.listening('mousemove')], ['', '{"side":180,"preview":null}', 0]);
  ui.startDrag('preview', { button: 0, clientX: 500 });
  p.fire('mousemove', { buttons: 1, clientX: 500 });
  assert.equal(ui.widths.preview, null, 'a click without moving changes nothing');
  p.fire('mousemove', { buttons: 1, clientX: 460 });
  assert.equal(ui.widths.preview, 340, 'the preview grows to the left');
  p.fire('mousemove', { buttons: 0, clientX: 0 }); // released outside the window
  assert.deepEqual([ui.drag, ui.widths.preview], ['', 340]);
  ui.resetWidth('preview');
  assert.equal(p.storage['osm.widths'], '{"side":180,"preview":null}');
  assert.deepEqual(plain(load({ storage: { 'osm.widths': '{oops' } }).ui.widths), { side: null, preview: null });
});

test('messages go away by themselves, errors later', async () => {
  const p = await start();
  for (let i = 0; i < 5; i++) p.ui.toast('m' + i);
  p.ui.toast('bad', 'err');
  assert.equal(p.ui.toasts.length, 4);
  await p.advance(3100);
  assert.deepEqual(p.toasts(), ['err: bad']);
  await p.advance(5000);
  assert.deepEqual(p.toasts(), []);
});

test('sizes, kinds and icons', async () => {
  const { ui } = load();
  const cases = [[0, '0 B'], [1023, '1023 B'], [1024, '1.00 KB'], [10240, '10.0 KB'], [5 * 1024 ** 4, '5.00 TB'], [null, ''], ['x', '']];
  for (const [n, want] of cases) assert.equal(ui.fmtSize(n), want);
  for (const [n, want] of [['a.JPG', 'image'], ['a.tar.gz', 'archive'], ['README', 'file'], ['a.unknown', 'file']]) assert.equal(ui.fileKind(n), want);
  assert.match(ui.icon('plus', 20), /^<svg.*20/);
  assert.equal(ui.icon('nope'), ui.icon('file'));
});
