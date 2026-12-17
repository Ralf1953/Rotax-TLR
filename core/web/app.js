/* TLR-Win user interface */
(function () {
  "use strict";
  const $ = (s) => document.querySelector(s);
  const $$ = (s) => Array.from(document.querySelectorAll(s));

  const state = { view: "home", status: {}, cal: null, pages: null, page: 0, monTimer: null, jobTimer: null,
                  thr: null, adTimer: null };

  // ------------------------------------------------------------------ i18n
  // The texts live in editable files (lang/en.json, lang/de.json) in the
  // program folder; the button top right switches between them.
  let LANG = {}, LANGCODE = "en";
  function t(key) {
    let s = (LANG && LANG[key] != null) ? LANG[key] : key;
    for (let i = 1; i < arguments.length; i++) s = s.split("{" + (i - 1) + "}").join(arguments[i]);
    return s;
  }
  function applyI18n(root) {
    (root || document).querySelectorAll("[data-i18n]").forEach((el) => { el.textContent = t(el.dataset.i18n); });
    (root || document).querySelectorAll("[data-i18n-html]").forEach((el) => { el.innerHTML = t(el.dataset.i18nHtml); });
    (root || document).querySelectorAll("[data-i18n-title]").forEach((el) => { el.title = t(el.dataset.i18nTitle); });
  }
  async function loadLang(code) {
    try {
      const d = await (await fetch("/api/lang?code=" + encodeURIComponent(code))).json();
      LANG = d; LANGCODE = code;
      document.documentElement.lang = code;
      // the button shows the language it switches TO
      $("#btnLang").textContent = code === "de" ? "EN" : "DE";
      applyI18n();
      refreshStatus();                 // re-label chips / "Saved files"
      const demo = $("#portSel option[value='DEMO']");
      if (demo) demo.textContent = t("demo.option");
      TLRInstruments.setLang(code);   // relabel instruments + readouts
      if (state.view === "help") loadHelp();   // show the manual in the new language
      if (state.view === "calibrate" && state.cal) renderCal(); // relabel the rows
      if (state.view === "setup" && state.status.connected) loadSetup();
    } catch (e) { /* keep current */ }
  }
  async function toggleLang() {
    const next = LANGCODE === "de" ? "en" : "de";
    try { localStorage.setItem("tlrwin.lang", next); } catch (e) {}
    await loadLang(next);
    post("/api/lang/set", { code: next }).catch(() => {});
  }

  // ------------------------------------------------------------------ API
  async function api(path, opts) {
    const o = Object.assign({ method: "GET" }, opts || {});
    if (o.json !== undefined) {
      o.method = o.method === "GET" ? "POST" : o.method;
      o.headers = Object.assign({ "Content-Type": "application/json" }, o.headers || {});
      o.body = JSON.stringify(o.json);
      delete o.json;
    }
    let r;
    try { r = await fetch(path, o); }
    catch (e) { throw new Error(t("err.notrunning")); }
    const data = await r.json().catch(() => ({}));
    if (!r.ok || data.error) throw new Error(data.error || t("err.code", r.status));
    return data;
  }
  const post = (p, json) => api(p, { method: "POST", json: json || {} });

  function msg(text, err) {
    const s = $("#statusLine");
    s.textContent = err ? "/ERROR: " + text : text;
    s.classList.toggle("err", !!err);
  }

  function ask(title, html, yes) {
    return new Promise((resolve) => {
      const d = $("#dlg");
      $("#dlgTitle").textContent = title;
      $("#dlgBody").innerHTML = html;
      $("#dlgYes").textContent = yes || t("btn.ok");
      d.onclose = () => resolve(d.returnValue === "yes");
      d.showModal();
      $("#dlgNo").focus();
    });
  }
  const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
  const linkify = (s) => s.replace(/(https?:\/\/[^\s<]+)/g, '<a href="$1" target="_blank" rel="noopener">$1</a>');

  // single-button information dialog (reuses #dlg)
  function info(title, html, wide) {
    const d = $("#dlg");
    $("#dlgTitle").textContent = title;
    $("#dlgBody").innerHTML = html;
    $("#dlgNo").hidden = true;
    $("#dlgYes").textContent = t("btn.ok");
    d.classList.toggle("wide", !!wide);
    d.onclose = () => { $("#dlgNo").hidden = false; d.classList.remove("wide"); };
    d.showModal();
    $("#dlgYes").focus();
  }
  function showCopyright() {
    info("Copyright © R. Kleinjung", '<pre class="copyright-text">' + linkify(esc(t("copyright.text"))) + "</pre>", true);
  }

  // ------------------------------------------------------------------ Status / connection
  async function refreshPorts() {
    try {
      const r = await api("/api/ports");
      const sel = $("#portSel");
      sel.innerHTML = "";
      for (const p of r.ports) {
        const o = document.createElement("option");
        o.value = p.device; o.textContent = `${p.device} – ${p.description}`;
        sel.appendChild(o);
      }
      const demo = document.createElement("option");
      demo.value = "DEMO"; demo.textContent = t("demo.option");
      sel.appendChild(demo);
      if (r.last && r.ports.some((p) => p.device === r.last)) sel.value = r.last;
      else if (!r.ports.length) sel.value = "DEMO";
    } catch (e) { msg(e.message, true); }
  }

  async function refreshStatus() {
    try {
      const s = await api("/api/status");
      state.status = s;
      $("#portLabel").textContent = s.connected ? `(${s.port}:)` : "(—)";
      const chip = $("#chipTcu");
      if (s.connected && s.version) {
        chip.textContent = `${s.version}  ${s.dataset}${s.demo ? "  DEMO" : ""}`;
        chip.className = "chip " + (s.version === "TLR46" ? "on" : "warn");
      } else if (s.connected) { chip.textContent = t("chip.notresponding"); chip.className = "chip warn"; }
      else { chip.textContent = t("chip.notcu"); chip.className = "chip off"; }
      const lc = $("#chipLog");
      lc.textContent = s.log ? `LOG: ON  ${s.log_name}` : "LOG: OFF";
      lc.className = "chip " + (s.log ? "rec" : "off");
      $("#btnConnect").hidden = s.connected;
      $("#btnDisconnect").hidden = !s.connected;
      $("#portSel").disabled = s.connected;
      $("#dataDir").textContent = t("status.savedfiles", s.data_dir);
    } catch (e) { /* still */ }
  }

  async function connect() {
    const port = $("#portSel").value;
    msg(t("msg.connecting", port));
    try {
      const r = await post("/api/connect", { port });
      await refreshStatus();
      if (r.warning) msg(r.warning, true);
      else msg(t("msg.connected", state.status.version, port));
      if (["monitor"].includes(state.view)) go(state.view);
    } catch (e) { msg(e.message, true); }
  }
  async function disconnect() {
    stopMonitorPoll();
    await post("/api/disconnect").catch(() => {});
    await refreshStatus();
    msg(t("msg.disconnected"));
  }
  async function scanTCU() {
    msg(t("msg.scanning"));
    $("#btnScan").disabled = true;
    try {
      const r = await post("/api/scan");
      await refreshStatus();
      if (r.found) {
        const sel = $("#portSel");
        if (!Array.from(sel.options).some((o) => o.value === r.port)) {
          const o = document.createElement("option");
          o.value = r.port; o.textContent = r.port; sel.appendChild(o);
        }
        sel.value = r.port;
        msg(t("msg.scan.found", r.version, r.port));
        if (state.view === "monitor") go("monitor");
      } else {
        msg(t("msg.scan.none"), true);
      }
    } catch (e) { msg(e.message, true); }
    finally { $("#btnScan").disabled = false; }
  }

  // ------------------------------------------------------------------ Navigation
  const CFG_VIEWS = ["cfg", "read", "view", "print", "setup", "calibrate"];
  function go(v) {
    if (v === "quit") return quit();
    if (state.view === "monitor" && v !== "monitor") leaveMonitor();
    if (state.view === "throttle" && v !== "throttle") leaveThrottle();
    if (v === "cfg") v = CFG_VIEWS.includes(state.view) && state.view !== "cfg" ? state.view : "cfgmenu";
    state.view = v;
    const inCfg = CFG_VIEWS.includes(v) || v === "cfgmenu";
    $("#cfgMenu").hidden = !inCfg;
    $$("#mainMenu button").forEach((b) => b.classList.toggle("active",
      b.dataset.go === v || (b.dataset.go === "cfg" && inCfg)));
    $$("#cfgMenu button").forEach((b) => b.classList.toggle("active", b.dataset.go === v));
    $$(".view").forEach((s) => (s.hidden = true));
    const show = v === "cfgmenu" ? "home" : v;
    const sec = $("#v-" + show);
    if (sec) sec.hidden = false;
    if (v === "cfgmenu") msg(t("msg.cfghelp"));
    if (v === "monitor") enterMonitor();
    if (v === "read") readData();
    if (v === "view") loadView();
    if (v === "print") loadPrint();
    if (v === "throttle") enterThrottle();
    if (v === "graphs") loadGraphs();
    if (v === "help") loadHelp();
    if (v === "setup") loadSetup();
    if (v === "calibrate") loadCalibration();
  }

  function loadHelp() {
    const q = "lang=" + LANGCODE + "&t=" + Date.now();
    $("#manualFrame").src = "/api/manual?" + q;
    $("#lnkManual").href = "/api/manual?" + q;
    $("#lnkManualDl").href = "/api/manual?dl=1&" + q;
    msg(t("help.help"));
  }

  async function quit() {
    if (!(await ask(t("dlg.quit.title"), t("dlg.quit.body"), t("btn.quit")))) return;
    stopMonitorPoll();
    await post("/api/quit").catch(() => {});
    $$(".view").forEach((s) => (s.hidden = true));
    $("#v-quit").hidden = false;
    msg(t("msg.terminated"));
    setTimeout(() => window.close(), 400);
  }

  // ------------------------------------------------------------------ MONITOR
  let G = false;
  function buildGauges() {
    if (G) return;
    TLRInstruments.build($("#gauges"), $("#readouts"), LANGCODE);
    G = true;
  }
  async function enterMonitor() {
    buildGauges();
    if (!state.status.connected) { msg(t("msg.notconnected"), true); return; }
    try { await post("/api/monitor/start"); } catch (e) { msg(e.message, true); return; }
    msg(t("msg.monitorhelp", state.status.dataset || ""));
    stopMonitorPoll();
    state.monTimer = setInterval(pollMonitor, 150);
  }
  function stopMonitorPoll() { if (state.monTimer) clearInterval(state.monTimer); state.monTimer = null; }
  async function leaveMonitor() {
    stopMonitorPoll();
    if (state.status.log) {
      const keep = await ask(t("dlg.logrun.title"), t("dlg.logrun.body"), t("btn.continuerec"));
      if (keep) return;
    }
    await post("/api/monitor/stop").catch(() => {});
    refreshStatus();
  }
  async function pollMonitor() {
    let m;
    try { m = await api("/api/monitor"); } catch (e) { $("#monStatus").textContent = e.message; return; }
    const d = m.data;
    const stale = !d || m.age === null || m.age > 2.5;
    if (G) {
      const live = d && !stale;
      const vals = {
        rpm: live ? d.speed : null, throttle: live ? d.load : null,
        p_act: live ? d.airbox : null, p_nom: live ? d.setpoint : null,
        p_amb: live ? d.ambient : null, servo: live ? d.servo : null, t_airbox: live ? d.temp : null,
      };
      const boost = TLRInstruments.update(vals);
      const bl = $("#lampBoost"), bt = $("#txtBoost");
      bl.classList.toggle("on", !!boost);
      bt.classList.toggle("on", !!boost);
      bt.textContent = boost ? t("mon.boost", Math.round(d.airbox), TLRInstruments.BOOST_MBAR) : "";
    }
    const ms = $("#monStatus");
    if (m.error) { ms.textContent = "/ERROR: " + t("mon.err", m.error); ms.className = "err"; }
    else { ms.textContent = t("mon.status", state.status.dataset || "", state.status.version || ""); ms.className = ""; }
    $("#rawLine").textContent = d ? "P: " + d.raw.join(" ") : "";
    const lb = $("#btnLog"), ls = $("#logState");
    lb.classList.toggle("on", m.log);
    ls.classList.toggle("on", m.log);
    ls.textContent = m.log ? "LOG: ON" : "LOG: OFF";
    $("#logFile").textContent = m.log ? t("logfile.lines", m.log_name, m.log_lines) : (state.lastLog ? t("logfile.last", state.lastLog) : "");
    if (m.log !== state.status.log) refreshStatus();
  }
  async function toggleLog() {
    if (state.view !== "monitor") return;
    try {
      if (state.status.log) {
        await post("/api/log/stop");
        msg(t("msg.csvclosed", state.status.log_name));
        state.lastLog = state.status.log_name;
      } else {
        const r = await post("/api/log/start");
        msg(t("msg.logon", r.name));
      }
      await refreshStatus();
    } catch (e) { msg(e.message, true); }
  }

  // ------------------------------------------------------------------ background jobs
  function trackJob(progEl, onDone) {
    progEl.hidden = false;
    progEl.classList.remove("err");
    const fill = progEl.querySelector(".fill"), txt = progEl.querySelector("span");
    if (state.jobTimer) clearInterval(state.jobTimer);
    state.jobTimer = setInterval(async () => {
      let j;
      try { j = (await api("/api/job")).job; } catch (e) { return; }
      if (!j) return;
      fill.style.width = Math.round(j.progress * 100) + "%";
      txt.textContent = j.error ? "ERROR: " + j.error : j.message;
      if (j.done) {
        clearInterval(state.jobTimer); state.jobTimer = null;
        if (j.error) { progEl.classList.add("err"); msg(j.error, true); }
        else msg(j.message);
        onDone && onDone(j);
        refreshStatus();
      }
    }, 250);
  }

  // ------------------------------------------------------------------ SETUP (C > S) – read-only
  async function loadSetup() {
    if (!state.status.connected) { msg(t("msg.notcon.tcu"), true); return; }
    try {
      const s = await api("/api/setup");
      $("#suEngine").textContent = s.engine_valid ? s.engine : t("setup.notvalid");
      $("#suHours").textContent = s.hours_valid ? s.hours_text + " [h:mm]" : t("setup.notvalid");
      msg(t("setup.help"));
    } catch (e) { msg(e.message, true); }
  }

  // ------------------------------------------------------------------ CALIBRATE (C > C) – read-only
  async function loadCalibration() {
    if (!state.status.connected) { msg(t("msg.notcon.tcu"), true); return; }
    msg("READ_CALIBRATION …");
    try {
      const c = await api("/api/calibration");
      state.cal = c;
      renderCal();
      msg(t("cal.help"));
    } catch (e) { msg(e.message, true); }
  }
  function renderCal() {
    const c = state.cal, tb = $("#calTable tbody");
    tb.innerHTML = "";
    for (const f of c.fields) {
      const tr = document.createElement("tr");
      const cur = c.values[f.key], std = c.standard[f.key];
      const label = LANG["cal.f." + f.key] ? t("cal.f." + f.key) : f.label;
      tr.innerHTML = `<td>${esc(label)}</td><td class="num">${cur}</td>
        <td class="num ${cur !== std ? "dev" : ""}">${std}</td>`;
      tb.appendChild(tr);
    }
  }

  // ------------------------------------------------------------------ READ_DATA (C > R)
  async function readData() {
    if (state.jobTimer) return;                 // a read is already running
    if (!state.status.connected) return msg(t("msg.notcon.tcu"), true);
    try {
      await post("/api/memory/read");
      msg(t("read.reading"));
      trackJob($("#rdProg"), (j) => { if (!j.error) { state.pages = null; msg(t("read.donehelp", j.message)); } });
    } catch (e) { msg(e.message, true); }
  }
  async function clearData() {
    if (!(await ask(t("dlg.clear.title"), t("dlg.clear.body"), t("btn.cleardata")))) return;
    try {
      await post("/api/data/clear");
      state.pages = null; state.lastLog = null;
      msg(t("msg.cleared"));
      await refreshStatus();
    } catch (e) { msg(e.message, true); }
  }
  // ------------------------------------------------------------------ VIEW_DATA / PRINT_DATA
  async function loadView() {
    try {
      const r = await api("/api/memory");
      if (!r.loaded) { $("#vwText").textContent = t("view.nodata"); $("#vwPage").textContent = ""; $("#vwSource").textContent = ""; state.pages = null; return; }
      state.pages = r.pages; state.page = 0;
      $("#vwSource").textContent = r.source;
      showPage();
      msg(t("view.help"));
    } catch (e) { msg(e.message, true); }
  }
  function showPage() {
    if (!state.pages) return;
    $("#vwText").textContent = state.pages[state.page].join("\n");
    $("#vwPage").textContent = t("view.page", state.page + 1, state.pages.length);
    $("#vwText").scrollTop = 0;
  }
  function page(delta) {
    if (state.view !== "view" || !state.pages) return;
    state.page = Math.max(0, Math.min(state.pages.length - 1, state.page + delta));
    showPage();
  }
  async function loadPrint() {
    try {
      const r = await api("/api/memory");
      if (!r.loaded) { $("#pdfFrame").removeAttribute("src"); $("#prInfo").textContent = t("print.nodata.info"); msg(t("print.nodata.msg"), true); return; }
      const ts = Date.now();
      $("#pdfFrame").src = "/api/memory/pdf?t=" + ts;
      $("#lnkPdf").href = "/api/memory/pdf?t=" + ts;
      $("#lnkPdfDl").href = "/api/memory/pdf?dl=1&t=" + ts;
      $("#prInfo").textContent = r.source;
      msg(t("print.help"));
    } catch (e) { msg(e.message, true); }
  }

  // ------------------------------------------------------------------ GRAPHS (G)
  async function loadGraphs() {
    try {
      const r = await api("/api/logs");
      const sel = $("#logSel");
      sel.innerHTML = "";
      for (const f of r.logs) {
        const o = document.createElement("option");
        o.value = f.name;
        o.textContent = `${f.name}  (${f.modified}, ${(f.size / 1024).toFixed(0)} KB)`;
        sel.appendChild(o);
      }
      if (r.logs.length) {
        showLogPdf(sel.value);
        msg(t("graphs.help"));
      } else {
        $("#logFrame").removeAttribute("src");
        $("#logInfo").textContent = t("graphs.none.info");
        msg(t("graphs.none.msg"), true);
      }
    } catch (e) { msg(e.message, true); }
  }
  function showLogPdfQuery(q, label) {
    const ts = "&t=" + Date.now();
    $("#logFrame").src = "/api/logs/pdf?" + q + ts;
    $("#lnkLogPdf").href = "/api/logs/pdf?" + q + ts;
    $("#lnkLogPdfDl").href = "/api/logs/pdf?dl=1&" + q + ts;
    $("#logInfo").textContent = t("graphs.chartsfor", label);
  }
  function showLogPdf(name) {
    showLogPdfQuery("name=" + encodeURIComponent(name), name);
  }
  async function browseLog() {
    try {
      const r = await api("/api/logs/browse");   // native Open dialog, starts in Data\Logs
      if (!r.path) return;                        // user canceled
      showLogPdfQuery("path=" + encodeURIComponent(r.path), r.path);
      msg(t("graphs.chartsfrom", r.path));
    } catch (e) { msg(e.message, true); }
  }

  // ------------------------------------------------------------------ THROTTLE (T)
  function enterThrottle() {
    state.thr = { step: 0, idle: null, full: null, ad: null };
    $("#adMarkIdle").hidden = $("#adMarkFull").hidden = true;
    $("#tResult").hidden = true;
    if (!state.status.connected) { setStep(t("msg.notcon.tcu"), "err"); msg(t("msg.notcon.tcu"), true); return; }
    setStep(t("thr.step.idle"));
    $("#btnTEnter").textContent = t("thr.btn.takeidle");
    msg(t("thr.help"));
    if (state.adTimer) clearInterval(state.adTimer);
    state.adTimer = setInterval(pollAD, 250);
    pollAD();
  }
  function leaveThrottle() { if (state.adTimer) clearInterval(state.adTimer); state.adTimer = null; }
  function setStep(t, cls) { const s = $("#tStep"); s.textContent = t; s.className = "tstep" + (cls ? " " + cls : ""); }
  async function pollAD() {
    try {
      const r = await api("/api/throttle/ad");
      state.thr.ad = r.ad;
      $("#adVal").textContent = r.ad;
      $("#adFill").style.width = Math.max(0, Math.min(100, (r.ad / 1023) * 100)) + "%";
    } catch (e) { $("#adVal").textContent = "—"; msg(e.message, true); }
  }
  function mark(id, v) { const m = $(id); m.hidden = false; m.style.left = (v / 1023) * 100 + "%"; }
  async function throttleEnter() {
    const th = state.thr;
    if (!th || th.ad === null) return;
    if (th.step === 0) {
      th.idle = th.ad; mark("#adMarkIdle", th.idle); th.step = 1;
      setStep(t("thr.step.full", th.idle));
      $("#btnTEnter").textContent = t("thr.btn.takefull");
    } else if (th.step === 1) {
      th.full = th.ad; mark("#adMarkFull", th.full); th.step = 2;
      const rng = th.full - th.idle;
      $("#tOff").textContent = th.idle; $("#tRng").textContent = rng;
      $("#tResult").hidden = false;
      if (rng < 100) {
        setStep(t("thr.rangelimit", rng), "err");
        th.step = 3; $("#btnTEnter").textContent = "–"; return;
      }
      setStep(t("thr.offrng", th.idle, rng));
      $("#btnTEnter").textContent = t("thr.btn.store");
    } else if (th.step === 2) {
      try {
        const r = await post("/api/throttle/save", { idle: th.idle, full: th.full });
        th.step = 3;
        const chk = r.check_offset === r.offset && r.check_range === r.range;
        setStep(t("thr.complete", r.offset, r.range) + (chk ? "" : t("thr.reports", r.check_offset, r.check_range)), "done");
        $("#btnTEnter").textContent = "–";
        msg(t("thr.completemsg"));
      } catch (e) { setStep(e.message, "err"); msg(e.message, true); }
    }
  }

  // ------------------------------------------------------------------ keyboard
  document.addEventListener("keydown", (e) => {
    if ($("#dlg").open) return;
    const inInput = ["INPUT", "SELECT", "TEXTAREA"].includes(document.activeElement.tagName) && document.activeElement.type !== "checkbox";
    if (e.key === "Escape") {
      e.preventDefault();
      if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
      if (["read", "view", "print", "setup", "calibrate"].includes(state.view)) go("cfgmenu");
      else if (state.view !== "home") go("home");
      return;
    }
    if (state.view === "throttle" && e.key === "Enter") { e.preventDefault(); throttleEnter(); return; }
    if (state.view === "view" && (e.key === "PageDown" || e.key === "PageUp")) { e.preventDefault(); page(e.key === "PageDown" ? 1 : -1); return; }
    if (inInput || e.ctrlKey || e.altKey || e.metaKey) return;
    const k = e.key.toUpperCase();
    const cfg = ["cfgmenu", "read", "view", "print", "setup", "calibrate"].includes(state.view);
    if (state.view === "monitor" && k === "L") { e.preventDefault(); toggleLog(); return; }
    if (cfg) {
      const m = { R: "read", V: "view", P: "print", S: "setup", C: "calibrate" }[k];
      if (m) { e.preventDefault(); go(m); return; }
    }
    const main = { M: "monitor", C: "cfg", T: "throttle", G: "graphs", D: "download", H: "help", Q: "quit" }[k];
    if (main) { e.preventDefault(); go(main); }
  });

  // ------------------------------------------------------------------ events
  $$("nav button").forEach((b) => b.addEventListener("click", () => go(b.dataset.go)));
  $("#btnSetupRead").addEventListener("click", loadSetup);
  $("#btnCalRead").addEventListener("click", loadCalibration);
  $("#btnConnect").addEventListener("click", connect);
  $("#btnDisconnect").addEventListener("click", disconnect);
  $("#btnScan").addEventListener("click", scanTCU);
  $("#btnRefresh").addEventListener("click", refreshPorts);
  $("#btnLog").addEventListener("click", toggleLog);
  $("#btnRead").addEventListener("click", readData);
  $("#btnFolder").addEventListener("click", () => post("/api/open_folder").catch(() => {}));
  $("#btnDownload").setAttribute("href", "/api/download");
  $("#btnDownload").setAttribute("download", "TLR-Win-Data.zip");
  $("#btnDownload").addEventListener("click", () => msg(t("msg.downloaded")));
  $("#btnClear").addEventListener("click", clearData);
  $("#btnPgUp").addEventListener("click", () => page(-1));
  $("#btnPgDn").addEventListener("click", () => page(1));
  $("#btnTEnter").addEventListener("click", throttleEnter);
  $("#btnTRestart").addEventListener("click", enterThrottle);
  $("#logSel").addEventListener("change", (e) => showLogPdf(e.target.value));
  $("#btnLogRefresh").addEventListener("click", loadGraphs);
  $("#btnLogBrowse").addEventListener("click", browseLog);
  $("#btnLang").addEventListener("click", toggleLang);
  $("#btnCopyright").addEventListener("click", showCopyright);

  async function initLang() {
    let code = "en";
    try {
      const r = await (await fetch("/api/lang/list")).json();
      code = r.current || "en";
    } catch (e) {}
    try { const s = localStorage.getItem("tlrwin.lang"); if (s === "de" || s === "en") code = s; } catch (e) {}
    await loadLang(code);
  }

  initLang().then(() => refreshPorts()).then(refreshStatus);
  setInterval(refreshStatus, 2000);
  go("home");
})();
