// The calculator page (index.html): forms, results, report, scenarios, map.
"use strict";
const $ = (s, el = document) => el.querySelector(s);
const legsEl = $("#legs");
let vehicleLists = {};
let vehicleNames = {}, loadModels = []; // alias -> dataset vehicle type; road load models
let aliasLoadModels = {}; // alias -> the vehicle type of its load model, for the names that have one
// loadModelOf finds the load model of a vehicle by short name or dataset type.
const loadModelOf = vt => {
  const full = aliasLoadModels[vt] || vehicleNames[vt] || vt;
  return loadModels.find(m => full === m.vehicle_type || full.startsWith(m.vehicle_type + "/"));
};
// What the dataset offers to choose from: its fuels (groups of {key, label},
// and key -> the fuel's ids by unit) and the countries with a grid factor.
let fuelChoices = { groups: [], units: {} }, countries = [], regionLabels = {};

// payloadHint says what a load factor means in tonnes for the leg's vehicle.
function payloadHint(node) {
  const el = node.querySelector(".payload-hint");
  const vt = node.querySelector('[name="vehicle_type"]').value.trim();
  const m = loadModelOf(vt);
  if (!m) { el.textContent = ""; return; }
  const lf = parseFloat(node.querySelector('[name="load_factor"]').value);
  const now = lf > 0 ? `Load factor ${lf} here means ${fmt(lf * m.payload_t, 1)} t on the truck. ` : "";
  el.textContent = now + `Load factor 1 is ${fmt(m.payload_t, 1)} t for this vehicle: the dataset's average full load, not ` +
    `the truck's rated payload. In GLEC and EcoTransIT a load factor is a share of the rated payload (about 26 t ` +
    `for a 40 t truck), so the same percentage means more tonnes there. If you know the weight, give the tonnes.`;
}

// Numbers in the page's language when a translated copy is shown; English pages keep the browser's locale.
const LOC = document.documentElement.lang && document.documentElement.lang !== "en" ? document.documentElement.lang : undefined;
const fmt = (v, d = 1) => Number(v).toLocaleString(LOC, { minimumFractionDigits: d, maximumFractionDigits: d });
const kg = v => v >= 10000 ? fmt(v / 1000, 2) + " t" : fmt(v, 1) + " kg";
const esc = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
// Names people know for the dataset's short vehicle names.
const vehicleLabels = {
  hgv: "Truck (HGV), regional default", hgv_rigid: "Rigid truck", hgv_artic: "Articulated truck 34–40 t",
  hgv_artic_33t: "Articulated truck over 33 t", hgv_reefer: "Refrigerated truck", van: "Van up to 3.5 t",
  van_electric: "Electric van", truck_electric: "Electric truck 34–40 t", truck_bio_lng: "Bio-LNG truck 34–40 t", truck_urban: "Urban truck 3.5–7.5 t", freight_train: "Freight train, regional average",
  freight_train_diesel: "Freight train, diesel", freight_train_electric: "Freight train, electric", freight_train_reefer: "Freight train, temperature-controlled",
  container_ship: "Container ship (by trade lane)", container_ship_reefer: "Container ship, reefer (by trade lane)",
  container_ship_short_sea: "Container ship, short sea (EU MRV)", container_ship_deep_sea: "Container ship, deep sea (EU MRV)",
  bulk_carrier: "Bulk carrier", general_cargo: "General cargo ship", roro: "RoRo ferry", ropax: "RoPax ferry (freight and passengers)",
  air_freight: "Air freight (aircraft unknown)", air_freighter: "Air freight, freighter", air_belly: "Air freight, belly cargo",
  barge: "Motor vessel 85–110 m", container_barge: "Container barge 110 m" };
const vehicleLabel = v => vehicleLabels[v] || v;

// ---- Lists to choose from ----
// pretty turns a part of a dataset id ("diesel_b7", "bio_lng") into words.
const acronyms = new Set(["hfo", "vlsfo", "ulsfo", "mdo", "mgo", "lng", "cng", "lpg", "hvo", "smr", "hgv", "uk", "us", "eu", "dwt", "teu", "rf", "cv", "gj"]);
const pretty = s => s.split("_").map((w, i) =>
  acronyms.has(w) || /^(b|e|hvo)\d+$/.test(w) ? w.toUpperCase() : i ? w : w.charAt(0).toUpperCase() + w.slice(1)).join(" ");
const unitName = u => ({ l: "litres", t: "tonnes", m3: "cubic metres" }[u] || u);
const fuelLabels = { diesel: "Diesel", petrol: "Petrol", hvo: "HVO", jet_fuel: "Jet fuel", marine_fuel_oil: "Marine fuel oil", marine_gas_oil: "Marine gas oil" };
const fuelRegions = { eu: "Europe", na: "North America", cn: "China", in: "India", marine: "ships", air: "aircraft" };
const ownFuel = "__own", ownUnits = ["l", "kg", "t", "kWh", "m3", "GJ"];

// fuelIndex arranges the dataset's fuels for the form: a fuel, then the unit
// it was measured in. The short names come first; they take the value of
// the leg's region.
function fuelIndex(d) {
  const byId = Object.fromEntries((d.fuels || []).map(f => [f.fuel, f]));
  const units = {}, groups = new Map();
  const add = (group, key, label, id, unit) => {
    if (!units[key]) {
      units[key] = [];
      if (!groups.has(group)) groups.set(group, []);
      groups.get(group).push({ key, label });
    }
    units[key].push({ id, unit });
  };
  const seen = new Set();
  for (const [alias, id] of Object.entries(d.fuel_aliases || {}).sort(([a], [b]) => a.localeCompare(b))) {
    if (!byId[id] || seen.has(id)) continue; // two names for one fuel: the first
    seen.add(id);
    add("Common fuels", alias, fuelLabels[alias] || pretty(alias), alias, byId[id].unit);
  }
  for (const f of d.fuels || []) {
    const p = f.fuel.split("/");
    const from = ((f.source || "").match(/^(DESNZ \d+|GLEC Framework v[\d.]+)/) || [""])[0];
    let group = from || "Other fuels", name = p.slice(0, -1).map(pretty).join(", ") || f.fuel;
    if (p[0] === "glec" && p[1] === "fuel" && p.length === 5) { group += ": " + (fuelRegions[p[2]] || pretty(p[2])); name = pretty(p[3]); }
    else if (p.length === 3) { group += ": " + pretty(p[0]).toLowerCase(); name = pretty(p[1]); }
    add(group, p.length > 1 ? p.slice(0, -1).join("/") : f.fuel, name, f.fuel, f.unit);
  }
  // Metered electricity: a country's grid factor per kWh (the fuel "electricity/<country>").
  for (const g of d.grids || []) {
    const name = (g.source || "").includes(": ") ? g.source.split(": ").pop() : g.country;
    add("Electricity from a country's grid", "electricity/" + g.country, name, "electricity/" + g.country, "kWh");
  }
  // The short names first, then GLEC's fuels (the default values), then the rest.
  const rank = label => label === "Common fuels" ? 0 : label.startsWith("GLEC") ? 1 : 2;
  return { groups: [...groups].map(([label, fuels]) => ({ label, fuels })).sort((a, b) => rank(a.label) - rank(b.label)), units };
}

// typeOptions lists dataset vehicle types as options, grouped by GLEC
// table and region or by the dataset's own family of vehicles.
function typeOptions(types, selected) {
  const groups = new Map();
  for (const v of types) {
    const p = v.split("/");
    const n = p[0] === "glec" ? Math.min(3, p.length - 1) : p.length > 1 ? 1 : 0;
    const g = p.slice(0, n).join("/");
    if (!groups.has(g)) groups.set(g, []);
    groups.get(g).push([v, p.slice(n).map(pretty).join(", ")]);
  }
  const label = g => g.split("/").map((w, i, a) => w === "glec" ? "GLEC" : a[0] !== "glec" ? pretty(w) :
    i === 2 && regionLabels[w] ? regionLabels[w] : pretty(w).toLowerCase()).join(", ");
  return [...groups].map(([g, vs]) => {
    const opts = vs.map(([v, name]) => `<option value="${esc(v)}"${v === selected ? " selected" : ""}>${esc(name)}</option>`).join("");
    return g ? `<optgroup label="${esc(label(g))}">${opts}</optgroup>` : opts;
  }).join("");
}

// fillCountry lists the countries with a grid factor in a select, keeping
// its choice (data-want holds one made before the list arrived).
function fillCountry(sel) {
  const cur = sel.value || sel.dataset.want || "";
  sel.innerHTML = `<option value="">Choose a country</option>` +
    countries.map(c => `<option value="${esc(c.code)}">${esc(c.name)} (${esc(c.code)})</option>`).join("");
  if (cur && !countries.some(c => c.code === cur)) sel.insertAdjacentHTML("beforeend", `<option value="${esc(cur)}">${esc(cur)}</option>`);
  sel.value = cur;
}

// fillFuel lists the fuels in a leg's fuel select and the chosen fuel's
// units next to it. The leg's hidden "fuel" field holds the fuel's id.
function fillFuel(node) {
  const f = name => node.querySelector(`[name="${name}"]`);
  const cur = f("fuel").value.trim();
  f("fuel_pick").innerHTML = fuelChoices.groups.map(g =>
    `<optgroup label="${esc(g.label)}">${g.fuels.map(x => `<option value="${esc(x.key)}">${esc(x.label)}</option>`).join("")}</optgroup>`).join("") +
    `<option value="${ownFuel}">Supplier's own fuel…</option>`;
  // No fuel yet: the first of the list. One the list doesn't have: a supplier's own.
  const key = !cur ? f("fuel_pick").value : Object.keys(fuelChoices.units).find(k => fuelChoices.units[k].some(u => u.id === cur)) || ownFuel;
  f("fuel_pick").value = key;
  if (key === ownFuel && !f("fuel_name").value) f("fuel_name").value = cur;
  fillFuelUnits(node, cur);
  f("fuel").value = (fuelOf(node) || { fuel: "" }).fuel;
}

function fillFuelUnits(node, cur) {
  const f = name => node.querySelector(`[name="${name}"]`);
  const key = f("fuel_pick").value, own = key === ownFuel;
  const units = own ? ownUnits.map(u => ({ id: u, unit: u })) : fuelChoices.units[key] || [];
  // Another fuel keeps the unit the amount was in when it has it, else litres: the amount stays as typed.
  const before = f("fuel_unit").selectedOptions[0] ? unitName(f("fuel_unit").selectedOptions[0].dataset.unit) : "";
  f("fuel_unit").innerHTML = units.map(u => `<option value="${esc(u.id)}" data-unit="${esc(u.unit)}">${esc(unitName(u.unit))}</option>`).join("");
  const keep = units.find(u => u.id === cur) || units.find(u => unitName(u.unit) === before) || units.find(u => unitName(u.unit) === "litres");
  if (keep) f("fuel_unit").value = keep.id;
  f("fuel_unit").disabled = !units.length;
  f("fuel_name").hidden = !own;
  // A supplier's own fuel has no default value: it goes with the supplier's factor.
  const from = f("fuel_factor_from");
  if (own) from.value = "supplier";
  else if (from.disabled) from.value = "default"; // leaving a supplier's own fuel: its factor doesn't go with a listed one
  from.disabled = own;
  from.dispatchEvent(new Event("change"));
}

