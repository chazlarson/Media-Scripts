let allScripts = [];
let currentCategory = "";
let currentConfig = null;
let currentJobId = null;
let activeEventSource = null;
let pendingScript = null;

// Picker state
let pickerSection = "";
let pickerLetter = "";
let pickerPage = 1;
let pickerDetailKey = "";
let pickerParentShowKey = "";

const $ = (id) => document.getElementById(id);

function showToast(msg) {
  const el = $("toast");
  el.textContent = msg;
  el.classList.remove("hidden");
  clearTimeout(el._t);
  el._t = setTimeout(() => el.classList.add("hidden"), 3500);
}

async function api(url, opts = {}) {
  const res = await fetch(url, opts);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function switchTab(name) {
  document.querySelectorAll(".tab").forEach((t) => t.classList.toggle("active", t.dataset.tab === name));
  document.querySelectorAll(".tab-panel").forEach((p) => p.classList.toggle("active", p.id === `tab-${name}`));
  if (name === "picker" && !$("picker-library").options.length) {
    loadPickerLibraries();
  }
}

// --- Initialization ---
document.querySelectorAll(".tab").forEach((btn) => {
  btn.addEventListener("click", () => switchTab(btn.dataset.tab));
});

$("theme-toggle").addEventListener("click", () => {
  const cur = document.documentElement.getAttribute("data-theme");
  const next = cur === "light" ? "dark" : "light";
  document.documentElement.setAttribute("data-theme", next);
  localStorage.setItem("ms-theme", next);
});
const savedTheme = localStorage.getItem("ms-theme");
if (savedTheme) document.documentElement.setAttribute("data-theme", savedTheme);

async function init() {
  try {
    const status = await api("/api/status");
    $("status-subtitle").textContent = `v${status.version} • ${status.script_count} tools`;
    $("config-path-label").textContent = status.config_path;
    const badge = $("plex-badge");
    if (status.plex_configured) {
      badge.textContent = "Plex: Configured";
      badge.className = "badge badge-ok";
    } else {
      badge.textContent = "Plex: Setup Needed";
      badge.className = "badge badge-warn";
    }
    if (status.was_legacy) {
      $("legacy-banner").classList.remove("hidden");
    }
  } catch (e) {
    showToast("Failed to load status: " + e.message);
  }
  await Promise.all([loadScripts(), loadJobs(), loadConfig()]);
}

// --- Tools & Job Runner ---
async function loadScripts() {
  const data = await api("/api/scripts");
  allScripts = data.scripts || [];
  renderScripts();
}

function renderScripts() {
  const q = $("script-search").value.trim().toLowerCase();
  const grid = $("script-grid");
  const filtered = allScripts.filter((s) => {
    if (currentCategory && s.category !== currentCategory) return false;
    if (q && !`${s.id} ${s.name} ${s.description}`.toLowerCase().includes(q)) return false;
    return true;
  });
  grid.innerHTML = filtered.map((s) => `
    <div class="script-card">
      <div>
        <div class="row-gap" style="margin-bottom:0.35rem;">
          <span class="badge">${s.category.toUpperCase()}</span>
          ${s.requires_tmdb ? '<span class="badge">TMDB</span>' : ""}
        </div>
        <h4>${s.name}</h4>
        <p>${s.description}</p>
      </div>
      <div class="script-card-footer">
        <code class="muted small">${s.id}</code>
        <button class="btn btn-sm btn-primary" onclick="triggerScript('${s.id}')">Run</button>
      </div>
    </div>
  `).join("");
}

document.querySelectorAll("#category-filters .pill").forEach((p) => {
  p.addEventListener("click", () => {
    document.querySelectorAll("#category-filters .pill").forEach((x) => x.classList.remove("active"));
    p.classList.add("active");
    currentCategory = p.dataset.cat;
    renderScripts();
  });
});
$("script-search").addEventListener("input", renderScripts);

function triggerScript(id) {
  const def = allScripts.find((s) => s.id === id);
  if (!def) return;
  if (def.params && def.params.length > 0) {
    pendingScript = def;
    $("param-modal-title").textContent = `Run ${def.name}`;
    $("param-modal-desc").textContent = def.description;
    $("param-modal-fields").innerHTML = def.params.map((p) => `
      <div class="field">
        <label>${p.label}</label>
        <input class="input" data-param="${p.key}" type="${p.secret ? "password" : "text"}"
          value="${p.default || ""}" placeholder="${p.placeholder || ""}" />
      </div>
    `).join("");
    $("param-modal").classList.remove("hidden");
  } else {
    startJob(id, {});
  }
}

function closeParamModal() {
  $("param-modal").classList.add("hidden");
  pendingScript = null;
}

$("btn-param-run").addEventListener("click", () => {
  if (!pendingScript) return;
  const params = {};
  document.querySelectorAll("#param-modal-fields [data-param]").forEach((el) => {
    params[el.dataset.param] = el.value;
  });
  const id = pendingScript.id;
  closeParamModal();
  startJob(id, params);
});

async function startJob(scriptId, params) {
  try {
    const job = await api("/api/jobs", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ script_id: scriptId, params }),
    });
    watchJob(job.id);
    loadJobs();
  } catch (e) {
    showToast("Failed to start script: " + e.message);
  }
}

