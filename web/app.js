// Thin glue between the browser libraries and the Go app (wasm/app.wasm).
// All logic — rules, plan lookup, geometry, the side panel's HTML, chat
// answers — lives in Go. This file only:
//   * starts the WASM module,
//   * drives MapLibre (map) and three.js (3D view),
//   * reads IFC (web-ifc) and .3dm (rhino3dm) files into raw triangles,
//   * forwards events to Go and applies the View it returns.

import * as maplibregl from "maplibre-gl";
import * as THREE from "three";
import { OrbitControls } from "three/addons/controls/OrbitControls.js";
import { createRevisionHistory } from "./revisions.js";

const $ = (s) => document.querySelector(s);
let appReady = false;

// ------------------------------------------------------------- language ----
// The panel's text comes translated from Go; these are the few strings
// that live in the page and this file.
const UI = {
  en: {
    search: "Address, place or coordinates", searchSite: "Search site", suggestions: "Suggestions", language: "Language",
    upload: "Upload model", uploadRevision: "Upload revision", removeUpload: "Remove upload",
    selectSiteFirst: "Select a site first",
    confirmRemove: (name) => `Discard “${name}” and its check report? Earlier revisions will stay in history.`,
    removeFailed: "Couldn’t remove the saved upload. Try again.",
    history: "History", reportHistory: "Report history", compareRevisions: "Compare revisions",
    aiTitle: "Regulation Guide", hideAnswers: "Close guide",
    chatEmpty: "Click More on any regulation or check for plain-language guidance and fix options, or ask a question below.",
    askPlaceholder: "Ask a follow-up question…", ask: "Ask a question", send: "Send",
    importFormatsIntro: "Supported 3D model formats:",
    formatIfc: "IFC from Revit, ArchiCAD or SketchUp (include rooms/IfcSpace)",
    format3dm: "Rhino 3D model", chooseFile: "Choose .ifc or .3dm file…",
    trySample: "Try sample", cancel: "Cancel", close: "Close",
    map: "2D map", map3d: "3D map", map3dTitle: "Tilted map with surrounding buildings, the plan's height limits and your model",
    widerMap: "Back to wider view",
    model: "3D model", modelTitle: "Look at the model on its own",
    pmLegend: "No building (prickmark)", kmLegend: "Outbuildings only (korsmark)",
    envLegend: "Plan height limit (3D)", ctxLegend: "Preserved 3D neighbors", osmLegend: "Existing buildings",
    starting: "Starting…", reading: (n) => `Reading ${n}…`, cantRead: (n, e) => `Couldn't read ${n}: ${e}`,
    cantStart: (e) => `Couldn't start the app: ${e}`, initializationFailed: "The workspace could not be initialized.",
    noMatches: (q) => `No matches for “${q}”`,
    rotation: "Model rotation", resetPlacement: "Reset to pin",
    rotate: "Drag or use the arrow keys to rotate the building",
    thinking: "Thinking…",
    archivedModel: "Saved 3D model", sampleName: "Sample building",
    previewLabel: "Map and 3D view",
  },
  sv: {
    search: "Adress, plats eller koordinater", searchSite: "Sök plats", suggestions: "Förslag", language: "Språk",
    upload: "Ladda upp modell", uploadRevision: "Ladda upp revision", removeUpload: "Ta bort uppladdning",
    selectSiteFirst: "Välj en plats först",
    confirmRemove: (name) => `Ta bort ”${name}” och dess rapport? Tidigare revisioner finns kvar i historiken.`,
    removeFailed: "Det gick inte att ta bort den sparade uppladdningen. Försök igen.",
    history: "Historik", reportHistory: "Rapporthistorik", compareRevisions: "Jämför revisioner",
    aiTitle: "Regelguide", hideAnswers: "Stäng guide",
    chatEmpty: "Klicka Mer på en bestämmelse eller kontroll för förklaring och åtgärdsförslag, eller ställ en fråga nedan.",
    askPlaceholder: "Ställ en följdfråga…", ask: "Ställ en fråga", send: "Skicka",
    importFormatsIntro: "Filformat som stöds:",
    formatIfc: "IFC från Revit, ArchiCAD eller SketchUp (ta med rum/IfcSpace)",
    format3dm: "Rhino 3D-modell", chooseFile: "Välj .ifc- eller .3dm-fil…",
    trySample: "Prova exempel", cancel: "Avbryt", close: "Stäng",
    map: "2D-karta", map3d: "3D-karta", map3dTitle: "Lutad karta med omgivande byggnader, planens höjdgränser och din modell",
    widerMap: "Tillbaka till översikten",
    model: "3D-modell", modelTitle: "Titta på modellen för sig",
    pmLegend: "Ej byggnad (prickmark)", kmLegend: "Komplementbyggnad (korsmark)",
    envLegend: "Planens höjdgräns (3D)", ctxLegend: "Bevarade 3D-grannar", osmLegend: "Befintliga byggnader",
    starting: "Startar…", reading: (n) => `Läser ${n}…`, cantRead: (n, e) => `Kunde inte läsa ${n}: ${e}`,
    cantStart: (e) => `Appen kunde inte starta: ${e}`, initializationFailed: "Arbetsytan kunde inte startas.",
    noMatches: (q) => `Inga träffar för ”${q}”`,
    rotation: "Modellrotation", resetPlacement: "Återställ till nålen",
    rotate: "Dra eller använd piltangenterna för att vrida byggnaden",
    thinking: "Tänker…",
    archivedModel: "Sparad 3D-modell", sampleName: "Exempelbyggnad",
    previewLabel: "Karta och 3D-vy",
  },
};
let lang = (() => {
  try { const s = localStorage.getItem("lang"); if (s === "sv" || s === "en") return s; } catch {}
  return (navigator.language || "").toLowerCase().startsWith("sv") ? "sv" : "en";
})();
const L = (k, ...a) => { const v = UI[lang][k] ?? UI.en[k]; return typeof v === "function" ? v(...a) : v; };
function applyLang() {
  document.documentElement.lang = lang;
  for (const el of document.querySelectorAll("[data-i18n]")) el.textContent = L(el.dataset.i18n);
  for (const el of document.querySelectorAll("[data-i18n-placeholder]")) el.placeholder = L(el.dataset.i18nPlaceholder);
  for (const el of document.querySelectorAll("[data-i18n-title]")) el.title = L(el.dataset.i18nTitle);
  for (const el of document.querySelectorAll("[data-i18n-aria]")) el.setAttribute("aria-label", L(el.dataset.i18nAria));
  $("#language").value = lang;
  for (const el of document.querySelectorAll(".rot-handle")) {
    el.title = L("rotate");
    el.setAttribute("aria-label", L("rotation"));
  }
}
applyLang();
$("#language").addEventListener("change", async (e) => {
  lang = e.target.value;
  try { localStorage.setItem("lang", lang); } catch {}
  applyLang();
  closeSuggest();
  await call("action", "lang", lang, "");
});
const loading = (on, text = "Loading…") => { $("#loading").hidden = !on; $("#loading").textContent = text; };

if (!Object.hasOwn(HTMLElement.prototype, "popover")) {
  import("https://unpkg.com/@oddbird/popover-polyfill@latest/dist/popover.min.js").catch(() => {});
}
if (!("closedBy" in HTMLDialogElement.prototype)) {
  const outside = (e, dialog) => {
    const r = dialog.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };
  for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
    let pressedOutside = false;
    dialog.addEventListener("pointerdown", (e) => { pressedOutside = outside(e, dialog); });
    dialog.addEventListener("pointerup", (e) => { if (pressedOutside && outside(e, dialog)) dialog.close(); });
  }
}

let toastTimer;
function hideToast() {
  const t = $("#toast");
  clearTimeout(toastTimer);
  if (typeof t.hidePopover === "function") {
    try { if (t.matches(":popover-open")) t.hidePopover(); } catch {}
  } else {
    t.classList.remove(":popover-open");
  }
}
function scheduleToastHide() {
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    const t = $("#toast");
    if (t.contains(document.activeElement)) return;
    hideToast();
  }, 6000);
}
function toast(msg) {
  const t = $("#toast");
  $("#toast-text").textContent = msg;
  if (typeof t.showPopover === "function") {
    try { if (!t.matches(":popover-open")) t.showPopover(); } catch {}
  } else {
    t.classList.add(":popover-open");
  }
  if (typeof document.ariaNotify === "function") {
    document.ariaNotify(msg);
  } else {
    const live = $("#toast-live");
    if (live) live.textContent = msg;
  }
  scheduleToastHide();
}
$("#toast").addEventListener("focusout", () => {
  requestAnimationFrame(() => {
    const t = $("#toast");
    if (!t.contains(document.activeElement)) scheduleToastHide();
  });
});

// ---------------------------------------------------------------- WASM ----
async function startGo() {
  const go = new Go();
  const ready = new Promise((r) => (globalThis.__archregReady = r));
  const res = await WebAssembly.instantiateStreaming(fetch("wasm/app.wasm"), go.importObject);
  go.run(res.instance);
  await ready;
}

async function call(fn, ...args) {
  if (!appReady && fn !== "init") return;
  try {
    const view = JSON.parse(await archreg[fn](...args));
    if (["dropPin", "goTo", "search"].includes(fn) && history.isOpen) history.close(false);
    apply(view).catch(console.error);
    return view;
  } catch (e) {
    console.error(e);
    toast(String(e.message || e));
  }
}

// ----------------------------------------------------------------- map ----
// OpenFreeMap's grey "positron" style matches the design's nedtonad map
// without an API key. Lantmäteriet's map needs credentials (see README).
const map = new maplibregl.Map({
  container: "map",
  style: "https://tiles.openfreemap.org/styles/positron",
  center: [18.083, 59.341],
  zoom: 13.8,
  attributionControl: { compact: true },
  maxPitch: 75,
});
new ResizeObserver(() => map.resize()).observe($("#map"));
map.addControl(new maplibregl.NavigationControl({ showCompass: true }), "bottom-right");
const pin = new maplibregl.Marker({ color: "#d32f2f" });
const empty = { type: "FeatureCollection", features: [] };
let mapReady = new Promise((r) => map.on("load", r));

