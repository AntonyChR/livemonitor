const API_BASE = "/api";

const state = {
  tab: 0,
  loaded: false,
  status: null,
  settings: null,
  platforms: [],
  platformNames: new Map(),
  platformOptionsSignature: "",
  pendingRecording: new Map(),
  pendingAuto: new Map(),
  notice: "",
  noticeErr: false,
  addOpen: false,
  adding: false,
  addAlias: "",
  addUserID: "",
  addPlatform: "",
  addError: "",
  savingSettings: false,
  drafts: {
    outputDir: "",
    userList: "",
    quality: "",
    retryCount: 0,
    retryDelay: 0,
  },
  usersSignature: "",
  refreshing: false,
};

const el = (id) => document.getElementById(id);
const els = {};

function cacheElements() {
  els.backendStatus = document.querySelector(".backend-status");
  els.backendDot = el("backend-dot");
  els.backendLabel = el("backend-label");
  els.tabUsers = el("tab-users");
  els.tabSettings = el("tab-settings");
  els.notice = el("notice");
  els.noticeText = el("notice-text");
  els.noticeClose = el("notice-close");
  els.usersView = el("users-view");
  els.settingsView = el("settings-view");
  els.usersTitle = el("users-title");
  els.addToggle = el("add-toggle");
  els.addForm = el("add-form");
  els.addPlatform = el("add-platform");
  els.addAlias = el("add-alias");
  els.addId = el("add-id");
  els.addCancel = el("add-cancel");
  els.addSubmit = el("add-submit");
  els.addError = el("add-error");
  els.emptyUsers = el("empty-users");
  els.usersTableWrap = el("users-table-wrap");
  els.usersList = el("users-list");
  els.outputDir = el("output-dir");
  els.saveOutput = el("save-output");
  els.userList = el("user-list");
  els.saveUserList = el("save-user-list");
  els.quality = el("quality");
  els.saveQuality = el("save-quality");
  els.currentQuality = el("current-quality");
  els.retryCount = el("retry-count");
  els.retryDelay = el("retry-delay");
  els.saveRetries = el("save-retries");
  els.statUsers = el("stat-users");
  els.statRecordings = el("stat-recordings");
  els.statLive = el("stat-live");
}

async function request(method, path, body) {
  const options = {
    method,
    headers: { Accept: "application/json" },
  };
  if (body !== undefined) {
    options.headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(body);
  }

  const response = await fetch(API_BASE + path, options);
  if (!response.ok) {
    let message = `HTTP ${response.status}`;
    try {
      const data = await response.json();
      if (data && data.error) {
        message = data.error;
      }
    } catch {
      // Keep the generic HTTP error.
    }
    throw new Error(message);
  }
  if (response.status === 204) {
    return null;
  }
  const text = await response.text();
  return text ? JSON.parse(text) : null;
}

function keyOf(user) {
  return `${user.platform}:${user.id}`;
}

function keyOfSession(session) {
  return `${session.platform}:${session.user_id}`;
}

function userKeyObject(user) {
  return { platform: user.platform, id: user.id };
}

function platformName(id) {
  return state.platformNames.get(id) || id;
}

function sortUsers(users) {
  return [...users].sort((a, b) => {
    const left = (a.alias || "").toLowerCase();
    const right = (b.alias || "").toLowerCase();
    if (left !== right) {
      return left < right ? -1 : 1;
    }
    if (a.platform !== b.platform) {
      return a.platform < b.platform ? -1 : 1;
    }
    if (a.id !== b.id) {
      return a.id < b.id ? -1 : 1;
    }
    return 0;
  });
}

function setNotice(text, isError) {
  state.notice = text || "";
  state.noticeErr = Boolean(isError);
  renderNotice();
}

function syncSettingsInputs() {
  if (!state.settings) {
    return;
  }
  state.drafts.outputDir = state.settings.output_directory || "";
  state.drafts.userList = state.settings.default_user_list_file || "";
  state.drafts.quality = state.settings.quality || "";
  state.drafts.retryCount = Number(state.settings.recording_retry_count ?? 0);
  state.drafts.retryDelay = Number(state.settings.recording_retry_delay_seconds ?? 0);

  els.outputDir.value = state.drafts.outputDir;
  els.userList.value = state.drafts.userList;
  els.quality.value = state.drafts.quality;
  els.retryCount.value = String(state.drafts.retryCount);
  els.retryDelay.value = String(state.drafts.retryDelay);
  els.currentQuality.textContent = `Calidad de respaldo actual: ${state.drafts.quality}`;
  updateSettingsButtons();
}

