/* TLR-Win monitor instruments – canvas gauges, sliders and LCD readouts.
   Colours, zones and layout ported from the 914 Log-Analyse view. */
window.TLRInstruments = (function () {
  "use strict";
  const DPR = () => window.devicePixelRatio || 1;
  const clamp = (v, a, b) => (v < a ? a : v > b ? b : v);
  const A0 = Math.PI * 0.75, A1 = Math.PI * 2.25;
  const ZONE_COL = { red: "#e5484d", yellow: "#f5b82e", green: "#2fb35a" };

  // ratios
  const PROP_RATIO = 2.43, INHG = 0.0295300, BOOST_MBAR = 1280;

  // ----- channels (unit mbar == hPa; values come straight from the TCU) -----
  const CH = {
    rpm:      { de: "Drehzahl", en: "Engine speed", unit: "1/min", dec: 0, min: 0, max: 6500, color: "#f2c94c",
                zones: [[1400, 5500, "green"], [5500, 5800, "yellow"], [5800, 6500, "red"]], gauge_break: [4000, 0.5] },
    throttle: { de: "Drosselklappe", en: "Throttle position", unit: "%", dec: 1, min: 0, max: 115, color: "#56ccf2",
                zones: [[0, 106, "green"], [106, 112, "red"], [112, 115, "yellow"]], gauge_max: 115 },
    p_act:    { de: "Ladedruck Ist", en: "Manifold pressure act.", unit: "mbar", dec: 0, min: 700, max: 1900, color: "#6fcf97",
                zones: [[700, 1220, "green"], [1220, 1550, "yellow"], [1550, 1900, "red"]] },
    p_nom:    { de: "Ladedruck Soll", en: "Manifold pressure nom.", unit: "mbar", dec: 0, min: 700, max: 1900, color: "#bb6bd9", zones: [] },
    p_amb:    { de: "Umgebungsdruck", en: "Ambient pressure", unit: "mbar", dec: 0, min: 700, max: 1050, color: "#9aa5b1", zones: [] },
    servo:    { de: "Servo Position", en: "Servo position", unit: "%", dec: 1, min: 0, max: 110, color: "#f2994a", zones: [], gauge_max: 100 },
    t_airbox: { de: "Airbox-Temperatur", en: "Airbox temperature", unit: "°C", dec: 1, min: -10, max: 100, color: "#eb5757",
                zones: [[-10, 88, "green"], [88, 96, "yellow"], [96, 100, "red"]], gauge_max: 100 },
  };
  const EXTRA = {
    prop: { de: "Propellerdrehzahl", en: "Propeller speed", unit: "1/min", dec: 0, color: "#ffd27a",
            calc: v => v.rpm == null ? null : v.rpm / PROP_RATIO },
    inhg: { de: "Ladedruck", en: "Manifold pressure", unit: "inHg", dec: 1, color: "#6fcf97",
            calc: v => v.p_act == null ? null : v.p_act * INHG },
  };
  // readout order: 2 rows of 4
  const RO_ORDER = ["rpm", "prop", "throttle", "p_act", "p_nom", "inhg", "servo", "t_airbox"];

  let lang = "en", box = null, ro = null, widgets = [], readouts = {}, lastVals = null;
  const nameOf = (c) => (lang === "de" ? c.de : c.en);
  const fmtNum = (v, dec) => (v == null || isNaN(v)) ? "–" :
    v.toLocaleString(lang === "de" ? "de-DE" : "en-GB", { minimumFractionDigits: dec, maximumFractionDigits: dec });

  function fitCanvas(c) {
    const r = c.getBoundingClientRect();
    const w = Math.max(10, Math.round(r.width)), h = Math.max(10, Math.round(r.height)), d = DPR();
    if (c.width !== Math.round(w * d) || c.height !== Math.round(h * d)) { c.width = Math.round(w * d); c.height = Math.round(h * d); }
    const ctx = c.getContext("2d");
    ctx.setTransform(d, 0, 0, d, 0, 0);
    return { ctx, w, h };
  }
  function niceStep(range, target) {
    const raw = range / target, p = Math.pow(10, Math.floor(Math.log10(raw))), f = raw / p;
    return (f < 1.5 ? 1 : f < 3 ? 2 : f < 7 ? 5 : 10) * p;
  }
  function roundRect(ctx, x, y, w, h, r) {
    ctx.beginPath();
    ctx.moveTo(x + r, y);
    ctx.arcTo(x + w, y, x + w, y + h, r); ctx.arcTo(x + w, y + h, x, y + h, r);
    ctx.arcTo(x, y + h, x, y, r); ctx.arcTo(x, y, x + w, y, r); ctx.closePath();
  }

  const defs = () => [
    { type: "gauge", keys: ["rpm"], div: 1000, unitLabel: "×1000 " + CH.rpm.unit, extra: "prop", cls: "gauge" },
    { type: "gauge", keys: ["p_act", "p_nom"], div: 1, extra: "inhg", cls: "gauge" },
    { type: "sliders", keys: ["throttle", "servo", "t_airbox"], div: 1, cls: "sliders" },
  ];

  function build(gaugesEl, readoutsEl, lng) {
    lang = lng || lang;
    box = gaugesEl; ro = readoutsEl;
    box.innerHTML = ""; ro.innerHTML = "";
    widgets = []; readouts = {};
    defs().forEach(d => {
      const c = document.createElement("canvas");
      c.className = d.cls;
      box.appendChild(c);
      widgets.push({ c, d });
    });
    RO_ORDER.forEach(k => {
      const c = CH[k] || EXTRA[k];
      const el = document.createElement("div");
      el.className = "readout";
      el.style.borderLeft = "3px solid " + c.color;
      el.innerHTML = '<span class="lbl"></span><span class="val">–</span><span class="unit"></span>';
      el.querySelector(".lbl").textContent = nameOf(c);
      el.querySelector(".unit").textContent = c.unit;
      ro.appendChild(el);
      readouts[k] = { val: el.querySelector(".val"), dec: c.dec };
    });
    if (lastVals) update(lastVals);
  }
  function setLang(lng) { if (box && ro) build(box, ro, lng); else lang = lng; }

  // ----- gauge -----
  function makeAng(min, max, brk) {
    return v => {
      v = clamp(v, min, max);
      let f;
      if (brk) { const [bv, bf] = brk; f = v <= bv ? (v - min) / (bv - min) * bf : bf + (v - bv) / (max - bv) * (1 - bf); }
      else f = (v - min) / (max - min);
      return A0 + f * (A1 - A0);
    };
  }
  function ticks(min, max, brk, div) {
    const out = [], push = (v, major) => { if (!out.some(o => Math.abs(o.v - v) < 1e-6)) out.push({ v, major }); };
    if (brk) {
      const bv = brk[0], step = niceStep((bv - min) / div, 4) * div;
      for (let v = min; v <= bv + 1e-9; v += step / 2) push(v, Math.abs(v / step - Math.round(v / step)) < 1e-6);
      for (let v = bv; v <= max + 1e-9; v += step / 4) push(v, Math.abs(v / step - Math.round(v / step)) < 1e-6);
      push(max, true);
    } else {
      const step = niceStep((max - min) / div, 6) * div, minor = step / 5;
      for (let v = Math.ceil(min / minor) * minor; v <= max + 1e-9; v += minor) push(v, Math.abs(v / step - Math.round(v / step)) < 1e-6);
    }
    out.sort((a, b) => a.v - b.v);
    return out;
  }
  function drawGauge(g, vals) {
    const { ctx, w, h } = fitCanvas(g.c), d = g.d, main = CH[d.keys[0]];
    const cx = w / 2, cy = h / 2, R = Math.min(w, h) * 0.43;
    const min = d.keys.reduce((m, k) => Math.min(m, CH[k].min), Infinity);
    const max = d.keys.reduce((m, k) => Math.max(m, CH[k].max), -Infinity);
    const ang = makeAng(min, max, main.gauge_break);
    ctx.clearRect(0, 0, w, h);
    const gr = ctx.createRadialGradient(cx, cy - R * 0.3, R * 0.1, cx, cy, R * 1.12);
    gr.addColorStop(0, "#2b3038"); gr.addColorStop(1, "#0c0e11");
    ctx.fillStyle = gr; ctx.beginPath(); ctx.arc(cx, cy, R * 1.1, 0, Math.PI * 2); ctx.fill();
    ctx.strokeStyle = "#4a515c"; ctx.lineWidth = 2; ctx.stroke();
    (main.zones || []).forEach(([zf, zt, col]) => {
      ctx.strokeStyle = ZONE_COL[col] || col; ctx.lineWidth = R * 0.07;
      ctx.beginPath(); ctx.arc(cx, cy, R * 0.9, ang(zf), ang(zt)); ctx.stroke();
    });
    ctx.strokeStyle = "#d8dde3"; ctx.fillStyle = "#d8dde3";
    ctx.font = `600 ${Math.round(R * (max / d.div >= 1000 ? 0.105 : 0.125))}px Consolas, monospace`;
    ctx.textAlign = "center"; ctx.textBaseline = "middle";
    ticks(min, max, main.gauge_break, d.div).forEach(({ v, major }) => {
      const a = ang(v), r1 = R * (major ? 0.74 : 0.8), r2 = R * 0.86;
      ctx.lineWidth = major ? 2 : 1;
      ctx.beginPath(); ctx.moveTo(cx + Math.cos(a) * r1, cy + Math.sin(a) * r1); ctx.lineTo(cx + Math.cos(a) * r2, cy + Math.sin(a) * r2); ctx.stroke();
      if (major) {
        const x = v / d.div, lbl = Math.abs(x - Math.round(x)) > 1e-6 ? fmtNum(x, 1) : String(Math.round(x));
        ctx.fillText(lbl, cx + Math.cos(a) * R * 0.6, cy + Math.sin(a) * R * 0.6);
      }
    });
    // title (and propeller speed for the RPM gauge); auto-shrink so it never
    // collides with the scale numbers in the lower gap
    ctx.fillStyle = "#9aa5b1";
    let title = d.keys.length > 1 ? nameOf(main).replace(/\s+(Ist|act\.?)$/i, "") : nameOf(main);
    if (d.extra === "inhg") title += " [" + main.unit + "]";
    const fitTitle = (maxW) => {
      let tf = R * 0.1;
      ctx.font = `${Math.round(tf)}px "Segoe UI", Arial, sans-serif`;
      while (tf > 7 && ctx.measureText(title).width > maxW) { tf -= 0.5; ctx.font = `${Math.round(tf)}px "Segoe UI", Arial, sans-serif`; }
    };
    if (d.extra === "prop") {
      fitTitle(R * 1.0);
      ctx.fillText(title, cx, cy - R * 0.22);
      ctx.fillStyle = EXTRA.prop.color; ctx.font = `600 ${Math.round(R * 0.13)}px Consolas, monospace`;
      ctx.fillText("Prop " + fmtNum(EXTRA.prop.calc(vals), 0), cx, cy + R * 0.28);
    } else {
      fitTitle(R * 0.88);
      ctx.fillText(title, cx, cy + R * 0.3);
    }
    // needle (main) + triangle markers (e.g. p_nom = purple setpoint)
    for (let i = d.keys.length - 1; i >= 0; i--) {
      const k = d.keys[i], v = vals[k];
      if (v == null) continue;
      const a = ang(v);
      if (i === 0) {
        ctx.strokeStyle = "#ffffff"; ctx.lineWidth = Math.max(2, R * 0.035);
        ctx.shadowColor = "rgba(0,0,0,.6)"; ctx.shadowBlur = 4;
        ctx.beginPath(); ctx.moveTo(cx - Math.cos(a) * R * 0.12, cy - Math.sin(a) * R * 0.12); ctx.lineTo(cx + Math.cos(a) * R * 0.84, cy + Math.sin(a) * R * 0.84); ctx.stroke();
        ctx.shadowBlur = 0;
      } else {
        ctx.fillStyle = CH[k].color;
        const r = R * 1.0, s = R * 0.11;
        ctx.beginPath();
        ctx.moveTo(cx + Math.cos(a) * (r - s * 1.7), cy + Math.sin(a) * (r - s * 1.7));
        ctx.lineTo(cx + Math.cos(a + 0.1) * (r + s * 0.15), cy + Math.sin(a + 0.1) * (r + s * 0.15));
        ctx.lineTo(cx + Math.cos(a - 0.1) * (r + s * 0.15), cy + Math.sin(a - 0.1) * (r + s * 0.15));
        ctx.closePath(); ctx.fill();
        ctx.strokeStyle = "rgba(0,0,0,.6)"; ctx.lineWidth = 1; ctx.stroke();
      }
    }
    ctx.fillStyle = "#3a414c"; ctx.beginPath(); ctx.arc(cx, cy, R * 0.07, 0, Math.PI * 2); ctx.fill();
    // secondary values above the hub (e.g. setpoint)
    ctx.font = `600 ${Math.round(R * 0.085)}px Consolas, monospace`;
    let line = 0;
    d.keys.slice(1).forEach(k => {
      ctx.fillStyle = CH[k].color;
      const lbl = (lang === "de" ? "Soll " : "Nom. ");
      ctx.fillText(lbl + fmtNum(vals[k], CH[k].dec), cx, cy - R * 0.17 - line * R * 0.11); line++;
    });
    // LCD main value
    const v0 = vals[d.keys[0]], bw = R * 0.62, bh = R * 0.22, by = cy + R * 0.52;
    ctx.fillStyle = "#08130c"; ctx.fillRect(cx - bw / 2, by, bw, bh);
    ctx.fillStyle = "#45f07a"; ctx.font = `600 ${Math.round(bh * 0.72)}px Consolas, monospace`;
    ctx.fillText(fmtNum(v0, main.dec), cx, by + bh / 2 + 1);
    if (d.extra === "inhg") {
      ctx.fillStyle = "#45f07a"; ctx.font = `600 ${Math.round(R * 0.11)}px Consolas, monospace`;
      ctx.fillText(fmtNum(EXTRA.inhg.calc(vals), 1) + " inHg", cx, by + bh + R * 0.12);
    } else {
      ctx.fillStyle = "#7d8793"; ctx.font = `${Math.round(R * 0.1)}px "Segoe UI", Arial, sans-serif`;
      ctx.fillText(d.unitLabel || main.unit, cx, by + bh + R * 0.11);
    }
  }

  // ----- sliders (throttle, servo, airbox temperature) across full width -----
  function drawSliders(g, vals) {
    const { ctx, w, h } = fitCanvas(g.c);
    ctx.clearRect(0, 0, w, h);
    const gr = ctx.createLinearGradient(0, 0, 0, h);
    gr.addColorStop(0, "#262b33"); gr.addColorStop(1, "#0e1114");
    ctx.fillStyle = gr; ctx.strokeStyle = "#4a515c"; ctx.lineWidth = 2;
    roundRect(ctx, 1, 1, w - 2, h - 2, Math.min(w, h) * 0.04); ctx.fill(); ctx.stroke();
    const keys = g.d.keys, n = keys.length, top = h * 0.17, bot = h * 0.78;
    keys.forEach((k, j) => {
      const c = CH[k], v = vals[k], colW = w / n, cc = colW * (j + 0.5), tx = cc + colW * 0.08;
      const gmax = c.gauge_max != null ? c.gauge_max : c.max;
      const Y = x => bot - (clamp(x, c.min, gmax) - c.min) / (gmax - c.min) * (bot - top);
      // title
      ctx.fillStyle = "#9aa5b1"; ctx.textAlign = "center"; ctx.textBaseline = "middle";
      let fs = Math.round(h * 0.05); ctx.font = `${fs}px "Segoe UI", Arial, sans-serif`;
      const nm = nameOf(c);
      while (fs > 8 && ctx.measureText(nm).width > colW * 0.9) { fs--; ctx.font = `${fs}px "Segoe UI", Arial, sans-serif`; }
      ctx.fillText(nm, cc, h * 0.08);
      // scale (left of track)
      const step = niceStep(gmax - c.min, 5);
      ctx.font = `600 ${Math.round(h * 0.04)}px Consolas, monospace`; ctx.textAlign = "right";
      const tick = (x, major) => {
        const y = Math.round(Y(x)) + 0.5;
        ctx.strokeStyle = "#d8dde3"; ctx.lineWidth = major ? 1.5 : 1;
        ctx.beginPath(); ctx.moveTo(tx - colW * (major ? 0.15 : 0.11), y); ctx.lineTo(tx - colW * 0.07, y); ctx.stroke();
        if (major) { ctx.fillStyle = "#d8dde3"; ctx.fillText(String(Math.round(x)), tx - colW * 0.18, y); }
      };
      for (let x = Math.ceil(c.min / (step / 2)) * (step / 2); x <= gmax + 1e-9; x += step / 2) tick(x, Math.abs(x / step - Math.round(x / step)) < 1e-6);
      if (Math.abs(gmax / step - Math.round(gmax / step)) > 1e-6) tick(gmax, true);
      // zones (right of track)
      (c.zones || []).forEach(([zf, zt, col]) => {
        ctx.fillStyle = ZONE_COL[col] || col;
        ctx.fillRect(tx + colW * 0.07, Y(Math.min(zt, gmax)), colW * 0.035, Y(zf) - Y(Math.min(zt, gmax)));
      });
      // track
      const tw = colW * 0.08;
      ctx.fillStyle = "#07090b"; ctx.fillRect(tx - tw / 2, top, tw, bot - top);
      ctx.strokeStyle = "#3a414c"; ctx.lineWidth = 1; ctx.strokeRect(tx - tw / 2 + 0.5, top + 0.5, tw - 1, bot - top - 1);
      if (v != null) {
        const y = Y(v);
        ctx.fillStyle = c.color; ctx.globalAlpha = 0.75; ctx.fillRect(tx - tw / 2 + 2, y, tw - 4, bot - y - 1); ctx.globalAlpha = 1;
        const kw = colW * 0.28, kh = h * 0.045;
        const kg = ctx.createLinearGradient(0, y - kh / 2, 0, y + kh / 2);
        kg.addColorStop(0, "#f2f4f7"); kg.addColorStop(1, "#9aa3ad");
        ctx.fillStyle = kg; ctx.shadowColor = "rgba(0,0,0,.6)"; ctx.shadowBlur = 4;
        ctx.fillRect(tx - kw / 2, y - kh / 2, kw, kh); ctx.shadowBlur = 0;
        ctx.strokeStyle = "#ffb000"; ctx.lineWidth = 1.5;
        ctx.beginPath(); ctx.moveTo(tx - kw / 2, y); ctx.lineTo(tx + kw / 2, y); ctx.stroke();
      }
      // LCD
      const bw = colW * 0.62, bh = h * 0.1, by = h * 0.83, bx = cc - bw / 2;
      ctx.fillStyle = "#08130c"; ctx.fillRect(bx, by, bw, bh);
      ctx.fillStyle = "#45f07a"; ctx.textAlign = "center"; ctx.font = `600 ${Math.round(bh * 0.7)}px Consolas, monospace`;
      ctx.fillText(fmtNum(v, c.dec), cc, by + bh / 2 + 1);
      ctx.fillStyle = "#7d8793"; ctx.font = `${Math.round(h * 0.038)}px "Segoe UI", Arial, sans-serif`;
      ctx.fillText(c.unit, cc, by + bh + h * 0.035);
    });
  }

  // vals: {rpm, throttle, p_act, p_nom, p_amb, servo, t_airbox} – missing/null = no reading.
  // p_nom is the actual setpoint reported by the TCU (same value written to the log).
  function update(vals) {
    lastVals = vals;
    if (!box) return false;
    widgets.forEach(g => g.d.type === "sliders" ? drawSliders(g, vals) : drawGauge(g, vals));
    RO_ORDER.forEach(k => {
      const r = readouts[k]; if (!r) return;
      const v = EXTRA[k] ? EXTRA[k].calc(vals) : vals[k];
      r.val.textContent = fmtNum(v, r.dec);
    });
    return vals.p_act != null && vals.p_act >= BOOST_MBAR;
  }

  return { build, setLang, update, BOOST_MBAR };
})();