map.on("load", () => {
  map.addSource("plans", { type: "geojson", data: empty });
  map.addSource("plan-labels", { type: "geojson", data: empty });
  map.addSource("regs", { type: "geojson", data: empty });
  map.addSource("regs-labels", { type: "geojson", data: empty });
  map.addSource("context-buildings", { type: "geojson", data: empty });
  map.addSource("footprint", { type: "geojson", data: empty });
  map.addSource("envelope", { type: "geojson", data: empty });
  // Existing buildings with OpenStreetMap heights, for the 3D map. Below
  // the labels so street names stay readable.
  const firstLabel = map.getStyle().layers.find((l) => l.type === "symbol")?.id;
  map.addLayer({ id: "buildings-3d", type: "fill-extrusion", source: "openmaptiles", "source-layer": "building", minzoom: 13,
    filter: ["!=", ["get", "hide_3d"], true], layout: { visibility: "none" },
    // Buildings under the placed model (or replaced by curated preserved
    // 3D neighbors) are flattened so they don't Z-fight or hide the design.
    paint: { "fill-extrusion-color": "#d8d4cf",
             "fill-extrusion-height": ["case", ["boolean", ["feature-state", "replaced"], false], 0, ["coalesce", ["get", "render_height"], 6]],
             "fill-extrusion-base": ["case", ["boolean", ["feature-state", "replaced"], false], 0, ["coalesce", ["get", "render_min_height"], 0]],
             "fill-extrusion-opacity": 0.72 } }, firstLabel);
  map.addLayer({ id: "plans-fill", type: "fill", source: "plans",
    paint: { "fill-color": "#d9a77a", "fill-opacity": ["case", ["get", "selected"], 0.24, 0.08] } });
  map.addLayer({ id: "plans-line", type: "line", source: "plans",
    paint: { "line-color": "#1d1b20", "line-width": ["case", ["get", "selected"], 2.5, 1.2],
             "line-dasharray": ["case", ["get", "pdfOnly"], ["literal", [2, 2]], ["literal", [1, 0]]] } });
  map.addLayer({ id: "plans-label", type: "symbol", source: "plan-labels", minzoom: 10.5,
    layout: { "text-field": ["step", ["zoom"], ["get", "id"], 13.5, ["get", "label"]], "text-font": ["Noto Sans Bold"],
              "text-size": ["interpolate", ["linear"], ["zoom"], 10.5, 9, 13.5, 10.5, 16, 12],
              "text-line-height": 1.15, "text-max-width": 14, "text-allow-overlap": false },
    paint: { "text-color": "#1d1b20", "text-halo-color": "#ffffff", "text-halo-width": 1.6 } });
  map.addLayer({ id: "regs-fill", type: "fill", source: "regs",
    paint: { "fill-color": ["match", ["get", "kind"], "prickmark", "#c62828", "korsmark", "#ef8f00", "#5c6bc0"],
             "fill-opacity": ["match", ["get", "kind"], "prickmark", 0.24, "korsmark", 0.24, 0.08] } });
  map.addLayer({ id: "regs-line", type: "line", source: "regs",
    paint: { "line-color": ["match", ["get", "kind"], "prickmark", "#c62828", "korsmark", "#ef8f00", "#5c6bc0"],
             "line-width": ["match", ["get", "kind"], "prickmark", 1.8, "korsmark", 1.8, 1.2], "line-dasharray": [2, 1.5] } });
  map.addLayer({ id: "context-buildings-fill", type: "fill", source: "context-buildings",
    paint: { "fill-color": "#8c867f", "fill-opacity": 0.32 } });
  map.addLayer({ id: "context-buildings-outline", type: "line", source: "context-buildings",
    paint: { "line-color": "#55504a", "line-width": 1.5 } });
  map.addLayer({ id: "regs-label", type: "symbol", source: "regs-labels", minzoom: 15.2,
    layout: { "text-field": ["get", "label"], "text-font": ["Noto Sans Bold"], "text-size": 10.5,
              "text-line-height": 1.15, "text-max-width": 13, "text-allow-overlap": false },
    paint: { "text-color": ["match", ["get", "kind"], "prickmark", "#8e1c1c", "korsmark", "#945200", "#2f3b82"],
             "text-halo-color": "#ffffff", "text-halo-width": 1.6 } });
  // Green: placement checks pass; red: on prickmark/korsmark/outside the
  // plan/too close to the boundary/3D conflict; orange: needs review.
  const stateColor = ["match", ["get", "state"], "conflict", "#c62828", "ok", "#2e7d32", "#f57c00"];
  map.addLayer({ id: "footprint-fill", type: "fill", source: "footprint",
    paint: { "fill-color": stateColor, "fill-opacity": ["case", ["get", "highlight"], 0.75, 0.5] } });
  map.addLayer({ id: "footprint-line", type: "line", source: "footprint",
    paint: { "line-color": stateColor, "line-width": ["case", ["get", "highlight"], 3.5, 2] } });
  // Preserved 3D neighboring buildings on curated sites (never flattened).
  map.addLayer({ id: "context-buildings-3d", type: "fill-extrusion", source: "context-buildings", layout: { visibility: "none" },
    paint: { "fill-extrusion-color": "#9e978f", "fill-extrusion-height": ["get", "height"], "fill-extrusion-opacity": 0.92 } });
  map.addLayer({ id: "envelope", type: "fill-extrusion", source: "envelope", layout: { visibility: "none" },
    paint: { "fill-extrusion-color": "#5c6bc0", "fill-extrusion-height": ["get", "height"], "fill-extrusion-opacity": 0.22 } });
  // The model goes below the see-through envelope: fill-extrusions write
  // depth, so a model drawn after it would fail the depth test inside it.
  map.addLayer(modelLayer, "envelope");
  map.on("sourcedata", (e) => { if (e.sourceId === "openmaptiles" && e.isSourceLoaded) hideReplacedSoon(); });
  map.on("mouseenter", "footprint-fill", () => (map.getCanvas().style.cursor = "move"));
  map.on("mouseleave", "footprint-fill", () => (map.getCanvas().style.cursor = ""));
  bindMapTooltips();
});

// ------------------------------------------------------ model on the map ----
// The loaded model drawn into the map with three.js, sharing the map's
// WebGL context. Go sends where it stands (v.map.place); the matrix maps
// raw loader positions straight to MapLibre's Mercator space.
const onMap = { group: null, meshes: new Map(), matrix: null, visible: false };
const modelLayer = {
  id: "model-3d", type: "custom", renderingMode: "3d",
  onAdd(m, gl) {
    this.camera = new THREE.Camera();
    this.scene = new THREE.Scene();
    this.scene.add(new THREE.HemisphereLight(0xffffff, 0x888899, 2.2));
    const sun = new THREE.DirectionalLight(0xffffff, 1.5); sun.position.set(30, -40, 60); this.scene.add(sun);
    this.renderer = new THREE.WebGLRenderer({ canvas: m.getCanvas(), context: gl, antialias: true });
    this.renderer.autoClear = false;
  },
  render(gl, args) {
    if (!onMap.visible || !onMap.group || !onMap.matrix) return;
    if (onMap.group.parent !== this.scene) this.scene.add(onMap.group);
    const proj = new THREE.Matrix4().fromArray(args.defaultProjectionData.mainMatrix);
    this.camera.projectionMatrix = proj.multiply(onMap.matrix);
    this.renderer.resetState();
    this.renderer.render(this.scene, this.camera);
  },
};

function placeMatrix(p) {
  const o = maplibregl.MercatorCoordinate.fromLngLat(p.origin, 0);
  const e = maplibregl.MercatorCoordinate.fromLngLat(p.east, 0);
  const n = maplibregl.MercatorCoordinate.fromLngLat(p.north, 0);
  const up = o.meterInMercatorCoordinateUnits();
  const world = new THREE.Matrix4().set(
    e.x - o.x, n.x - o.x, 0, o.x,
    e.y - o.y, n.y - o.y, 0, o.y,
    0, 0, up, 0,
    0, 0, 0, 1);
  const k = p.scale;
  const local = p.yUp // raw (x, y up, z south) → local (x, -z, y)
    ? new THREE.Matrix4().set(k, 0, 0, -p.cx, 0, 0, -k, -p.cy, 0, k, 0, -p.groundZ, 0, 0, 0, 1)
    : new THREE.Matrix4().set(k, 0, 0, -p.cx, 0, k, 0, -p.cy, 0, 0, k, -p.groundZ, 0, 0, 0, 1);
  return world.multiply(local);
}

// The rotation handle sits just beyond the footprint in screen space.
const handleEl = document.createElement("div");
handleEl.className = "rot-handle"; handleEl.title = L("rotate");
const handleAngle = document.createElement("span");
handleAngle.className = "rotation-angle";
handleAngle.hidden = true;
handleAngle.setAttribute("aria-hidden", "true");
handleEl.append(handleAngle);
const handle = new maplibregl.Marker({ element: handleEl, draggable: true });
handleEl.tabIndex = 0;
handleEl.setAttribute("role", "slider");
handleEl.setAttribute("aria-label", L("rotation"));
handleEl.setAttribute("aria-valuemin", "-180");
handleEl.setAttribute("aria-valuemax", "180");
const rot = { place: null, start: null, dragging: false, requested: null };
let rotationTimer;
let pendingPlacement = null;
let placementUpdates = null;

function queuePlacement(...args) {
  if (modelBusy || !lastGeometry || archivedView !== null) return;
  pendingPlacement = args;
  placementUpdates ??= applyPlacementUpdates();
}

async function applyPlacementUpdates() {
  try {
    while (pendingPlacement) {
      const update = pendingPlacement;
      pendingPlacement = null;
      await call(...update);
    }
  } finally {
    placementUpdates = null;
    rot.requested = null;
    if (rot.place && !rot.dragging) displayRotation(rot.place.rotation);
  }
}
function handlePos(p) {
  const centre = map.project(p.origin);
  const north = map.project(p.north);
  const dx = north.x - centre.x, dy = north.y - centre.y;
  const magnitude = Math.hypot(dx, dy) || 1;
  // In the tilted view, use the near edge so the model does not cover the handle.
  const x = map.getPitch() > 0 ? 0 : dx / magnitude;
  const y = map.getPitch() > 0 ? 1 : dy / magnitude;
  const ring = lastFootprint?.features[0]?.geometry.coordinates[0] || [];
  let edge = 0;
  for (const coordinate of ring) {
    const point = map.project(coordinate);
    edge = Math.max(edge, (point.x - centre.x) * x + (point.y - centre.y) * y);
  }
  const distance = edge + handleEl.offsetWidth / 2 + 4;
  return map.unproject([centre.x + distance * x, centre.y + distance * y]);
}