function updateSettingsButtons() {
  const settings = state.settings;
  if (!settings) {
    return;
  }
  const output = state.drafts.outputDir.trim();
  const userList = state.drafts.userList.trim();
  const quality = state.drafts.quality.trim();
  const retryCount = Number(state.drafts.retryCount);
  const retryDelay = Number(state.drafts.retryDelay);

  els.saveOutput.disabled =
    state.savingSettings || output === "" || output === settings.output_directory;
  els.saveUserList.disabled =
    state.savingSettings || userList === "" || userList === settings.default_user_list_file;
  els.saveQuality.disabled =
    state.savingSettings || quality === "" || quality === settings.quality;
  els.saveRetries.disabled =
    state.savingSettings ||
    !Number.isFinite(retryCount) ||
    !Number.isFinite(retryDelay) ||
    retryCount < 0 ||
    retryDelay < 0 ||
    (retryCount === Number(settings.recording_retry_count) &&
      retryDelay === Number(settings.recording_retry_delay_seconds));
}

function render() {
  renderHeader();
  renderTabs();
  renderNotice();
  renderUsers();
  renderFooter();
  updateSettingsButtons();
}

function renderHeader() {
  const backendState = state.loaded && state.status ? state.status.state : "";
  const labels = {
    starting: "INICIANDO",
    running: "EN EJECUCIÓN",
    stopping: "DETENIENDO",
    stopped: "DETENIDO",
  };
  els.backendLabel.textContent = state.loaded ? labels[backendState] || backendState : "CONECTANDO";

  let cls = "default";
  if (backendState === "running") {
    cls = "running";
  } else if (backendState === "starting" || backendState === "stopping") {
    cls = "starting";
  }
  els.backendStatus.className = `backend-status ${cls}`;
}

function renderTabs() {
  const showUsers = state.tab === 0;
  els.usersView.classList.toggle("hidden", !showUsers);
  els.settingsView.classList.toggle("hidden", showUsers);
  els.tabUsers.classList.toggle("active", showUsers);
  els.tabSettings.classList.toggle("active", !showUsers);
}

function renderNotice() {
  if (!state.notice) {
    els.notice.classList.add("hidden");
    els.noticeText.textContent = "";
    return;
  }
  els.notice.classList.remove("hidden");
  els.notice.classList.toggle("error", state.noticeErr);
  els.noticeText.textContent = state.notice;
}

function renderAddForm() {
  els.addForm.classList.toggle("hidden", !state.addOpen);
  els.addSubmit.disabled = state.adding;
  els.addSubmit.textContent = state.adding ? "Agregando…" : "Agregar";
  els.addCancel.disabled = state.adding;

  els.addError.classList.toggle("hidden", !state.addError);
  els.addError.textContent = state.addError;

  const showPlatform = state.platforms.length > 1;
  els.addPlatform.classList.toggle("hidden", !showPlatform);
  if (showPlatform && els.addPlatform.value !== state.addPlatform) {
    els.addPlatform.value = state.addPlatform;
  }
}

function syncPlatformOptions() {
  const signature = JSON.stringify(state.platforms);
  if (signature === state.platformOptionsSignature) {
    return;
  }
  state.platformOptionsSignature = signature;
  els.addPlatform.replaceChildren();
  for (const platform of state.platforms) {
    const option = document.createElement("option");
    option.value = platform.id;
    option.textContent = platform.name || platform.id;
    els.addPlatform.appendChild(option);
  }
  if (!state.addPlatform || !state.platforms.some((p) => p.id === state.addPlatform)) {
    state.addPlatform = state.platforms[0]?.id || "";
  }
}

function usersSignature(users) {
  const sessions = (state.status?.active_recordings || []).map((session) => [
    session.platform,
    session.user_id,
    session.session_id,
    session.started_at || session.created_at || "",
  ]);
  return JSON.stringify({
    users: users.map((user) => [
      user.platform,
      user.id,
      user.alias,
      user.live_state,
      user.recording_state,
      Boolean(user.auto_record_enabled),
      user.available_qualities || [],
      user.selected_quality || "",
    ]),
    sessions,
    pendingRecording: Array.from(state.pendingRecording.entries()),
    pendingAuto: Array.from(state.pendingAuto.entries()),
  });
}