// fuelOf reads a leg's fuel: its id (a supplier's own fuel: its name) and
// the unit of the amount; nothing when no fuel is chosen.
function fuelOf(node) {
  const f = name => node.querySelector(`[name="${name}"]`);
  const key = f("fuel_pick").value, unit = f("fuel_unit");
  if (!key) return null;
  if (key === ownFuel) return { fuel: f("fuel_name").value.trim(), unit: unit.value };
  return { fuel: unit.value, unit: unit.selectedOptions[0] ? unit.selectedOptions[0].dataset.unit : "" };
}

// pickMany makes el a chooser of several values: a select that adds one,
// and the chosen ones below it, each with a button to take it away.
// el.picked holds them.
function pickMany(el, options, placeholder) {
  const chosen = el.picked || (el.picked = []);
  el.innerHTML = `<select id="${el.id}-add"><option value="">${esc(placeholder)}</option>${options}</select><ul class="chips"></ul>`;
  const sel = el.firstElementChild, list = el.lastElementChild;
  const draw = () => {
    list.innerHTML = chosen.map((v, i) =>
      `<li>${esc(vehicleLabel(v))} <button type="button" data-i="${i}" aria-label="Remove ${esc(vehicleLabel(v))}">×</button></li>`).join("");
  };
  sel.addEventListener("change", () => {
    if (sel.value && !chosen.includes(sel.value)) chosen.push(sel.value);
    sel.value = "";
    draw();
  });
  list.addEventListener("click", e => {
    const b = e.target.closest("button");
    if (b) { chosen.splice(Number(b.dataset.i), 1); draw(); }
  });
  draw();
}
const modeName = { road: "Road", rail: "Rail", sea: "Sea", air: "Air", inland_waterway: "Inland waterway" };
const distName = { given: "given", great_circle: "great-circle", great_circle_adjusted: "great-circle, adjusted",
  osrm: "road routing", osrm_rail: "rail routing", osrm_waterway: "waterway routing", sea_network: "sea route" };
const methodName = { intensity: "emission intensity", fuel: "measured fuel", load_model: "load model", energy: "electricity" };
// noResult empties a result area when a run fails, so an earlier result
// isn't read as this one's.
const noResult = el => { el.innerHTML = `<p class="empty">No result: the run failed. The reason is next to its button.</p>`; };

// choose makes a select show the fields of its choice only: the elements
// marked data-show (in its row or, with a scope, in that element) are
// hidden unless they name the select's value.
function choose(sel, scope = sel.closest(".row")) {
  const show = () => scope.querySelectorAll("[data-show]").forEach(el => { el.hidden = el.dataset.show !== sel.value; });
  sel.addEventListener("change", show);
  show();
}

// methodOf tells which way of calculating a leg's values ask for.
function methodOf(v) {
  const has = (...names) => names.some(n => v[n] !== undefined && v[n] !== "");
  return has("fuel") ? "fuel" : has("own_wtw", "own_source") ? "own" : has("vessel_imo") ? "vessel" : has("energy_kwh_per_tkm") ? "energy" :
    has("load_tonnes", "load_factor", "empty_trip_factor", "repositioning_km") ? "load" : "default";
}

let legSeq = 0; // element ids stay unique when legs are removed and added
function addLeg(values = {}) {
  const node = $("#leg-t").content.firstElementChild.cloneNode(true);
  const n = ++legSeq;
  values = { method: methodOf(values), distance_from: values.distance_km ? "given" : "route",
    load_as: values.load_factor ? "factor" : "tonnes", fuel_factor_from: values.fuel_wtw || values.fuel_source ? "supplier" : "default", ...values };
  node.querySelectorAll("input, select").forEach(el => {
    el.id = `leg${n}-${el.name}`;
    const lab = el.closest("div").querySelector("label");
    if (lab && !lab.htmlFor) lab.htmlFor = el.id;
    if (values[el.name] !== undefined) el.value = values[el.name];
  });
  const vt = node.querySelector('[name="vehicle_type"]');
  const pick = node.querySelector('[name="vehicle_pick"]');
  const other = node.querySelector('[name="vehicle_other"]');
  const mode = node.querySelector('[name="mode"]');
  const fillList = () => {
    const vs = vehicleLists[mode.value] || [];
    // A vehicle of another mode can't be right: take this mode's first.
    if (vs.length && !vs.includes(vt.value.trim())) vt.value = vs[0];
    fillPick();
    // The ways of calculating that the mode has: load models are for
    // trucks, energy per tonne-km for road and rail.
    for (const o of method.options) o.hidden = o.disabled = !!o.dataset.modes && !o.dataset.modes.split(" ").includes(mode.value);
    if (method.selectedOptions[0].disabled) method.value = "default";
    showMethod();
    payloadHint(node);
  };
  // One way of calculating at a time: only its fields show, and the vehicle
  // only where a value of the vehicle is used.
  const method = node.querySelector('[name="method"]');
  const showMethod = () => {
    node.querySelectorAll(".method").forEach(el => { el.hidden = el.dataset.method !== method.value; });
    node.querySelector(".vehicle").hidden = !["default", "load"].includes(method.value);
  };
  method.addEventListener("change", () => { showMethod(); fillPick(); payloadHint(node); });
  choose(node.querySelector('[name="distance_from"]'));
  choose(node.querySelector('[name="load_as"]'));
  choose(node.querySelector('[name="fuel_factor_from"]'), node.querySelector('[data-method="fuel"]'));
  // The vehicle by name: the dataset's short names, or under "Other" any of
  // its vehicle types. The hidden vehicle_type field holds the choice.
  function fillPick() {
    // Calculating from the truck's load takes a vehicle the dataset has a load model for.
    const all = (vehicleLists[mode.value] || []).filter(v => method.value !== "load" || loadModelOf(v));
    const aliases = all.filter(v => v in vehicleNames), types = all.filter(v => !(v in vehicleNames));
    if (all.length && !all.includes(vt.value.trim())) vt.value = all[0];
    const cur = vt.value.trim();
    const known = aliases.includes(cur) || (!all.length && cur);
    pick.innerHTML = (aliases.length ? aliases : known ? [cur] : []).map(v => `<option value="${esc(v)}">${esc(vehicleLabel(v))}</option>`).join("") +
      (types.length ? `<option value="__other">Other vehicle type…</option>` : "");
    pick.value = known ? cur : "__other";
    other.innerHTML = typeOptions(types, cur);
    other.hidden = !!known;
  }
  pick.addEventListener("change", () => {
    other.hidden = pick.value !== "__other";
    vt.value = other.hidden ? pick.value : other.value;
    payloadHint(node);
  });
  other.addEventListener("change", () => { vt.value = other.value; payloadHint(node); });
  mode.addEventListener("change", fillList);
  fillList();
  for (const ev of ["input", "change"]) {
    node.querySelector('[name="load_factor"]').addEventListener(ev, () => payloadHint(node));
  }
  payloadHint(node);
  // The fuel and its unit, and the country of the grid, from the dataset's lists.
  const fuel = node.querySelector('[name="fuel"]');
  const setFuel = () => { fuel.value = (fuelOf(node) || { fuel: "" }).fuel; };
  node.querySelector('[name="fuel_pick"]').addEventListener("change", () => { fillFuelUnits(node, ""); setFuel(); });
  node.querySelector('[name="fuel_unit"]').addEventListener("change", setFuel);
  node.querySelector('[name="fuel_name"]').addEventListener("input", setFuel);
  fillFuel(node);
  const country = node.querySelector('[name="country"]');
  if (values.country) country.dataset.want = values.country;
  fillCountry(country);
  node.querySelectorAll(".place").forEach(el => placeSearch(el, node));
  shipSearch(node);
  node.querySelector(".remove").addEventListener("click", () => { node.remove(); renumber(); });
  legsEl.appendChild(node);
  renumber();
}

// ---- Place search ----
const kindsFor = { sea: "port", inland_waterway: "port,inland", air: "airport", rail: "rail,inland,city", road: "" };
const kindName = { city: "city", port: "port", rail: "rail", road: "road terminal", airport: "airport", inland: "inland depot", border: "border" };
const placeLabel = p => `${p.name}${p.code ? " (" + p.code + ")" : ""}, ${p.country}`;

function placeSearch(box, leg) {
  const input = box.querySelector("input"), list = box.querySelector("ul");
  const side = input.name.startsWith("from") ? "from" : "to";
  const lat = leg.querySelector(`[name="${side}_lat"]`), lon = leg.querySelector(`[name="${side}_lon"]`);
  list.id = input.id + "-list";
  input.setAttribute("aria-controls", list.id);
  let items = [], active = -1, timer = 0, seq = 0;
  const close = () => { list.hidden = true; input.setAttribute("aria-expanded", "false"); active = -1; };
  const highlight = i => {
    active = i;
    [...list.children].forEach((li, j) => li.setAttribute("aria-selected", j === i ? "true" : "false"));
    if (list.children[i]) list.children[i].scrollIntoView({ block: "nearest" });
  };
  const choose = p => {
    input.value = placeLabel(p);
    lat.value = p.lat; lon.value = p.lon;
    close();
  };
  // Coordinates typed by hand are no longer the place picked: its name goes.
  [lat, lon].forEach(el => el.addEventListener("input", () => { input.value = ""; }));
  async function search() {
    const q = input.value.trim();
    if (q.length < 2) { close(); return; }
    const mode = leg.querySelector('[name="mode"]').value;
    const my = ++seq;
    let res;
    try {
      res = await (await fetch(`v1/places?limit=8&q=${encodeURIComponent(q)}&kind=${kindsFor[mode] || ""}`)).json();
    } catch { return; }
    if (my !== seq) return;
    items = res.places || [];
    const kinds = p => {
      const k = p.kinds.length > 1 ? p.kinds.filter(k => k !== "road") : p.kinds;
      const t = k.map(x => kindName[x] || x).join(", ");
      return t.charAt(0).toUpperCase() + t.slice(1);
    };
    list.innerHTML = items.length ? items.map((p, i) => `<li role="option" id="${list.id}-${i}">${esc(p.name)}${p.alt_name && p.alt_name !== p.name ? " · " + esc(p.alt_name) : ""}${p.code ? `<span class="code">${esc(p.code)}</span>` : ""}
        <span class="where">${esc(kinds(p))} · ${esc([p.region, p.country_name || p.country].filter(Boolean).join(", "))}</span></li>`).join("")
      : `<li class="none">${kindsFor[mode] ? `Nothing found (${modeName[mode]}).` : "Nothing found."} Try a city or a code like NLRTM or CPH.</li>`;
    [...list.querySelectorAll("li[role=option]")].forEach((li, i) => li.addEventListener("mousedown", e => { e.preventDefault(); choose(items[i]); }));
    list.hidden = false; input.setAttribute("aria-expanded", "true"); highlight(items.length ? 0 : -1);
  }
  input.addEventListener("input", () => {
    lat.value = ""; lon.value = ""; // the old place no longer applies
    clearTimeout(timer); timer = setTimeout(search, 180);
  });
  input.addEventListener("keydown", e => {
    if (list.hidden || !items.length) return;
    if (e.key === "ArrowDown") { e.preventDefault(); highlight((active + 1) % items.length); }
    else if (e.key === "ArrowUp") { e.preventDefault(); highlight((active - 1 + items.length) % items.length); }
    else if (e.key === "Enter" && active >= 0) { e.preventDefault(); choose(items[active]); }
    else if (e.key === "Escape") close();
  });
  input.addEventListener("blur", () => setTimeout(close, 100));
}