function watchJob(jobId) {
  currentJobId = jobId;
  if (activeEventSource) {
    activeEventSource.close();
    activeEventSource = null;
  }
  const logEl = $("log-output");
  logEl.textContent = "";
  const es = new EventSource(`/api/jobs/${jobId}/stream`);
  activeEventSource = es;

  es.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.type === "snapshot") {
      const j = msg.job;
      $("runner-title").textContent = j.script_name;
      setRunnerStatus(j.status);
      logEl.textContent = (j.logs || []).map((l) => `[${l.time}] ${l.message}`).join("\n");
      if (j.total > 0) updateProgress(j.current, j.total, j.progress_msg);
      logEl.scrollTop = logEl.scrollHeight;
    } else if (msg.type === "log" && msg.log) {
      logEl.textContent += (logEl.textContent ? "\n" : "") + `[${msg.log.time}] ${msg.log.message}`;
      logEl.scrollTop = logEl.scrollHeight;
    } else if (msg.type === "progress") {
      updateProgress(msg.current, msg.total, msg.progress_msg);
    } else if (msg.type === "status") {
      setRunnerStatus(msg.status);
      loadJobs();
      es.close();
    }
  };
  es.onerror = () => {
    es.close();
  };
}

function setRunnerStatus(status) {
  const b = $("runner-status");
  b.textContent = status;
  b.className = "badge " + (status === "completed" ? "badge-ok" : status === "failed" ? "badge-err" : "badge-warn");
  $("btn-cancel-job").classList.toggle("hidden", status !== "running");
}

function updateProgress(cur, total, text) {
  $("progress-wrap").classList.toggle("hidden", !total);
  const pct = total > 0 ? Math.min(100, Math.round((cur / total) * 100)) : 0;
  $("progress-fill").style.width = `${pct}%`;
  $("progress-text").textContent = `${cur}/${total} (${pct}%) ${text || ""}`;
}

$("btn-cancel-job").addEventListener("click", async () => {
  if (!currentJobId) return;
  await api(`/api/jobs/${currentJobId}/cancel`, { method: "POST" });
  showToast("Cancellation requested.");
});

async function loadJobs() {
  const data = await api("/api/jobs");
  const jobs = data.jobs || [];
  $("job-history").innerHTML = jobs.length
    ? jobs.map((j) => `
      <div class="job-row" onclick="watchJob('${j.id}')">
        <span><strong>${j.script_name}</strong> <span class="muted small">${j.script_id}</span></span>
        <span class="badge ${j.status === "completed" ? "badge-ok" : j.status === "failed" ? "badge-err" : "badge-warn"}">${j.status}</span>
      </div>`).join("")
    : '<span class="muted small">No runs yet in this session.</span>';
}