function renderUsers() {
  const users = sortUsers(state.status?.users || []);
  els.usersTitle.textContent = `USUARIOS (${users.length})`;

  syncPlatformOptions();
  renderAddForm();

  const hasUsers = users.length > 0;
  els.emptyUsers.classList.toggle("hidden", hasUsers);
  els.usersTableWrap.classList.toggle("hidden", !hasUsers);
  if (!hasUsers) {
    els.usersList.replaceChildren();
    state.usersSignature = "";
    return;
  }

  const signature = usersSignature(users);
  if (signature !== state.usersSignature) {
    state.usersSignature = signature;
    els.usersList.replaceChildren();
    for (const user of users) {
      els.usersList.appendChild(buildUserRow(user));
    }
  }
  updateTimers();
}

function makeNode(tag, className, text) {
  const node = document.createElement(tag);
  if (className) {
    node.className = className;
  }
  if (text !== undefined) {
    node.textContent = text;
  }
  return node;
}

function recordingStateFor(user) {
  const pending = state.pendingRecording.get(keyOf(user));
  if (pending) {
    return pending;
  }
  return user.recording_state || "idle";
}

function autoRecordFor(user) {
  const key = keyOf(user);
  if (state.pendingAuto.has(key)) {
    return state.pendingAuto.get(key);
  }
  return Boolean(user.auto_record_enabled);
}

function buildUserRow(user) {
  const key = keyOf(user);
  const stateName = recordingStateFor(user);
  const row = makeNode("div", "users-grid user-row");
  if (user.live_state === "live") {
    row.classList.add("live");
  }

  const identity = makeNode("div", "user-identity");
  identity.appendChild(makeNode("div", "user-alias", user.alias));
  identity.appendChild(
    makeNode("div", "user-meta", `${platformName(user.platform)} · ID ${user.id}`),
  );
  row.appendChild(identity);

  row.appendChild(buildLiveCell(user));
  row.appendChild(buildRecordingCell(user, stateName));
  row.appendChild(buildQualityCell(user, stateName));

  const autoCell = makeNode("div", "cell auto-cell");
  const autoLabel = makeNode("label");
  const checkbox = document.createElement("input");
  checkbox.type = "checkbox";
  checkbox.checked = autoRecordFor(user);
  checkbox.disabled = state.pendingAuto.has(key);
  checkbox.addEventListener("change", () => {
    setAutoRecord(userKeyObject(user), checkbox.checked);
  });
  autoLabel.appendChild(checkbox);
  autoLabel.appendChild(document.createTextNode(" Auto"));
  autoCell.appendChild(autoLabel);
  row.appendChild(autoCell);

  row.appendChild(buildActionsCell(user, stateName));
  return row;
}

function buildLiveCell(user) {
  const cell = makeNode("div", "cell");
  const dot = makeNode("span", "cell-dot");
  const label = makeNode("span", "cell-muted", "Desconocido");

  if (user.live_state === "live") {
    dot.classList.add("live");
    label.className = "cell-live";
    label.textContent = "Live";
  } else if (user.live_state === "offline") {
    label.className = "cell-offline";
    label.textContent = "offline";
  }
  cell.appendChild(dot);
  cell.appendChild(label);
  return cell;
}

function buildRecordingCell(user, stateName) {
  const cell = makeNode("div", "cell");
  const dot = makeNode("span", "cell-dot");
  const label = makeNode("span", "cell-muted", "—");

  switch (stateName) {
    case "recording":
      dot.classList.add("recording");
      label.className = "cell-recording";
      label.textContent = "GRABANDO";
      cell.appendChild(dot);
      cell.appendChild(label);
      const clock = makeNode("span", "recording-clock", formatClockFor(user));
      clock.dataset.sessionKey = keyOf(user);
      cell.appendChild(clock);
      return cell;
    case "starting":
      dot.classList.add("warning");
      label.className = "cell-starting";
      label.textContent = "INICIANDO…";
      break;
    case "stopping":
      dot.classList.add("warning");
      label.className = "cell-stopping";
      label.textContent = "DETENIENDO…";
      break;
    case "failed":
      dot.classList.add("error");
      label.className = "cell-error";
      label.textContent = "ERROR";
      break;
    default:
      label.textContent = "—";
      break;
  }

  cell.appendChild(dot);
  cell.appendChild(label);
  return cell;
}