// ---- Ship search ----
// A ship with its own reported values (GET v1/vessels), by name or IMO
// number; the hidden vessel_imo field holds the choice.
function shipSearch(leg) {
  const box = leg.querySelector(".shipbox");
  const input = box.querySelector('[name="vessel_q"]'), list = box.querySelector("ul"), imo = box.querySelector('[name="vessel_imo"]');
  const hint = leg.querySelector(".ship-hint");
  list.id = input.id + "-list";
  input.setAttribute("aria-controls", list.id);
  let items = [], active = -1, timer = 0, seq = 0;
  const g = v => v.toLocaleString(LOC, { maximumFractionDigits: 2 });
  const close = () => { list.hidden = true; input.setAttribute("aria-expanded", "false"); active = -1; };
  const highlight = i => {
    active = i;
    [...list.children].forEach((li, j) => li.setAttribute("aria-selected", j === i ? "true" : "false"));
    if (list.children[i]) list.children[i].scrollIntoView({ block: "nearest" });
  };
  const describe = v => `${v.name}, IMO ${v.imo}: ${v.ship_type}, ${g(v.wtw_g_per_tkm)} g CO₂e per tonne-km well-to-wheel in ${v.year}, ${Math.round(v.cargo_t).toLocaleString(LOC)} t of cargo on board on average.`;
  const choose = v => {
    input.value = `${v.name} (IMO ${v.imo})`;
    imo.value = v.imo;
    hint.textContent = describe(v);
    close();
  };
  if (imo.value) input.value = `IMO ${imo.value}`;
  async function search() {
    const q = input.value.trim();
    if (q.length < 2) { close(); return; }
    const my = ++seq;
    let res;
    try {
      res = await (await fetch(`v1/vessels?limit=8&q=${encodeURIComponent(q)}`)).json();
    } catch { return; }
    if (my !== seq) return;
    items = res.vessels || [];
    list.innerHTML = items.length ? items.map((v, i) => `<li role="option" id="${list.id}-${i}">${esc(v.name)}<span class="code">IMO ${esc(v.imo)}</span>
        <span class="where">${esc(v.ship_type)} · ${esc(g(v.wtw_g_per_tkm))} g CO₂e/tkm</span></li>`).join("")
      : `<li class="none">No ship with an EU report found. A ship that never calls at EU ports has none: use a default value.</li>`;
    [...list.querySelectorAll("li[role=option]")].forEach((li, i) => li.addEventListener("mousedown", e => { e.preventDefault(); choose(items[i]); }));
    list.hidden = false; input.setAttribute("aria-expanded", "true"); highlight(items.length ? 0 : -1);
  }
  input.addEventListener("input", () => {
    imo.value = ""; hint.textContent = ""; // the old ship no longer applies
    clearTimeout(timer); timer = setTimeout(search, 180);
  });
  input.addEventListener("keydown", e => {
    if (list.hidden || !items.length) return;
    if (e.key === "ArrowDown") { e.preventDefault(); highlight((active + 1) % items.length); }
    else if (e.key === "ArrowUp") { e.preventDefault(); highlight((active - 1 + items.length) % items.length); }
    else if (e.key === "Enter" && active >= 0) { e.preventDefault(); choose(items[active]); }
    else if (e.key === "Escape") close();
  });
  input.addEventListener("blur", () => setTimeout(close, 100));
}

function renumber() {
  [...legsEl.children].forEach((leg, i) => {
    leg.querySelector("h3").textContent = `Leg ${i + 1}`;
    leg.querySelector(".remove").hidden = legsEl.children.length === 1;
  });
}

function num(el) { return el.value === "" ? undefined : Number(el.value); }

function buildShipment() {
  const s = { id: $("#sid").value.trim() || undefined, legs: [] };
  if ($('input[name="cargo"]:checked').value === "teu") {
    s.teu = num($("#teu")); s.teu_net_tonnes = num($("#teut"));
  } else {
    s.weight_kg = num($("#weight"));
  }
  if ($("#cargotype").value) s.cargo_type = $("#cargotype").value;
  [...legsEl.children].forEach((leg, i) => {
    const f = name => leg.querySelector(`[name="${name}"]`);
    const method = f("method").value;
    const l = { id: `leg-${i + 1}`, mode: f("mode").value };
    if (method === "default" || method === "load") l.vehicle_type = f("vehicle_type").value.trim();
    const d = num(f("distance_km"));
    if (d && f("distance_from").value === "given") l.distance_km = d;
    const coords = ["from_lat", "from_lon", "to_lat", "to_lon"].map(n => num(f(n)));
    if (coords.every(c => c !== undefined)) {
      l.from = { lat: coords[0], lon: coords[1] }; l.to = { lat: coords[2], lon: coords[3] };
      const fq = f("from_q").value.trim(), tq = f("to_q").value.trim();
      if (fq) l.from.name = fq;
      if (tq) l.to.name = tq;
    }
    // Only what the chosen way of calculating takes.
    const take = (...keys) => { for (const k of keys) { const v = num(f(k)); if (v) l[k] = v; } };
    if (method === "load") {
      take(f("load_as").value === "factor" ? "load_factor" : "load_tonnes", "empty_trip_factor", "repositioning_km");
    } else if (method === "energy") {
      take("energy_kwh_per_tkm");
      if (f("country").value) l.country = f("country").value;
    } else if (method === "fuel") {
      const fuel = fuelOf(leg) || { fuel: "", unit: "" };
      l.fuel = { fuel: fuel.fuel, amount: num(f("fuel_amount")) || 0, vehicle_tonne_km: num(f("vehicle_tonne_km")) };
      if (f("fuel_factor_from").value === "supplier") {
        l.fuel.factor = { unit: fuel.unit, wtw_kg_per_unit: num(f("fuel_wtw")) || 0, ttw_kg_per_unit: num(f("fuel_ttw")),
          source: f("fuel_source").value.trim() };
      }
    } else if (method === "own") {
      l.own_factor = { wtw_g_per_tkm: num(f("own_wtw")) || 0, ttw_g_per_tkm: num(f("own_ttw")), source: f("own_source").value.trim() };
      if (f("own_basis").value) l.own_factor.distance_basis = f("own_basis").value;
    } else if (method === "vessel") {
      // The ship picked, or an IMO number typed in.
      l.vessel_imo = f("vessel_imo").value || f("vessel_q").value.trim();
    }
    s.legs.push(l);
  });
  if (!$("#roadlegs").checked) s.add_road_legs = false;
  if (!$("#terminals").checked) s.add_terminals = false;
  return s;
}

// source "example" marks the page's own example, so a hosted service can
// tell it from what visitors calculate themselves. Resolves to the HTTP
// status (0 when the server wasn't reached).
async function calculate(e, source) {
  e && e.preventDefault();
  $("#error").textContent = "";
  const req = buildShipment();
  const btn = $("#csubmit");
  if (btn.disabled) return; // one calculation at a time
  const half = req.legs.findIndex(l => l.fuel && l.fuel.factor && !(l.fuel.fuel && l.fuel.factor.wtw_kg_per_unit > 0 &&
    l.fuel.factor.ttw_kg_per_unit !== undefined && l.fuel.factor.source));
  if (half >= 0) {
    $("#error").textContent = `Leg ${half + 1}: a supplier's own emission factor needs the fuel's name, ` +
      "its well-to-wheel and tank-to-wheel values per unit, and the source.";
    noResult($("#result"));
    return 400;
  }
  btn.disabled = true; btn.textContent = "Calculating…";
  let res, body;
  try {
    res = await fetch("v1/calculate?path=true&explain=true" + (source ? "&source=" + source : ""), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(req) });
    body = await res.json();
  } catch (err) {
    $("#error").textContent = "Couldn't reach the Sootcase server. Check it's still running.";
    noResult($("#result"));
    return 0;
  } finally {
    btn.disabled = false; btn.textContent = "Calculate";
  }
  if (!res.ok) { $("#error").textContent = body.error || `Request failed (HTTP ${res.status}).`; noResult($("#result")); return res.status; }
  render(req, body);
  // Calculated from the form: bring the result into view when it's out of sight
  // (below the form on phones, above a long form on wide screens).
  const top = $("#res-h").getBoundingClientRect().top;
  if (e && (top < 0 || top > window.innerHeight * 0.7)) {
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    $("#res-h").scrollIntoView({ behavior: reduce ? "auto" : "smooth", block: "start" });
  }
  return res.status;
}

// legInfo names a result leg, "Leg 2" for the shipment's own (found by id) or "Added" for a road leg the
// calculator added, and finds its request leg.
function legInfo(req, l) {
  const i = req.legs.findIndex(x => x.id === l.leg_id);
  return { name: l.added ? "Added" : `Leg ${i + 1}`, req: req.legs[i] || {} };
}