function positionRotationHandle() {
  if (rot.place && !rot.dragging) handle.setLngLat(handlePos(rot.place));
}
map.on("move", positionRotationHandle);
function angleAt(p, ll) {
  const k = Math.cos(p.origin[1] * Math.PI / 180);
  return Math.atan2(ll.lat - p.origin[1], (ll.lng - p.origin[0]) * k) * 180 / Math.PI;
}
handle.on("dragstart", () => {
  if (!rot.place || modelBusy || archivedView !== null) return;
  rot.dragging = true;
  rot.start = { rotation: rot.place.rotation, angle: angleAt(rot.place, handle.getLngLat()), place: rot.place };
});
function rotateFromHandle() {
  const s = rot.start; if (!s) return;
  let deg = s.rotation + angleAt(s.place, handle.getLngLat()) - s.angle;
  deg = ((deg + 540) % 360) - 180;
  requestRotation(Math.round(deg));
}
handle.on("drag", rotateFromHandle);
handle.on("dragend", async () => {
  rotateFromHandle();
  rot.dragging = false;
  rot.start = null;
  expireRotationBadge();
  await placementUpdates;
  positionRotationHandle();
});
// Flatten generic OSM buildings overlapping the placed model or curated
// preserved 3D neighbors (so preserved buildings don't Z-fight with OSM).
let replaced = new Set(), replaceTimer;
let lastContextBuildings = null;
let lastRegs = null;
function hideReplacedSoon() { clearTimeout(replaceTimer); replaceTimer = setTimeout(hideReplaced, 150); }
function hideReplaced() {
  if (!map.getSource("openmaptiles")) return;
  const rings = [];
  const fpRing = lastFootprint?.features?.[0]?.geometry?.coordinates?.[0];
  if (fpRing && onMap.visible) rings.push(fpRing);
  if (onMap.visible && lastContextBuildings?.features?.length) {
    for (const cf of lastContextBuildings.features) {
      const g = cf.geometry;
      if (g?.type === "Polygon" && g.coordinates?.[0]) rings.push(g.coordinates[0]);
      else if (g?.type === "MultiPolygon") for (const p of g.coordinates ?? []) if (p[0]) rings.push(p[0]);
    }
  }
  const now = new Set();
  if (rings.length) {
    for (const f of map.querySourceFeatures("openmaptiles", { sourceLayer: "building" })) {
      if (f.id == null || now.has(f.id)) continue;
      const g = f.geometry;
      const polys = g.type === "Polygon" ? [g.coordinates] : g.type === "MultiPolygon" ? g.coordinates : [];
      if (polys.some((p) => rings.some((r) => overlaps(p[0], r)))) now.add(f.id);
    }
  }
  const key = (id) => ({ source: "openmaptiles", sourceLayer: "building", id });
  for (const id of replaced) if (!now.has(id)) map.setFeatureState(key(id), { replaced: false });
  for (const id of now) map.setFeatureState(key(id), { replaced: true });
  replaced = now;
}

const mapTooltip = new maplibregl.Popup({ closeButton: false, closeOnClick: false, className: "map-tooltip", offset: 10 });
function buildTooltipContent(title, subtitle, body) {
  const wrap = document.createElement("div");
  const strong = document.createElement("strong");
  strong.textContent = title;
  wrap.append(strong);
  if (subtitle) {
    const sub = document.createElement("div");
    sub.className = "tt-sub";
    sub.textContent = subtitle;
    wrap.append(sub);
  }
  if (body) {
    const p = document.createElement("div");
    p.className = "tt-body";
    p.textContent = body;
    wrap.append(p);
  }
  return wrap;
}
function bindMapTooltips() {
  const showHover = (e) => {
    if (dragging.on || rot.dragging) { mapTooltip.remove(); return; }
    if (map.queryRenderedFeatures(e.point, { layers: ["footprint-fill"] }).length) { mapTooltip.remove(); return; }
    const ctxHits = map.queryRenderedFeatures(e.point, { layers: ["context-buildings-3d", "context-buildings-fill"].filter((id) => map.getLayer(id)) });
    if (ctxHits.length) {
      const p = ctxHits[0].properties || {};
      const h = p.height ? `${Math.round(Number(p.height))} m` : "";
      mapTooltip.setLngLat(e.lngLat).setDOMContent(buildTooltipContent(p.name || "Preserved building", h, p.role || "")).addTo(map);
      return;
    }
    const regHits = map.queryRenderedFeatures(e.point, { layers: ["regs-fill"] });
    if (regHits.length) {
      // Prefer prickmark/korsmark over broader height sub-zones when stacked.
      regHits.sort((a, b) => {
        const rank = (k) => (k === "prickmark" ? 0 : k === "korsmark" ? 1 : 2);
        return rank(a.properties?.kind) - rank(b.properties?.kind);
      });
      const p = regHits[0].properties || {};
      const heading = p.zoneLabel || p.label || p.kind || "";
      const sub = p.plain || "";
      const body = p.reason || p.text || "";
      mapTooltip.setLngLat(e.lngLat).setDOMContent(buildTooltipContent(heading, sub, body)).addTo(map);
      return;
    }
    mapTooltip.remove();
  };
  map.on("mousemove", showHover);
  map.on("mouseout", () => mapTooltip.remove());
}

function regLabelFeatures(regsFC) {
  const features = [];
  for (const f of regsFC?.features ?? []) {
    const p = f.properties || {};
    const label = p.zoneLabel || (p.kind === "prickmark" ? "Prickmark" : p.kind === "korsmark" ? "Korsmark" : "");
    const c = featureCentroid(f);
    if (!c || !label) continue;
    features.push({ type: "Feature", geometry: { type: "Point", coordinates: c }, properties: { label, kind: p.kind || "" } });
  }
  return { type: "FeatureCollection", features };
}

function updateMapLegend() {
  const legend = $("#map-legend");
  if (!legend) return;
  const tilted = currentView === "map3d";
  const hasZones = (lastRegs?.features ?? []).some((f) => f.properties?.kind === "prickmark" || f.properties?.kind === "korsmark");
  const hasCtx = (lastContextBuildings?.features ?? []).length > 0;
  legend.classList.toggle("is-3d", tilted);
  legend.classList.toggle("has-zones", hasZones);
  legend.classList.toggle("has-ctx", hasCtx);
  legend.hidden = currentView === "3d" || (!tilted && !hasZones);
}
function inRing([x, y], ring) {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i], [xj, yj] = ring[j];
    if ((yi > y) !== (yj > y) && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}
function overlaps(a, b) { return a.some((p) => inRing(p, b)) || b.some((p) => inRing(p, a)); }

function displayRotation(degrees) {
  const value = Math.round(degrees);
  handleAngle.textContent = `${value}°`;
  handleEl.setAttribute("aria-valuenow", String(value));
  handleEl.setAttribute("aria-valuetext", handleAngle.textContent);
}

function hideRotationBadge() {
  clearTimeout(rotationTimer);
  handleAngle.hidden = true;
}

function expireRotationBadge() {
  clearTimeout(rotationTimer);
  if (!handleAngle.hidden) rotationTimer = setTimeout(hideRotationBadge, 1500);
}

function requestRotation(degrees) {
  if (!rot.place || modelBusy || archivedView !== null) return;
  if (degrees === (rot.requested ?? Math.round(rot.place.rotation))) return;
  rot.requested = degrees;
  displayRotation(degrees);
  clearTimeout(rotationTimer);
  handleAngle.hidden = false;
  if (!rot.dragging) expireRotationBadge();
  queuePlacement("action", "rotate", String(degrees), "");
}

handleEl.addEventListener("keydown", (event) => {
  const steps = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1, PageDown: -10, PageUp: 10 };
  if (!Object.hasOwn(steps, event.key) && event.key !== "Home" && event.key !== "End") return;
  event.preventDefault();
  event.stopPropagation();
  if (!rot.place || rot.dragging) return;
  const current = rot.requested ?? Math.round(rot.place.rotation);
  const value = event.key === "Home" ? -180 : event.key === "End" ? 180 : current + steps[event.key];
  requestRotation(Math.min(180, Math.max(-180, value)));
});
$("#reset-placement").addEventListener("click", async () => {
  await placementUpdates;
  hideRotationBadge();
  call("action", "reset-placement", "", "");
});

let placementStatusTimer;
let currentPlacementStatus;
function updatePlacementStatus(status) {
  currentPlacementStatus = status;
  const label = status?.label || "";
  const announcer = $("#placement-announcement");
  if (announcer.textContent === label) return;
  announcer.textContent = label;
  showPlacementStatus();
}

function showPlacementStatus() {
  clearTimeout(placementStatusTimer);
  const message = $("#map-placement-status");
  const status = currentView === "3d" ? null : currentPlacementStatus;
  message.hidden = !status;
  if (status) {
    message.textContent = status.label;
    message.dataset.state = status.state;
    placementStatusTimer = setTimeout(() => { message.hidden = true; }, 3500);
  }
}

function applyPlace(p) {
  const wasPlaced = rot.place !== null;
  rot.place = p;
  onMap.matrix = p ? placeMatrix(p) : null;
  $("#reset-placement").hidden = !p || !lastPin;
  if (p) {
    if (!wasPlaced) handle.setLngLat(p.origin).addTo(map);
    if (!rot.dragging) {
      positionRotationHandle();
      if (rot.requested === null) displayRotation(p.rotation);
    }
  } else {
    hideRotationBadge();
    handle.remove();
  }
  hideReplacedSoon();
  map.triggerRepaint();
}

let lastFootprint = null;
let lastPin = null;
let lastPlans = null;
map.on("click", (e) => {
  if (dragging.moved) return;
  if (map.queryRenderedFeatures(e.point, { layers: ["footprint-fill"] }).length) return;
  call("dropPin", e.lngLat.lng, e.lngLat.lat);
});
let vpTimer;
map.on("moveend", () => {
  clearTimeout(vpTimer);
  vpTimer = setTimeout(() => {
    const b = map.getBounds();
    call("viewport", b.getWest(), b.getSouth(), b.getEast(), b.getNorth(), map.getZoom());
  }, 200);
});

// Drag the building footprint to move it.
const dragging = { on: false, moved: false, start: null, origin: null };
map.on("mousedown", "footprint-fill", (e) => {
  if (modelBusy || !rot.place || e.originalEvent.button !== 0) return;
  e.preventDefault();
  dragging.on = true; dragging.moved = false; dragging.start = e.lngLat; dragging.origin = rot.place.origin;
  map.dragPan.disable();
});
function moveFromPointer(e) {
  dragging.moved = true;
  const lng = dragging.origin[0] + (e.lngLat.lng - dragging.start.lng);
  const lat = dragging.origin[1] + (e.lngLat.lat - dragging.start.lat);
  queuePlacement("moveModel", lng, lat);
}
map.on("mousemove", (e) => {
  if (dragging.on) moveFromPointer(e);
});
function endMove() {
  if (!dragging.on) return;
  dragging.on = false; map.dragPan.enable();
  setTimeout(() => (dragging.moved = false), 0);
}
map.on("mouseup", (e) => {
  if (dragging.on && dragging.moved) moveFromPointer(e);
  endMove();
});
window.addEventListener("mouseup", endMove);
window.addEventListener("blur", endMove);
function ringCentroid(ring) {
  if (!ring || ring.length < 3) return null;
  let x = 0, y = 0; const n = ring.length - 1;
  for (let i = 0; i < n; i++) { x += ring[i][0]; y += ring[i][1]; }
  return [x / n, y / n];
}
function centroid(f) {
  return ringCentroid(f?.features?.[0]?.geometry?.coordinates?.[0]);
}
function featureCentroid(f) {
  const g = f?.geometry;
  if (!g) return null;
  if (g.type === "Polygon") return ringCentroid(g.coordinates?.[0]);
  if (g.type === "MultiPolygon") return ringCentroid(g.coordinates?.[0]?.[0]);
  return null;
}
function selectedCenter() {
  const fp = centroid(lastFootprint);
  if (fp) return fp;
  if (lastPin) return lastPin;
  const sel = lastPlans?.features?.find((f) => f.properties?.selected);
  if (sel) return featureCentroid(sel);
  return null;
}