function buildQualityCell(user, stateName) {
  const cell = makeNode("div", "cell");
  const qualities = user.available_qualities || [];
  if (user.live_state !== "live" || qualities.length === 0) {
    cell.appendChild(makeNode("span", "cell-muted", "—"));
    return cell;
  }

  const select = document.createElement("select");
  select.className = "field field-select quality-select";
  select.setAttribute("aria-label", `Calidad de ${user.alias}`);
  for (const quality of qualities) {
    const option = document.createElement("option");
    option.value = quality;
    option.textContent = quality;
    select.appendChild(option);
  }
  select.value = user.selected_quality || qualities[0];
  select.disabled =
    stateName === "recording" || stateName === "starting" || stateName === "stopping";
  select.addEventListener("change", () => {
    setQuality(userKeyObject(user), select.value);
  });
  cell.appendChild(select);
  return cell;
}

function buildActionsCell(user, stateName) {
  const key = keyOf(user);
  const live = user.live_state === "live";
  const starting = stateName === "starting";
  const stopping = stateName === "stopping";
  const recording = stateName === "recording";
  const busy = state.pendingRecording.has(key);

  const canRecord = live && !starting && !stopping && !recording && !busy;
  const canStop = recording && !busy;

  const cell = makeNode("div", "actions-cell");

  const watch = makeNode("button", "btn", "Ver directo");
  watch.type = "button";
  watch.disabled = !live;
  watch.addEventListener("click", () => openLiveURL(userKeyObject(user)));
  cell.appendChild(watch);

  const record = makeNode(
    "button",
    "btn btn-primary",
    starting ? "Iniciando…" : "Grabar",
  );
  record.type = "button";
  record.disabled = !canRecord;
  record.addEventListener("click", () => startRecording(userKeyObject(user)));
  cell.appendChild(record);

  const stop = makeNode("button", canStop ? "btn btn-danger" : "btn", stopping ? "Deteniendo…" : "Detener");
  stop.type = "button";
  stop.disabled = !canStop;
  stop.addEventListener("click", () => stopRecording(userKeyObject(user)));
  cell.appendChild(stop);

  return cell;
}

function sessionFor(key) {
  const sessions = state.status?.active_recordings || [];
  return sessions.find((session) => keyOfSession(session) === key);
}

function formatClock(milliseconds) {
  const totalSeconds = Math.max(0, Math.floor(milliseconds / 1000));
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  return [hours, minutes, seconds].map((value) => String(value).padStart(2, "0")).join(":");
}

function formatClockFor(user) {
  const session = sessionFor(keyOf(user));
  if (!session) {
    return "00:00:00";
  }
  const started = session.started_at || session.created_at;
  const startedAt = started ? Date.parse(started) : NaN;
  if (Number.isNaN(startedAt)) {
    return "00:00:00";
  }
  return formatClock(Date.now() - startedAt);
}

function updateTimers() {
  for (const clock of els.usersList.querySelectorAll("[data-session-key]")) {
    const key = clock.dataset.sessionKey;
    const session = sessionFor(key);
    if (!session) {
      clock.textContent = "00:00:00";
      continue;
    }
    const started = session.started_at || session.created_at;
    const startedAt = started ? Date.parse(started) : NaN;
    clock.textContent = Number.isNaN(startedAt)
      ? "00:00:00"
      : formatClock(Date.now() - startedAt);
  }
}

function renderFooter() {
  const users = state.status?.users || [];
  const live = users.filter((user) => user.live_state === "live").length;
  const recordings = (state.status?.active_recordings || []).length;

  els.statUsers.textContent = String(users.length);
  els.statRecordings.textContent = String(recordings);
  els.statLive.textContent = String(live);
  els.statRecordings.classList.toggle("danger", recordings > 0);
  els.statLive.classList.toggle("success", live > 0);
}

