'use strict';

const volumeSelect = document.querySelector('#volume');
const filesList = document.querySelector('#files');
const fileCount = document.querySelector('#file-count');
const statusLine = document.querySelector('#status');
const breadcrumbs = document.querySelector('#breadcrumbs');
const searchInput = document.querySelector('#search');
const sortSelect = document.querySelector('#sort');
const storageCapacity = document.querySelector('#storage-capacity');
const storageProgress = document.querySelector('#storage-progress');
const ejectButton = document.querySelector('#eject');
const uploadInput = document.querySelector('#upload-file');
const selectedFiles = document.querySelector('#selected-file');
const queuePanel = document.querySelector('#upload-queue');
const queueItems = document.querySelector('#queue-items');
const previewModal = document.querySelector('#preview-modal');
const previewImage = document.querySelector('#preview-image');
const previewError = document.querySelector('#preview-error');
const previewTitle = document.querySelector('#preview-title');
const previewSize = document.querySelector('#preview-size');
const previewDownload = document.querySelector('#preview-download');
const moveModal = document.querySelector('#move-modal');
const moveName = document.querySelector('#move-name');
const moveFolders = document.querySelector('#move-folders');
const moveBreadcrumbs = document.querySelector('#move-breadcrumbs');
const moveError = document.querySelector('#move-error');
const moveSave = document.querySelector('#move-save');

let currentPath = new URLSearchParams(location.search).get('path') || '';
let volumeIDs = [];
let entries = [];
let initialized = false;
let loadToken = 0;
let moveToken = 0;
let previewState = null;
let moveState = null;
let moveFolder = '';
let queue = [];
let processingQueue = false;

function setStatus(message) { statusLine.textContent = message; }
function el(tag, className, content) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (content !== undefined) node.textContent = content;
  return node;
}
function apiURL(endpoint, options = {}) {
  const url = new URL('/api/v1/' + endpoint, location.href);
  const volume = Object.prototype.hasOwnProperty.call(options, 'volume') ? options.volume : volumeSelect.value;
  const path = Object.prototype.hasOwnProperty.call(options, 'path') ? options.path : currentPath;
  url.searchParams.set('volume', volume);
  if (path !== null) url.searchParams.set('path', path);
  for (const [key, value] of Object.entries(options)) {
    if (key !== 'volume' && key !== 'path') url.searchParams.set(key, value);
  }
  return url;
}
function pageURL(volume, path) {
  const url = new URL('/', location.href);
  url.searchParams.set('volume', volume);
  if (path) url.searchParams.set('path', path);
  return url;
}
function writePageURL(replace = false) {
  const url = pageURL(volumeSelect.value, currentPath);
  history[replace ? 'replaceState' : 'pushState'](null, '', url);
}
function childPath(name, parent = currentPath) { return parent ? parent + '/' + name : name; }
function parentPath(value) { return value.split('/').slice(0, -1).join('/'); }
function formatBytes(value) {
  if (value < 1024) return value + ' Б';
  const units = ['КиБ', 'МиБ', 'ГиБ', 'ТиБ'];
  let amount = value;
  let index = -1;
  do { amount /= 1024; index++; } while (amount >= 1024 && index < units.length - 1);
  return amount.toFixed(1) + ' ' + units[index];
}
function formatDate(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleDateString('ru-RU', {day: '2-digit', month: 'short', year: 'numeric'});
}
function previewable(name) { return /\.(jpe?g|png|gif|webp)$/i.test(name); }
function errorText(error) {
  const message = error && error.message ? error.message : String(error);
  if (message.includes('USB volume is disconnected')) return 'USB-том отключён.';
  if (message.includes('USB volume is busy')) return 'USB-том занят. Завершите передачи и закройте открытые файлы.';
  if (message.includes('destination already exists')) return 'В папке назначения уже есть файл или папка с таким именем.';
  if (message.includes('destination folder does not exist')) return 'Папка назначения больше не существует.';
  return message;
}
async function request(url, options) {
  const response = await fetch(url, options);
  if (!response.ok) {
    const error = new Error((await response.text()).trim() || 'HTTP ' + response.status);
    error.status = response.status;
    throw error;
  }
  return response;
}