const widerMapButton = $("#wider-map");
let widerMapView = null;
let widerMapTimer;
let manualZoomView = null;
let lastSettledZoom = map.getZoom();
const siteZoomRange = { min: 16, max: 18.5, fallback: 18 };

function siteDetailZoom(site) {
  const boundary = site.plans?.features?.find((f) => f.properties?.selected)?.geometry;
  const planRing = boundary?.type === "Polygon" ? boundary.coordinates[0]
    : boundary?.type === "MultiPolygon" ? boundary.coordinates.find(([ring]) => inRing(site.pin, ring))?.[0]
    : null;
  const footprint = site.footprint?.features?.[0]?.geometry?.coordinates?.[0];
  const [lon, lat] = site.pin;
  let dx = 0, dy = 0;
  // Keep the pin in the middle while fitting the footprint and its local plan.
  for (const ring of [planRing, footprint]) {
    for (const [x, y] of ring ?? []) {
      dx = Math.max(dx, Math.abs(x - lon));
      dy = Math.max(dy, Math.abs(y - lat));
    }
  }
  if (!dx || !dy) return siteZoomRange.fallback;
  const { clientWidth, clientHeight } = map.getContainer();
  const fit = map.cameraForBounds([[lon - dx, lat - dy], [lon + dx, lat + dy]], {
    bearing: map.getBearing(),
    padding: Math.floor(Math.min(clientWidth, clientHeight) * 0.18),
    maxZoom: siteZoomRange.max,
  });
  return Math.max(siteZoomRange.min, fit?.zoom ?? siteZoomRange.fallback);
}

function focusSite(site) {
  if (currentView === "3d") return;
  const currentZoom = map.getZoom();
  const searchZoom = site.flyTo?.[2];
  // Searches for whole districts and cities keep their overview scale.
  const zoom = searchZoom && searchZoom < siteZoomRange.min
    ? searchZoom
    : Math.max(currentZoom, siteDetailZoom(site));
  const zoomChange = zoom - currentZoom;
  if (!searchZoom && zoomChange < 0.05) return;

  if (zoomChange >= 0.05) {
    widerMapView = {
      center: map.getCenter(), zoom: currentZoom,
      pitch: map.getPitch(), bearing: map.getBearing(), view: currentView,
      dismissZoom: Math.max(currentZoom, zoom - 1.5),
    };
    widerMapButton.hidden = false;
    clearTimeout(widerMapTimer);
    widerMapTimer = setTimeout(dismissWiderMapView, 5000);
  }
  const duration = 750 + Math.min(Math.abs(zoomChange), 10) * 50;
  map.flyTo({ center: site.pin, zoom, duration });
}

function dismissWiderMapView() {
  clearTimeout(widerMapTimer);
  widerMapView = null;
  if (document.activeElement === widerMapButton) map.getCanvas().focus({ preventScroll: true });
  widerMapButton.hidden = true;
}

map.on("zoomstart", (event) => {
  // MapLibre can omit the input event when it animates a single wheel tick.
  const manual = event.originalEvent || map.scrollZoom.isZooming();
  manualZoomView = manual ? widerMapView : null;
});

map.on("zoomend", () => {
  const view = manualZoomView;
  manualZoomView = null;
  const zoom = map.getZoom();
  const zoomedOut = zoom < lastSettledZoom;
  lastSettledZoom = zoom;
  if (zoomedOut && view && view === widerMapView && zoom <= view.dismissZoom + 0.01) {
    dismissWiderMapView();
  }
});

widerMapButton.addEventListener("click", () => {
  if (!widerMapView) return;
  const { center, zoom, pitch, bearing, view } = widerMapView;
  dismissWiderMapView();
  const camera = currentView === view ? { center, zoom, pitch, bearing } : { center, zoom };
  map.flyTo({ ...camera, duration: 650 });
});

function formatPlanLabel(props) {
  const id = props?.id || "";
  let name = (props?.name || "").replace(/^Exempelplan\s+/i, "").replace(/\s*\([^)]*fiktiv[^)]*\)\s*/gi, "").trim();
  return name && name !== id ? `${id}\n${name}` : id;
}
function planLabelFeatures(plansFC) {
  const features = [];
  for (const f of plansFC?.features ?? []) {
    const c = featureCentroid(f);
    const label = formatPlanLabel(f.properties);
    const id = f.properties?.id || "";
    if (!c || !label) continue;
    features.push({ type: "Feature", geometry: { type: "Point", coordinates: c }, properties: { id, label, selected: !!f.properties?.selected } });
  }
  return { type: "FeatureCollection", features };
}

// ------------------------------------------------------------- 3D view ----
const viewer = { scene: null, camera: null, renderer: null, controls: null, meshes: new Map(), group: null, raf: 0 };
let lastGeometry = null; // { raw, positions } of the loaded model
let archivedView = null;
let currentHighlight = [];
let modelBusy = true;

const siteHint = $("#site-required-hint");
let siteHintButton = null;
let siteHintTimer;

function hideSiteHint() {
  clearTimeout(siteHintTimer);
  siteHintButton = null;
  siteHint.hidden = true;
}

function showSiteHint(button) {
  hideSiteHint();
  siteHintButton = button;
  siteHint.hidden = false;
  const bounds = button.getBoundingClientRect();
  const width = siteHint.offsetWidth;
  siteHint.style.left = `${Math.max(8, Math.min(bounds.left, document.documentElement.clientWidth - width - 8))}px`;
  siteHint.style.top = `${bounds.bottom + 5}px`;
  siteHintTimer = setTimeout(hideSiteHint, 1800);
}

function syncSiteActions() {
  for (const [button, blocked] of [[$(".checks-nav"), !lastPin], [$("#upload-model"), !!lastGeometry && !lastPin]]) {
    if (!button) continue;
    button.classList.toggle("site-blocked", blocked);
    if (blocked) {
      button.setAttribute("aria-disabled", "true");
      button.setAttribute("aria-describedby", siteHint.id);
    } else {
      button.removeAttribute("aria-disabled");
      button.removeAttribute("aria-describedby");
    }
  }
  if (siteHintButton && (!siteHintButton.isConnected || !siteHintButton.matches(".site-blocked:not([hidden])"))) hideSiteHint();
}

const toolbar = $(".top");
toolbar.addEventListener("pointerover", (event) => {
  const button = event.target.closest("button.site-blocked");
  if (button && !button.contains(event.relatedTarget)) showSiteHint(button);
});
toolbar.addEventListener("pointerout", (event) => {
  if (siteHintButton?.contains(event.target) && !siteHintButton.contains(event.relatedTarget)) hideSiteHint();
});
toolbar.addEventListener("focusin", (event) => {
  if (event.target.matches("button.site-blocked")) showSiteHint(event.target);
});
toolbar.addEventListener("focusout", (event) => {
  if (event.target === siteHintButton) hideSiteHint();
});
toolbar.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && siteHintButton) hideSiteHint();
});
window.addEventListener("scroll", hideSiteHint);
window.addEventListener("resize", hideSiteHint);

function syncModelTools() {
  const upload = $("#upload-model");
  upload.dataset.i18n = lastGeometry ? "uploadRevision" : "upload";
  upload.textContent = L(upload.dataset.i18n);
  upload.disabled = modelBusy;
  upload.hidden = archivedView !== null;
  const remove = $("#remove-model");
  remove.hidden = !lastGeometry || archivedView !== null;
  remove.disabled = modelBusy;
  handleEl.setAttribute("aria-disabled", String(modelBusy));
  $("#reset-placement").disabled = modelBusy;
  $('.seg [data-view="3d"]').hidden = !lastGeometry;
  syncSiteActions();
}

function setModelBusy(busy) {
  modelBusy = busy;
  syncModelTools();
}

const KIND_COLORS = { wall: 0xe9e4dc, slab: 0xcfc9c0, roof: 0x9b8f84, window: 0x8ec5ff, door: 0xa1724a, space: 0x7e57c2, transport: 0x777777, other: 0xdedad4 };

function initViewer() {
  if (viewer.renderer) return;
  const el = $("#viewer");
  viewer.scene = new THREE.Scene();
  viewer.camera = new THREE.PerspectiveCamera(45, 1, 0.1, 5000);
  viewer.camera.up.set(0, 0, 1);
  viewer.renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true });
  viewer.renderer.setPixelRatio(devicePixelRatio);
  el.appendChild(viewer.renderer.domElement);
  viewer.controls = new OrbitControls(viewer.camera, viewer.renderer.domElement);
  viewer.scene.add(new THREE.HemisphereLight(0xffffff, 0x888899, 2.2));
  const sun = new THREE.DirectionalLight(0xffffff, 1.5); sun.position.set(30, -40, 60); viewer.scene.add(sun);
  new ResizeObserver(resizeViewer).observe(el);
  const loop = () => { viewer.raf = requestAnimationFrame(loop); if (!el.hidden) { viewer.controls.update(); viewer.renderer.render(viewer.scene, viewer.camera); } };
  loop();
}
function resizeViewer() {
  const el = $("#viewer"); const w = el.clientWidth, h = el.clientHeight;
  if (!w || !h) return;
  viewer.renderer.setSize(w, h); viewer.camera.aspect = w / h; viewer.camera.updateProjectionMatrix();
}