function render(req, r) {
  const parts = [
    ...r.legs.map(l => ({ label: `${legInfo(req, l).name}, ${modeName[l.mode] || l.mode}`, ttw: l.ttw_kg, wtt: l.wtt_kg, wtw: l.wtw_kg })),
    // Hub factors are well-to-wheel totals with no TTW/WTT split (GLEC v3.3 Table 3): drawn as a total.
    ...(r.hubs || []).map(h => ({ label: h.hub_type, ttw: 0, wtt: 0, wtw: h.wtw_kg, hub: true })),
  ];
  const total = r.wtw_kg || 1;
  const segs = parts.map(p => {
    const w = Math.max(p.wtw / total * 100, 0.6);
    const t = p.wtw ? p.ttw / p.wtw * 100 : 0;
    return p.hub ? `<div class="seg hub" style="flex:0 0 ${w}%" title="${esc(p.label)}: ${kg(p.wtw)} (well-to-wheel, no split)"><div class="h" style="flex:1"></div></div>`
      : `<div class="seg" style="flex:0 0 ${w}%" title="${esc(p.label)}: ${kg(p.wtw)}">
      <div class="t" style="flex:0 0 ${t}%"></div><div class="w" style="flex:1"></div></div>`;
  }).join("");
  const labels = parts.map(p => `<span style="flex:0 0 ${Math.max(p.wtw / total * 100, 0.6)}%">${esc(p.label)}</span>`).join("");

  const unit = u => String(u || "").replace(/s$/, "");
  const rows = r.legs.map(l => {
    const f = l.factor || {}, ff = l.fuel_factor, info = legInfo(req, l);
    let how;
    if (ff) {
      how = `${fmt(ff.wtt_kg_per_unit + ff.ttw_kg_per_unit, 3)} kg CO₂e per ${esc(unit(ff.unit))}` +
        (l.allocation_share < 1 ? `, ${fmt(l.allocation_share * 100, 1)}% of the trip allocated` : "") + `. ${esc(ff.source)}`;
    } else if (l.factor_tonnes && f.tonnes_per_teu) {
      how = `${fmt(((f.ttw_g_per_tkm || 0) + (f.wtt_g_per_tkm || 0)) * f.tonnes_per_teu, 1)} g CO₂e per TEU-km, as published (the cargo is given in TEU). ${esc(f.source)}`;
    } else {
      how = `${fmt((f.ttw_g_per_tkm || 0) + (f.wtt_g_per_tkm || 0), 2)} g CO₂e per tonne-km. ${esc(f.source)}`;
    }
    if (l.factor_note) how += `<br>${esc(l.factor_note)}`;
    const partName = { ferry: "by ferry", electrified: "on electrified track", not_electrified: "on track that isn't electrified", electrification_unknown: "on track without recorded electrification" };
    for (const p of l.parts || []) {
      const pf = p.factor || {};
      how += `<br>Includes ${fmt(p.distance_km, 0)} km ${partName[p.kind] || esc(p.kind)}: ${kg(p.wtw_kg)}, ` +
        `${fmt((pf.ttw_g_per_tkm || 0) + (pf.wtt_g_per_tkm || 0), 2)} g CO₂e per tonne-km. ${esc(pf.source)}`;
    }
    const rp = l.route_parts_km || {};
    const track = (rp.electrified || 0) + (rp.not_electrified || 0) + (rp.electrification_unknown || 0);
    if (track > 0 && !(l.parts || []).length) {
      how += `<br>Track: ${fmt((rp.electrified || 0) / l.distance_km * 100, 0)}% electrified, ` +
        `${fmt((rp.not_electrified || 0) / l.distance_km * 100, 0)}% not, the rest unknown. ` +
        `Give energy per tonne-km and a country to calculate the electrified part on the grid.`;
    }
    const vt = f.vehicle_type || l.vehicle_type || info.req.vehicle_type || "";
    const vname = l.vessel ? `${l.vessel.name} (IMO ${l.vessel.imo}), ${l.vessel.ship_type}` :
      vehicleLabels[info.req.vehicle_type] || vehicleLabels[l.vehicle_type] || "";
    if (l.note) how = `<div class="note">${esc(l.note)}</div>` + how;
    return `<tr>
      <td><strong>${info.name}</strong> ${esc(modeName[l.mode] || "")}${l.added ? `<br><span class="dtype added">added</span>` : ""}</td>
      <td class="num">${fmt(l.distance_km, 0)} km<div class="id">${esc(distName[l.distance_method] || l.distance_method || "")}</div></td>
      <td>${esc(methodName[l.method] || l.method)}<br><span class="dtype ${esc(l.data_type)}">${esc(l.data_type)}</span></td>
      <td class="num">${kg(l.ttw_kg)}</td><td class="num">${kg(l.wtt_kg)}</td><td class="num"><strong>${kg(l.wtw_kg)}</strong></td>
    </tr><tr class="how-row"><td colspan="6"><div class="id">${vname ? `<strong>${esc(vname)}</strong> · ` : ""}${esc(vt)}</div><div class="how">${how}</div></td></tr>`;
  }).join("") + (r.hubs || []).map(h => `<tr>
      <td><strong>Hub</strong> ${esc(h.hub_type)}</td><td></td>
      <td>hub factor<br><span class="dtype ${esc(h.data_type)}">${esc(h.data_type)}</span></td>
      <td class="num">–</td><td class="num">–</td><td class="num"><strong>${kg(h.wtw_kg)}</strong></td></tr>
      <tr class="how-row"><td colspan="6"><div class="how">${h.added ? `Added where the mode changes, for ${fmt(h.containers, 1)} containers. ` : ""}${esc(h.source)}</div></td></tr>`).join("");

  const share = Math.round(r.primary_data_share * 100);
  const added = r.legs.filter(l => l.added).length;
  const warnings = (r.warnings || []).map(w => `<li>${esc(w)}</li>`).join("");
  $("#result").innerHTML = `
    <p class="answer">This shipment emits <strong>${kg(r.wtw_kg)}</strong> CO₂e well-to-wheel.</p>
    ${added ? `<p class="warn">${added === 1 ? "A road leg was added to join up the trip; it is marked <em>added</em> below and included in the total." : `${added} road legs were added to join up the trip; they are marked <em>added</em> below and included in the total.`}</p>` : ""}
    ${warnings ? `<div class="warn">Check these, they may make the result too low:<ul>${warnings}</ul></div>` : ""}
    <p class="answer-sub">${fmt(r.weight_kg / 1000, 2)} t over ${fmt(r.tonne_km, 0)} tonne-km:
      ${kg(r.ttw_kg)} from the vehicles, ${kg(r.wtt_kg)} from producing their fuel or electricity,${(r.hubs || []).length ?
      ` ${kg(r.hubs.reduce((a, h) => a + h.wtw_kg, 0))} at hubs (well-to-wheel, no split),` : ""}
      ${fmt(r.intensity_g_per_tkm, 1)} g per tonne-km. ${share}% from measured data.${r.biogenic_co2_kg > 0 ? `
      Biogenic CO₂ ${kg(r.biogenic_co2_kg)}, reported separately and not included (GLEC Framework v3.3).` : ""}</p>
    <div class="ribbon grow" role="img" aria-label="Share of emissions by leg">${segs}</div>
    <div class="ribbon-labels" aria-hidden="true">${labels}</div>
    <div class="legend"><span><i style="background:var(--ttw)"></i>Vehicle (tank-to-wheel)</span>
      <span><i style="background:var(--wtt)"></i>Fuel and electricity supply (well-to-tank)</span>${(r.hubs || []).length ?
      `<span><i style="background:var(--hub)"></i>Hubs (well-to-wheel total; GLEC gives no split)</span>` : ""}</div>
    <div id="map" class="map" hidden></div>
    <div id="map-legend" class="legend map-legend" hidden></div>
    <h3 style="font-size:1rem;margin-bottom:8px">How each number was made</h3>
    <div class="scroll"><table>
      <thead><tr><th>Element</th><th class="num">Distance</th><th>Method</th>
        <th class="num">Vehicle</th><th class="num">Supply</th><th class="num">Total</th></tr></thead>
      <tbody>${rows}</tbody></table></div>
    ${ghgHTML(r.ghg_protocol)}
    ${airHTML(r.air_pollutants)}
    ${basisHTML(r)}
    ${sheetHTML(r.explanation)}
    <details class="json"><summary>Show request and response JSON</summary>
      <pre>${esc(JSON.stringify(req, null, 2))}</pre><pre>${esc(JSON.stringify(r, (k, v) =>
        k === "path" && Array.isArray(v) ? `[${v.length} points]` : k === "explanation" ? "(see above)" : v, 2))}</pre></details>`;
  if (r.explanation) {
    $("#sheet-md").addEventListener("click", () => download(sheetMarkdown(r.explanation, r), "text/markdown",
      `calculation-${(r.shipment_id || "shipment").replace(/[^\w.-]+/g, "_")}.md`));
    $("#sheet-print").addEventListener("click", () => { $("#sheet").open = true; window.print(); });
  }
  drawMap(r);
}

// ---- GHG Protocol scopes ----
function ghgHTML(g, cat) {
  if (!g) return "";
  const s3 = cat === 4 ? "Scope 3, category 4 (transport it pays for)" : cat === 9 ? "Scope 3, category 9 (sold products, transport it doesn't pay for)"
    : "Scope 3: category 4 if it pays for the transport, 9 for sold products moved by transport it doesn't pay for";
  return `<h3 class="sub">GHG Protocol scopes</h3>
    <div class="scroll"><table class="report-table"><tbody>
      <tr><td><strong>Company buying the transport</strong>: ${s3}</td><td class="num"><strong>${kg(g.scope3_shipper_kg)}</strong></td></tr>
      <tr><td><strong>Operator of the vehicles</strong>: scope 1, fuel burnt in the vehicles</td><td class="num">${kg(g.operator_scope1_kg)}</td></tr>
      <tr><td>Scope 2, electricity the vehicles use (location-based for grid factors, market-based for a supplier's own)</td><td class="num">${kg(g.operator_scope2_kg)}</td></tr>
      <tr><td>Scope 3, category 3, producing and delivering the fuel</td><td class="num">${kg(g.operator_scope3_cat3_kg)}</td></tr>
      ${g.hubs_kg ? `<tr><td>Hub operations (not split by scope)</td><td class="num">${kg(g.hubs_kg)}</td></tr>` : ""}
    </tbody></table></div>
    <p class="id">GHG Protocol Corporate Value Chain (Scope 3) Standard and technical guidance, chapters 3, 4 and 9. Electricity includes the upstream share its factor contains.</p>`;
}

// ---- Air pollutants (GLEC Framework v3.3 Module 6) ----
const polKg = v => v < 1 ? fmt(v * 1000, 1) + " g" : fmt(v, 2) + " kg";
function airHTML(a) {
  if (!a) return "";
  const partial = new Set(a.partial || []);
  const rows = [["nox_kg", "Nitrogen oxides (NOx)"], ["so2_kg", "Sulphur dioxide (SO₂)"], ["pm10_kg", "Particulate matter (PM10)"],
    ["pm2_5_kg", "Fine particulate matter (PM2.5)"], ["bc_kg", "Black carbon"], ["co_kg", "Carbon monoxide (CO)"]].map(([k, name]) => {
    const v = a[k] == null ? "No factor" : partial.has(k) ? polKg(a[k]) + " (some legs not counted)" : polKg(a[k]);
    return `<tr><td>${name}</td><td class="num">${v}</td></tr>`;
  }).join("");
  const nk = (a.not_known || []).map(x => `<li>${esc(x)}</li>`).join("");
  return `<h3 class="sub">Air pollutants (exhaust)</h3>
    <div class="scroll"><table class="report-table"><tbody>${rows}</tbody></table></div>
    <p class="id">GLEC Framework v3.3 Module 6, Tier 1: fuel burnt in the vehicle × an emission factor per kg of fuel. Exhaust only: electric vehicles count as 0, and fuel production, tyres and brakes aren't included.</p>
    ${nk ? `<p class="id">Not counted:</p><ul class="notes">${nk}</ul>` : ""}`;
}