function renderBreadcrumbs() {
  breadcrumbs.replaceChildren();
  const list = el('ul');
  const parts = currentPath ? currentPath.split('/') : [];
  for (let index = 0; index <= parts.length; index++) {
    const target = parts.slice(0, index).join('/');
    const label = index ? parts[index - 1] : 'Корень';
    const item = el('li', index === parts.length ? 'is-active' : '');
    const link = el('a', '', label);
    link.href = pageURL(volumeSelect.value, target);
    if (index === parts.length) link.setAttribute('aria-current', 'page');
    link.addEventListener('click', event => {
      event.preventDefault();
      navigateTo(volumeSelect.value, target);
    });
    item.append(link);
    list.append(item);
  }
  breadcrumbs.append(list);
  document.querySelector('#up').disabled = !currentPath;
}
async function navigateTo(volume, path, writeHistory = true) {
  if (!volumeIDs.includes(volume)) volume = 'internal';
  volumeSelect.value = volume;
  currentPath = path;
  searchInput.value = '';
  entries = [];
  renderBreadcrumbs();
  filesList.replaceChildren();
  fileCount.textContent = 'Загрузка…';
  if (writeHistory) writePageURL();
  await Promise.all([loadFiles(), loadStorage()]);
}
async function loadVolumes() {
  const volumes = await (await request('/api/v1/volumes')).json();
  const ids = volumes.map(volume => volume.id);
  const previous = volumeSelect.value;
  const wanted = initialized ? previous : (new URLSearchParams(location.search).get('volume') || 'internal');
  if (ids.join('|') !== volumeIDs.join('|')) {
    volumeIDs = ids;
    volumeSelect.replaceChildren();
    for (const volume of volumes) {
      const option = el('option', '', volume.name);
      option.value = volume.id;
      volumeSelect.append(option);
    }
  }
  const chosen = ids.includes(wanted) ? wanted : 'internal';
  volumeSelect.value = chosen;
  if (initialized && previous !== chosen) {
    currentPath = '';
    searchInput.value = '';
    entries = [];
    writePageURL(true);
    renderBreadcrumbs();
    await loadFiles();
  } else if (!initialized && chosen !== wanted) {
    currentPath = '';
    writePageURL(true);
  }
  initialized = true;
  renderBreadcrumbs();
  await loadStorage();
}
async function loadStorage() {
  const selected = volumeSelect.value;
  ejectButton.hidden = selected === 'internal';
  try {
    const info = await (await request(apiURL('storage', {volume: selected, path: null}))).json();
    if (volumeSelect.value !== selected) return;
    storageCapacity.textContent = 'Свободно ' + formatBytes(info.free) + ' из ' + formatBytes(info.total);
    storageProgress.value = info.total ? Math.round((info.total - info.free) / info.total * 100) : 0;
    storageProgress.hidden = !info.total;
  } catch (error) {
    if (volumeSelect.value === selected) {
      storageCapacity.textContent = errorText(error);
      storageProgress.hidden = true;
    }
  }
}
function sortedEntries(items) {
  const mode = sortSelect.value;
  return [...items].sort((a, b) => {
    if (a.dir !== b.dir) return a.dir ? -1 : 1;
    if (mode === 'name-desc') return b.name.localeCompare(a.name, 'ru');
    if (mode === 'newest') return new Date(b.modified) - new Date(a.modified) || a.name.localeCompare(b.name, 'ru');
    if (mode === 'oldest') return new Date(a.modified) - new Date(b.modified) || a.name.localeCompare(b.name, 'ru');
    if (!a.dir && mode === 'largest') return b.size - a.size || a.name.localeCompare(b.name, 'ru');
    if (!a.dir && mode === 'smallest') return a.size - b.size || a.name.localeCompare(b.name, 'ru');
    return a.name.localeCompare(b.name, 'ru');
  });
}
function renderFiles() {
  const query = searchInput.value.trim().toLocaleLowerCase('ru');
  const visible = sortedEntries(entries.filter(item => item.name.toLocaleLowerCase('ru').includes(query)));
  filesList.replaceChildren();
  fileCount.textContent = query ? 'Найдено ' + visible.length + ' из ' + entries.length : entries.length + ' элементов';
  if (!visible.length) {
    filesList.append(el('div', 'panel-block has-text-grey', query ? 'Ничего не найдено' : 'Папка пуста'));
    return;
  }
  const volume = volumeSelect.value;
  const folder = currentPath;
  for (const item of visible) filesList.append(fileRow(item, volume, folder));
}
function fileRow(item, volume, folder) {
  const itemPath = childPath(item.name, folder);
  const row = el('div', 'panel-block file-row');
  row.setAttribute('role', 'listitem');
  row.append(el('span', 'tag entry-kind ' + (item.dir ? 'is-info is-light' : 'is-light'), item.dir ? 'Папка' : 'Файл'));
  const name = el('span', 'entry-name');
  if (item.dir || previewable(item.name)) {
    const open = el('button', 'button is-ghost entry-open', item.name);
    open.type = 'button';
    open.addEventListener('click', () => item.dir ? navigateTo(volume, itemPath) : openPreview(item, volume, itemPath, open));
    name.append(open);
  } else {
    const link = el('a', 'entry-open', item.name);
    link.href = apiURL('content', {volume, path: itemPath});
    link.download = item.name;
    name.append(link);
  }
  row.append(name);
  const details = el('span', 'entry-details has-text-grey');
  if (!item.dir) details.append(el('span', '', formatBytes(item.size)));
  const modified = el('span', 'entry-date', formatDate(item.modified));
  details.append(modified);
  row.append(details);
  const actions = el('div', 'entry-actions');
  if (!item.dir) {
    const download = el('a', 'button is-small is-light', 'Скачать');
    download.href = apiURL('content', {volume, path: itemPath});
    download.download = item.name;
    actions.append(download);
  }
  const change = el('button', 'button is-small is-light', 'Изменить');
  change.type = 'button';
  change.addEventListener('click', () => openMove(item, volume, itemPath, folder, change));
  actions.append(change);
  const remove = el('button', 'button is-small is-light has-text-danger', 'Удалить');
  remove.type = 'button';
  remove.setAttribute('aria-label', 'Удалить ' + item.name);
  remove.addEventListener('click', () => deleteEntry(item, volume, itemPath));
  actions.append(remove);
  row.append(actions);
  return row;
}
async function loadFiles() {
  const token = ++loadToken;
  const volume = volumeSelect.value;
  const folder = currentPath;
  try {
    const items = await (await request(apiURL('files', {volume, path: folder}))).json();
    if (token !== loadToken || volume !== volumeSelect.value || folder !== currentPath) return;
    if (JSON.stringify(items) !== JSON.stringify(entries)) {
      entries = items;
      renderFiles();
    } else if (!filesList.childElementCount) {
      renderFiles();
    }
  } catch (error) {
    if (token !== loadToken) return;
    entries = [];
    filesList.replaceChildren();
    fileCount.textContent = 'Файлы недоступны';
    setStatus(errorText(error));
  }
}
async function deleteEntry(item, volume, itemPath) {
  const prompt = item.dir
    ? 'Удалить пустую папку «' + item.name + '»?'
    : 'Удалить файл «' + item.name + '»?';
  if (!confirm(prompt)) return false;
  try {
    await request(apiURL('files', {volume, path: itemPath}), {method: 'DELETE'});
    if (previewState && previewState.path === itemPath && previewState.volume === volume) closePreview();
    if (volumeSelect.value === volume) await loadFiles();
    await loadStorage();
    setStatus('Удалено: ' + item.name);
    return true;
  } catch (error) {
    setStatus(errorText(error));
    return false;
  }
}

