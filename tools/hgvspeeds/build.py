"""Builds deploy/hgv_speeds.geojson: legal speed limits for a heavy truck by
country (and US state, Canadian province, Australian state, Belgian region),
read by deploy/truck.lua through osrm-extract --location-dependent-data.

  python3 tools/hgvspeeds/build.py [-o deploy/hgv_speeds.geojson] [-table out.csv]

Sources (both fetched from GitHub, pinned):
- Legal default speed limits: the OpenStreetMap wiki page "Default speed
  limits" (https://wiki.openstreetmap.org/wiki/Default_speed_limits), as
  parsed by westnordost/osm-legal-default-speeds (data file at commit DATA_REV,
  wiki revision in its meta). Wiki content: CC BY-SA 2.0, so the geojson this
  writes is CC BY-SA 2.0 too (see NOTICE).
- Areas: Natural Earth 1:10m admin-0 countries and admin-1 states and
  provinces, v5.1.2 (public domain), simplified to about 0.01 degree.

The truck is a 40 t articulated vehicle (a tractor with a semi-trailer):
weightrating 40, articulated. Not "trailer": in OSM's conditions that means a
vehicle towing a drawbar trailer, and rules for it (often for cars with a
caravan) would wrongly slow every articulated truck. For each area it takes three road
classes, as OSRM sees them:
  motorway  highway=motorway(_link)
  trunk     highway=trunk(_link)
  other     every other road outside towns (the area's default rule)
A class gets a value only where the truck's legal limit is lower than the
car's on the same rule, so roads without a truck rule keep the car speeds
the profile already gives. Rules for towns are left out: the car speeds there
are already at or under the truck's.
"""
import argparse, csv, json, re, urllib.request

DATA_REV = "b40a8dfc72d8802f097f8530670fb66dd55ec45b"
DATA_URL = f"https://raw.githubusercontent.com/westnordost/osm-legal-default-speeds/{DATA_REV}/demo/distribution/legal_default_speeds.json"
NE = "https://raw.githubusercontent.com/nvkelso/natural-earth-vector/v5.1.2/geojson/"
TRUCK = {"weightrating": 40.0, "articulated": True, "trailer": False, "axles": 5, "length": 16.5}
MPH = 1.609344


def fetch(url):
    with urllib.request.urlopen(url, timeout=120) as r:
        return json.load(r)


def speed(v):
    """km/h of a maxspeed value, or None (walk, none, signals...)."""
    if v is None:
        return None
    m = re.fullmatch(r"\s*(\d+(?:\.\d+)?)\s*(mph)?\s*", v)
    if not m:
        return None
    return float(m.group(1)) * (MPH if m.group(2) else 1)


UNITS = {"": 1, "t": 1, "lb": 0.00045359237, "lbs": 0.00045359237, "st": 0.90718474,  # to tonnes
         "m": 1, "ft": 0.3048}  # to metres


def atom(a):
    a = a.strip()
    if a in ("trailer", "articulated"):
        return TRUCK[a]
    m = re.fullmatch(r"(weightrating|axles|length)\s*(>=|>|<=|<)\s*(\d+(?:\.\d+)?)\s*([a-z]*)", a)
    if m and m.group(4) in UNITS:
        n = float(m.group(3)) * UNITS[m.group(4)]
        v = TRUCK[m.group(1)]
        return {">": v > n, ">=": v >= n, "<": v < n, "<=": v <= n}[m.group(2)]
    return False  # wet, time, emptyweight, trailers>=2, ...: not the truck's normal case


def conditional(v):
    """Values of the rules in a :conditional tag that apply to the truck."""
    out = []
    for part in re.split(r";(?![^(]*\))", v or ""):
        m = re.fullmatch(r"\s*(.+?)\s*@\s*\((.*)\)\s*", part)
        if m and all(atom(a) for a in re.split(r"\s+AND\s+", m.group(2))):
            s = speed(m.group(1))
            if s:
                out.append(s)
    return out


def limits(tags):
    """(truck, car) legal limits in km/h for one rule."""
    car = speed(tags.get("maxspeed"))
    if car is None and tags.get("maxspeed", "none") == "none":
        car = 1000.0  # no general limit (German motorways: an advisory 130)
    # hgv is the heavy kind of goods vehicle: its own limit first, else the
    # goods vehicles' one.
    own = speed(tags.get("maxspeed:hgv")) or speed(tags.get("maxspeed:goods"))
    truck = own or car
    lower = [v for k in ("maxspeed:conditional", "maxspeed:goods:conditional", "maxspeed:hgv:conditional")
             for v in conditional(tags.get(k))]
    if lower:
        truck = min([truck] + lower) if truck else min(lower)
    return truck, car, own


def refs(types, name, seen=None):
    """Road type names a rule's filters refer to, itself included."""
    seen = seen if seen is not None else set()
    if name in seen:
        return seen
    seen.add(name)
    t = types.get(name, {})
    for f in (t.get("filter", ""), t.get("fuzzyFilter", "")):
        for r in re.findall(r"\{([^}]+)\}", f):
            refs(types, r, seen)
    return seen


def classify(types, name):
    if name is None:
        return "other"
    rs = refs(types, name)
    raw = " ".join(types.get(n, {}).get("filter", "") + " " + types.get(n, {}).get("fuzzyFilter", "") for n in rs)
    if "urban" in rs or any(w in name.lower() for w in ("urban", "residential", "business", "school", "living street",
                                                          "pedestrian", "alley", "playground", "park", "village", "cycle", "footway", "parking")):
        return "town"
    if "motorway" in rs or "highway~motorway" in raw:
        return "motorway"
    if rs & {"motorroad", "expressway", "trunk", "dual carriageway"} or "highway~trunk" in raw:
        return "trunk"
    if name == "rural":
        return "other"
    # Narrower rules, used only for a class that has no rule of its own:
    # roads named by their reference (state highways, A roads) count as
    # trunk roads, the rest (lanes, surfaces) as other roads.
    return "narrow_trunk" if re.search(r"\bref~", raw) else "narrow_other"