// --- Configuration UI ---
async function loadConfig() {
  const data = await api("/api/config");
  currentConfig = data.config;
  $("config-yaml-preview").textContent = data.yaml;
  renderConfigForm(currentConfig);
}

function renderConfigForm(cfg) {
  const f = $("config-form");
  const textField = (label, path, val, type = "text", placeholder = "") => `
    <div class="field">
      <label>${label}</label>
      <input class="input" type="${type}" data-cfg="${path}" value="${escapeAttr(val ?? "")}" placeholder="${placeholder}" />
    </div>`;
  const listField = (label, path, arr) => `
    <div class="field">
      <label>${label} <span class="muted">(comma-separated)</span></label>
      <input class="input" type="text" data-cfg-list="${path}" value="${escapeAttr((arr || []).join(", "))}" />
    </div>`;
  const checkField = (label, path, val) => `
    <label class="field-check">
      <input type="checkbox" data-cfg-bool="${path}" ${val ? "checked" : ""} />
      <span>${label}</span>
    </label>`;

  f.innerHTML = `
    <div class="card">
      <div class="card-header">
        <h3>Plex Server</h3>
        <button class="btn btn-sm btn-secondary" onclick="testPlexConnection()">Test &amp; Fetch Libraries</button>
      </div>
      ${textField("Plex URL", "plex.url", cfg.plex.url, "url", "http://192.168.1.10:32400")}
      ${textField("Plex Token", "plex.token", cfg.plex.token, "password", "Your X-Plex-Token")}
      ${listField("Target Libraries", "plex.libraries", cfg.plex.libraries)}
      <div id="plex-test-result" class="muted small" style="margin-bottom:0.5rem;"></div>
      ${textField("Timeout (seconds)", "plex.timeout_seconds", cfg.plex.timeout_seconds, "number")}
      ${checkField("Skip SSL Certificate Verification", "plex.skip_verify_ssl", cfg.plex.skip_verify_ssl)}
    </div>

    <div class="card">
      <div class="card-header"><h3>API Keys &amp; General</h3></div>
      ${textField("TMDB API Key", "tmdb.api_key", cfg.tmdb.api_key, "password")}
      ${textField("TMDB Language", "tmdb.language", cfg.tmdb.language)}
      ${textField("TVDB v4 API Key (optional)", "tvdb.api_key", cfg.tvdb.api_key, "password")}
      ${textField("Kometa Config Directory", "kometa.config_dir", cfg.kometa.config_dir, "text", "/opt/kometa/config")}
      ${textField("Delay Between Items (seconds)", "general.delay_seconds", cfg.general.delay_seconds, "number")}
      ${checkField("Verbose Logging (superchat)", "general.verbose", cfg.general.verbose)}
    </div>

    <div class="card">
      <div class="card-header"><h3>Artwork &amp; Grab All Posters</h3></div>
      ${textField("Asset Directory", "artwork.asset_dir", cfg.artwork.asset_dir)}
      ${textField("Poster Directory (non-asset mode)", "artwork.poster_dir", cfg.artwork.poster_dir)}
      ${textField("TMDB Logo Directory", "artwork.logo_dir", cfg.artwork.logo_dir)}
      ${textField("Poster Depth (0 = all)", "artwork.poster_depth", cfg.artwork.poster_depth, "number")}
      ${textField("Default Years Back (0 = all time)", "artwork.default_years_back", cfg.artwork.default_years_back, "number")}
      ${checkField("Use Kometa Asset Naming", "artwork.use_asset_naming", cfg.artwork.use_asset_naming)}
      ${checkField("Use Asset Folders", "artwork.use_asset_folders", cfg.artwork.use_asset_folders)}
      ${checkField("Sort Assets by Library", "artwork.assets_by_library", cfg.artwork.assets_by_library)}
      ${checkField("Use A-Z Subfolders", "artwork.use_asset_subfolders", cfg.artwork.use_asset_subfolders)}
      ${checkField("Use movie/show Type Subfolders", "artwork.use_asset_type_subfolders", cfg.artwork.use_asset_type_subfolders)}
      ${checkField("Include Seasons", "artwork.seasons", cfg.artwork.seasons)}
      ${checkField("Include Episodes", "artwork.episodes", cfg.artwork.episodes)}
      ${checkField("Include Backgrounds", "artwork.backgrounds", cfg.artwork.backgrounds)}
      ${checkField("Include Logos", "artwork.logos", cfg.artwork.logos)}
      ${checkField("Include Square Art", "artwork.square_art", cfg.artwork.square_art)}
      ${checkField("Only Current Artwork", "artwork.only_current", cfg.artwork.only_current)}
      ${checkField("Detect EXIF Overlays (Kometa/TCM)", "artwork.detect_overlays", cfg.artwork.detect_overlays)}
      ${checkField("Threaded Downloads", "artwork.threaded_downloads", cfg.artwork.threaded_downloads)}
    </div>

    <div class="card">
      <div class="card-header"><h3>Reset Posters</h3></div>
      ${listField("Target Labels (blank = all items)", "reset_posters.target_labels", cfg.reset_posters.target_labels)}
      ${checkField("Dry Run (log only, no changes)", "reset_posters.dry_run", cfg.reset_posters.dry_run)}
      ${checkField("Reset Seasons", "reset_posters.reset_seasons", cfg.reset_posters.reset_seasons)}
      ${checkField("Reset Episodes", "reset_posters.reset_episodes", cfg.reset_posters.reset_episodes)}
      ${checkField("Reset Square Art", "reset_posters.reset_square_art", cfg.reset_posters.reset_square_art)}
      ${checkField("Remove Target Labels After Reset", "reset_posters.remove_labels", cfg.reset_posters.remove_labels)}
      ${checkField("Override Kometa Overlay Guard", "reset_posters.override_overlay_guard", cfg.reset_posters.override_overlay_guard)}
      ${checkField("Track Resume Status", "reset_posters.track_status", cfg.reset_posters.track_status)}
    </div>

    <div class="card">
      <div class="card-header"><h3>Collections, Maintenance &amp; Status Sync</h3></div>
      ${listField("Keep Collections (never delete)", "collections.keep", cfg.collections.keep)}
      ${textField("Delete Collections Containing", "collections.delete_containing", cfg.collections.delete_containing)}
      ${textField("Low Poster Count Threshold", "maintenance.low_poster_threshold", cfg.maintenance.low_poster_threshold, "number")}
      ${checkField("Refresh 1970-01-01 Dates Only", "maintenance.refresh_1970_only", cfg.maintenance.refresh_1970_only)}
      ${checkField("Rematch Unmatched Items Only", "maintenance.rematch_unmatched_only", cfg.maintenance.rematch_unmatched_only)}
      ${checkField("Adjust Epoch (1970) Dates Only", "maintenance.adjust_date_epoch_only", cfg.maintenance.adjust_date_epoch_only)}
      ${textField("Target Plex URL (for Apply Status)", "status_sync.target_plex_url", cfg.status_sync.target_plex_url)}
      ${textField("Target Plex Token", "status_sync.target_plex_token", cfg.status_sync.target_plex_token, "password")}
    </div>

    <div class="card">
      <div class="card-header"><h3>People, Metadata Export &amp; Captions</h3></div>
      ${textField("Actor Cast Depth", "people.cast_depth", cfg.people.cast_depth, "number")}
      ${textField("Top Actor Count", "people.top_count", cfg.people.top_count, "number")}
      ${textField("Crew Target Job", "people.crew_target_job", cfg.people.crew_target_job)}
      ${textField("TMDB People Dir", "people.tmdb_people_dir", cfg.people.tmdb_people_dir)}
      ${checkField("Actor Count: Build Kometa YAML", "people.build_collections", cfg.people.build_collections)}
      ${checkField("Metadata Export: Only First Genre", "metadata_export.only_first_genre", cfg.metadata_export.only_first_genre)}
      ${checkField("Metadata Export: Include Artwork Files", "metadata_export.include_files", cfg.metadata_export.include_files)}
      ${textField("YouTube Captions Channel URL", "captions.channel_url", cfg.captions.channel_url, "url")}
    </div>
  `;
}