function buildMeshes(geometry = lastGeometry, placeOnMap = true) {
  initViewer();
  onMap.group?.removeFromParent();
  for (const mesh of onMap.meshes.values()) {
    mesh.material.dispose();
    mesh.userData.base.dispose();
  }
  onMap.meshes.clear();
  onMap.group = null;
  if (viewer.group) {
    viewer.scene.remove(viewer.group);
    for (const mesh of viewer.meshes.values()) {
      mesh.geometry.dispose();
      mesh.material.dispose();
      mesh.userData.base.dispose();
    }
  }
  viewer.meshes.clear();
  viewer.group = new THREE.Group();
  if (!geometry) { map.triggerRepaint(); return; }
  const { raw, positions } = geometry;
  const mapGroup = placeOnMap ? new THREE.Group() : null;
  for (const el of raw.elements) {
    if (!el.len || el.kind === "storey" || el.kind === "site") continue;
    const g = new THREE.BufferGeometry();
    g.setAttribute("position", new THREE.BufferAttribute(positions.slice(el.off, el.off + el.len), 3));
    g.computeVertexNormals();
    const space = el.kind === "space";
    const mat = new THREE.MeshLambertMaterial({
      color: KIND_COLORS[el.kind] ?? KIND_COLORS.other, transparent: true,
      opacity: space ? 0.12 : el.kind === "window" ? 0.7 : 1, depthWrite: !space, side: THREE.DoubleSide,
    });
    const m = new THREE.Mesh(g, mat);
    m.userData = { kind: el.kind, base: mat.clone() };
    if (raw.source === "3dm") m.scale.setScalar(1); // viewer doesn't need metres
    viewer.group.add(m);
    viewer.meshes.set(el.id, m);
    if (mapGroup) {
      // Independent material instance so 3D map and standalone 3D viewer never
      // accidentally leak highlight/transparency state across tabs.
      const mapMat = mat.clone();
      const mm = new THREE.Mesh(g, mapMat);
      mm.userData = { kind: el.kind, base: mapMat.clone() };
      mapGroup.add(mm);
      onMap.meshes.set(el.id, mm);
    }
  }
  viewer.scene.add(viewer.group);
  if (mapGroup) onMap.group = mapGroup;
  viewerFocusedOnIssue = false;
  map.triggerRepaint();
}

let viewerFocusedOnIssue = false;
let currentTab = "site";

function fitViewer() {
  if (!viewer.group) return;
  const box = new THREE.Box3().setFromObject(viewer.group);
  if (box.isEmpty()) return;
  const c = box.getCenter(new THREE.Vector3()), s = box.getSize(new THREE.Vector3()).length();
  viewer.controls.target.copy(c);
  viewer.camera.position.set(c.x + s * 0.6, c.y - s * 0.9, c.z + s * 0.6);
  viewer.camera.near = s / 1000; viewer.camera.far = s * 20; viewer.camera.updateProjectionMatrix();
}

function paintMeshMap(meshMap, on) {
  for (const [id, m] of meshMap) {
    const base = m.userData.base;
    if (on.size === 0) {
      m.material.color.copy(base.color);
      m.material.opacity = base.opacity;
      m.material.depthWrite = base.depthWrite;
    } else if (on.has(id)) {
      m.material.color.setHex(0xd32f2f);
      m.material.opacity = 0.96;
      m.material.depthWrite = true;
    } else {
      m.material.color.copy(base.color);
      m.material.opacity = Math.min(base.opacity, 0.14);
      m.material.depthWrite = false;
    }
  }
}

function highlight(ids) {
  // Keep x-ray transparency + red highlight strictly on the Regulation checks
  // tab (or archived revision review); Site and Model tabs always show the
  // clean original solid render.
  const allowHighlight = currentTab === "results" || archivedView !== null;
  const activeIds = allowHighlight ? (ids || []) : [];
  const on = new Set(activeIds.filter((id) => viewer.meshes.has(id)));
  paintMeshMap(viewer.meshes, on);
  paintMeshMap(onMap.meshes, on);
  map.triggerRepaint();
  if (on.size) {
    const box = new THREE.Box3();
    for (const id of on) { const m = viewer.meshes.get(id); if (m) box.expandByObject(m); }
    if (!box.isEmpty()) {
      const c = box.getCenter(new THREE.Vector3()), s = Math.max(box.getSize(new THREE.Vector3()).length(), 3);
      viewer.controls.target.copy(c);
      viewer.camera.position.set(c.x + s * 1.5, c.y - s * 2.5, c.z + s * 1.2);
      viewerFocusedOnIssue = true;
    }
  } else if (viewerFocusedOnIssue) {
    viewerFocusedOnIssue = false;
    fitViewer();
  }
}

let currentView = "map";
function show(view) {
  if (view === "3d" && !lastGeometry && archivedView === null) view = "map";
  const wasModel = currentView === "3d";
  currentView = view;
  const model = view === "3d", tilted = view === "map3d";
  $("#map").hidden = model; $("#viewer").hidden = !model;
  $("#map-search").hidden = model;
  $("#map-dock").hidden = model;
  if (model) hideRotationBadge();
  if (wasModel !== model) showPlacementStatus();
  if (model) setMapSearch(false);
  for (const b of document.querySelectorAll(".seg button")) b.setAttribute("aria-pressed", String(b.dataset.view === view));
  if (model) { initViewer(); resizeViewer(); updateMapLegend(); if (viewer.renderer) highlight(currentHighlight); return; }
  map.resize();
  onMap.visible = tilted;
  for (const id of ["buildings-3d", "context-buildings-3d", "envelope"]) if (map.getLayer(id)) map.setLayoutProperty(id, "visibility", tilted ? "visible" : "none");
  updateMapLegend();
  hideReplacedSoon();
  if (viewer.renderer) highlight(currentHighlight);
  if (tilted) {
    const center = selectedCenter();
    const opts = { zoom: Math.max(map.getZoom(), 16.5), duration: 900 };
    if (map.getPitch() < 30) {
      opts.pitch = 60;
      opts.bearing = map.getBearing() || -20;
    }
    if (center) opts.center = center;
    if (center || map.getPitch() < 30) map.easeTo(opts);
  }
  if (!tilted && map.getPitch() > 0) map.easeTo({ pitch: 0, bearing: 0, duration: 600 });
  map.triggerRepaint();
}
for (const b of document.querySelectorAll(".seg button")) b.addEventListener("click", () => show(b.dataset.view));

const history = createRevisionHistory({
  layout: $("#layout"), review: $("#revision-review"), warning: $("#storage-warning"),
  language: () => lang, toast, highlight,
  preview(geometry) {
    archivedView ??= currentView;
    syncModelTools();
    setChatOpen(false);
    $(".stage .seg").hidden = true;
    $(".archive-view-label").hidden = false;
    buildMeshes(geometry, false);
    show("3d");
    fitViewer();
  },
  restore() {
    const view = archivedView;
    archivedView = null;
    syncModelTools();
    $(".stage .seg").hidden = false;
    $(".archive-view-label").hidden = true;
    buildMeshes();
    show(view || "map");
    fitViewer();
    highlight(currentHighlight);
  },
});

// ---------------------------------------------------------- apply view ----
let lastTab = "";
let lastPanel = "";
let lastNavigation = "";
let lastReportSequence = 0;
let renderedLanguage = "";
const userDetailsState = new Map();
const keptDetails = new Map(); // site and results groups the user opened or closed
async function apply(v) {
  lastPin = v.map.pin || null;
  const refreshReview = renderedLanguage !== v.lang || !!v.reportSequence;
  renderedLanguage = v.lang;
  if (v.reportSequence > lastReportSequence) {
    lastReportSequence = v.reportSequence;
    if (v.report) history.update(v.report);
  }
  $("#layout").classList.toggle("checks-layout", v.tab === "results");
  if (lastNavigation !== v.navigation) {
    lastNavigation = v.navigation;
    const navigation = $("#workspace-nav");
    const focused = navigation.contains(document.activeElement) ? document.activeElement.dataset.value : null;
    navigation.innerHTML = v.navigation;
    syncSiteActions();
    if (focused) navigation.querySelector(`[data-value="${focused}"]`)?.focus({ preventScroll: true });
  } else syncSiteActions();
  // Keep the pane's scroll position and explicit <details> toggles across re-renders of the same tab.
  const panelChanged = lastPanel !== v.panel;
  if (panelChanged) {
    lastPanel = v.panel;
    const panel = $("#panel");
    const old = panel.querySelector(".pane");
    const scroll = old && v.tab === lastTab ? old.scrollTop : 0;
    const focused = document.activeElement;
    const action = panel.contains(focused) ? focused.dataset?.action : null;
    panel.innerHTML = v.panel;
    const pane = panel.querySelector(".pane");
    if (pane) {
      if (v.tab === "model") {
        for (const d of pane.querySelectorAll("details.card")) {
          const key = d.id || d.querySelector("summary h3")?.textContent?.trim();
          if (key && userDetailsState.has(key)) d.open = userDetailsState.get(key);
        }
      }
      for (const d of pane.querySelectorAll("details[data-keep]")) {
        if (keptDetails.has(d.dataset.keep)) d.open = keptDetails.get(d.dataset.keep);
      }
      pane.scrollTop = scroll;
    }
    if (action) {
      const replacement = [...panel.querySelectorAll("[data-action]")].find(el =>
        el.dataset.action === action && el.dataset.value === focused.dataset.value && el.dataset.id === focused.dataset.id);
      replacement?.focus({ preventScroll: true });
    }
  }
  updatePlacementStatus(v.map.placementStatus);
  if (panelChanged || refreshReview) history.render(refreshReview);
  lastTab = v.tab;
  currentTab = v.tab;
  const chat = $("#chat"); chat.innerHTML = v.chat;
  $("#chat-empty").hidden = chat.children.length > 0;
  chat.scrollTop = chat.scrollHeight;
  if (v.error) toast(v.error);

  if (v.model) {
    currentHighlight = v.model.highlight || [];
    if (v.model.clear) {
      lastGeometry = null;
      userDetailsState.clear();
      syncModelTools();
    }
    if (!archivedView) {
      if (v.model.clear || v.model.rebuild) { userDetailsState.clear(); buildMeshes(); }
      if (v.model.fit) fitViewer();
      if (viewer.renderer) highlight(currentHighlight);
    }
  } else if (!archivedView && viewer.renderer) {
    highlight([]);
  }
  // Go asks for "map" when a plan result is picked; a tilted map is a map too.
  if (!archivedView && v.focus && !(v.focus === "map" && currentView === "map3d")) show(v.focus);

  await mapReady;
  map.getSource("plans").setData(v.map.plans);
  map.getSource("plan-labels").setData(planLabelFeatures(v.map.plans));
  map.getSource("regs").setData(v.map.regs);
  map.getSource("regs-labels").setData(regLabelFeatures(v.map.regs));
  map.getSource("context-buildings").setData(v.map.contextBuildings || empty);
  map.getSource("footprint").setData(v.map.footprint);
  map.getSource("envelope").setData(v.map.envelope);
  const note = $("#map-note"); note.textContent = v.map.envelopeNote || ""; note.hidden = !v.map.envelopeNote;
  lastFootprint = v.map.footprint;
  lastPlans = v.map.plans || null;
  lastRegs = v.map.regs || null;
  lastContextBuildings = v.map.contextBuildings || null;
  updateMapLegend();
  applyPlace(v.map.place || null);
  if (v.map.pin) pin.setLngLat(v.map.pin).addTo(map); else pin.remove();
  if (v.map.siteSelected) focusSite(v.map);
  else if (v.map.flyTo) map.flyTo({ center: [v.map.flyTo[0], v.map.flyTo[1]], zoom: v.map.flyTo[2] });

}