function showModal(modal) {
  modal.hidden = false;
  modal.classList.add('is-active');
  document.body.classList.add('is-clipped');
}
function hideModal(modal) {
  modal.classList.remove('is-active');
  modal.hidden = true;
  if (previewModal.hidden && moveModal.hidden) document.body.classList.remove('is-clipped');
}
function openPreview(item, volume, path, trigger) {
  previewState = {item, volume, path, trigger};
  previewTitle.textContent = item.name;
  previewSize.textContent = formatBytes(item.size);
  previewDownload.href = apiURL('content', {volume, path});
  previewDownload.download = item.name;
  previewError.hidden = true;
  previewImage.hidden = false;
  previewImage.alt = item.name;
  showModal(previewModal);
  previewImage.src = apiURL('preview', {volume, path});
  previewModal.querySelector('button[data-close-preview]').focus();
}
function closePreview() {
  if (!previewState) return;
  const trigger = previewState.trigger;
  previewState = null;
  previewImage.removeAttribute('src');
  hideModal(previewModal);
  if (trigger.isConnected) trigger.focus();
}
previewImage.addEventListener('error', () => {
  if (!previewState) return;
  previewImage.hidden = true;
  previewError.textContent = 'Не удалось открыть изображение. Можно скачать исходный файл.';
  previewError.hidden = false;
});
document.querySelectorAll('[data-close-preview]').forEach(button => button.addEventListener('click', closePreview));
document.querySelector('#preview-delete').addEventListener('click', () => {
  if (previewState) deleteEntry(previewState.item, previewState.volume, previewState.path);
});