async function loadInitial() {
  const [status, settings, platforms] = await Promise.all([
    request("GET", "/status"),
    request("GET", "/settings"),
    request("GET", "/platforms"),
  ]);
  state.status = status;
  state.settings = settings;
  state.platforms = platforms || [];
  state.platformNames = new Map(state.platforms.map((item) => [item.id, item.name || item.id]));
  state.addPlatform = settings.default_platform || state.platforms[0]?.id || "";
  state.loaded = true;
  syncSettingsInputs();
  render();
}

async function refreshTick() {
  if (state.refreshing) {
    return;
  }
  state.refreshing = true;
  try {
    if (!state.loaded) {
      await loadInitial();
    } else {
      state.status = await request("GET", "/status");
      render();
    }
  } catch (err) {
    setNotice(`No se pudo actualizar el estado: ${err.message}`, true);
  } finally {
    state.refreshing = false;
  }
}

async function openLiveURL(key) {
  try {
    const result = await request("POST", "/users/live-url", { key });
    if (result && result.live_url) {
      window.open(result.live_url, "_blank");
    }
  } catch (err) {
    setNotice(`No se pudo abrir el directo: ${err.message}`, true);
  }
}

async function startRecording(key) {
  const id = `${key.platform}:${key.id}`;
  if (state.pendingRecording.has(id)) {
    return;
  }
  state.pendingRecording.set(id, "starting");
  render();
  try {
    await request("POST", "/users/record/start", { key });
  } catch (err) {
    setNotice(`No se pudo iniciar la grabación: ${err.message}`, true);
  } finally {
    state.pendingRecording.delete(id);
    render();
    refreshTick();
  }
}

async function stopRecording(key) {
  const id = `${key.platform}:${key.id}`;
  if (state.pendingRecording.has(id)) {
    return;
  }
  state.pendingRecording.set(id, "stopping");
  render();
  try {
    await request("POST", "/users/record/stop", { key });
  } catch (err) {
    setNotice(`No se pudo detener la grabación: ${err.message}`, true);
  } finally {
    state.pendingRecording.delete(id);
    render();
    refreshTick();
  }
}

async function setAutoRecord(key, enabled) {
  const id = `${key.platform}:${key.id}`;
  if (state.pendingAuto.has(id)) {
    return;
  }
  state.pendingAuto.set(id, enabled);
  render();
  try {
    await request("POST", "/users/auto", { key, enabled });
  } catch (err) {
    setNotice(`No se pudo actualizar la grabación automática: ${err.message}`, true);
  } finally {
    state.pendingAuto.delete(id);
    render();
    refreshTick();
  }
}

async function setQuality(key, quality) {
  if (!quality) {
    return;
  }
  const user = (state.status?.users || []).find(
    (item) => item.platform === key.platform && item.id === key.id,
  );
  if (user) {
    user.selected_quality = quality;
    render();
  }
  try {
    await request("POST", "/users/quality", { key, quality });
  } catch (err) {
    setNotice(`No se pudo actualizar la calidad: ${err.message}`, true);
  }
  refreshTick();
}

function openAddUser() {
  state.addOpen = true;
  state.addError = "";
  els.addAlias.value = state.addAlias;
  els.addId.value = state.addUserID;
  renderAddForm();
  els.addAlias.focus();
}

function closeAddUser() {
  state.addOpen = false;
  state.addError = "";
  state.addAlias = "";
  state.addUserID = "";
  els.addAlias.value = "";
  els.addId.value = "";
  renderAddForm();
}

async function submitNewUser() {
  if (state.adding) {
    return;
  }
  const alias = state.addAlias.trim();
  const userID = state.addUserID.trim();
  const platform = (state.addPlatform || state.settings?.default_platform || "").trim();
  if (!alias || !userID || !platform) {
    state.addError = "Plataforma, Alias y User ID son obligatorios.";
    renderAddForm();
    return;
  }

  state.adding = true;
  state.addError = "";
  renderAddForm();
  try {
    await request("POST", "/users", {
      platform,
      id: userID,
      alias,
      should_record: false,
    });
    state.addOpen = false;
    state.addAlias = "";
    state.addUserID = "";
    els.addAlias.value = "";
    els.addId.value = "";
    setNotice(`Usuario ${alias} añadido.`, false);
  } catch (err) {
    state.addError = err.message;
  } finally {
    state.adding = false;
    renderAddForm();
    refreshTick();
  }
}