// ------------------------------------------------------- panel events ----
function openImportDialog() {
  if (modelBusy || archivedView !== null) return;
  const upload = $("#upload-model");
  if (upload.classList.contains("site-blocked")) return showSiteHint(upload);
  const heading = $("#import-dialog-title");
  heading.dataset.i18n = lastGeometry ? "uploadRevision" : "upload";
  heading.textContent = L(heading.dataset.i18n);
  $("#import-dialog").showModal();
}
$("#workspace-nav").addEventListener("click", (e) => {
  const button = e.target.closest('[data-action="tab"]');
  const tab = button?.dataset.value;
  if (!tab) return;
  if (button.classList.contains("site-blocked")) return showSiteHint(button);
  if (history.isOpen) history.close(false);
  if (tab === "site" && currentView === "3d") show("map");
  call("action", "tab", tab, "");
});

const historyMenu = $("#history-tools");
historyMenu.addEventListener("click", async (e) => {
  const mode = e.target.closest("[data-review]")?.dataset.review;
  if (!mode) return;
  historyMenu.open = false;
  historyMenu.querySelector("summary").focus();
  if (await call("action", "tab", "results", "")) history.open(mode);
});
historyMenu.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && historyMenu.open) {
    e.preventDefault();
    historyMenu.open = false;
    historyMenu.querySelector("summary").focus();
  }
});
$("#panel").addEventListener("toggle", (e) => {
  const d = e.target;
  if (lastTab === "model" && d.tagName === "DETAILS" && d.classList.contains("card")) {
    const key = d.id || d.querySelector("summary h3")?.textContent?.trim();
    if (key) userDetailsState.set(key, d.open);
  }
}, true);
$("#panel").addEventListener("click", (e) => {
  const card = e.target.closest("button.check-count");
  if (card) {
    const section = document.getElementById(card.getAttribute("aria-controls"));
    if (!section) return;
    if (history.isOpen) history.close(false);
    for (const empty of $("#panel").querySelectorAll("[data-empty-checks]")) empty.hidden = empty !== section;
    if (section instanceof HTMLDetailsElement) {
      section.open = true;
      keptDetails.set(section.dataset.keep, true);
    }
    const heading = section.querySelector("summary, h3");
    heading.focus({ preventScroll: true });
    heading.scrollIntoView({ block: "start" });
    return;
  }
  // Remember a group the user opens or closes (clicks only: rendering
  // an open <details> fires "toggle" too). Enter/Space on a summary is a click.
  const sum = e.target.closest("summary");
  if (sum && sum.parentElement.dataset.keep) keptDetails.set(sum.parentElement.dataset.keep, !sum.parentElement.open);
  const openGuideBtn = e.target.closest("button[data-open-guide]");
  if (openGuideBtn) {
    setChatOpen(true);
    $("#ask input")?.focus();
    return;
  }
  const askBtn = e.target.closest("button[data-ask-prompt]");
  if (askBtn) {
    askQuestion(askBtn.dataset.askPrompt);
    return;
  }
  const t = e.target.closest("button[data-action]");
  if (!t) return;
  call("action", t.dataset.action, t.dataset.value ?? "", t.dataset.id ?? "");
});
$("#panel").addEventListener("change", (e) => {
  const t = e.target;
  if (!t.dataset?.action || t.tagName === "BUTTON") return;
  const value = t.type === "checkbox" ? String(t.checked) : t.value;
  call("action", t.dataset.action, value, t.dataset.id ?? "");
});
$("#panel").addEventListener("submit", async (e) => {
  const form = e.target;
  if (!form.dataset.checkInput) return;
  e.preventDefault();
  const action = e.submitter?.value === "reset" ? "reset-input" : "correct-input";
  const view = await call("action", action, form.elements.namedItem("value").value, form.dataset.checkInput);
  if (view?.report) {
    const updated = $("#panel .issue.open .row") || $("#check-title");
    updated?.focus({ preventScroll: true });
    updated?.scrollIntoView({ block: "nearest" });
  }
});

// ------------------------------------------------------ search + suggest ----
// Go does the geocoding (engine/app/search.go); this only draws the list.
const search = { form: $("#search"), input: $("#search input"), list: $("#suggest"),
  places: [], active: -1, seq: 0, timer: null };
const searchToggle = $("#search-toggle");

function setMapSearch(open, focus = false) {
  search.form.hidden = !open;
  searchToggle.setAttribute("aria-expanded", String(open));
  if (open) {
    search.input.focus();
    return;
  }
  clearTimeout(search.timer);
  search.seq++;
  setBusy(false);
  closeSuggest();
  if (focus) searchToggle.focus({ preventScroll: true });
}

searchToggle.addEventListener("click", () => setMapSearch(search.form.hidden, true));
document.addEventListener("pointerdown", (e) => {
  if (!search.form.hidden && !$("#map-search").contains(e.target)) setMapSearch(false);
  if (historyMenu.open && !historyMenu.contains(e.target)) historyMenu.open = false;
});

function setBusy(on) { search.form.classList.toggle("busy", on); search.input.setAttribute("aria-busy", on); }

function closeSuggest() {
  search.list.hidden = true; search.list.replaceChildren(); search.places = []; search.active = -1;
  search.input.setAttribute("aria-expanded", "false"); search.input.removeAttribute("aria-activedescendant");
}

function renderSuggest(places, q) {
  search.places = places; search.active = -1;
  search.list.replaceChildren();
  if (!places.length) {
    const li = document.createElement("li"); li.className = "none";
    li.textContent = L("noMatches", q);
    search.list.append(li);
  }
  places.forEach((p, i) => {
    const li = document.createElement("li");
    li.id = "sg-" + i; li.setAttribute("role", "option"); li.dataset.i = i;
    const b = document.createElement("b"); b.textContent = p.label;
    const s = document.createElement("span"); s.textContent = p.detail;
    li.append(b, s);
    search.list.append(li);
  });
  search.list.hidden = false; search.input.setAttribute("aria-expanded", "true");
}

function setActive(i) {
  const n = search.places.length; if (!n) return;
  search.active = (i + n) % n;
  [...search.list.children].forEach((li, j) => li.setAttribute("aria-selected", j === search.active));
  search.input.setAttribute("aria-activedescendant", "sg-" + search.active);
  search.list.children[search.active].scrollIntoView({ block: "nearest" });
}

async function choose(p) {
  closeSuggest();
  search.input.value = p.detail && p.kind !== "coordinate" ? `${p.label}, ${p.detail}` : p.label;
  const view = await call("goTo", p.lon, p.lat, p.zoom, search.input.value);
  if (view?.map.siteSelected && !view.error) setMapSearch(false, document.activeElement === search.input);
}

search.input.addEventListener("input", () => {
  clearTimeout(search.timer);
  const q = search.input.value.trim();
  if (q.length < 2) { search.seq++; setBusy(false); closeSuggest(); return; }
  search.timer = setTimeout(async () => {
    const seq = ++search.seq; setBusy(true);
    try {
      const c = map.getCenter();
      const places = JSON.parse(await archreg.suggest(q, c.lng, c.lat));
      if (seq === search.seq && document.activeElement === search.input) renderSuggest(places, q);
    } catch (e) {
      console.error(e);
    } finally {
      if (seq === search.seq) setBusy(false);
    }
  }, 250);
});

search.input.addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown") { e.preventDefault(); if (search.list.hidden) search.input.dispatchEvent(new Event("input")); else setActive(search.active + 1); }
  else if (e.key === "ArrowUp") { e.preventDefault(); setActive(search.active - 1); }
  else if (e.key === "Escape") {
    e.preventDefault();
    if (!search.list.hidden) {
      search.seq++;
      setBusy(false);
      closeSuggest();
    } else {
      setMapSearch(false, true);
    }
  }
});

// mousedown, not click: picking must happen before the input's blur closes the list.
search.list.addEventListener("mousedown", (e) => {
  e.preventDefault();
  const li = e.target.closest("li[data-i]");
  if (li) choose(search.places[+li.dataset.i]);
});
search.list.addEventListener("mousemove", (e) => {
  const li = e.target.closest("li[data-i]");
  if (li && +li.dataset.i !== search.active) setActive(+li.dataset.i);
});
search.input.addEventListener("blur", () => setTimeout(closeSuggest, 100));

search.form.addEventListener("submit", async (e) => {
  e.preventDefault();
  clearTimeout(search.timer); search.seq++;
  const q = search.input.value.trim(); if (!q) return;
  if (search.active >= 0 && search.places[search.active]) return choose(search.places[search.active]);
  closeSuggest(); setBusy(true);
  try {
    const c = map.getCenter();
    const view = await call("search", q, c.lng, c.lat);
    if (view?.map.siteSelected && !view.error) setMapSearch(false, document.activeElement === search.input);
  } finally { setBusy(false); }
});
// The AI chat lives in a collapsible right panel so the stage uses full
// width when closed and the left Issues/Site/Model list is never squished.
let chatOpen = false;
let askBusy = false;

function setChatOpen(open) {
  chatOpen = open;
  $("#layout").classList.toggle("chat-open", open);
  $("#askpane").hidden = !open;
  if (open) {
    const chat = $("#chat");
    chat.scrollTop = chat.scrollHeight;
  }
  requestAnimationFrame(() => { map.resize(); resizeViewer(); });
}

function renderInlineDOM(parent, s) {
  let i = 0, buf = "";
  const flush = () => { if (buf) { parent.append(document.createTextNode(buf)); buf = ""; } };
  while (i < s.length) {
    if (s[i] === "`") {
      const end = s.indexOf("`", i + 1);
      if (end !== -1) {
        flush();
        const code = document.createElement("code");
        code.textContent = s.slice(i + 1, end);
        parent.append(code);
        i = end + 1;
        continue;
      }
    } else if (s.startsWith("**", i)) {
      const end = s.indexOf("**", i + 2);
      if (end > i + 2) {
        flush();
        const strong = document.createElement("strong");
        renderInlineDOM(strong, s.slice(i + 2, end));
        parent.append(strong);
        i = end + 2;
        continue;
      }
    } else if (s[i] === "*") {
      const end = s.indexOf("*", i + 1);
      if (end > i + 1) {
        flush();
        const em = document.createElement("em");
        renderInlineDOM(em, s.slice(i + 1, end));
        parent.append(em);
        i = end + 1;
        continue;
      }
    }
    buf += s[i++];
  }
  flush();
}