function showMoveError(message) {
  moveError.textContent = message;
  moveError.hidden = !message;
}
async function openMove(item, volume, path, folder, trigger) {
  moveState = {item, volume, path, trigger};
  moveFolder = folder;
  moveName.value = item.name;
  showMoveError('');
  showModal(moveModal);
  await loadMoveFolders();
  moveName.focus();
  moveName.select();
}
function closeMove() {
  if (!moveState) return;
  const trigger = moveState.trigger;
  moveState = null;
  ++moveToken;
  hideModal(moveModal);
  if (trigger.isConnected) trigger.focus();
}
function renderMoveBreadcrumbs() {
  moveBreadcrumbs.replaceChildren();
  const list = el('ul');
  const parts = moveFolder ? moveFolder.split('/') : [];
  for (let index = 0; index <= parts.length; index++) {
    const target = parts.slice(0, index).join('/');
    const item = el('li', index === parts.length ? 'is-active' : '');
    const link = el('a', '', index ? parts[index - 1] : 'Корень');
    link.href = '#';
    link.addEventListener('click', event => {
      event.preventDefault();
      moveFolder = target;
      loadMoveFolders();
    });
    item.append(link);
    list.append(item);
  }
  moveBreadcrumbs.append(list);
}
async function loadMoveFolders() {
  if (!moveState) return;
  const token = ++moveToken;
  const {volume, path, item} = moveState;
  const folder = moveFolder;
  showMoveError('');
  renderMoveBreadcrumbs();
  moveFolders.replaceChildren(el('p', 'has-text-grey is-size-7', 'Загрузка папок…'));
  try {
    const items = await (await request(apiURL('files', {volume, path: folder}))).json();
    if (token !== moveToken || !moveState) return;
    moveFolders.replaceChildren();
    const folders = items.filter(entry => {
      if (!entry.dir) return false;
      const destination = childPath(entry.name, folder);
      return !item.dir || (destination !== path && !destination.startsWith(path + '/'));
    }).sort((a, b) => a.name.localeCompare(b.name, 'ru'));
    if (!folders.length) {
      moveFolders.append(el('p', 'has-text-grey is-size-7', 'Вложенных папок нет'));
      return;
    }
    for (const entry of folders) {
      const button = el('button', 'button is-white is-fullwidth move-folder-button', '📁 ' + entry.name);
      button.type = 'button';
      button.addEventListener('click', () => {
        moveFolder = childPath(entry.name, folder);
        loadMoveFolders();
      });
      moveFolders.append(button);
    }
  } catch (error) {
    if (token === moveToken) {
      moveFolders.replaceChildren();
      showMoveError(errorText(error));
    }
  }
}
moveSave.addEventListener('click', async () => {
  if (!moveState) return;
  const name = moveName.value.trim();
  if (!name || name === '.' || name === '..' || name.includes('/')) {
    showMoveError('Введите имя без символа /.');
    return;
  }
  const {volume, path} = moveState;
  const destination = childPath(name, moveFolder);
  if (destination === path) { closeMove(); return; }
  moveSave.disabled = true;
  showMoveError('');
  try {
    await request(apiURL('move', {volume, path: null}), {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({from: path, to: destination})
    });
    closeMove();
    if (volumeSelect.value === volume) await loadFiles();
    setStatus('Сохранено: ' + destination);
  } catch (error) {
    showMoveError(errorText(error));
  } finally {
    moveSave.disabled = false;
  }
});
document.querySelectorAll('[data-close-move]').forEach(button => button.addEventListener('click', closeMove));
document.addEventListener('keydown', event => {
  if (event.key !== 'Escape') return;
  if (!previewModal.hidden) closePreview();
  else if (!moveModal.hidden) closeMove();
});