// ---- Calculation sheet: every step with its numbers and its GLEC / ISO 14083 basis ----
function sheetHTML(sh) {
  if (!sh) return "";
  let group = "";
  const steps = sh.steps.map(st => {
    const head = st.group !== group ? `<h4>${esc(st.group)}</h4>` : "";
    group = st.group;
    return `${head}<div class="step"><strong>${esc(st.title)}</strong>
      ${st.text ? `<p>${esc(st.text)}</p>` : ""}${st.formula ? `<pre class="formula">${esc(st.formula)}</pre>` : ""}
      ${(st.basis || []).length ? `<p class="basis">${st.basis.map(esc).join("<br>")}</p>` : ""}</div>`;
  }).join("");
  return `<details class="sheet" id="sheet"><summary>Check the calculation step by step (GLEC Framework v3.3, ISO 14083)</summary>
    <p class="answer-sub">${esc(sh.summary)} Each step shows the numbers used and where the method comes from, so it can be redone by hand.</p>
    <div class="actions"><button type="button" class="btn" id="sheet-md">Download as Markdown</button>
      <button type="button" class="btn" id="sheet-print">Print or save as PDF</button></div>
    ${steps}
    <p class="basis">${esc(sh.note)}</p>
    <p class="basis">References: ${sh.references.map(esc).join("; ")}.</p></details>`;
}
// basisText says what a result was calculated by and that Sootcase isn't
// certified under Regulation (EU) 2026/1030 (the API's own words).
function basisText(r) {
  if (!r || !r.basis) return "";
  return `Basis: ${r.basis.standard}, ${r.basis.framework}, Sootcase ${r.basis.sootcase}. ${r.certification}.`;
}
function basisHTML(r) {
  const t = basisText(r);
  return t ? `<p class="basis">${esc(t)}</p>` : "";
}

function sheetMarkdown(sh, r) {
  const out = [`# Calculation: ${sh.shipment_id || "shipment"}`, "", sh.summary, ""];
  let group = "";
  for (const st of sh.steps) {
    if (st.group !== group) { out.push(`## ${st.group}`, ""); group = st.group; }
    out.push(`### ${st.title}`, "");
    if (st.text) out.push(st.text, "");
    if (st.formula) out.push("```", st.formula, "```", "");
    for (const b of st.basis || []) out.push(`- ${b}`);
    if ((st.basis || []).length) out.push("");
  }
  out.push("---", "", sh.note, "", "References:", "", ...sh.references.map(r => `- ${r}`), "",
    "Calculated with Sootcase (https://sootcase.org).", "", ...(basisText(r) ? [basisText(r), ""] : []));
  return out.join("\n");
}

// ---- Route map (Leaflet, bundled; tiles from OpenStreetMap) ----
const modeColor = { road: "#1F5E8C", rail: "#8E5BB5", sea: "#1C9C8C", inland_waterway: "#3BA3D0", air: "#E07A1F" };
let leaflet = null, map = null, mapLayer = null;
function loadLeaflet() {
  if (leaflet) return leaflet;
  leaflet = new Promise((resolve, reject) => {
    const css = document.createElement("link");
    css.rel = "stylesheet"; css.href = "static/leaflet.css";
    document.head.appendChild(css);
    const js = document.createElement("script");
    js.src = "static/leaflet.js"; js.onload = () => resolve(window.L); js.onerror = reject;
    document.head.appendChild(js);
  });
  return leaflet;
}
// unwrap keeps a line continuous across the antimeridian.
function unwrap(path) {
  const out = [];
  let prev = null;
  for (const [lon, lat] of path) {
    let x = lon;
    if (prev !== null) { while (x - prev > 180) x -= 360; while (x - prev < -180) x += 360; }
    out.push([lat, x]); prev = x;
  }
  return out;
}
async function drawMap(r) {
  const legs = (r.legs || []).filter(l => Array.isArray(l.path) && l.path.length >= 2);
  const box = $("#map"), legend = $("#map-legend");
  if (!legs.length) return;
  let L;
  try { L = await loadLeaflet(); } catch { return; } // no map, the numbers still stand
  box.hidden = false;
  if (map) { map.remove(); map = null; }
  map = L.map(box, { scrollWheelZoom: false, worldCopyJump: true });
  map.attributionControl.setPrefix('<a href="https://leafletjs.com">Leaflet</a>');
  L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
    maxZoom: 18, referrerPolicy: "strict-origin-when-cross-origin",
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
  }).addTo(map);
  mapLayer = L.featureGroup().addTo(map);
  const used = new Set();
  let straight = false;
  legs.forEach(l => {
    const pts = unwrap(l.path), color = modeColor[l.mode] || "#5A6878", line = l.path.length === 2;
    straight ||= line; used.add(l.mode);
    const name = l.added ? "Added road leg" : `Leg ${String(l.leg_id).replace(/^leg-/, "")}, ${modeName[l.mode] || l.mode}`;
    L.polyline(pts, { color, weight: l.added ? 3 : 4, opacity: l.added ? .7 : .9, dashArray: line ? "8 8" : null })
      .bindTooltip(`${name}: ${fmt(l.distance_km, 0)} km`).addTo(mapLayer);
    for (const p of [pts[0], pts[pts.length - 1]])
      L.circleMarker(p, { radius: 5, color: "#1D2A38", weight: 2, fillColor: "#fff", fillOpacity: 1 }).addTo(mapLayer);
  });
  map.fitBounds(mapLayer.getBounds(), { padding: [24, 24] });
  legend.hidden = false;
  legend.innerHTML = [...used].map(m => `<span><i style="background:${modeColor[m] || "#5A6878"}"></i>${esc(modeName[m] || m)}</span>`).join("") +
    (straight ? `<span>Dashed: straight line (distance given or estimated, not routed)</span>` : "");
}

// Examples: realistic shipments, one for each kind of transport chain.
const P = {
  suzhou: ["Suzhou, CN", 31.2989, 120.5853], yangshan: ["Shanghai port (Yangshan), CN", 30.6264, 122.065],
  hamPort: ["Hamburg port, DE", 53.532, 9.931], riem: ["Munich-Riem rail terminal, DE", 48.1366, 11.6942],
  munich: ["Munich, DE", 48.1374, 11.5755], rtm: ["Rotterdam Maasvlakte, NL", 51.95, 4.05],
  duisburg: ["Duisburg port, DE", 51.4513, 6.7347], dus: ["Düsseldorf, DE", 51.2277, 6.7735],
  frankfurt: ["Frankfurt, DE", 50.1109, 8.6821], fra: ["Frankfurt airport (FRA), DE", 50.0379, 8.5622],
  ord: ["Chicago O'Hare (ORD), US", 41.9742, -87.9073], chicago: ["Chicago, US", 41.8781, -87.6298],
  turin: ["Turin, IT", 45.0703, 7.6869], zaragoza: ["Zaragoza, ES", 41.6488, -0.8891],
  milan: ["Milan, IT", 45.4642, 9.19], genoa: ["Genoa port, IT", 44.4056, 8.91],
  bcnPort: ["Barcelona port, ES", 41.35, 2.16], cph: ["Copenhagen, DK", 55.6761, 12.5683],
  aarhus: ["Aarhus, DK", 56.1629, 10.2039],
};
const between = (a, b) => ({ from_q: P[a][0], from_lat: P[a][1], from_lon: P[a][2], to_q: P[b][0], to_lat: P[b][1], to_lon: P[b][2] });
const examples = [
  { name: "Suzhou → Munich: truck, container ship, train", id: "SZH-MUC-0412", weight: 14000, legs: [
    { mode: "road", vehicle_type: "hgv_artic_33t", ...between("suzhou", "yangshan"), load_tonnes: 14 },
    { mode: "sea", vehicle_type: "container_ship", ...between("yangshan", "hamPort") },
    { mode: "rail", vehicle_type: "freight_train", ...between("hamPort", "riem") },
    { mode: "road", vehicle_type: "hgv_rigid", ...between("riem", "munich") }] },
  { name: "Rotterdam → Düsseldorf: barge and truck", id: "RTM-DUS-2207", weight: 20000, legs: [
    { mode: "inland_waterway", vehicle_type: "container_barge", ...between("rtm", "duisburg") },
    { mode: "road", vehicle_type: "hgv_artic_33t", ...between("duisburg", "dus"), load_tonnes: 20, empty_trip_factor: 0.25 }] },
  { name: "Frankfurt → Chicago: van and air freight", id: "FRA-CHI-0093", weight: 1200, legs: [
    { mode: "road", vehicle_type: "van", ...between("frankfurt", "fra") },
    { mode: "air", vehicle_type: "air_freight", ...between("fra", "ord") },
    { mode: "road", vehicle_type: "van", ...between("ord", "chicago") }] },
  { name: "Milan → Barcelona: truck and RoRo ship", id: "MIL-BCN-1150", weight: 16000, legs: [
    { mode: "road", vehicle_type: "hgv_artic_33t", ...between("milan", "genoa"), load_tonnes: 16 },
    { mode: "sea", vehicle_type: "roro", ...between("genoa", "bcnPort") }] },
  { name: "Turin → Zaragoza: full truck, 30% empty running", id: "TRN-ZAZ-0640", weight: 16000, legs: [
    { mode: "road", vehicle_type: "hgv_artic_33t", ...between("turin", "zaragoza"), load_tonnes: 16, empty_trip_factor: 0.3 }] },
  { name: "Copenhagen → Aarhus: truck with measured fuel", id: "CPH-AAR-3318", weight: 12000, legs: [
    { mode: "road", vehicle_type: "hgv", ...between("cph", "aarhus"), fuel: "diesel", fuel_amount: 95 }] },
];

function loadExample(i = 0) {
  const ex = examples[i];
  legsEl.innerHTML = "";
  $("#sid").value = ex.id;
  $('input[name="cargo"][value="weight"]').checked = true; toggleCargo();
  $("#weight").value = ex.weight;
  $("#cargotype").value = ex.cargo || "";
  ex.legs.forEach(l => addLeg(l));
}

function toggleCargo() {
  const teu = $('input[name="cargo"]:checked').value === "teu";
  $("#by-teu").hidden = !teu; $("#by-weight").hidden = teu;
}

async function loadFactors() {
  try {
    const d = await (await fetch("v1/factors")).json();
    $("#dataset").textContent = `Factors: ${d.name}.`;
    const lists = {};
    for (const a of d.vehicle_aliases || []) { (lists[a.mode] ||= []).push(a.alias); vehicleNames[a.alias] = a.vehicle_type;
      if (a.load_model) aliasLoadModels[a.alias] = a.load_model; }
    for (const c of d.cargo_types || []) {
      if (c.name === "average") continue;
      const o = document.createElement("option"); o.value = c.name; o.textContent = c.label || c.name; $("#cargotype").append(o);
    }
    loadModels = (d.load_models || []).filter(m => m.mode === "road");
    for (const f of d.legs || []) (lists[f.mode] ||= []).push(f.vehicle_type);
    vehicleLists = lists;
    fuelChoices = fuelIndex(d);
    regionLabels = Object.fromEntries((d.regions || []).map(r => [r.name, r.label || r.name]));
    countries = (d.grids || []).map(g => ({ code: g.country, name: (g.source || "").includes(": ") ? g.source.split(": ").pop() : g.country }))
      .sort((a, b) => a.name.localeCompare(b.name));
    document.querySelectorAll('[name="mode"]').forEach(m => m.dispatchEvent(new Event("change")));
    document.querySelectorAll(".leg").forEach(leg => { payloadHint(leg); fillFuel(leg); fillCountry(leg.querySelector('[name="country"]')); });
    scenarioLists(d);
  } catch { /* the lists stay empty: the form still takes what the examples set */ }
}