function renderMarkdownDOM(container, text) {
  const frag = document.createDocumentFragment();
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  let para = [];
  const flushPara = () => {
    if (!para.length) return;
    const p = document.createElement("p");
    para.forEach((l, idx) => {
      if (idx > 0) p.append(document.createElement("br"));
      renderInlineDOM(p, l);
    });
    frag.append(p);
    para = [];
  };

  for (let i = 0; i < lines.length;) {
    const trimmed = lines[i].trim();
    if (!trimmed) { flushPara(); i++; continue; }

    if (trimmed.startsWith("```")) {
      flushPara(); i++;
      const codeLines = [];
      while (i < lines.length && !lines[i].trim().startsWith("```")) codeLines.push(lines[i++]);
      if (i < lines.length) i++;
      const pre = document.createElement("pre");
      const code = document.createElement("code");
      code.textContent = codeLines.join("\n");
      pre.append(code);
      frag.append(pre);
      continue;
    }

    const hm = /^(#{1,6})\s+(.*)$/.exec(trimmed);
    if (hm) {
      flushPara();
      const h = document.createElement("h4");
      renderInlineDOM(h, hm[2].trim());
      frag.append(h);
      i++; continue;
    }

    if (trimmed.startsWith(">")) {
      flushPara();
      const bq = document.createElement("blockquote");
      let first = true;
      while (i < lines.length && lines[i].trim().startsWith(">")) {
        if (!first) bq.append(document.createElement("br"));
        first = false;
        renderInlineDOM(bq, lines[i].trim().slice(1).trim());
        i++;
      }
      frag.append(bq);
      continue;
    }

    if (/^[-*]\s+/.test(trimmed)) {
      flushPara();
      const ul = document.createElement("ul");
      while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
        const li = document.createElement("li");
        renderInlineDOM(li, lines[i].trim().slice(2).trim());
        ul.append(li);
        i++;
      }
      frag.append(ul);
      continue;
    }

    if (/^\d+\.\s+/.test(trimmed)) {
      flushPara();
      const ol = document.createElement("ol");
      while (i < lines.length) {
        const om = /^\d+\.\s+(.*)$/.exec(lines[i].trim());
        if (!om) break;
        const li = document.createElement("li");
        renderInlineDOM(li, om[1]);
        ol.append(li);
        i++;
      }
      frag.append(ol);
      continue;
    }

    para.push(trimmed);
    i++;
  }
  flushPara();
  container.replaceChildren(frag);
}

async function askQuestion(rawQ) {
  if (askBusy) return;
  const form = $("#ask");
  const input = form.q;
  const btn = form.querySelector('button[type="submit"]');
  const q = rawQ.trim();
  if (!q) return;
  setChatOpen(true);
  askBusy = true;
  input.value = "";
  if (btn) btn.disabled = true;

  try {
    const prep = JSON.parse(await archreg.prepareAsk(q));
    await apply(prep.view);
    if (prep.fallback) return;

    const chat = $("#chat");
    $("#chat-empty").hidden = true;
    const bubble = document.createElement("div");
    bubble.className = "msg app md thinking";
    bubble.textContent = L("thinking");
    chat.append(bubble);
    chat.scrollTop = chat.scrollHeight;

    let fullText = "", rateLimited = false, raf = 0;
    const paint = () => {
      raf = 0;
      bubble.className = "msg app md ai streaming";
      renderMarkdownDOM(bubble, fullText);
      chat.scrollTop = chat.scrollHeight;
    };

    try {
      const resp = await fetch("api/ask/stream", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(prep.payload),
      });
      if (resp.status === 429) {
        rateLimited = true;
      } else if (resp.ok && resp.body) {
        const reader = resp.body.getReader();
        const dec = new TextDecoder();
        let buf = "";
        const handleFrame = (frame) => {
          let ev = "message", dataLines = [];
          for (const line of frame.split("\n")) {
            if (line.startsWith("event:")) ev = line.slice(6).trim();
            else if (line.startsWith("data:")) dataLines.push(line.slice(5).trimStart());
          }
          if (!dataLines.length) return;
          try {
            const data = JSON.parse(dataLines.join("\n"));
            if (ev === "delta" && data.text) {
              fullText += data.text;
              if (!raf) raf = requestAnimationFrame(paint);
            }
          } catch {}
        };
        while (true) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += dec.decode(value, { stream: true }).replace(/\r\n/g, "\n");
          let idx;
          while ((idx = buf.indexOf("\n\n")) !== -1) {
            handleFrame(buf.slice(0, idx));
            buf = buf.slice(idx + 2);
          }
        }
        if (buf.trim()) handleFrame(buf);
      }
    } catch (err) {
      console.error(err);
    } finally {
      if (raf) cancelAnimationFrame(raf);
    }
    if (fullText) paint();
    await call("finishAsk", q, fullText, fullText.length > 0, rateLimited);
  } finally {
    askBusy = false;
    if (btn) btn.disabled = false;
  }
}

$("#ask").addEventListener("submit", (e) => {
  e.preventDefault();
  askQuestion(e.target.q.value);
});
$("#chat").addEventListener("click", (e) => {
  const chip = e.target.closest("button[data-ask-prompt]");
  if (chip) askQuestion(chip.dataset.askPrompt);
});
$("#chat-fold").addEventListener("click", () => {
  setChatOpen(false);
});
$("#upload-model").addEventListener("click", openImportDialog);
$("#remove-model").addEventListener("click", async () => {
  if (modelBusy || !lastGeometry || archivedView !== null) return;
  if (!window.confirm(L("confirmRemove", lastGeometry.raw.fileName || L("sampleName")))) return;
  setModelBusy(true);
  let cleared = false;
  try {
    await placementUpdates;
    if (await history.discardCurrent()) {
      hideToast();
      cleared = !!await call("action", "clear-model", "", "");
    } else {
      toast(L("removeFailed"));
    }
  } finally { setModelBusy(false); }
  $(cleared ? "#upload-model" : "#remove-model").focus({ preventScroll: true });
});
$("#import-choose").addEventListener("click", () => { $("#import-dialog").close(); $("#file").click(); });
$("#import-sample").addEventListener("click", async () => { $("#import-dialog").close(); await loadSample(); });
$("#import-cancel").addEventListener("click", () => $("#import-dialog").close());
$("#import-close").addEventListener("click", () => $("#import-dialog").close());
$("#file").addEventListener("change", async (e) => {
  const f = e.target.files[0]; e.target.value = "";
  if (f) await loadFile(f);
});

// ------------------------------------------------------------ loaders ----
async function loadModel(raw, positions, savedState) {
  await placementUpdates;
  const buffer = new Uint8Array(positions.buffer, positions.byteOffset, positions.byteLength);
  const view = JSON.parse(await archreg.loadModel(JSON.stringify(raw), buffer, savedState ? JSON.stringify(savedState) : ""));
  if (!view.model?.rebuild || !view.report) {
    if (view.error) toast(view.error);
    return false;
  }
  if (history.isOpen) history.close(false);
  hideToast();
  lastGeometry = { raw, positions };
  syncModelTools();
  if (!savedState) history.add(view.report, lastGeometry, L("sampleName"));
  const rendering = apply(view);
  if (savedState && view.map.pin) show("3d");
  else {
    if (currentView !== "map3d") show("map");
    $("#model-title")?.focus({ preventScroll: true });
  }
  await rendering;
  return true;
}

async function loadSample() {
  if (modelBusy) return;
  setModelBusy(true);
  try {
    const { raw, positions: bytes } = archreg.sample();
    const positions = new Float32Array(bytes.buffer, bytes.byteOffset, bytes.byteLength / 4);
    await loadModel(JSON.parse(raw), positions);
  } catch (error) {
    toast(L("cantRead", L("sampleName"), error.message || error));
  } finally { setModelBusy(false); }
}

async function loadFile(file) {
  if (modelBusy) return;
  setModelBusy(true);
  const ext = file.name.toLowerCase().split(".").pop();
  loading(true, L("reading", file.name));
  try {
    const buf = new Uint8Array(await file.arrayBuffer());
    const { raw, positions } = ext === "3dm" ? await read3dm(buf) : await readIFC(buf);
    raw.fileName = file.name;
    await loadModel(raw, positions);
  } catch (e) {
    console.error(e);
    toast(L("cantRead", file.name, e.message || e));
  } finally {
    loading(false);
    setModelBusy(false);
  }
}

// Collects triangles per element into one Float32Array.
class Soup {
  constructor() { this.chunks = []; this.n = 0; }
  begin() { return this.n; }
  push(x, y, z) { this.chunks.push(x, y, z); this.n += 3; }
  build() { return new Float32Array(this.chunks); }
}