function queueLabel(item) {
  if (item.status === 'queued') return 'В очереди';
  if (item.status === 'checking') return 'Проверка имени…';
  if (item.status === 'uploading') return item.percent + '% · ' + item.speed.toFixed(2) + ' МБ/с';
  if (item.status === 'done') return 'Загружено';
  if (item.status === 'skipped') return 'Пропущено';
  if (item.status === 'cancelled') return 'Отменено';
  return 'Ошибка: ' + (item.error || 'неизвестная ошибка');
}
function updateQueueItem(item) {
  item.statusNode.textContent = queueLabel(item);
  item.progressNode.value = item.percent;
  item.progressNode.hidden = item.status !== 'uploading';
  item.cancelButton.hidden = !['queued', 'checking', 'uploading'].includes(item.status);
  item.retryButton.hidden = !['failed', 'cancelled', 'skipped'].includes(item.status);
}
function addQueueItem(file, volume, folder) {
  const item = {file, volume, folder, path: childPath(file.name, folder),
    status: 'queued', percent: 0, speed: 0, error: '', xhr: null};
  item.row = el('div', 'queue-item');
  const head = el('div', 'queue-item-head');
  head.append(el('strong', 'queue-name', file.name));
  item.statusNode = el('span', 'is-size-7 has-text-grey');
  head.append(item.statusNode);
  item.row.append(head);
  item.progressNode = el('progress', 'progress is-primary is-small mt-2');
  item.progressNode.max = 100;
  item.progressNode.value = 0;
  item.row.append(item.progressNode);
  const actions = el('div', 'buttons are-small mt-1');
  item.cancelButton = el('button', 'button is-light', 'Отменить');
  item.cancelButton.type = 'button';
  item.cancelButton.addEventListener('click', () => {
    item.status = 'cancelled';
    if (item.xhr) item.xhr.abort();
    updateQueueItem(item);
  });
  actions.append(item.cancelButton);
  item.retryButton = el('button', 'button is-light', 'Повторить');
  item.retryButton.type = 'button';
  item.retryButton.addEventListener('click', () => {
    item.status = 'queued';
    item.percent = 0;
    item.error = '';
    updateQueueItem(item);
    processQueue();
  });
  actions.append(item.retryButton);
  item.row.append(actions);
  queue.push(item);
  queueItems.append(item.row);
  queuePanel.hidden = false;
  updateQueueItem(item);
}
function putQueueItem(item, overwrite) {
  return new Promise(resolve => {
    const xhr = new XMLHttpRequest();
    item.xhr = xhr;
    xhr.open('PUT', apiURL('content', {volume: item.volume, path: item.path, overwrite: String(overwrite)}));
    const started = performance.now();
    xhr.upload.addEventListener('progress', event => {
      if (!event.lengthComputable || item.status !== 'uploading') return;
      item.percent = Math.round(event.loaded / event.total * 100);
      item.speed = event.loaded / Math.max((performance.now() - started) / 1000, 0.001) / 1e6;
      updateQueueItem(item);
    });
    xhr.addEventListener('load', () => resolve({status: xhr.status, body: xhr.responseText}));
    xhr.addEventListener('error', () => resolve({status: 0, body: 'Ошибка сети'}));
    xhr.addEventListener('abort', () => resolve({aborted: true}));
    xhr.send(item.file);
  });
}
async function uploadOne(item) {
  item.status = 'checking';
  updateQueueItem(item);
  try {
    const url = apiURL('content', {volume: item.volume, path: item.path});
    const head = await fetch(url, {method: 'HEAD'});
    if (item.status === 'cancelled') return;
    let overwrite = false;
    if (head.status === 200) {
      overwrite = confirm('«' + item.file.name + '» уже существует. Заменить файл? Отмена пропустит его.');
      if (!overwrite) {
        item.status = 'skipped';
        updateQueueItem(item);
        return;
      }
    } else if (head.status !== 404) {
      throw new Error('Не удалось проверить имя файла: HTTP ' + head.status);
    }
    item.status = 'uploading';
    item.percent = 0;
    updateQueueItem(item);
    let result = await putQueueItem(item, overwrite);
    item.xhr = null;
    if (result.aborted || item.status === 'cancelled') return;
    if (result.status === 409 && !overwrite) {
      if (confirm('«' + item.file.name + '» появился во время загрузки. Заменить?')) {
        item.percent = 0;
        updateQueueItem(item);
        result = await putQueueItem(item, true);
        item.xhr = null;
      } else {
        item.status = 'skipped';
        updateQueueItem(item);
        return;
      }
    }
    if (result.aborted || item.status === 'cancelled') return;
    if (result.status !== 201) throw new Error((result.body || 'HTTP ' + result.status).trim());
    item.status = 'done';
    item.percent = 100;
    updateQueueItem(item);
    if (volumeSelect.value === item.volume && currentPath === item.folder) await loadFiles();
    if (volumeSelect.value === item.volume) await loadStorage();
    setStatus('Загружено: ' + item.file.name);
  } catch (error) {
    if (item.status === 'cancelled') return;
    item.status = 'failed';
    item.error = errorText(error);
    updateQueueItem(item);
  }
}
async function processQueue() {
  if (processingQueue) return;
  processingQueue = true;
  try {
    let next;
    while ((next = queue.find(item => item.status === 'queued'))) await uploadOne(next);
  } finally {
    processingQueue = false;
  }
}
uploadInput.addEventListener('change', () => {
  const files = [...uploadInput.files];
  selectedFiles.textContent = files.length ? files.length + ' файл(ов): ' + files.map(file => file.name).join(', ') : 'Файлы не выбраны';
});
document.querySelector('#upload-form').addEventListener('submit', event => {
  event.preventDefault();
  const files = [...uploadInput.files];
  if (!files.length) return;
  const volume = volumeSelect.value;
  const folder = currentPath;
  files.forEach(file => addQueueItem(file, volume, folder));
  uploadInput.value = '';
  selectedFiles.textContent = 'Файлы не выбраны';
  processQueue();
});
document.querySelector('#queue-clear').addEventListener('click', () => {
  queue = queue.filter(item => {
    const active = ['queued', 'checking', 'uploading'].includes(item.status);
    if (!active) item.row.remove();
    return active;
  });
  queuePanel.hidden = !queue.length;
});