// scenarioLists fills the scenario form's lists: the grid country and the
// road vehicle types a change can be limited to (for fuller trucks, those
// the dataset has a load model for).
function scenarioLists(d = {}) {
  fillCountry($("#s-el-country"));
  const road = vehicleLists.road || [];
  const options = (aliases, types) => (aliases.length ? `<optgroup label="Common">` +
    aliases.map(v => `<option value="${esc(v)}">${esc(vehicleLabel(v))}</option>`).join("") + `</optgroup>` : "") + typeOptions(types);
  const types = road.filter(v => !(v in vehicleNames));
  const all = options(road.filter(v => v in vehicleNames), types);
  pickMany($("#s-el-vt"), all, "Add a vehicle type…");
  pickMany($("#s-fuel-vt"), all, "Add a vehicle type…");
  const modelled = new Set((d.vehicle_aliases || []).filter(a => a.mode === "road" && a.load_model).map(a => a.alias));
  pickMany($("#s-load-vt"), options(road.filter(v => modelled.has(v)),
    types.filter(v => loadModels.some(m => v === m.vehicle_type || v.startsWith(m.vehicle_type + "/")))), "Add a vehicle type…");
}

// ---- Report ----
const exampleCSV = `shipment_id,weight_kg,leg_id,mode,vehicle_type,from_lat,from_lon,to_lat,to_lon,load_tonnes,empty_trip_factor,fuel,fuel_amount
SZH-MUC-0412,14000,L1,road,hgv_artic_33t,31.2989,120.5853,30.6264,122.065,14,,,
SZH-MUC-0412,,L2,sea,container_ship,30.6264,122.065,53.532,9.931,,,,
SZH-MUC-0412,,L3,rail,freight_train,53.532,9.931,48.1366,11.6942,,,,
SZH-MUC-0412,,L4,road,hgv_rigid,48.1366,11.6942,48.1374,11.5755,,,,
RTM-DUS-2207,20000,L1,inland_waterway,container_barge,51.95,4.05,51.4513,6.7347,,,,
RTM-DUS-2207,,L2,road,hgv_artic_33t,51.4513,6.7347,51.2277,6.7735,20,0.25,,
FRA-CHI-0093,1200,L1,road,van,50.1109,8.6821,50.0379,8.5622,,,,
FRA-CHI-0093,,L2,air,air_freight,50.0379,8.5622,41.9742,-87.9073,,,,
FRA-CHI-0093,,L3,road,van,41.9742,-87.9073,41.8781,-87.6298,,,,
MIL-BCN-1150,16000,L1,road,hgv_artic_33t,45.4642,9.19,44.4056,8.91,16,,,
MIL-BCN-1150,,L2,sea,roro,44.4056,8.91,41.35,2.16,,,,
TRN-ZAZ-0640,16000,L1,road,hgv_artic_33t,45.0703,7.6869,41.6488,-0.8891,16,0.3,,
CPH-AAR-3318,12000,L1,road,hgv,55.6761,12.5683,56.1629,10.2039,,,diesel,95
HAM-GDN-0571,10000,L1,sea,container_ship,53.532,9.931,54.4,18.67,,,,
HAM-POZ-0208,24000,L1,rail,freight_train,53.532,9.931,52.4064,16.9252,,,,
GOT-NYC-0815,9000,L1,sea,container_ship,57.6889,11.8606,40.6681,-74.0451,,,,
GOT-NYC-0815,,L2,road,hgv_artic_33t,40.6681,-74.0451,40.7357,-74.1724,9,,,
CPH-LHR-0042,300,L1,air,air_freight,55.618,12.656,51.47,-0.4543,,,,
`;

function reportQuery(format) {
  const q = new URLSearchParams();
  const org = $("#rorg").value.trim();
  if (org) q.set("organisation", org);
  if ($("#rfrom").value) q.set("period_from", $("#rfrom").value);
  if ($("#rto").value) q.set("period_to", $("#rto").value);
  if ($("#riso").checked) q.set("declare_iso", "true");
  if ($("#rcat").value) q.set("scope3_category", $("#rcat").value);
  if (!$("#rroadlegs").checked) q.set("add_road_legs", "false");
  if (!$("#rterminals").checked) q.set("add_terminals", "false");
  if (format) q.set("format", format);
  else { q.set("results", "true"); q.set("markdown", "true"); } // all downloads from one calculation
  return q.toString();
}

async function postReport(body, format) {
  return fetch("v1/report?" + reportQuery(format), { method: "POST", headers: { "Content-Type": "text/csv" }, body });
}

let reportBusy = false;
let lastReportBody = null; // the shipments of the report shown, for the iLEAP download

async function makeReport(e, body) {
  e && e.preventDefault();
  if (reportBusy) return; // one report at a time
  $("#rerror").textContent = "";
  if (!body) {
    const file = $("#rfile").files[0];
    if (!file) { $("#rerror").textContent = "Choose a CSV file first."; return; }
    body = file;
  }
  // Show that it's working: large files take a while.
  reportBusy = true;
  const buttons = [$("#rsubmit"), $("#rexample")], working = $("#rworking"), started = Date.now();
  buttons.forEach(b => b.disabled = true);
  $("#rsubmit").textContent = "Making report…";
  $("#rform").setAttribute("aria-busy", "true");
  const tick = () => {
    const s = Math.round((Date.now() - started) / 1000);
    working.textContent = `Calculating the shipments${s >= 2 ? `, ${s} s` : ""}. Large files take up to a minute.`;
  };
  tick(); working.hidden = false;
  const timer = setInterval(tick, 1000);
  let res, r;
  try {
    res = await postReport(body);
    r = await res.json();
  } catch {
    $("#rerror").textContent = "Couldn't reach the Sootcase server, or it took too long. Try again.";
    noResult($("#report")); lastReportBody = null;
    return;
  } finally {
    clearInterval(timer);
    working.hidden = true;
    buttons.forEach(b => b.disabled = false);
    $("#rsubmit").textContent = "Make report";
    $("#rform").removeAttribute("aria-busy");
    reportBusy = false;
  }
  if (!res.ok) { $("#rerror").textContent = r.error || `Request failed (HTTP ${res.status}).`; noResult($("#report")); lastReportBody = null; return; }
  lastReportBody = body;
  renderReport(r);
}

// The same shipments in the iLEAP data model (ShipmentFootprints, TOCs, HOCs),
// with what iLEAP requires that the data lacks listed, not guessed.
async function downloadILEAP() {
  const btn = $("#dl-ileap"), msg = $("#ileap-msg");
  if (!lastReportBody || btn.disabled) return;
  const q = new URLSearchParams();
  const org = $("#rorg").value.trim();
  if (org) q.set("company", org);
  if ($("#rfrom").value) q.set("period_from", $("#rfrom").value);
  if ($("#rto").value) q.set("period_to", $("#rto").value);
  if (!$("#rroadlegs").checked) q.set("add_road_legs", "false");
  if (!$("#rterminals").checked) q.set("add_terminals", "false");
  btn.disabled = true; msg.textContent = "Making the iLEAP file…";
  let res, r;
  try {
    res = await fetch("v1/ileap?" + q, { method: "POST", headers: { "Content-Type": "text/csv" }, body: lastReportBody });
    r = await res.json();
  } catch {
    msg.textContent = "Couldn't reach the Sootcase server, or it took too long. Try again.";
    return;
  } finally { btn.disabled = false; }
  if (!res.ok) { msg.textContent = r.error || `Request failed (HTTP ${res.status}).`; return; }
  download(JSON.stringify(r, null, 2), "application/json", "ileap.json");
  const gaps = (r.gaps || []).length;
  msg.textContent = r.conformant ? "Downloaded: complete, every value iLEAP requires is in it."
    : (gaps === 1 ? "Downloaded. 1 value iLEAP requires isn't in the data: listed under “gaps” in the file, not guessed" : `Downloaded. ${gaps} values iLEAP requires aren't in the data: listed under “gaps” in the file, not guessed`)
      + (!org || !$("#rfrom").value || !$("#rto").value ? " (fill in organisation and period to add those)." : ".");
}

const pct = v => fmt(v * 100, 1) + "%";
const legs = n => n === 1 ? "1 leg" : `${n} legs`;
const distLabel = m => Object.entries(m || {}).sort((a, b) => b[1] - a[1])
  .map(([k, v]) => (Object.keys(m).length > 1 ? `${{ sfd: "SFD", gcd: "GCD", actual: "Actual" }[k] || "Unspecified"} ${pct(v)}`
    : ({ sfd: "SFD", gcd: "GCD", actual: "Actual" }[k] || "Unspecified"))).join(", ");