function escapeAttr(v) {
  return String(v).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");
}

function setByPath(obj, path, val) {
  const parts = path.split(".");
  let cur = obj;
  for (let i = 0; i < parts.length - 1; i++) {
    cur = cur[parts[i]];
  }
  cur[parts[parts.length - 1]] = val;
}

function collectConfigFromForm() {
  const copy = JSON.parse(JSON.stringify(currentConfig));
  document.querySelectorAll("[data-cfg]").forEach((el) => {
    const val = el.type === "number" ? Number(el.value || 0) : el.value;
    setByPath(copy, el.dataset.cfg, val);
  });
  document.querySelectorAll("[data-cfg-bool]").forEach((el) => {
    setByPath(copy, el.dataset.cfgBool, el.checked);
  });
  document.querySelectorAll("[data-cfg-list]").forEach((el) => {
    const arr = el.value.split(",").map((s) => s.trim()).filter(Boolean);
    setByPath(copy, el.dataset.cfgList, arr);
  });
  return copy;
}

$("btn-save-config").addEventListener("click", async () => {
  try {
    const next = collectConfigFromForm();
    const res = await api("/api/config", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(next),
    });
    currentConfig = res.config;
    $("config-yaml-preview").textContent = res.yaml;
    $("legacy-banner").classList.add("hidden");
    showToast("Saved configuration to " + res.saved);
    init();
  } catch (e) {
    showToast("Save failed: " + e.message);
  }
});