def area_values(types, rules):
    by = {"motorway": [], "trunk": [], "other": [], "narrow_trunk": [], "narrow_other": []}
    vehicle = []  # a truck limit above the car's (e.g. 80 in Finnish towns): the truck's top speed anywhere
    for r in rules:
        c = classify(types, r.get("name"))
        t, car, own = limits(r["tags"])
        if own and car and own > car + 0.01:
            vehicle.append(own)
        if c in by and t and car:
            by[c].append((t, car))
    for c in ("trunk", "other"):
        by[c] = by[c] or by["narrow_" + c]
    out = {}
    other = by["other"][0] if by["other"] else None  # the area's default rule comes first
    top = max(vehicle) if vehicle else None
    for c in ("motorway", "trunk", "other"):
        # A class without a rule of its own takes the next one down: a
        # motorway the trunk roads' rule (motorroads, expressways), then the
        # default; but never above the truck's top speed.
        own = by[c]
        # In the wiki's lists a road takes the most specific rule that fits,
        # else the area's default rule (e.g. CEMAC road code art. 90: 60 km/h
        # for over 12.5 t on every road outside towns, motorways included).
        pairs = own or (by["trunk"] if c == "motorway" else []) or ([other] if other else [])
        if not pairs:
            continue
        t, car = max(pairs, key=lambda p: (p[1], p[0]))  # the class's main rule: the highest car limit
        if top and not own:
            t, car = min(t, top), max(car, 1000.0)  # roads of this class may be signed above the default
        if t < car - 0.01:
            out["hgv_" + c] = round(t, 1)
    return out


# Rule sets left out (the truck keeps car speeds there), each checked against
# the law and found to disagree with or misread it, 2026-12-03:
LEFT_OUT = {
    # Ark. Code 27-51-201: trucks of 1.5 t capacity or more 50 mph off
    # controlled-access highways, commercial vehicles 70 mph on them; the
    # wiki's 30 mph for over 64,000 lb is (c)(4), for overweight and
    # oversize vehicles, which a 40 t truck is not in normal use.
    "US-AR",
    # The wiki gives 25 km/h for goods vehicles over 10.2 t on every road,
    # motorways included; National Highways & Motorway Police allow heavy
    # vehicles 110 km/h on motorways. No source for the 25 found.
    "PK",
}


def simplify(geom):
    from shapely.geometry import shape, mapping
    g = shape(geom).simplify(0.01, preserve_topology=True)
    return mapping(g)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("-o", default="deploy/hgv_speeds.geojson")
    ap.add_argument("-table")
    ap.add_argument("-data", help="local legal_default_speeds.json")
    ap.add_argument("-ne", help="local folder with the Natural Earth geojson files")
    a = ap.parse_args()
    d = json.load(open(a.data)) if a.data else fetch(DATA_URL)
    load = (lambda f: json.load(open(f"{a.ne}/{f}"))) if a.ne else (lambda f: fetch(NE + f))
    types, areas = d["roadTypesByName"], d["speedLimitsByCountryCode"]
    values = {code: ({} if code in LEFT_OUT else area_values(types, rules)) for code, rules in areas.items()}

    # Countries whose rules differ by state are drawn by their states (and no
    # country polygon), so areas never overlap: a state's own rules, else its
    # country's.
    split = {"US", "CA", "AU", "BE", "GB"}
    feats = []
    for f in load("ne_10m_admin_0_countries.geojson")["features"]:
        code = f["properties"].get("ISO_A2_EH")
        if code not in split and values.get(code):
            feats.append((code, values[code], f["geometry"]))
    for f in load("ne_10m_admin_1_states_provinces.geojson")["features"]:
        p = f["properties"]
        code, country = p.get("iso_3166_2") or "", p.get("iso_a2")
        if country not in split:
            continue
        if country == "GB":
            code = "GB-SCT" if p.get("geonunit") == "Scotland" else "GB"
        elif country == "BE":
            code = {"Capital Region": "BE-BRU", "Flemish": "BE-VLG", "Walloon": "BE-WAL"}.get(p.get("region"), "BE")
        v = values[code] if code in areas else values.get(country, {})
        if v:
            feats.append((code, v, f["geometry"]))
    out = [{"type": "Feature", "properties": {"code": c, **v}, "geometry": simplify(g)} for c, v, g in feats]
    json.dump({"type": "FeatureCollection",
               "license": "CC BY-SA 2.0: speed limits from the OpenStreetMap wiki, Default speed limits, revision "
                          + d["meta"]["revisionId"] + "; areas from Natural Earth v5.1.2 (public domain)",
               "features": out}, open(a.o, "w"), separators=(",", ":"))
    if a.table:
        with open(a.table, "w", newline="") as fh:
            w = csv.writer(fh)
            w.writerow(["code", "hgv_motorway", "hgv_trunk", "hgv_other"])
            for code in sorted(values):
                v = values[code]
                w.writerow([code, v.get("hgv_motorway", ""), v.get("hgv_trunk", ""), v.get("hgv_other", "")])
    print(f"{len(out)} areas, {sum(1 for v in values.values() if v)} of {len(values)} rule sets with a truck limit")


if __name__ == "__main__":
    main()