async function saveSettings(next, successMessage) {
  if (state.savingSettings) {
    return;
  }
  state.savingSettings = true;
  updateSettingsButtons();
  try {
    const applied = await request("PUT", "/settings", next);
    state.settings = applied;
    syncSettingsInputs();
    setNotice(successMessage, false);
  } catch (err) {
    syncSettingsInputs();
    setNotice(`No se pudo actualizar la configuración: ${err.message}`, true);
  } finally {
    state.savingSettings = false;
    updateSettingsButtons();
  }
}

function saveOutputDirectory() {
  const value = state.drafts.outputDir.trim();
  if (!value) {
    setNotice("La carpeta de grabaciones no puede estar vacía.", true);
    return;
  }
  saveSettings({ ...state.settings, output_directory: value }, "Carpeta de grabaciones actualizada.");
}

function saveUserListPath() {
  const value = state.drafts.userList.trim();
  if (!value) {
    setNotice("La ruta del archivo de usuarios no puede estar vacía.", true);
    return;
  }
  saveSettings(
    { ...state.settings, default_user_list_file: value },
    "Archivo de usuarios actualizado.",
  );
}

function saveQuality() {
  const value = state.drafts.quality.trim();
  if (!value) {
    setNotice("La calidad de grabación no puede estar vacía.", true);
    return;
  }
  saveSettings({ ...state.settings, quality: value }, `Calidad actualizada a ${value}.`);
}

function saveRetrySettings() {
  const count = Number(state.drafts.retryCount);
  const delay = Number(state.drafts.retryDelay);
  if (!Number.isFinite(count) || !Number.isFinite(delay) || count < 0 || delay < 0) {
    setNotice("Los reintentos y el tiempo entre ellos no pueden ser negativos.", true);
    return;
  }
  saveSettings(
    {
      ...state.settings,
      recording_retry_count: Math.round(count),
      recording_retry_delay_seconds: Math.round(delay),
    },
    "Reintentos de grabación actualizados.",
  );
}

function bindEvents() {
  els.tabUsers.addEventListener("click", () => {
    state.tab = 0;
    renderTabs();
  });
  els.tabSettings.addEventListener("click", () => {
    state.tab = 1;
    renderTabs();
  });
  els.noticeClose.addEventListener("click", () => {
    setNotice("", false);
  });

  els.addToggle.addEventListener("click", () => {
    if (state.addOpen) {
      closeAddUser();
    } else {
      openAddUser();
    }
  });
  els.addCancel.addEventListener("click", closeAddUser);
  els.addSubmit.addEventListener("click", submitNewUser);
  els.addAlias.addEventListener("input", () => {
    state.addAlias = els.addAlias.value;
  });
  els.addId.addEventListener("input", () => {
    state.addUserID = els.addId.value;
  });
  els.addPlatform.addEventListener("change", () => {
    state.addPlatform = els.addPlatform.value;
  });
  els.addAlias.addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
      submitNewUser();
    }
  });
  els.addId.addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
      submitNewUser();
    }
  });

  els.outputDir.addEventListener("input", () => {
    state.drafts.outputDir = els.outputDir.value;
    updateSettingsButtons();
  });
  els.userList.addEventListener("input", () => {
    state.drafts.userList = els.userList.value;
    updateSettingsButtons();
  });
  els.quality.addEventListener("input", () => {
    state.drafts.quality = els.quality.value;
    updateSettingsButtons();
  });
  els.retryCount.addEventListener("input", () => {
    state.drafts.retryCount = els.retryCount.value;
    updateSettingsButtons();
  });
  els.retryDelay.addEventListener("input", () => {
    state.drafts.retryDelay = els.retryDelay.value;
    updateSettingsButtons();
  });

  els.saveOutput.addEventListener("click", saveOutputDirectory);
  els.saveUserList.addEventListener("click", saveUserListPath);
  els.saveQuality.addEventListener("click", saveQuality);
  els.saveRetries.addEventListener("click", saveRetrySettings);
}

function start() {
  cacheElements();
  bindEvents();
  render();
  refreshTick();
  window.setInterval(refreshTick, 1000);
}

start();