function renderReport(r) {
  const t = r.total, c = r.coverage, d = r.data_quality;
  const modes = (r.modes || []).map(m => `<tr><td>${esc(modeName[m.mode] || m.mode)}</td>
    <td class="num">${fmt(m.tonne_km, 0)}</td><td>${esc(distLabel(m.distance_types))}</td>
    <td class="num">${kg(m.ttw_kg)}</td><td class="num">${kg(m.wtt_kg)}</td><td class="num"><strong>${kg(m.wtw_kg)}</strong></td>
    <td class="num">${fmt(m.intensity_g_per_tkm, 1)}</td></tr>`).join("");
  const hubs = (r.hubs || []).map(h => `<tr><td>${esc(h.hub_type)}</td><td class="num">${h.stops}</td>
    <td class="num">${fmt(h.tonnes, 1)}</td><td class="num"><strong>${kg(h.wtw_kg)}</strong></td><td class="num">${fmt(h.intensity_g_per_t, 0)}</td></tr>`).join("");
  const energy = (r.energy_carriers || []).map(e => `<tr><td>${e.carrier === "unspecified" ? "Not stated (an intensity or load model, default or own)" : esc(e.carrier)}</td>
    <td class="num">${kg(e.wtw_kg)}</td><td class="num">${pct(e.share)}</td></tr>`).join("");
  const sources = (d.default_sources || []).map(s => `<li>${esc(s.source)}: ${kg(s.wtw_kg)} (${pct(s.share)})</li>`).join("");
  const models = (d.models || []).map(m => `<li>${esc(m.model)}. ${legs(m.legs)}, ${kg(m.wtw_kg)}.<br>
    <span class="id">${Object.entries(m.parameters).map(([k, v]) => `${esc(k.replaceAll("_", " "))}: ${esc(v)}`).join("; ")}</span></li>`).join("");
  const dafs = (r.distance_adjustments || []).map(a => `<li>${esc(a.source)}: ${legs(a.legs)}, factor ${fmt(a.min, 3)}${a.max !== a.min ? "–" + fmt(a.max, 3) : ""}</li>`).join("");
  const notes = (r.notes || []).map(n => `<li>${esc(n)}</li>`).join("");
  const period = r.period.from || r.period.to ? `${esc(r.period.from || "…")} to ${esc(r.period.to || "…")}` : "period not stated";

  $("#report").innerHTML = `
    <p class="answer">${c.calculated} shipments emit <strong>${kg(t.wtw_kg)}</strong> CO₂e well-to-wheel.</p>
    <p class="answer-sub">${r.organisation ? esc(r.organisation) + ", " : ""}${period}. ${fmt(t.tonne_km, 0)} tonne-km,
      ${fmt(t.intensity_g_per_tkm, 1)} g per tonne-km. Transport: ${kg(t.ttw_kg)} from the vehicles and ${kg(t.wtt_kg)} from
      producing their energy${t.hub_wtw_kg ? `; hubs ${kg(t.hub_wtw_kg)}` : ""}.
      ${c.failed ? `<strong>${c.failed} of ${c.shipments} shipments excluded</strong> (see below).` : ""}
      ${c.retryable_failed ? `<strong>${c.retryable_failed} of them failed for a temporary reason, not the data: make the report again.</strong>` : ""}</p>
    <div class="actions"><button type="button" class="btn" id="dl-md">Report as Markdown</button>
      <button type="button" class="btn" id="dl-json">Report as JSON</button>
      <button type="button" class="btn" id="dl-ileap">iLEAP (JSON)</button></div>
    <p class="id" id="ileap-msg" role="status">iLEAP: the same shipments in the <a href="https://specs.ileap.global/" rel="noopener">iLEAP</a> v1.1.0 format, for sharing with partners. Uses the organisation and period above.</p>
    ${(r.results || []).length ? `<p class="id">Each shipment's full calculation, as for a single shipment above:</p>
    <div class="actions"><button type="button" class="btn" id="dl-rcsv">Shipments as CSV (a row per leg)</button>
      <button type="button" class="btn" id="dl-rjson">Shipments as JSON</button></div>` : ""}
    <h3 class="sub">By mode of transport</h3>
    <div class="scroll"><table class="report-table"><thead><tr><th>Mode</th><th class="num">Tonne-km</th><th>Distance type</th>
      <th class="num">Vehicle</th><th class="num">Supply</th><th class="num">Total</th><th class="num">g/tkm</th></tr></thead>
      <tbody>${modes}</tbody></table></div>
    ${hubs ? `<h3 class="sub">By hub operation</h3><div class="scroll"><table class="report-table"><thead><tr><th>Hub type</th>
      <th class="num">Stops</th><th class="num">Tonnes</th><th class="num">Total</th><th class="num">g/t</th></tr></thead><tbody>${hubs}</tbody></table></div>` : ""}
    <h3 class="sub">By energy carrier</h3>
    <div class="scroll"><table class="report-table long-names"><thead><tr><th>Energy carrier</th><th class="num">Total</th><th class="num">Share</th></tr></thead>
      <tbody>${energy}</tbody></table></div>
    <h3 class="sub">Data quality</h3>
    <div class="quality" role="img" aria-label="Primary ${pct(d.primary_share)}, modelled ${pct(d.modelled_share)}, default ${pct(d.default_share)}">
      <span class="q-primary" style="flex:0 0 ${d.primary_share * 100}%"></span><span class="q-modelled" style="flex:0 0 ${d.modelled_share * 100}%"></span><span class="q-default" style="flex:1"></span></div>
    <div class="legend"><span><i class="q-primary"></i>Primary ${pct(d.primary_share)}</span><span><i class="q-modelled"></i>Modelled ${pct(d.modelled_share)}</span>
      <span><i class="q-default"></i>Default ${pct(d.default_share)}</span></div>
    ${sources ? `<p class="id">Default values from:</p><ul class="notes">${sources}</ul>` : ""}
    ${models ? `<p class="id">Models:</p><ul class="notes">${models}</ul>` : ""}
    ${dafs ? `<h3 class="sub">Distance adjustment factors</h3><ul class="notes">${dafs}</ul>` : ""}
    ${ghgHTML(r.ghg_protocol, r.ghg_protocol && r.ghg_protocol.scope3_category)}
    ${airHTML(r.air_pollutants)}
    ${(c.warnings || []).length ? `<h3 class="sub">Warnings</h3>
      <div class="scroll"><table class="report-table long-names"><thead><tr><th>Warning</th><th class="num">Shipments</th></tr></thead>
      <tbody>${c.warnings.map(x => `<tr><td>${esc(x.reason)}</td><td class="num">${x.shipments}</td></tr>`).join("")}</tbody></table></div>` : ""}
    ${c.failed ? `<h3 class="sub">Shipments not calculated</h3>
      <div class="scroll"><table class="report-table long-names"><thead><tr><th>Reason</th><th class="num">Shipments</th></tr></thead>
      <tbody>${(c.failure_reasons || []).map(x => `<tr><td>${esc(x.reason)}${x.retryable ? `<br><span class="dtype added">temporary: make the report again</span>` : ""}</td><td class="num">${x.shipments}</td></tr>`).join("")}</tbody></table></div>
      <details class="json"><summary>First ${(c.failures || []).length} by shipment</summary>
      <div class="scroll"><table class="report-table long-names"><tbody>${(c.failures || []).map(x =>
        `<tr><td>${esc(x.shipment_id)}</td><td>${esc(x.error)}</td></tr>`).join("")}</tbody></table></div></details>` : ""}
    ${notes ? `<h3 class="sub">Notes, omissions and deviations</h3><ul class="notes">${notes}</ul>` : ""}
    <p class="statement">${esc(r.statement)}</p>
    ${basisHTML(r)}`;
  const { results, markdown, ...rep } = r;
  $("#dl-json").addEventListener("click", () => download(JSON.stringify(rep, null, 2), "application/json", "emissions-report.json"));
  $("#dl-md").addEventListener("click", () => download(markdown || "", "text/markdown", "emissions-report.md"));
  $("#dl-ileap").addEventListener("click", downloadILEAP);
  if ((results || []).length) {
    $("#dl-rcsv").addEventListener("click", () => download("\ufeff" + resultsCSV(results), "text/csv", "emissions-by-shipment.csv"));
    $("#dl-rjson").addEventListener("click", () => download(JSON.stringify(results, null, 2), "application/json", "emissions-by-shipment.json"));
  }
}