$("btn-toggle-yaml").addEventListener("click", () => {
  $("config-yaml-wrap").classList.toggle("hidden");
});

async function testPlexConnection() {
  const draft = collectConfigFromForm();
  const out = $("plex-test-result");
  out.textContent = "Testing connection...";
  try {
    const res = await api("/api/plex/test", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        url: draft.plex.url,
        token: draft.plex.token,
        skip_verify_ssl: draft.plex.skip_verify_ssl,
      }),
    });
    const names = (res.sections || []).map((s) => s.title);
    out.innerHTML = `<span style="color:var(--ok)">Connected to <strong>${res.server.FriendlyName}</strong> (${res.server.Version}). Libraries: ${names.join(", ")}</span>`;
  } catch (e) {
    out.innerHTML = `<span style="color:var(--danger)">Failed: ${e.message}</span>`;
  }
}

// Legacy Migration Modal
$("btn-open-migrate").addEventListener("click", () => $("migrate-modal").classList.remove("hidden"));
function closeMigrateModal() { $("migrate-modal").classList.add("hidden"); }
$("migrate-file").addEventListener("change", async (e) => {
  const file = e.target.files[0];
  if (!file) return;
  $("migrate-input").value = await file.text();
});
$("btn-migrate-apply").addEventListener("click", async () => {
  try {
    const res = await api("/api/config/import-legacy", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ yaml: $("migrate-input").value, apply: true }),
    });
    currentConfig = res.config;
    renderConfigForm(currentConfig);
    $("config-yaml-preview").textContent = res.yaml;
    $("migrate-notes").textContent = (res.notes || []).join(" ");
    $("legacy-banner").classList.add("hidden");
    showToast("Migrated and saved v2 config!");
    closeMigrateModal();
  } catch (e) {
    showToast("Migration failed: " + e.message);
  }
});