let ifcApi = null;
async function readIFC(buf) {
  const W = await import("web-ifc");
  if (!ifcApi) {
    ifcApi = new W.IfcAPI();
    ifcApi.SetWasmPath("https://cdn.jsdelivr.net/npm/web-ifc@0.0.78/", true);
    await ifcApi.Init(undefined, true);
  }
  const api = ifcApi;
  const id = api.OpenModel(buf, { COORDINATE_TO_ORIGIN: false });
  try {
    const kindOf = new Map([
      [W.IFCSPACE, "space"], [W.IFCWINDOW, "window"], [W.IFCDOOR, "door"], [W.IFCROOF, "roof"],
      [W.IFCSLAB, "slab"], [W.IFCWALL, "wall"], [W.IFCWALLSTANDARDCASE, "wall"], [W.IFCCURTAINWALL, "wall"],
      [W.IFCTRANSPORTELEMENT, "transport"], [W.IFCSITE, "site"], [W.IFCGEOGRAPHICELEMENT, "site"],
      [W.IFCCOLUMN, "other"], [W.IFCBEAM, "other"], [W.IFCSTAIR, "other"], [W.IFCSTAIRFLIGHT, "other"],
    ].filter(([type]) => type != null));
    const val = (x) => (x && typeof x === "object" && "value" in x ? x.value : x);

    // Storey containment.
    const parents = new Map();
    const storeys = [];
    const storeyIDs = new Set(api.GetLineIDsWithType(id, W.IFCBUILDINGSTOREY));
    for (const sid of storeyIDs) {
      const s = api.GetLine(id, sid);
      storeys.push({ id: "#" + sid, kind: "storey", name: val(s.Name) || "", attrs: { Elevation: val(s.Elevation) }, off: 0, len: 0 });
    }
    const roofParts = new Set();
    const roofs = new Set(api.GetLineIDsWithType(id, W.IFCROOF));
    for (const rel of [W.IFCRELCONTAINEDINSPATIALSTRUCTURE, W.IFCRELAGGREGATES]) {
      for (const rid of api.GetLineIDsWithType(id, rel)) {
        const r = api.GetLine(id, rid);
        const parent = val(r.RelatingStructure) ?? val(r.RelatingObject);
        for (const c of r.RelatedElements ?? r.RelatedObjects ?? []) {
          if (roofs.has(parent)) roofParts.add(val(c));
          if (!parents.has(val(c))) parents.set(val(c), parent);
        }
      }
    }
    const storeyOf = (eid) => {
      const visited = new Set();
      for (let parent = parents.get(eid); parent != null && !visited.has(parent); parent = parents.get(parent)) {
        if (storeyIDs.has(parent)) return "#" + parent;
        visited.add(parent);
      }
      return "";
    };

    // Geometry → triangle soup, three.js Y-up → our Z-up.
    const soup = new Soup();
    const byId = new Map();
    const v = new THREE.Vector3(), mtx = new THREE.Matrix4();
    const take = (mesh) => {
      const eid = mesh.expressID;
      if (byId.has(eid)) return;
      const off = soup.begin();
      const geoms = mesh.geometries;
      for (let i = 0; i < geoms.size(); i++) {
        const pg = geoms.get(i);
        const g = api.GetGeometry(id, pg.geometryExpressID);
        const verts = api.GetVertexArray(g.GetVertexData(), g.GetVertexDataSize());
        const idx = api.GetIndexArray(g.GetIndexData(), g.GetIndexDataSize());
        mtx.fromArray(pg.flatTransformation);
        for (let k = 0; k < idx.length; k++) {
          const j = idx[k] * 6;
          v.set(verts[j], verts[j + 1], verts[j + 2]).applyMatrix4(mtx);
          soup.push(v.x, -v.z, v.y);
        }
        g.delete();
      }
      byId.set(eid, { off, len: soup.begin() - off });
    };
    api.StreamAllMeshes(id, take);
    api.StreamAllMeshesWithTypes(id, [W.IFCSPACE], take);

    // Elements with attributes and property sets.
    const elements = [...storeys];
    const wantProps = new Set(["space", "window", "door"]);
    const readAttrs = async (eid, attrs) => {
      try {
        for (const ps of await api.properties.getPropertySets(id, eid, true)) {
          for (const p of ps.HasProperties ?? ps.Quantities ?? []) {
            const name = val(p.Name);
            const value = val(p.NominalValue) ?? val(p.AreaValue) ?? val(p.LengthValue) ?? val(p.VolumeValue);
            if (name && attrs[name] == null && ["string", "boolean", "number"].includes(typeof value)) attrs[name] = value;
          }
        }
      } catch { /* property sets are optional */ }
    };
    const elementIDs = new Set(byId.keys());
    for (const [type, kind] of kindOf) {
      if (kind === "site") continue;
      for (const eid of api.GetLineIDsWithType(id, type)) elementIDs.add(eid);
    }
    for (const eid of elementIDs) {
      const range = byId.get(eid) || { off: 0, len: 0 };
      const line = api.GetLine(id, eid);
      const typeCode = api.GetLineType(id, eid);
      const kind = roofParts.has(eid) ? "roof" : kindOf.get(typeCode) || "other";
      const attrs = Object.create(null);
      for (const k of ["OverallWidth", "OverallHeight", "Elevation"]) if (val(line[k]) != null) attrs[k] = val(line[k]);
      if (wantProps.has(kind)) await readAttrs(eid, attrs);
      elements.push({
        id: "#" + eid, kind, ifcType: api.GetNameFromTypeCode(typeCode),
        name: val(line.Name) || "", longName: val(line.LongName) || "", objectType: val(line.ObjectType) || "",
        predefined: val(line.PredefinedType) || val(line.OperationType) || "", storey: storeyOf(eid), tag: val(line.Tag) || "",
        description: val(line.Description) || "", attrs, off: range.off, len: range.len,
      });
    }
    let buildingName = "";
    const buildingFacts = {};
    const buildingIDs = [...api.GetLineIDsWithType(id, W.IFCBUILDING)];
    if (buildingIDs.length === 1) {
      const [bid] = buildingIDs;
      const building = api.GetLine(id, bid);
      buildingName = val(building.LongName) || val(building.Name) || "";
      const attrs = Object.create(null);
      await readAttrs(bid, attrs);
      for (const [source, target] of [
        ["BuildingUse", "use"], ["Apartments", "apartments"], ["BikeParking", "bikeParking"],
        ["CarParking", "carParking"], ["ChargingPoints", "chargingPoints"], ["Elevators", "elevators"],
      ]) {
        if (attrs[source] != null) buildingFacts[target] = attrs[source];
      }
    }
    // Storey gross floor areas (quantity sets).
    for (const s of storeys) {
      try {
        for (const ps of await api.properties.getPropertySets(id, Number(s.id.slice(1)), true))
          for (const q of ps.Quantities ?? []) if (val(q.Name) === "GrossFloorArea") s.attrs.GrossFloorArea = val(q.AreaValue);
      } catch {}
    }

    // Units and georeference.
    let unitScale = 1;
    for (const uid of api.GetLineIDsWithType(id, W.IFCSIUNIT)) {
      const u = api.GetLine(id, uid);
      if (val(u.UnitType) === "LENGTHUNIT") unitScale = { MILLI: 0.001, CENTI: 0.01, DECI: 0.1, KILO: 1000 }[val(u.Prefix)] ?? 1;
    }
    for (const uid of api.GetLineIDsWithType(id, W.IFCCONVERSIONBASEDUNIT)) {
      const u = api.GetLine(id, uid);
      if (val(u.UnitType) === "LENGTHUNIT") unitScale = /inch/i.test(val(u.Name)) ? 0.0254 : /foot|feet/i.test(val(u.Name)) ? 0.3048 : unitScale;
    }
    let mapConversion;
    for (const mid of api.GetLineIDsWithType(id, W.IFCMAPCONVERSION)) {
      const m = api.GetLine(id, mid, true);
      mapConversion = {
        eastings: val(m.Eastings) * unitScale, northings: val(m.Northings) * unitScale, height: (val(m.OrthogonalHeight) ?? 0) * unitScale,
        xAxisAbscissa: val(m.XAxisAbscissa) ?? 1, xAxisOrdinate: val(m.XAxisOrdinate) ?? 0, scale: val(m.Scale) ?? 1,
        crs: val(m.TargetCRS?.Name) || "",
      };
    }
    return { raw: { source: "ifc", unitScale, geomScale: 1, elements, mapConversion, buildingName, buildingFacts }, positions: soup.build() };
  } finally {
    api.CloseModel(id);
  }
}

let rhinoMod = null;
async function read3dm(buf) {
  if (!rhinoMod) {
    const rhino3dm = (await import("rhino3dm")).default;
    rhinoMod = await rhino3dm({ locateFile: (f) => "https://cdn.jsdelivr.net/npm/rhino3dm@8.35.0/" + f });
  }
  const rhino = rhinoMod;
  const doc = rhino.File3dm.fromByteArray(buf);
  if (!doc) throw new Error("not a valid .3dm file");
  const objs = doc.objects(), layers = doc.layers();
  const soup = new Soup();
  const elements = [];
  const box = (b) => {
    const [x0, y0, z0] = b.min, [x1, y1, z1] = b.max;
    const c = [[x0,y0,z0],[x1,y0,z0],[x1,y1,z0],[x0,y1,z0],[x0,y0,z1],[x1,y0,z1],[x1,y1,z1],[x0,y1,z1]];
    for (const f of [[0,2,1],[0,3,2],[4,5,6],[4,6,7],[0,1,5],[0,5,4],[2,3,7],[2,7,6],[1,2,6],[1,6,5],[3,0,4],[3,4,7]])
      for (const i of f) soup.push(...c[i]);
  };
  const pushMesh = (mesh) => {
    const vs = mesh.vertices(), fs = mesh.faces();
    for (let i = 0; i < fs.count; i++) {
      const f = fs.get(i); // [a, b, c, d]
      const tri = (a, b, c) => { for (const k of [a, b, c]) soup.push(...vs.get(k)); };
      tri(f[0], f[1], f[2]); if (f[3] !== f[2]) tri(f[0], f[2], f[3]);
    }
  };
  for (let i = 0; i < objs.count; i++) {
    const o = objs.get(i), g = o.geometry(), a = o.attributes();
    const layer = layers.get(a.layerIndex)?.name || "Default";
    const off = soup.begin();
    let meshed = false;
    try {
      if (g instanceof rhino.Mesh) { pushMesh(g); meshed = true; }
      else if (g instanceof rhino.Brep) {
        const faces = g.faces();
        for (let j = 0; j < faces.count; j++) { const m = faces.get(j).getMesh(rhino.MeshType.Any); if (m) { pushMesh(m); meshed = true; } }
      } else if (g instanceof rhino.Extrusion) {
        const m = g.getMesh(rhino.MeshType.Any); if (m) { pushMesh(m); meshed = true; }
      }
    } catch { /* fall back to the bounding box */ }
    if (!meshed) {
      const bb = g.getBoundingBox?.();
      if (bb && bb.isValid) box(bb);
    }
    elements.push({ id: a.id || "obj" + i, kind: "other", name: a.name || "", layer, off, len: soup.begin() - off });
  }
  const us = doc.settings().modelUnitSystem;
  return { raw: { source: "3dm", rhinoUnitSystem: typeof us === "object" ? us.value : us, elements }, positions: soup.build() };
}

// --------------------------------------------------------------- start ----
loading(true, L("starting"));
try {
  await startGo();
  const initial = await call("init", lang);
  if (!initial) throw new Error(L("initializationFailed"));
  appReady = true;
  if (initial.lang !== lang) await call("action", "lang", lang, "");
  const saved = await history.init();
  if (saved?.record) {
    try {
      if (!await loadModel(saved.geometry.raw, saved.geometry.positions, saved.record.report.state)) history.resumeFailed();
    } catch (error) {
      console.error(error);
      history.resumeFailed();
    }
  } else if (saved?.emptyState) await call("restoreWorkspace", JSON.stringify(saved.emptyState));
  history.render();
  const b = map.getBounds();
  await mapReady;
  call("viewport", b.getWest(), b.getSouth(), b.getEast(), b.getNorth(), map.getZoom());
  searchToggle.disabled = false;
  setModelBusy(false);
} catch (e) {
  console.error(e);
  toast(L("cantStart", e.message || e));
} finally {
  loading(false);
}