// resultsCSV writes each shipment's legs and hubs, a row each, with how every number was made.
function resultsCSV(results) {
  const cols = ["shipment_id", "weight_kg", "shipment_wtw_kg", "row", "leg_id", "added", "mode", "vehicle_type", "factor",
    "from", "from_lat", "from_lon", "to", "to_lat", "to_lon", "distance_km", "distance_method", "distance_type", "daf",
    "tonne_km", "method", "data_type", "ttw_kg", "wtt_kg", "wtw_kg", "biogenic_co2_kg", "intensity_g_per_tkm", "factor_source", "parts",
    "note", "factor_note", "warnings", "error", "retryable", "basis", "certification"];
  const cell = v => {
    if (v === undefined || v === null) return "";
    if (typeof v === "number") return Number.isFinite(v) ? String(Math.round(v * 1e4) / 1e4) : "";
    let t = String(v);
    if (/^[=+\-@\t\r]/.test(t)) t = "'" + t; // not a formula in a spreadsheet
    return /[",\n\r]/.test(t) ? `"${t.replaceAll('"', '""')}"` : t;
  };
  const lines = [cols.join(",")];
  const row = o => lines.push(cols.map(c => cell(o[c])).join(","));
  for (const it of results) {
    const res = it.result;
    if (!res) { row({ shipment_id: it.shipment_id, error: it.error, retryable: it.retryable ? "yes" : "no" }); continue; }
    const base = { shipment_id: it.shipment_id, weight_kg: res.weight_kg, shipment_wtw_kg: res.wtw_kg,
      warnings: (res.warnings || []).join(" | "),
      basis: res.basis && `${res.basis.standard}, ${res.basis.framework}, Sootcase ${res.basis.sootcase}`, certification: res.certification };
    for (const l of res.legs || []) {
      const f = l.factor || l.fuel_factor || {};
      row({ ...base, row: "leg", leg_id: l.leg_id, added: l.added, mode: l.mode, vehicle_type: l.vehicle_type, factor: f.vehicle_type || f.fuel,
        from: l.from && (l.from.name || l.from.code), from_lat: l.from && l.from.lat, from_lon: l.from && l.from.lon,
        to: l.to && (l.to.name || l.to.code), to_lat: l.to && l.to.lat, to_lon: l.to && l.to.lon,
        distance_km: l.distance_km, distance_method: l.distance_method, distance_type: l.distance_type, daf: l.daf,
        tonne_km: l.tonne_km, method: l.method, data_type: l.data_type, ttw_kg: l.ttw_kg, wtt_kg: l.wtt_kg, wtw_kg: l.wtw_kg, biogenic_co2_kg: l.biogenic_co2_kg,
        intensity_g_per_tkm: l.intensity_g_per_tkm, factor_source: f.source,
        parts: (l.parts || []).map(p => `${p.kind} ${Math.round(p.distance_km * 10) / 10} km ${Math.round(p.wtw_kg * 100) / 100} kg`).join("; "),
        note: l.note, factor_note: l.factor_note });
    }
    for (const h of res.hubs || [])
      row({ ...base, row: "hub", leg_id: h.hub_id, vehicle_type: h.hub_type, wtw_kg: h.wtw_kg, data_type: h.data_type, factor_source: h.source });
  }
  return lines.join("\r\n") + "\r\n";
}

function download(text, type, name) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([text], { type }));
  a.download = name;
  document.body.appendChild(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

$("#rform").addEventListener("submit", makeReport);
$("#rexample").addEventListener("click", () => {
  if (!$("#rorg").value) $("#rorg").value = "Example Logistics";
  makeReport(null, exampleCSV);
});

// ---- Scenarios ----
// An empty share is left out, so the server's default share applies.
const shareOf = id => $(id).value.trim() === "" ? undefined : Math.min(100, Math.max(0, Number($(id).value) || 0)) / 100;

function scenarioPlan() {
  const changes = [];
  // An empty number field is left out, so the server's default applies (not 0).
  const numOf = id => $(id).value.trim() === "" ? undefined : Number($(id).value);
  if ($("#s-rail").checked) changes.push({ type: "road_to_rail", min_road_km: numOf("#s-rail-km"),
    share: shareOf("#s-rail-share"), min_rail_km: numOf("#s-rail-min") });
  if ($("#s-el").checked) {
    const c = { type: "electrify", kwh_per_tkm: Number($("#s-el-kwh").value), country: $("#s-el-country").value,
      share: shareOf("#s-el-share"), source: $("#s-el-src").value.trim() };
    const vt = $("#s-el-vt").picked; if (vt.length) c.vehicle_types = vt;
    changes.push(c);
  }
  if ($("#s-fuel").checked) {
    const c = { type: "fuel_switch", fuel: $("#s-fuel-name").value, share: shareOf("#s-fuel-share"),
      energy_ratio: numOf("#s-fuel-ratio") };
    const src = $("#s-fuel-src").value.trim(); if (src) c.source = src;
    const vt = $("#s-fuel-vt").picked; if (vt.length) c.vehicle_types = vt;
    changes.push(c);
  }
  if ($("#s-load").checked) {
    const c = { type: "load", load_tonnes: Number($("#s-load-t").value) };
    if ($("#s-load-etf").value !== "") c.empty_trip_factor = Number($("#s-load-etf").value);
    const vt = $("#s-load-vt").picked; if (vt.length) c.vehicle_types = vt;
    changes.push(c);
  }
  return { name: "web", changes };
}

let scenarioBusy = false, lastScenario = null;

async function compare(e, body) {
  e && e.preventDefault();
  if (scenarioBusy) return;
  $("#serror").textContent = "";
  const plan = scenarioPlan();
  if (!plan.changes.length) { $("#serror").textContent = "Tick at least one change."; return; }
  if (!body) {
    const file = $("#sfile").files[0];
    if (!file) { $("#serror").textContent = "Choose a CSV file first, or try the example data."; return; }
    body = file;
  }
  const q = new URLSearchParams({ plan: JSON.stringify(plan) });
  if (!$("#sroadlegs").checked) q.set("add_road_legs", "false");
  if (!$("#sterminals").checked) q.set("add_terminals", "false");
  scenarioBusy = true;
  const buttons = [$("#ssubmit"), $("#sexample")], working = $("#sworking"), started = Date.now();
  buttons.forEach(b => b.disabled = true);
  $("#sform").setAttribute("aria-busy", "true");
  const tick = () => {
    const s = Math.round((Date.now() - started) / 1000);
    working.textContent = `Calculating the shipments now and with the changes${s >= 2 ? `, ${s} s` : ""}.`;
  };
  tick(); working.hidden = false;
  const timer = setInterval(tick, 1000);
  let res, r;
  try {
    res = await fetch("v1/scenario?" + q, { method: "POST", headers: { "Content-Type": "text/csv" }, body });
    r = await res.json();
  } catch {
    $("#serror").textContent = "Couldn't reach the Sootcase server, or it took too long. Try again.";
    noResult($("#scenario")); lastScenario = null;
    return;
  } finally {
    clearInterval(timer);
    working.hidden = true;
    buttons.forEach(b => b.disabled = false);
    $("#sform").removeAttribute("aria-busy");
    scenarioBusy = false;
  }
  if (!res.ok) { $("#serror").textContent = r.error || `Request failed (HTTP ${res.status}).`; noResult($("#scenario")); lastScenario = null; return; }
  lastScenario = r;
  renderScenario(r);
}

const changeName = { road_to_rail: "Road to rail", electrify: "Electric trucks", fuel_switch: "Other fuel", load: "Fuller trucks" };

function renderScenario(r) {
  const b = r.base, sc = r.scenario, max = Math.max(b.wtw_kg, sc.wtw_kg) || 1;
  const bar = t => `<div class="track" role="img" aria-label="${esc(kg(t.wtw_kg))}: ${esc(kg(t.ttw_kg))} vehicles, ${esc(kg(t.wtt_kg))} energy provision">
    <span style="width:${t.ttw_kg / max * 100}%;background:var(--ttw)"></span><span style="width:${t.wtt_kg / max * 100}%;background:var(--wtt)"></span><span style="width:${Math.max(t.wtw_kg - t.ttw_kg - t.wtt_kg, 0) / max * 100}%;background:var(--hub)"></span></div>`;
  const down = r.diff_kg < 0;
  const changes = (r.changes || []).map(c => `<li><strong>${esc(changeName[c.type] || c.type)}</strong>, ${fmt(c.share * 100, 0)}% of the cargo:
    ${c.shipments_affected} shipments, ${legs(c.legs_affected)}.
    ${(c.sources || []).length ? `<details><summary>Based on</summary><ul>${c.sources.map(x => `<li>${esc(x)}</li>`).join("")}</ul></details>` : ""}</li>`).join("");
  const failed = (r.shipments || []).filter(x => x.error).map(x => `<li>${esc(x.shipment_id)}: ${esc(x.error)}</li>`).join("");
  const notes = (r.shipments || []).flatMap(x => (x.notes || []).map(n => `<li>${esc(x.shipment_id)}: ${esc(n)}</li>`)).join("");
  const change = `<strong>${kg(Math.abs(r.diff_kg))}</strong> (${fmt(Math.abs(r.diff_pct), 1)}%)`;
  const verdict = down ? `The changes would cut emissions by ${change} well-to-wheel.` : `The changes would raise emissions by ${change} well-to-wheel.`;
  $("#scenario").innerHTML = `
    <p class="answer">${verdict}</p>
    <p class="answer-sub">${esc(r.label)}</p>
    <div class="cmp"><span>Now</span>${bar(b)}<span>Scenario</span>${bar(sc)}</div>
    <div class="legend"><span><i style="background:var(--ttw)"></i>Vehicles (tank-to-wheel)</span>
      <span><i style="background:var(--wtt)"></i>Energy provision (well-to-tank)</span></div>
    <table><thead><tr><th></th><th class="num">Now</th><th class="num">Scenario</th></tr></thead><tbody>
      <tr><td>Tank-to-wheel</td><td class="num">${kg(b.ttw_kg)}</td><td class="num">${kg(sc.ttw_kg)}</td></tr>
      <tr><td>Well-to-tank</td><td class="num">${kg(b.wtt_kg)}</td><td class="num">${kg(sc.wtt_kg)}</td></tr>
      <tr><td><strong>Well-to-wheel</strong></td><td class="num"><strong>${kg(b.wtw_kg)}</strong></td><td class="num"><strong>${kg(sc.wtw_kg)}</strong></td></tr>
      ${(b.biogenic_co2_kg || sc.biogenic_co2_kg) ? `<tr><td>Biogenic CO₂, separate (not included above)</td>
        <td class="num">${kg(b.biogenic_co2_kg || 0)}</td><td class="num">${kg(sc.biogenic_co2_kg || 0)}</td></tr>` : ""}
    </tbody></table>
    <h3>Changes</h3><ul>${changes}</ul>
    ${notes ? `<h3>Notes</h3><ul>${notes}</ul>` : ""}
    ${failed ? `<h3>${r.failed} shipments left out</h3><ul>${failed}</ul>` : ""}
    ${basisHTML(r)}
    <div class="actions"><button type="button" class="btn" id="dl-sjson">Comparison as JSON</button></div>`;
  $("#dl-sjson").addEventListener("click", () => download(JSON.stringify(lastScenario, null, 2), "application/json", "scenario.json"));
}

$("#sform").addEventListener("submit", compare);
$("#sexample").addEventListener("click", () => compare(null, exampleCSV));

document.querySelectorAll('input[name="cargo"]').forEach(r => r.addEventListener("change", toggleCargo));
$("#add").addEventListener("click", () => addLeg());
examples.forEach((ex, i) => $("#example").add(new Option(ex.name, String(i))));
$("#example").addEventListener("change", e => {
  if (e.target.value === "") return;
  loadExample(Number(e.target.value));
  e.target.value = "";
  calculate(null, "example");
});
$("#form").addEventListener("submit", calculate);
// A new shipment: the form with one empty road leg, and no result.
$("#new").addEventListener("click", () => {
  legsEl.innerHTML = "";
  $("#sid").value = ""; $("#weight").value = ""; $("#teu").value = ""; $("#teut").value = ""; $("#cargotype").value = "";
  $('input[name="cargo"][value="weight"]').checked = true; toggleCargo();
  $("#error").textContent = "";
  addLeg({ mode: "road" });
  legsEl.querySelectorAll('[name="mode"]').forEach(m => m.dispatchEvent(new Event("change")));
  $("#result").innerHTML = `<p class="empty">Fill in the cargo and each leg, then calculate.</p>`;
  $("#weight").focus();
});
// The example shipments file, to see the format or fill in.
document.querySelectorAll(".download-example").forEach(b => b.addEventListener("click", () =>
  download(exampleCSV, "text/csv", "sootcase-example-shipments.csv")));
// A link to the file's columns opens them.
document.querySelectorAll('a[href="#columns"]').forEach(a => a.addEventListener("click", () => { $("#columns").open = true; }));
// A hosting site can give its menu at ../site-nav.json ({"links":[{"href","label"}]},
// and optionally "groups":[{"label","links"}], a group without a label being links of
// its own): in a row on wide screens (groups as dropdowns), behind a Menu button on
// phones (groups as headed sections).
fetch("../site-nav.json").then(r => r.ok ? r.json() : null).then(d => {
  if (!d) return;
  const link = l => `<a href="${esc(l.href)}"${l.current ? ' aria-current="page"' : ""}>${esc(l.label)}</a>`;
  const ok = ls => (Array.isArray(ls) ? ls : []).filter(l => l && typeof l.href === "string" && /^\//.test(l.href));
  const groups = Array.isArray(d.groups) ? d.groups.map(g => ({ label: typeof g.label === "string" ? g.label : "", links: ok(g.links) })).filter(g => g.links.length)
    : [{ label: "", links: ok(d.links) }];
  if (!groups.length) return;
  $("#sitenav").innerHTML = groups.map(g => !g.label ? g.links.map(link).join("") :
    `<details class="grp" name="sitenav"${g.links.some(l => l.current) ? " data-cur" : ""}><summary>${esc(g.label)}</summary><div class="grp-list">${g.links.map(link).join("")}</div></details>`).join("");
  $("#sitemenu nav").innerHTML = groups.map((g, i) => (g.label ? `<span class="grp-h">${esc(g.label)}</span>` : i ? '<span class="grp-h"></span>' : "") + g.links.map(link).join("")).join("");
  $("#sitemenu").hidden = false;
  // A group or the phone menu closes on a click elsewhere or Escape.
  const open = () => document.querySelectorAll("details.grp[open], details.menu[open]");
  document.addEventListener("click", e => open().forEach(x => { if (!x.contains(e.target)) x.open = false; }));
  document.addEventListener("keydown", e => {
    if (e.key !== "Escape") return;
    open().forEach(x => { const back = x.contains(document.activeElement); x.open = false; if (back) x.querySelector("summary").focus(); });
  });
}).catch(() => {});
scenarioLists();
// A change's settings show only while the change is ticked.
document.querySelectorAll(".change").forEach(box => {
  const tick = box.querySelector('input[type="checkbox"]');
  const show = () => [...box.children].slice(1).forEach(el => { el.hidden = !tick.checked; });
  tick.addEventListener("change", show);
  show();
});
try { loadExample(0); } finally { document.documentElement.classList.remove("js-loading"); }
// The examples leave their distances to the server's routers, and the first
// needs road, rail and sea routing. A server that routes less (one small
// road map, or nothing) opens with the first example it can calculate.
async function openExample() {
  for (let i = 0; i < examples.length; i++) {
    if (i) loadExample(i);
    if (await calculate(null, "example") !== 422) return; // done, or a failure another example won't mend
  }
  loadExample(0);
  $("#error").textContent = "This server can't find the examples' distances: it has no routing for them. " +
    "Enter each leg's distance in km, or start Sootcase with routing (see the README).";
}
loadFactors().then(openExample);