// --- Plex Image Picker ---
function renderLetterBar() {
  const letters = ["", "0-9", ..."ABCDEFGHIJKLMNOPQRSTUVWXYZ".split("")];
  $("picker-letters").innerHTML = letters.map((l) => `
    <button class="letter-btn ${pickerLetter === l ? "active" : ""}" onclick="setPickerLetter('${l}')">${l || "All"}</button>
  `).join("");
}

function setPickerLetter(l) {
  pickerLetter = l;
  pickerPage = 1;
  renderLetterBar();
  loadPickerItems();
}

async function loadPickerLibraries() {
  try {
    const data = await api("/api/picker/libraries");
    const sel = $("picker-library");
    sel.innerHTML = (data.libraries || []).map((l) => `<option value="${l.key}">${l.title} (${l.type})</option>`).join("");
    if (data.libraries && data.libraries.length > 0) {
      pickerSection = data.libraries[0].key;
      renderLetterBar();
      loadPickerItems();
    }
  } catch (e) {
    $("picker-items").innerHTML = `<p class="muted">Configure Plex URL &amp; Token first (${e.message}).</p>`;
  }
}

$("picker-library").addEventListener("change", (e) => {
  pickerSection = e.target.value;
  pickerPage = 1;
  closePickerDetail();
  loadPickerItems();
});
$("picker-search").addEventListener("input", () => { pickerPage = 1; loadPickerItems(); });
$("picker-missing-only").addEventListener("change", () => { pickerPage = 1; loadPickerItems(); });

$("btn-picker-refresh").addEventListener("click", async () => {
  try {
    const res = await api("/api/picker/refresh-cache", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ asset_dir: $("picker-asset-dir").value }),
    });
    showToast(`Scanned asset dir: ${res.asset_root}`);
    loadPickerItems();
  } catch (e) {
    showToast("Scan failed: " + e.message);
  }
});

async function loadPickerItems() {
  if (!pickerSection) return;
  const params = new URLSearchParams({
    section: pickerSection,
    q: $("picker-search").value,
    letter: pickerLetter,
    missing_only: $("picker-missing-only").checked ? "1" : "0",
    page: String(pickerPage),
  });
  const data = await api(`/api/picker/items?${params}`);
  const items = data.items || [];
  $("picker-items").innerHTML = items.length
    ? items.map((it) => `
      <div class="poster-card" onclick="openPickerItem('${it.rating_key}', '')">
        <img loading="lazy" src="${it.thumb ? `/api/picker/proxy?path=${encodeURIComponent(it.thumb)}` : ""}" alt="${escapeAttr(it.title)}" />
        <div class="poster-meta">
          <div class="poster-title" title="${escapeAttr(it.title)}">${it.title}</div>
          <div class="row-gap" style="margin-top:0.25rem;">
            <span class="muted small">${it.year || ""}</span>
            ${it.has_poster ? '<span class="badge badge-ok">P</span>' : ""}
            ${it.has_background ? '<span class="badge badge-ok">BG</span>' : ""}
          </div>
        </div>
      </div>`).join("")
    : '<p class="muted">No items match this filter.</p>';

  $("picker-pagination").innerHTML = `
    <button class="btn btn-sm" ${data.page <= 1 ? "disabled" : ""} onclick="pickerPage=${data.page - 1};loadPickerItems()">Prev</button>
    <span class="muted small">Page ${data.page} of ${data.total_pages} (${data.total} items)</span>
    <button class="btn btn-sm" ${data.page >= data.total_pages ? "disabled" : ""} onclick="pickerPage=${data.page + 1};loadPickerItems()">Next</button>
  `;
}