document.querySelector('#refresh').addEventListener('click', async () => {
  try { await loadVolumes(); await loadFiles(); }
  catch (error) { setStatus(errorText(error)); }
});
document.querySelector('#up').addEventListener('click', () => navigateTo(volumeSelect.value, parentPath(currentPath)));
volumeSelect.addEventListener('change', () => navigateTo(volumeSelect.value, ''));
searchInput.addEventListener('input', renderFiles);
sortSelect.addEventListener('change', renderFiles);
window.addEventListener('popstate', () => {
  const params = new URLSearchParams(location.search);
  navigateTo(params.get('volume') || 'internal', params.get('path') || '', false);
});
document.querySelector('#mkdir-form').addEventListener('submit', async event => {
  event.preventDefault();
  const input = document.querySelector('#directory-name');
  const name = input.value.trim();
  if (!name || name.includes('/') || name === '.' || name === '..') {
    setStatus('Некорректное имя папки');
    return;
  }
  try {
    await request(apiURL('directories', {path: childPath(name)}), {method: 'POST'});
    input.value = '';
    await loadFiles();
    setStatus('Создана папка: ' + name);
  } catch (error) { setStatus(errorText(error)); }
});
ejectButton.addEventListener('click', async () => {
  const volume = volumeSelect.value;
  if (queue.some(item => item.volume === volume && ['queued', 'checking', 'uploading'].includes(item.status))) {
    setStatus('Сначала завершите загрузку файлов на этот USB-том.');
    return;
  }
  if (!confirm('Безопасно отключить том ' + volume + '? После отключения выньте устройство и подключите заново для дальнейшей работы.')) return;
  ejectButton.disabled = true;
  try {
    await request(apiURL('eject', {volume, path: null}), {method: 'POST'});
    await loadVolumes();
    setStatus(volume + ' отключён. Теперь его можно извлечь. Если на устройстве есть другие тома, отключите и их.');
  } catch (error) {
    setStatus(errorText(error));
  } finally {
    ejectButton.disabled = false;
  }
});

(async () => {
  try {
    await loadVolumes();
    await loadFiles();
  } catch (error) { setStatus(errorText(error)); }
})();
setInterval(async () => {
  try {
    await loadVolumes();
    if (!queue.some(item => item.status === 'uploading' && item.volume === volumeSelect.value && item.folder === currentPath)) {
      await loadFiles();
    }
  } catch (error) { setStatus(errorText(error)); }
}, 10000);