async function openPickerItem(ratingKey, parentShowKey) {
  pickerDetailKey = ratingKey;
  if (parentShowKey !== undefined) pickerParentShowKey = parentShowKey;
  const artType = $("picker-art-type").value;
  let data;
  try {
    data = await api(`/api/picker/item/${ratingKey}?art_type=${artType}`);
  } catch (e) {
    showToast("Failed to load item: " + e.message);
    return;
  }
  const it = data.item;
  if (it.type === "show") pickerParentShowKey = it.ratingKey;

  $("picker-detail").classList.remove("hidden");
  $("picker-detail-title").textContent = `${it.title}${it.year ? ` (${it.year})` : ""}`;
  $("picker-breadcrumb").textContent = `${it.type.toUpperCase()} • ratingKey ${it.ratingKey}`;

  const chWrap = $("picker-children");
  if (data.children && data.children.length > 0) {
    chWrap.classList.remove("hidden");
    chWrap.innerHTML = data.children.map((c) => `
      <button class="btn btn-sm btn-secondary" onclick="openPickerItem('${c.ratingKey}', '${pickerParentShowKey}')">
        ${c.type === "episode" ? `E${String(c.index).padStart(2, "0")} ` : ""}${c.title}
      </button>
    `).join("");
  } else {
    chWrap.classList.add("hidden");
    chWrap.innerHTML = "";
  }

  const arts = data.artworks || [];
  $("picker-artworks").innerHTML = arts.length
    ? arts.map((a) => {
        const imgPath = a.thumb || a.key;
        const src = imgPath.startsWith("/") ? `/api/picker/proxy?path=${encodeURIComponent(imgPath)}` : imgPath;
        return `
          <div class="artwork-card">
            <img loading="lazy" src="${src}" />
            <div class="artwork-actions">
              <span class="muted small">${a.provider || "plex"}${a.selected ? " ★" : ""}</span>
              <button class="btn btn-sm btn-primary" onclick="downloadPickerArt('${escapeAttr(imgPath)}')">Save</button>
            </div>
          </div>`;
      }).join("")
    : '<p class="muted">No artwork returned by Plex for this type.</p>';
  $("picker-detail").scrollIntoView({ behavior: "smooth" });
}

function closePickerDetail() {
  $("picker-detail").classList.add("hidden");
}

$("picker-art-type").addEventListener("change", () => {
  if (pickerDetailKey) openPickerItem(pickerDetailKey, pickerParentShowKey);
});

async function downloadPickerArt(imgPath) {
  try {
    const res = await api("/api/picker/download", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        rating_key: pickerDetailKey,
        parent_show_key: pickerParentShowKey,
        art_type: $("picker-art-type").value,
        image_path: imgPath,
        asset_dir: $("picker-asset-dir").value,
      }),
    });
    showToast("Saved to " + res.saved);
  } catch (e) {
    showToast("Download failed: " + e.message);
  }
}

$("btn-picker-upload-url").addEventListener("click", async () => {
  try {
    const res = await api("/api/picker/upload-url", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        rating_key: pickerDetailKey,
        parent_show_key: pickerParentShowKey,
        art_type: $("picker-art-type").value,
        image_url: $("picker-upload-url").value,
        asset_dir: $("picker-asset-dir").value,
      }),
    });
    $("picker-upload-url").value = "";
    showToast("Saved to " + res.saved);
  } catch (e) {
    showToast("URL upload failed: " + e.message);
  }
});

$("btn-picker-upload-file").addEventListener("click", async () => {
  const file = $("picker-upload-file").files[0];
  if (!file) return showToast("Choose a file first.");
  const fd = new FormData();
  fd.append("image_file", file);
  fd.append("rating_key", pickerDetailKey);
  fd.append("parent_show_key", pickerParentShowKey);
  fd.append("art_type", $("picker-art-type").value);
  fd.append("asset_dir", $("picker-asset-dir").value);
  try {
    const res = await api("/api/picker/upload-file", { method: "POST", body: fd });
    showToast("Saved to " + res.saved);
  } catch (e) {
    showToast("Upload failed: " + e.message);
  }
});

init();
