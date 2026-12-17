# Sootcase

*Formerly Carbonara (renamed October 2026; old links and `CARBONARA_*` settings still work).*

[![CI](https://github.com/majidkabir/Sootcase/actions/workflows/ci.yml/badge.svg)](https://github.com/majidkabir/Sootcase/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/majidkabir/Sootcase)](https://github.com/majidkabir/Sootcase/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/majidkabir/sootcase.svg)](https://pkg.go.dev/github.com/majidkabir/sootcase)
[![License: PolyForm Noncommercial](https://img.shields.io/badge/license-PolyForm%20Noncommercial-blue)](LICENSE)
[![Try it](https://img.shields.io/badge/try%20it-sootcase.org-1F5E8C)](https://sootcase.org)

Source-available freight emissions calculator following the GLEC Framework / ISO 14083 approach. Free for non-commercial use; see [License](#license).

**Try it at [sootcase.org](https://sootcase.org)**: a free test service with worldwide road, rail, inland waterway and sea routing. No sign-up needed for the calculator; sign in with your email for an API key and bigger files.

![The Sootcase web page: a shipment entered leg by leg on the left; on the right its emissions, a bar per leg split into vehicle and fuel-supply emissions, and the route on a map](docs/screenshot.png)

<sub>The calculator on sootcase.org, 2 November 2026, GLEC Framework v3.3 default values. Map: © [OpenStreetMap](https://www.openstreetmap.org/copyright) contributors.</sub>

Ships with the **GLEC Framework v3.3 default values** built in (Smart Freight Centre, used with permission): road by region, rail, air, inland waterway, container ships by trade lane, other ships by size and fuel, and logistics hubs; GLEC's fuel emission factors (Module 1) for measured fuel; plus the **UK DESNZ 2026** conversion factors for load models, ferries and the rest. Every transport factor is split into tank-to-wheel and well-to-tank (GLEC's hub values are well-to-wheel only).

## Quick start

```sh
go install github.com/majidkabir/sootcase/cmd/sootcase@latest

sootcase calc examples/cph-rotterdam.json      # one shipment -> JSON
sootcase batch examples/shipments.csv          # many shipments -> CSV
sootcase serve -addr :8080                     # HTTP API
sootcase factors                               # list vehicle types and fuels
sootcase calc -factors my-glec.json shipment.json   # use your own dataset
```

Docker:

```sh
docker run -p 8080:8080 ghcr.io/majidkabir/sootcase
curl -X POST localhost:8080/v1/calculate --data @examples/cph-rotterdam.json
```

### Everything, with real routing

[`compose.yaml`](compose.yaml) runs Sootcase with an OSRM road router and Eurostat's maritime network:

```sh
docker compose up -d            # first start downloads and prepares the data
open http://localhost:8080
```

| Setting | Default | |
|---|---|---|
| `OSRM_PBF_URL` | Denmark from Geofabrik | any `.osm.pbf`; preparing needs roughly 5–10× its size in RAM |
| `SEA_RESOLUTION_KM` | `20` | `5`, `10`, `20`, `50` or `100` |
| `SOOTCASE_PORT` | `8080` | |
| `SOOTCASE_BIND` | `127.0.0.1` | the address the port is published on; the API has no sign-in, so open it to the network (`0.0.0.0`) only behind your own proxy or firewall |
| `SOOTCASE_FACTORS` | `desnz-2026,nl-iww-2026,eu-mrv-2025,glec-3.3` | as `-factors` |

Prepared data is kept in volumes and reused; changing the region re-prepares it. The maritime network (EUPL-1.2) is downloaded on your machine from a pinned SeaRoute commit and checked by SHA-256. A weekly CI job brings the whole stack up on a small region and checks that road and sea legs are actually routed.

## As a Go library

```sh
go get github.com/majidkabir/sootcase
```

```go
ds, _ := factors.Open(factors.Default) // or "desnz-2026,my-tocs.json"
c := calc.Calculator{Factors: ds, Distances: ds.Distances()}
res, err := c.Calculate(ctx, calc.Shipment{
	WeightKg: 12_000,
	Legs: []calc.Leg{{Mode: calc.Road, VehicleType: "hgv", DistanceKm: 290}},
})
// res.WTWKg, res.Legs[0].DataType, res.Legs[0].Factor.Source, ...
```

`pkg/calc` has no dependencies outside the standard library; nothing in the module does. Runnable examples for each package are on [pkg.go.dev](https://pkg.go.dev/github.com/majidkabir/sootcase) (they appear after the next release is fetched there).

## Calculation

Five methods per leg:

**Intensity (default values)** — the default:
```
tonne-km = weight_t × distance_km
TTW kg   = tonne-km × TTW g/tkm / 1000
WTW kg   = tonne-km × (TTW + WTT) g/tkm / 1000
```

**Fuel (primary data)** — when a leg has `fuel`:
```
share  = shipment tonne-km / vehicle_tonne_km   (1 if not given)
TTW kg = fuel_amount × TTW kg/unit × share
WTW kg = fuel_amount × (TTW + WTT) kg/unit × share
```

**Load model** — when a leg has `load_tonnes` or `load_factor` (and optionally `empty_trip_factor`), for truck classes:
```
E(load)  = emissions per vehicle-km at that load (linear between 0%, 50%, 100% laden)
g/tkm    = (E(load) + empty_trip_factor × E(empty)) / (payload_t × load_factor)
```
This is the capacity-utilisation approach EcoTransIT World and GLEC use, built entirely from DESNZ data: per-km factors at 0/50/100% laden give the load curve, and per-km ÷ per-tonne-km at 100% laden gives each class's payload (e.g. 17.9 t for an artic over 33 t). It reproduces DESNZ's per-tonne-km factors at 50% and 100% load within 0.82% WTW. (DESNZ's own well-to-tank rows per km and per tonne-km disagree by up to 3.6%; the model follows the per-km rows.) Works with aliases like `hgv`, or class ids like `hgv_non_refrigerated_all_diesel/articulated_33t`.

`load_factor` is a share of that payload, DESNZ's average full load, **not** of the truck's rated payload as in EcoTransIT: there a 40 t truck carries about 26 t at 100%, here an artic over 33 t carries 17.9 t, so the same "60%" means fewer tonnes and higher emissions per tonne. To compare with another tool, or when you know the weight, give `load_tonnes` instead: the tonnes on the truck (all cargo, averaged over the loaded km). For example, a semitrailer with 16 t on board is 60% loaded in GLEC's terms, but `load_factor: 0.6` here means 10.7 t and about a third more CO2e per tonne-km than `load_tonnes: 16`. Results and the calculation sheet say how many tonnes a load factor meant. A load factor that puts less on the truck than the shipment's own weight is refused, as a `load_tonnes` below it is (the shipment can't be more than the vehicle carries). Loads above the model's payload are real (17.9 t is an average full load, not the legal maximum), so for `load_tonnes` the model is extended along its 50–100% line up to 1.6 × the payload (28.7 t for an artic over 33 t, about a 44 t truck's legal payload), and the factor source says so. Vans have no load data in DESNZ, so no model. Cargo-type presets (bulk/average/volume load and empty-trip values) aren't included: EcoTransIT's values need their permission to reuse.

**Own values** — a leg's `own_factor` (`wtw_g_per_tkm`, `ttw_g_per_tkm`, `source`, optional `distance_basis`) uses the carrier's or your own intensity instead of a default value, as primary data (ISO 14083 7.2.3); TTW is required with WTW (0 only when no fuel is burnt in the vehicle, e.g. electric), as WTW alone can't be split into TTW, WTT and the GHG Protocol scopes; a DAF applies when its distance basis differs from the leg's. With measured fuel, `fuel.factor` (`unit`, `wtw_kg_per_unit`, `ttw_kg_per_unit`, `source`, optional `biogenic_co2_kg_per_unit`) uses the fuel supplier's emission factor instead of the dataset's (TTW required here too); a factor with TTW 0, per energy (kWh, MWh, GWh, GJ, MJ), named electricity before any other fuel or naming none (a green tariff; not hydrogen), counts as electricity: the operator's scope 2. An own intensity (`own_factor`) can't say its WTT is electricity, so its WTT counts as fuel supply (scope 3 category 3). In CSV: `own_wtw_g_per_tkm`, `own_ttw_g_per_tkm`, `own_factor_source`, `own_distance_basis`; `fuel_unit`, `fuel_wtw_kg_per_unit`, `fuel_ttw_kg_per_unit`, `fuel_factor_source`, `fuel_biogenic_co2_kg_per_unit`.

**Energy** — when a leg has `energy_kwh_per_tkm` and `country` (ISO alpha-3, e.g. `DNK`), for electric trains or trucks: the electricity used per tonne-km × that country's grid intensity, all well-to-tank (nothing is emitted at the vehicle). Grid intensities for 213 countries come from Ember via Our World in Data, the latest year for each: 2024 or 2025 for 195 of them, older for 18 (the oldest, Western Sahara, 2009). There's no default energy figure: give your operator's, or your own. For metered kWh use the fuel method with fuel `electricity/DNK`.

**Repositioning** — `repositioning_km` on a truck leg: km driven empty for this trip (to the pickup, or back after delivery). They are shared over the truck's load like empty running: added to the empty trip factor as km per actual loaded km. Without a load, the shipment is taken as the whole load (a dedicated truck).

**Hubs** (yours, or a terminal handling where the mode changes: see below) add `weight_t × hub g/t / 1000` to the total, or `containers × hub g/container / 1000` for per-container hub types; GLEC's hub values are WTW only, a HOC from your own data keeps its TTW and WTT. Intensity (g/tkm) covers transport only.

**GHG Protocol scopes** — every result has `ghg_protocol`: for a company buying the transport, all of it is scope 3 (category 4 for transport it pays for, inbound or outbound; category 9 for sold products moved by transport it doesn't pay for); for the operator of the vehicles, scope 1 (fuel burnt), scope 2 (electricity used, including the upstream share its factor contains) and scope 3 category 3 (producing and delivering the fuel). Measured electricity is scope 2: fuel `electricity/<country>`, or a supplier's own factor with TTW 0, per energy (kWh, MWh, GWh, GJ or MJ), whose name says electricity before any other fuel (in any of the site's languages) or names no fuel. GLEC's European rail average for unknown traction mixes diesel and electric trains (62% electric): its electric part is scope 2 (`electricity_g_per_tkm` on the factor). GLEC's Indian rail average mixes them too but doesn't say in what shares, so all of its energy provision counts as category 3. Hubs are well-to-wheel only and given apart. Reports take `scope3_category` (4 or 9) to name the category. Battery electric vehicle factors from DESNZ (electricity generation and T&D) are counted as energy provision (WTT), none at the vehicle (DESNZ methodology, Table 15).

**Air pollutants** — every result has `air_pollutants` (each leg too, and reports sum them): NOx, SO2, PM10, PM2.5, black carbon and CO in kg, by GLEC Framework v3.3 Section 3 Module 6, Tier 1: the fuel burnt in the vehicle × an emission factor per kg of that fuel. The fuel burnt is the leg's measured fuel (litres to kg by GLEC Module 1's density), or, for a default value, its TTW ÷ the TTW per kg of the fuel behind the value (Module 6 Table 2), only where the value's id or text names that fuel and their TTW shares of WTW agree. Factors: road (heavy-duty diesel; light commercial diesel and petrol) and shipping (bunker fuel oil, MDO/MGO, LNG) from Module 6 and its full report (Smart Freight Centre and SEI, *Air Pollutant Emissions Methodology for the Logistics Sector*, October 2025), SO2 from fuel sulphur (its Equation 10 and Table 6); rail diesel PM and black carbon from Module 6, NOx and CO from the EMEP/EEA guidebook 2023 (1.A.3.c, Table 3-1), which Module 6 points to. Electric vehicles burn nothing (0): Module 6 counts exhaust only, not fuel production, tyres or brakes. A leg or part whose value names no fuel (container trade lanes, DESNZ ships, own intensities, HVO, gas trucks), and air freight (neither source gives a Tier 1 factor per kg of jet fuel), gets no figure: `not_known` says why, and `partial` names the pollutants whose sums are therefore too low. Ships have no PM2.5 factor. Hubs are outside Module 6. Batch CSV columns: `nox_kg`, `so2_kg`, `pm10_kg`, `pm2_5_kg`, `bc_kg`, `co_kg`.

**Distance** comes from `distance_km` when given. Otherwise:

| Mode | Source | Distance type |
|---|---|---|
| road | an [OSRM](https://project-osrm.org) server, with `-osrm URL` | shortest feasible (`sfd`) |
| sea | shortest route on a maritime network, with `-sea-network file.geojson` | shortest feasible (`sfd`) |
| rail | an OSRM server built with the rail profile, with `-osrm-rail URL` | shortest feasible (`sfd`) |
| inland waterway | an OSRM server built with the barge profile, with `-osrm-waterway URL` | shortest feasible (`sfd`) |
| air without a server | great-circle | great-circle (`gcd`) |
| road, rail, sea or inland waterway without a server | none: the leg is refused, give `distance_km`. A straight line is no road, rail, sea or river distance, and GLEC gives no DAF to make it one | |

A dataset of your own may define `distance_adjustments` (`gcd × multiplier + add_km`) to estimate a mode's route distance from the great circle; such a distance has no known type, so it only works with factors that state no `distance_basis`. The built-in datasets define none.

**Distance adjustment factors (DAF).** Following the GLEC Framework v3.3 and ISO 14083, emissions are `tonne-km × intensity × DAF`. A DAF is needed when the leg's distance type differs from the distance type a factor was built on (`distance_basis`: `sfd`, `gcd` or `actual`). Give the type of a given distance with `distance_type`. Built-in GLEC defaults:

| Mode | From → to | DAF |
|---|---|---|
| air | actual flown → great-circle | actual − 95 km (GLEC: GCD / (GCD + 95 km)) |
| air | great-circle → actual flown | GCD + 95 km (an own intensity per km flown, GLEC Section 1 Chapter 4) |
| road | shortest feasible → actual | × 1.05 (GLEC Section 1 Chapter 4: a DAF must be applied when the intensity is based on actual distance; 5% as in GLEC's own road default values) |
| road | actual → shortest feasible | ÷ 1.05, for GLEC's road values, which include the 5% and so are per shortest feasible distance |
| sea | shortest feasible → actual | × 1.15 (Clean Cargo, cited by GLEC) |
| sea | actual → shortest feasible | ÷ 1.15, for GLEC's container ship values, which include the 15% |
| inland waterway | shortest feasible ↔ actual | × 1 (GLEC p. 43: the network leaves little room for a difference) |
| rail | none | GLEC's rail values are per shortest feasible distance and GLEC gives no DAF for rail (an actual distance needs one established for it, p. 46), so a rail leg needs a routed or `sfd` distance |

DESNZ air factors are per great-circle tonne-km, as GLEC and ISO 14083 measure air; so a great-circle leg needs no DAF and a flown distance gets the air DAF. DESNZ road factors and load models are per km actually driven (fuel use from the DfT road freight survey), so a routed road distance gets the road DAF and a given `actual` distance none; GLEC gives no DAF from great-circle to actual for road, so a road leg without a router needs `distance_km`. A mismatch with no DAF is an error rather than a silent guess. A given distance without a `distance_type` is taken as the kind of distance the factor is per. Results report `distance_type`, `daf` and `daf_source` per leg.

Each leg result records `distance_method` (`given`, `osrm`, `sea_network`, `great_circle`, `great_circle_adjusted`) so every number can be traced. A great circle badly understates sea distances (Rotterdam to Shanghai, city centres: 8,927 km great-circle vs 19,730 km on the 20 km sea network, measured on sootcase.org in November 2026), which is why a sea leg needs a sea network or its `distance_km`.

### Sea routing

Uses Eurostat's [SeaRoute](https://github.com/eurostat/searoute) maritime network. It's EUPL-1.2 licensed, so it isn't bundled. The Compose setup prepares it for you (or run `python deploy/prepare_sea.py 20 marnet.geojson`); with GDAL it's:

```sh
curl -LO https://github.com/eurostat/searoute/raw/master/modules/core/src/main/resources/marnet/marnet_plus_20km.gpkg
ogr2ogr -f GeoJSON marnet_20km.geojson marnet_plus_20km.gpkg
sootcase calc -sea-network marnet_20km.geojson shipment.json
```

Straits and canals can be closed with `-sea-avoid suez,panama`. The Arctic routes (`northwest`, `northeast`) are closed by default; open them with `-sea-open`. Points are snapped to the nearest network node; `-sea-max-snap-km` rejects points too far from the sea.

On the 20 km network, distances are within 0.3% of SeaRoute's own output for 7 of 8 test routes (Rotterdam–Shanghai, Hamburg–New York, Yokohama–Los Angeles, …), and 1.6% for a short Baltic route where endpoint snapping dominates.

### Road routing

Run your own OSRM server; the public demo server isn't meant for production traffic:

```sh
docker run -t -v "$PWD:/data" -v "$PWD/deploy:/profiles:ro" ghcr.io/project-osrm/osrm-backend osrm-extract -p /profiles/truck.lua /data/denmark-latest.osm.pbf
docker run -t -v "$PWD:/data" ghcr.io/project-osrm/osrm-backend osrm-partition /data/denmark-latest.osrm
docker run -t -v "$PWD:/data" ghcr.io/project-osrm/osrm-backend osrm-customize /data/denmark-latest.osrm
docker run -t -p 5000:5000 -v "$PWD:/data" ghcr.io/project-osrm/osrm-backend osrm-routed --algorithm mld --max-alternatives 5 /data/denmark-latest.osrm
sootcase serve -osrm http://localhost:5000
```

[`deploy/truck.lua`](deploy/truck.lua) is OSRM's car profile with classes for roads a truck may not use, so that legs with a `vehicle` can leave them out ([Truck restrictions](#truck-restrictions)); without a vehicle its routes are the car profile's. `/opt/car.lua` works too, without truck restrictions.

OSRM takes any point to the nearest road it knows, however far away, so a point outside its map would get a distance that means nothing. A road leg that starts or ends more than 25 km from a road is therefore refused; `-road-max-snap-km` changes the limit.

### Rail routing

[`deploy/rail.lua`](deploy/rail.lua) is an OSRM profile for freight trains on OpenStreetMap's `railway=rail` lines, including sidings and yards that reach terminals. Trams, light rail, subways, narrow gauge and tourist lines are left out. Trains can't turn sharply or reverse at a junction, so turns over 60° carry a 100 km penalty. Points more than `-rail-max-snap-km` (default 5 km) from a line are refused.

```sh
docker compose -f compose.yaml -f compose.rail.yaml up -d
```

It works with any region, and combines with the waterway file. CI routes Saarbrücken–Saarlouis on Saarland's map each week. Without it, a rail leg needs `distance_km`: GLEC's rail values are per shortest feasible distance (Section 1 Chapter 4, p. 46), and a straight line would undercount the track.

**Ferries on road routes.** When a routed road leg crosses water by ferry, those kilometres are calculated as a sea part with `-ferry-vehicle` (default `ropax`, DESNZ's large RoPax ferry), and the rest with the truck. The leg's result lists the ferry under `parts`, and reports credit it to sea. CI checks this on the Faroe Islands, where Tórshavn–Tvøroyri needs the Suðuroy ferry.

**Electrified rail.** The rail profile records which track is electrified (OpenStreetMap's `electrified` tag); results show it as `route_parts_km`. A rail leg on a default value of unknown traction (GLEC's European average, the `freight_train` and `freight_train_reefer` aliases) is calculated by that track: electrified track on GLEC's electric value (10.8 g CO2e/tkm), track tagged `electrified=no` on its diesel value (30.7 g), track with no tag on traction unknown (18.4 g), each for the same cargo; the kind with the most km is the leg's own value and the others are `parts`, and a `factor_note` gives the km of each. GLEC gives rail values by traction where it is known; here the track's electrification is taken as the train's (a diesel train can run under wires). To keep GLEC's traction-unknown value, give its id (`glec/rail/eu/average_traction_unknown`) as the vehicle type. When a rail leg also has `energy_kwh_per_tkm` and `country`, track tagged `electrified=no` is calculated with a diesel train: the diesel counterpart of the leg's own value, for the same region, commodity and temperature control (GLEC's European electric and traction-unknown rows become its European diesel rows; a value that is diesel already, such as GLEC's North American average, or can't be split, such as India's, stays as it is; `freight_train_diesel` when the leg names no type), with a `factor_note` saying so, and the rest on that country's grid, as EcoTransIT does. Track with no tag is treated as electric, following your input. There's no default energy figure for electric freight trains: give your operator's.

### Inland waterway routing

[`deploy/barge.lua`](deploy/barge.lua) is an OSRM profile that routes along OpenStreetMap waterways a freight barge can use: CEMT class I or higher, `ship=yes`, canals with `usage=transportation`, and fairways. Routes are the shortest such path, so they're shortest feasible distances, and the inland waterway factors need no DAF on them (GLEC). Points more than `-waterway-max-snap-km` (default 10 km) from a navigable waterway are refused.

With Docker Compose, add the override file and pick a region with navigable waterways:

```sh
OSRM_PBF_URL=https://download.geofabrik.de/europe/netherlands/netherlands-latest.osm.pbf \
  docker compose -f compose.yaml -f compose.waterway.yaml up -d
```

Or by hand, as for roads, with `osrm-extract -p barge.lua`, then `sootcase calc -osrm-waterway http://localhost:5001 ...`. CI routes a barge along the Saar on Saarland's map each week. Routes follow OSM's tagging, so check a few known distances for your region.

### Missing road legs

A shipment's legs should join up, a sea, rail or river leg should start and end on its network, and an air leg at airports. When they don't, Sootcase adds road legs (on by default):

- **Gaps.** When a leg starts more than 5 km from where the one before ended, a road leg is added across the gap.
- **First and last mile.** When a sea leg starts or ends inland (more than 50 km from the sea network and not at a sea port), it is moved to a large cargo sea port, and a road leg is added between the port and the inland point. The port is the one with the best trip from the point by road and on by sea, counting a road kilometre as three sea kilometres and preferring ports in the same country, so Munich goes to Hamburg for New York and to Venice for Shanghai. The port list is [`pkg/places/seaports.go`](pkg/places/seaports.go). A rail or river leg whose end is off its network (more than 5 km / 10 km away) is moved to the nearest rail terminal or port on the network that gives the best trip in the same way.
- **Airports.** The GLEC Framework measures air distance as the great circle between the origin and destination airports (Section 1 Chapter 4). An air leg whose end is more than 5 km from any airport is moved to a large airport (OurAirports `large_airport`; any airport where there is none within 500 km) chosen the same way, and a road leg is added to it.

A leg that would start and end at the same port, rail terminal or airport after its ends are moved is refused (no part is left for that mode: give it by road). Added road legs use the shipment's first road leg's vehicle type, or `hgv` (`-road-leg-vehicle` sets another); they carry the cargo type of the leg they reach. They are marked `added` (`gap` or `access`) with a `note` saying why, moved legs carry a `note` too, and reports count them. An added leg that can't be routed is left out with a warning, as it would have been without adding it.

Turn it off with `"add_road_legs": false` on a shipment, `?add_road_legs=false` on the API, the checkbox on the web page or `-road-legs=false` on the command line. Gaps, inland sea ends and air ends away from airports are then listed in the result's `warnings` instead. Distances given as `distance_km` are never changed.

### Terminal handling where the mode changes

ISO 14083 counts hub operations as part of a transport chain. At each change of mode between legs whose cargo goes through an intermodal terminal (road, rail, and sea or inland waterway on container vessels), a shipment that lists no hubs of its own gets a terminal handling: GLEC v3.3's intermodal terminal value (Table 3, 18.2 kg CO2e per container; 21.4 where a leg on either side carries temperature-controlled cargo), for the shipment's TEU or its tonnes ÷ GLEC's tonnes per TEU (10 t average, 6 light, 14.5 heavy). Added road legs count as legs, so a truck to a port and the ship from it is a change. Results list these in `hubs` with `"added": "mode_change"` and a note. Air has no GLEC airport value, and bulk, tanker, general cargo and Ro-Ro ships no terminal value, so changes to and from them aren't counted. A shipment that lists hubs says where its cargo is handled, so nothing is added to it. Turn it off with `"add_terminals": false` on a shipment, `?add_terminals=false` on the API, the checkbox on the web page or `-terminals=false` on the command line.

## Verified against GLEC

[`pkg/toc/glec_test.go`](pkg/toc/glec_test.go) reproduces worked examples from the GLEC Framework v3.3 (Section 3, Module 4; the PDF as Smart Freight Centre updated it on 6 November 2026) end to end through Sootcase: fuel and activity data → TOC/HOC intensities → shipment emissions. Road (p.119), a hybrid diesel/electric fleet (p.121), refrigerant losses of a temperature-controlled fleet (p.123), air (p.131–132), bulk sea with hubs (p.135–136) and a two-intensity container terminal (p.138–139) all match GLEC's published figures to the precision printed. Notes from doing this:

- GLEC sometimes rounds an intensity before applying it (air: 1.244 kg/tkm), so a few published results differ from the unrounded calculation in the last digit. The tests allow for that.
- Hub example: GLEC rounds the intensities (0.22 and 1.33 kg/t) before applying them, so its client results (19.14 and 155 kg) are slightly above the unrounded ones (19.02 and 154.7 kg). Table 13 prints German electricity as 0.443 kg/kWh; Table 14's items use 0.44284.
- Smart Freight Centre corrected several figures in the v3.3 PDF on 6 November 2026 after Sootcase's tests found them (hub example, bulk sea Table 11, parcels, Module 5).
- Refrigerants: GLEC prints the reefer units' loss rounded (17.88 kg, 20.13 kg in all), but its total (30,791.25 kg CO2e) uses 17.875 kg. The test uses 17.875.
- Hybrid fleet: GLEC prints 334.47 g/kWh as "equivalent" to Module 1's 92.8 g/MJ; SFC's working file converts with 3.6042 MJ/kWh (3.6 gives 334.08). The test uses the printed value; Sootcase's GLEC dataset uses 92.8 g/MJ.

## Reporting

Results are shaped for ISO 14083-style reporting:

- **Per element**: every leg and hub reports its emissions separately.
- **Three components**: tank-to-wheel (`ttw_kg`), well-to-tank (`wtt_kg`) and well-to-wheel (`wtw_kg`), plus WTW intensity per tonne-km, for each leg and in total. GLEC's hub values are WTW only, so those hubs count in WTW alone; an operator's own hub values (`sootcase toc`) keep their TTW/WTT split in the totals.
- **Data type** per element: `primary` (measured fuel, or the carrier's own intensity), `modelled` (load or energy model from shipment inputs) or `default` (published factor), and `primary_data_share` of total WTW.
- **Traceability**: each leg carries its factor with source and year, its `distance_method`, and the result names the `dataset`.

Sootcase isn't certified or verified against ISO 14083. Treat results as calculations for your own reporting process.

**Basis and Regulation (EU) 2026/1030** (since v0.17.0). Every result, report, scenario, recommendation and iLEAP export
carries `basis` (`standard` EN ISO 14083:2023, `framework` GLEC Framework v3.3, `sootcase` the version) and
`certification`: "Not certified under Regulation (EU) 2026/1030 (applies from 2 December 2030)". The batch CSV has them as
the `basis` and `certification` columns, the Markdown report and the calculator page as a line. The Regulation
(CountEmissions EU) bases calculations on EN ISO 14083:2023 (Art. 3(1)) and applies from 2 December 2030 (Art. 20(2)).
Its Art. 10(1) statement is only for output from a calculation tool certified under Art. 11 and on the Commission's
list (Art. 9(2), 11(4)), so Sootcase never gives it out; a test checks that no output, page or document does. A
build from `main` without a release tag names the last release in `RELEASE`.

### Report over many shipments

`sootcase report` (or `POST /v1/report`) turns a set of shipments into a report with the basic content ISO 14083 asks for at the level of transport or hub services (GLEC v3.3, Section 2, Chapter 1):

- what's covered: period, shipments, legs, hub stops, and the shipments that failed (excluded and listed);
- total emissions, split into operational (TTW) and energy provision (WTT), and the emission intensity with the types of distance used;
- the same per mode of transport and per hub type, and a breakdown by energy carrier;
- data quality: shares of primary, modelled and default data, the sources of default values, and each model with its parameters;
- distance adjustment factors applied, notes on omissions and deviations, and where supporting information is.

```sh
sootcase report -org "Acme Logistics" -from 2026-01-01 -to 2026-03-31 shipments.csv > q1.md
sootcase report -format json shipments.csv > q1.json
```

It reads the same CSV as `batch`, streaming, so any size works. The ISO sentence "These calculation results have been established in accordance with ISO 14083:2023" is added only with `-declare-iso` (`"declare_iso": true` in the API): conformity depends on your data collection and boundaries, which only you can vouch for.

### Your own operational data (TOCs and HOCs)

Carriers can calculate from their own measured data: group similar operations into a *transport operation category* (TOC) or *hub operation category* (HOC), and total a period's fuel and electricity against the activity carried out:

```
TOC intensity (g CO2e/tkm)       = (Σ fuel × fuel factor + Σ refrigerant lost × GWP) / tonne-km carried (incl. empty running)
HOC intensity (g CO2e/t)         = (Σ energy × energy factor + Σ refrigerant lost × GWP) / tonnes handled
HOC intensity (g CO2e/container) = the same / containers handled, for container terminals
```

`sootcase toc` turns an [operations file](examples/operations.json) into a dataset layer. Shipments then use the TOC id as their vehicle type, or the HOC id as their hub type (with `containers` on the hub stop for a per-container HOC), and are labelled primary data, or modelled data when the category says `"data_type": "modelled"` (a period extrapolated from a sample, as ISO 14083 calls it):

```sh
sootcase toc -o acme-2025.json examples/operations.json
#  TOC dk_road_ambient    93.51 g CO2e/tkm WTW (66.56 TTW + 26.95 WTT)
#  TOC dk_road_electric   33.05 g CO2e/tkm WTW (0.00 TTW + 33.05 WTT)
#  HOC cph_crossdock      797.3 g CO2e/t WTW (188.7 TTW + 608.7 WTT)
#  HOC cph_cold_store    7372.3 g CO2e/t WTW (3940.0 TTW + 3432.3 WTT)
#  HOC aarhus_terminal   6254.0 g CO2e/container WTW (3340.8 TTW + 2913.2 WTT)
sootcase calc -factors desnz-2026,acme-2025.json shipment.json
```

Fuels are converted with the selected dataset's fuel factors, including `electricity/<country>`, the country's grid mix (location-based, as ISO 14083 asks; results with a supplier's own mix are reported apart from ISO 14083 results: Fraunhofer IML, *Guide for GHG Emissions Accounting at Logistics Hubs* v2.1, s. 8.3). Refrigerant losses are the kg refilled in the period (`"refrigerants": [{"refrigerant": "R-404A", "kg": 25}]`), times the GWP100 from GLEC v3.3 Module 3, Table 2 (IPCC AR6), and count as direct emissions (TTW), as in GLEC v3.3 Module 4, s. 1.3. For a refrigerant GLEC doesn't list (R-717 has no value there), give `gwp` and `gwp_source`. A HOC keeps its TTW and WTT parts (`ttw_g_per_tonne`, `wtt_g_per_tonne`, or `_per_container`), and hubs calculated with it show `ttw_kg` and `wtt_kg`, as ISO 14083 (13.3.2) asks at hub level. GLEC's hub default values are WTW only, so hubs on defaults show `wtw_kg` alone.

For an iLEAP export (below), operations can also give the exact period (`period_start`, `period_end`: first and last day), a HOC's `hub_type` (`transshipment`, `storage_transshipment`, `warehouse`, `liquid_bulk_terminal`, `maritime_container_terminal`), a TOC's or HOC's `temperature_control` (`ambient`, `refrigerated`, `mixed`), when a category uses more than one fuel, each fuel's `activity_share` (its share of the category's activity), and, for a HOC per container, `containers_in_teu: true` when its containers are counted in TEU (iLEAP's container unit). None of them changes a calculation.

### iLEAP export

`sootcase ileap` (and `POST /v1/ileap`) writes calculated shipments in the data model of the [iLEAP Technical Specifications](https://specs.ileap.global/) v1.1.0: a ShipmentFootprint per shipment, a TCE per leg and per hub stop, and the TOCs and HOCs they were calculated with. With `-operations` (or `POST /v1/ileap/operations`), an operator's own categories become iLEAP TOCs and HOCs too, with their energy carriers, energy use per unit of activity and emission factors; shipments calculated with them refer to them by id.

```sh
sootcase ileap -company "Acme Logistics" -from 2025-01-01 -to 2025-12-31 \
  -operations examples/operations.json examples/shipments.csv > acme-ileap.json
```

iLEAP makes some properties mandatory that a calculation on default values can't fill: the energy carrier of a default value that doesn't name one (GLEC's rail "traction unknown", Clean Cargo trade lanes), a TTW value for GLEC's hub values, which are WTW only, and a TEU unit for values per container of no given size. Sootcase doesn't invent them: it leaves them out, lists each one in `gaps`, and sets `conformant` to `false`. Energy carriers are taken only from what a value states: GLEC road rows end in their fuel, GLEC rail rows name diesel or electric traction, GLEC's inland vessels, US rail and ship rows name their fuel, GLEC's European electric trucks give their electricity factor, and air freight factors are for jet fuel. Their emission factors per litre, kg or kWh are GLEC v3.3 Module 1's (DESNZ's for DESNZ rows), with the energy used per unit of activity (the intensity over the factor: 0.029 l of diesel per tonne-km for GLEC's 34–40 t truck, as GLEC's Table 8 gives), and only where they are the ones behind the value: the value's TTW share of WTW must match the fuel's (so GLEC's ship rows named HFO and MDO get Module 1's HFO (HSHFO) and MDO/MGO (VLSFO) factors, whose shares they have, and GLEC's Indian CNG trucks, whose share doesn't match GLEC's Indian CNG factor, get none). iLEAP's LNG and CNG are natural gas, so bio-LNG and biomethane have no carrier type. A TCE's emissions equal its transport activity times its TOC's intensity, per tonne-km; on sea and inland waterways, a container leg's TOC is per TEU-km, as iLEAP asks: with the TEU given, the TCE carries it (`packagingOrTrEqAmount`); for a shipment given in kg, the TEU is tonnes / 10 t per TEU (GLEC v3.3's average), stated in the ShipmentFootprint's `comment`, so TEU × distance × intensity equals the TCE. GLEC's container values are published per TEU-km, so their TOCs show GLEC's own figure. Bulk, tanker and general cargo stay per tonne-km. The load model's load factor is a share of DESNZ's "100% laden" payload, not of the vehicle's maximum legal load as iLEAP's `loadFactor` is, so it isn't given; the empty trip factor (empty km per loaded km) becomes iLEAP's `emptyDistanceFactor` (empty km over all km). Hub TCEs carry distance and transport activity 0, as iLEAP requires both. The company and the period aren't in a calculation, so they are inputs. This is the data model only: serving it to data recipients (the iLEAP REST API with its authentication) is not part of this repository. Sootcase is not iLEAP-approved; SFC's approval needs a prior GLEC approval.

## Scenarios (what-if)

`sootcase scenario shipments.csv plan.json` (or `POST /v1/scenario`) calculates the shipments as they are and with the plan's changes, with the same method, and shows both totals and the difference. Results are scenarios, not reported emissions; every value a change uses is given by you (with its source) or a default with its source, listed in the output.

```json
{"name": "2030", "changes": [
  {"type": "road_to_rail"},
  {"type": "electrify", "vehicle_types": ["hgv_rigid"], "kwh_per_tkm": 0.06, "country": "DEU", "source": "maker's data sheet"},
  {"type": "fuel_switch", "fuel": "hvo", "share": 0.5},
  {"type": "load", "vehicle_types": ["hgv_artic_33t"], "load_tonnes": 20, "empty_trip_factor": 0.15}
]}
```

| Change | What it does | Defaults (source) |
|---|---|---|
| `road_to_rail` | Road legs longer than `min_road_km` go by rail for `share` of the cargo; the rail part must be longer than `min_rail_km` in a straight line, with road legs to and from the nearest rail terminal on the network reachable by road (`terminal`: `nearest`, or `best_trip` for the calculator's usual choice), and each terminal handling counted with GLEC v3.3's intermodal terminal value per container. The place list can't tell which terminals handle containers or trailers | 300 km and 30% (EU Transport White Paper 2011: "30% of road freight over 300 km should shift to other modes … by 2030"); 100 km (Directive 92/106/EEC on combined transport, Art. 1) |
| `electrify` | Matching road legs (not those electric already, nor own intensities with TTW 0): no tank-to-wheel emissions, `kwh_per_tkm` × the `country`'s grid factor upstream | none: give `kwh_per_tkm`, `country` and `source` |
| `fuel_switch` | Matching diesel road legs use `fuel` (`hvo`, `b100`, `biomethane`, `biomethane_lng`, `cng`, `lng` or a dataset fuel id): energy from the leg's diesel emissions and DESNZ's diesel factor per kWh, × `energy_ratio`, × the fuel's factor per GJ (modelled, ISO 14083 7.2.4). Biofuel factors exclude biogenic CO2, which is given separately as `biogenic_co2_kg` (GLEC v3.3 p. 64) | `energy_ratio` 1 (same energy per tonne-km; an assumption, stated in the output) |
| `load` | The shipment's own matching road legs get `load_tonnes` or `load_factor`, and `empty_trip_factor` | none |

`vehicle_types` limits a change to those road vehicle types (empty: all road legs). `share` applies a change to that share of the cargo on each matching leg: emissions are (1 − share) × before + share × after. Changes apply in order; a later change works on what an earlier one left on diesel. The CSV is the same as for `batch`; up to 2,500 shipments per API request.

## Recommendations (route changes)

`sootcase recommend shipments.csv` (or `POST /v1/recommend`) looks for route changes that lower each shipment's emissions and calculates every alternative with the same method as the shipment. It lists those lower than now, best first, with totals per kind and per lane. Results are scenarios, not reported emissions.

| Kind | What it tries |
|---|---|
| `road_to_rail` | Road legs over `min_road_km` by rail, with road to and from the nearest rail terminal and a terminal handling at each end |
| `road_to_waterway` | The same legs by inland waterway (`waterway_vehicle`, default `container_barge`) |
| `road_to_short_sea` | The same legs by sea (`short_sea_vehicle`, default `roro`) |
| `air_to_sea`, `air_to_rail` | Each air leg, with the road legs next to it, as one sea or rail leg from where the cargo starts to where it ends |
| `other_port` | The large sea ports within `port_radius_km` of each port used now, with the leg on the land side going there |
| `fuller_loads` | The shipment's road vehicles at `load_tonnes` or `load_factor` (and `empty_trip_factor`, `load_vehicle`); only when you give a load |
| `larger_truck` | Same route, rigid trucks as articulated 34–40 t (GLEC default value) |
| `electric_truck` | Same route, the electric truck or van of the leg's own vehicle's size class (GLEC v3.3 Tables 10–11 Europe, 12 China, 13a India) |
| `bio_lng_truck` | Same route, bio-LNG articulated truck 34–40 t (GLEC v3.3 Table 8; Europe, South America, Oceania, Asia and Africa outside China and India) |

The three vehicle kinds change only road legs on a GLEC default value, and only those the new vehicle makes lower; the others stay as they are. A leg on a value for a cargo category (temperature-controlled, light, heavy, container) keeps it on the new vehicle (for temperature control GLEC's uplift, p. 106), or stays as it is. Route changes (and the scenario `road_to_rail`) keep a temperature-controlled or container category given by a leg's vehicle type too, for the new legs and the terminal handlings.

Kinds are grouped by the GLEC Framework's five reduction areas (v3.3, Section 2 Chapter 2, Figure 2, p. 67; results' `areas` and each option's `area`): optimize freight transport modes (the route changes), increase asset utilization (fuller loads), improve fleet energy efficiency (larger truck), reduce carbon content of energy (electric and bio-LNG trucks). The fifth, reduce freight transport demand, needs business data and has no kind.

Rules (defaults, with sources, all settable): road legs over 300 km (EU Transport White Paper 2011); the rail, waterway or sea part over 100 km in a straight line, road to and from a waterway or sea port within 150 km of it, and road to the nearest rail terminal (Council Directive 92/106/EEC, Article 1). Sea and waterway alternatives need their networks loaded.

Not taken into account (also in every result): transit times and costs; whether a service runs on the lane; terminal equipment; combining shipments (the CSV has no dates). New rail, waterway and sea legs run between rail terminals or ports, with road to and from the nearest one (Directive 92/106/EEC), and each terminal handling this adds counts GLEC v3.3's intermodal terminal value per container (Table 3; containers = TEU given, or tonnes ÷ GLEC's tonnes per TEU); airports, Ro-Ro and bulk terminals have no GLEC value and are not counted. Up to 1,000 shipments per API request; shipments with the same legs are calculated once and scaled by weight.

## Inputs

**Biogenic CO2.** Fuels with DESNZ's "outside of scopes" factor (biofuels, and the biofuel share of average diesel and petrol) carry `biogenic_co2_kg_per_unit`. A leg given as measured fuel reports `biogenic_co2_kg`, and results, reports and the batch CSV (`biogenic_co2_kg`) sum it, separately and not in the totals, as the GLEC Framework v3.3 asks (p. 64). Fleet-average vehicle factors don't give it.

**Weight or containers.** Give `weight_kg`, or `teu` plus either `teu_net_tonnes` (net cargo tonnes per TEU) or `container_load`, a profile name from the dataset's `container_loads`. The default dataset has GLEC's: `average` 10 t, `light` 6 t, `heavy` 14.5 t per TEU (GLEC Framework v3.3, Section 1 Chapter 2, for when the mass is known only in TEU); `teu` alone uses `average`. Results show the `weight_kg` used, its `weight_basis` and the `container_load` used. Container tare weight is not added.

**Cargo type.** `cargo_type` on the shipment (or a leg) is one of GLEC v3.3's cargo or load categories: `container`, `temperature_controlled`, `light`, `heavy`, and for European rail `cars`, `chemicals`, `coal_steel`, `building_materials`, `manufactured_products`, `cereals`, `truck_trailer_on_train`, `trailer_on_train` (`average` is the default). It picks GLEC's value for that cargo only where GLEC has one for the leg's own vehicle: the container row of the same truck, the European diesel or electric train for that commodity, the reefer factor of the container trade lane, GLEC's +12% (+15% for vans) on a truck or train for temperature control, the temperature-controlled intermodal terminal. Otherwise the vehicle's own value is kept and the leg's note says so; it never changes the vehicle's size, and it doesn't apply to legs with measured fuel, a load or energy use. The dataset lists them in `cargo_types`, with `cargo_variants` and `hub_cargo_variants`.

**JSON** — see [`examples/cph-rotterdam.json`](examples/cph-rotterdam.json) and the [OpenAPI spec](internal/api/openapi.yaml).

**CSV** — one row per leg or hub stop, grouped by `shipment_id`. Separated by commas, or by semicolons or tabs when the header row has those and no comma; a semicolon file may use decimal commas (`12,5`), as spreadsheets save CSV in many countries; a dot between groups of three digits (`12.000`, not `0.500` or a coordinate) is refused there, as it could be a thousands separator. Columns (any order):

| Column | Use |
|---|---|
| `shipment_id` | required |
| `weight_kg`, or `teu` with `teu_net_tonnes` / `container_load` | cargo; can be on the first row only |
| `cargo_type` | optional: GLEC cargo or load category (see above) |
| `leg_cargo_type` | optional: a leg's own cargo type, overriding the shipment's for that leg |
| `leg_id`, `mode`, `vehicle_type`, `distance_km`, `distance_type` | leg |
| `from_lat`, `from_lon`, `to_lat`, `to_lon` | leg, when `distance_km` is empty |
| `from_code`, `to_code` | leg, instead of coordinates: a UN/LOCODE (`NLRTM`) or IATA airport code (`CPH`); an airport's UN/LOCODE (`CNSHA`, Shanghai Hongqiao) works too |
| `fuel`, `fuel_amount`, `vehicle_tonne_km` | leg, fuel method |
| `load_tonnes` or `load_factor`, `empty_trip_factor` | leg, load model |
| `repositioning_km` | leg, trucks: empty km for this trip |
| `energy_kwh_per_tkm`, `country` | leg, energy method |
| `own_wtw_g_per_tkm`, `own_ttw_g_per_tkm`, `own_factor_source`, `own_distance_basis` | leg, the carrier's or your own intensity (primary data) |
| `vessel_imo` | sea leg, the ship's IMO number: its own intensity from its EU MRV report (primary data) |
| `fuel_unit`, `fuel_wtw_kg_per_unit`, `fuel_ttw_kg_per_unit`, `fuel_factor_source`, `fuel_biogenic_co2_kg_per_unit` | leg with `fuel`, the supplier's emission factor |
| `hub_id`, `hub_type`, `hub_containers` | hub stop (row is a hub when `hub_type` is set; a hub row with leg cells filled is refused); containers for per-container hub types only |

A bad row fails only its shipment; the rest still calculate. Only failures caused by the data are final: when a shipment fails because a routing service didn't answer (unreachable, timed out, overloaded or restarting), it is tried again after 1 s and 3 s. If it still fails, it is marked `retryable` (batch results, reports' `retryable_failed`, HTTP 503 with `Retry-After` for a single shipment), so you know to send it again rather than fix it.

`batch` streams: it reads one shipment at a time and calculates in parallel (`-workers`, default one per CPU), writing results in input order. Memory stays flat — a million rows used about 50 MB. This needs each shipment's rows next to each other (sorted or grouped by `shipment_id`); split-up shipments are reported per shipment. For unsorted files use `-ungrouped`, which loads the whole file.

## Web page

`sootcase serve` also serves a page at `/`: enter a shipment leg by leg, picking each leg's start and end by name or code (cities, ports, rail and road terminals, airports; the list follows the mode), and see its emissions, a bar of each leg's share split into vehicle and fuel-supply emissions, and for every number the distance method, calculation method, data type and factor source. It opens with a worked example. The examples leave their distances to the server's routers, so the page opens with the first one the server can route (with `docker compose up` and its Denmark map: Copenhagen to Aarhus); without any routing, enter each leg's distance in km.

Each leg takes one way of calculating at a time: a default value for the vehicle, the truck's load and empty running, measured fuel, the carrier's own intensity, or electricity used. Vehicles, fuels and their units, and grid countries are chosen from lists the server's dataset fills.

Below it, **Report** takes a shipments CSV (the `batch` columns), an organisation and a period, and shows the [report](#report-over-many-shipments): totals, modes, hubs, energy carriers, data quality, notes. Download it as Markdown or JSON, each shipment's full calculation as CSV (a row per leg and hub: distance and how it was found, method, data type, emissions, factor source, notes on added legs) or JSON, and the shipments in the [iLEAP data model](#ileap-export) (JSON), all from the one calculation. **Scenarios** below it runs the same file through the [what-if changes](#scenarios-what-if). `POST /v1/report` takes the CSV directly with `Content-Type: text/csv`, report details in the query (`?organisation=...&period_from=...`).

**Check the calculation.** Under each result, "Check the calculation step by step" lays out every step: the cargo mass, each leg's distance and how it was found, the transport activity, the intensity (the factor and its source, the load model's per-km values, the DAF, the fuel or electricity used) and the emissions, then the total and the data quality. Each step shows its arithmetic with the numbers used, and the GLEC Framework v3.3 page and ISO 14083:2023 clause it follows (the clause numbers are those GLEC lists in its "ISO References" boxes), so someone who knows the methods can redo it by hand. Download it as Markdown, or print it to PDF. The API gives the same with `POST /v1/calculate?explain=true`.

Each calculation also shows the legs on a map: the route as routed (road, rail, river, sea), or a dashed straight line where the distance was given or estimated. The map uses the bundled Leaflet and OpenStreetMap's tiles; everything else on the page works offline (no external scripts or fonts), in light or dark mode.

## Streaming (Kafka and pipes)

`sootcase stream` reads one shipment JSON per line and writes one result per line, in input order:

```sh
kcat -C -b broker:9092 -t shipments -u -q -o end \
  | sootcase stream \
  | kcat -P -b broker:9092 -t shipment-emissions
```

Each output line is `{"line": n, "shipment_id": "...", "result": {...}}`, or `{"line": n, "shipment_id": "...", "error": "..."}` for a message that's invalid or can't be calculated; bad messages never stop the stream. Unknown fields are rejected, so a misspelt field can't silently change a result. Output is flushed every 100 ms (`-flush`), so results flow while input is idle. On SIGINT/SIGTERM it flushes what's done and exits; results still in flight are dropped, so pair it with at-least-once consumption. Throughput: about 60,000 shipments/s on 2 cores in 15 MB of memory.

## API

| Method | Path | |
|---|---|---|
| `POST` | `/v1/calculate` | one shipment; `?explain=true` adds the step-by-step calculation sheet (`explanation`); `?path=true` adds each leg's route as GeoJSON `[lon, lat]` points (`legs[].path`): `true`/`simplified` (a few dozen points), `detailed` (at most 1,000) or `full` (every point); `?country_km=true` adds each road and rail leg's km by country (`legs[].country_km`, ISO 3166-1 alpha-2, `XK` for Kosovo, Natural Earth's three-letter code for the few areas without one; ferry km stay in `route_parts_km`), and in Belgium by region (`legs[].region_km`: `BE-VLG`, `BE-WAL`, `BE-BRU`, ISO 3166-2; from Statbel's statistical sectors, CC BY 4.0), and (since v0.16.0) the leg by country in route order (`legs[].country_sections`: `country`, `from_km`, `to_km` along the leg from 0 to `distance_km`; a ferry crossing is its own section with `ferry: true` and `country: ""`; a country entered twice has two sections, which add up to its `country_km`; in Germany and Belgium each section has `regions` the same way, Germany's 16 states from Natural Earth's 1:10m admin-1, public domain; no extra routing, the same with or without `path`); `?alternatives=2`…`5` (since v0.14.0) adds other routes per routed road leg (`legs[].alternatives`, each calculated like the leg's own route, with `id`, `summary` of main roads and ferries, and `duration_h`; see [Alternative routes](#alternative-routes)); `?avoid=ferries` (since v0.14.0) routes road legs on land only, refusing a leg with no land route; a leg's `vehicle` (since v0.15.0) routes it on roads that truck may use and adds `legs[].restrictions` (see [Truck restrictions](#truck-restrictions)) |
| `POST` | `/v1/calculate/batch` | `{"shipments": [...]}`, up to 10,000; `?country_km=true` as for one shipment |
| `POST` | `/v1/ileap` | the shipments as iLEAP ShipmentFootprints with their TOCs and HOCs (`company`, `company_ids`, `period_from`, `period_to`, `shipments`), and the `gaps` iLEAP requires that the data lacks |
| `POST` | `/v1/ileap/operations` | an operator's measured data (`operations`, as for `sootcase toc`) as iLEAP TOCs and HOCs |
| `POST` | `/v1/scenario` | the shipments now and with a plan's changes (`{"shipments", "plan"}`, or CSV with `?plan=`); see [Scenarios](#scenarios-what-if) |
| `POST` | `/v1/recommend` | route changes that lower each shipment's emissions (`{"shipments", "settings"}`, or CSV with `?settings=`); see [Recommendations](#recommendations-route-changes) |
| `POST` | `/v1/report` | `{"organisation", "period_from", "period_to", "shipments": [...]}`, JSON or `?format=md`; with `?results=true`, `?country_km=true` as for one shipment |
| `GET` | `/v1/places?q=rotterdam&kind=port` | find places by name, UN/LOCODE or IATA code |
| `GET` | `/v1/factors` | loaded dataset |
| `GET` | `/openapi.yaml` | spec |
| `GET` | `/healthz` | liveness |
| `GET` | `/` | web page |

### Alternative routes

`POST /v1/calculate?alternatives=N` (N from 1 to 5; since v0.14.0) looks for up to N routes per routed road leg, its own included, for comparing them (e.g. their tolls and fares). Every routed road leg of a single calculation has `summary` (since v0.18.0, with or without this parameter; in batches, reports, scenarios and recommendations a leg whose km came from an OSRM distance table, for speed, has neither: its main roads by reference, in the order driven, each one the route drives at least 20 km and 5% of its length on, at most 8, and its ferry crossings with their names, ports and km, from OpenStreetMap) and `duration_h` (the router's driving time with ferry time, at a heavy truck's speeds: each road's car speed, at most a 40 t articulated truck's legal limit there, from the road's own truck limit or the country's default for that kind of road; routes are the same as without it; see `deploy/truck.lua` and `tools/hgvspeeds`). With N above 1 it also has `alternatives`: the other routes, each with the fields of a leg result, calculated exactly like the leg's own route, an `id` (`alt1`, `alt2`, …) and its own `summary` and `duration_h`. A leg with measured fuel gets none (the fuel was burnt on the route driven; its note says so). Which routes count:

- no longer than 1.5 × the leg's route;
- two routes sharing 80% or more of their length are one route, unless they cross different ferries;
- a route with a ferry gets the best land-only route among its alternatives; a land-only route gets a ferry route when the router offers one; each other set of ferry crossings gets its best route; the rest go by the router's cost (OSRM's weight), and the chosen are listed in that order;
- fewer come back when there are fewer different routes, and the same request on the same map gives the same routes.

The shipment's totals stay those of each leg's own route. `alternatives=1`, or no parameter, adds no other routes. `avoid=ferries` routes road legs on land only (OSRM's `exclude=ferry`; a leg without a land route is refused, 422) and combines with `alternatives`. Road legs routed across two routing regions have no alternatives. The OSRM server needs `--max-alternatives 5` for five routes (its default allows 3, and Sootcase then asks for 3).

### Truck restrictions

A road leg can say what truck drives it (since v0.15.0), so that its route keeps to roads that truck may use:

```json
"vehicle": {"height_m": 4.0, "width_m": 2.55, "length_m": 16.5, "gross_weight_kg": 40000,
            "axle_load_kg": 11500, "axles": 5, "trailer": "semi", "tunnel_code": "D"}
```

Every field is optional, and `"vehicle": {}` routes exactly like no vehicle; `vehicle_type` still picks the emission factors. A value out of range (height 1.5–5.0 m, width 1.5–3.5 m, length 4–30 m, gross weight 3,500–60,000 kg, axle load 1,000–15,000 kg, axles 2–12, trailer `none`, `semi` or `drawbar`, tunnel code B–E) is refused with HTTP 400 naming the field.

The road router ([`deploy/truck.lua`](deploy/truck.lua)) sorts roads into classes from their OpenStreetMap tags when its data is built, and a leg with a vehicle leaves the classes out (OSRM's `exclude`). OSRM allows 7 classes and 6 combinations of them to leave out, so routing is built for one truck profile: Directive 96/53/EC's limits, with the refrigerated width and the road-train length.

| Left out for every vehicle | OpenStreetMap tags |
|---|---|
| roads closed to trucks | `hgv=no`, `hgv=destination`, `hgv=delivery` |
| lower than 4.0 m | `maxheight`, `maxheight:physical` below 4.0 m |
| narrower than 2.60 m | `maxwidth`, `maxwidth:physical` below 2.60 m |
| shorter than 18.75 m | `maxlength`, `maxlength:hgv` below 18.75 m |
| lighter than 40 t | `maxweight`, `maxweight:hgv`, `maxweightrating(:hgv)` below 40 t |
| lighter than 11.5 t per axle | `maxaxleload`, `maxaxleload:hgv` below 11.5 t |
| **With dangerous goods** | |
| tunnels barring the load's code | `hazmat:B=no` … `hazmat:E=no` for tunnel code B … E (OpenStreetMap tags every code a tunnel bars); `hazmat=no`. Codes B and C share one class, so a code C load is routed as code B (it also avoids tunnels that bar only code B) |

So any truck within those limits gets roads it may use; a smaller or lighter one gets the same roads (a road it could use may be left out), and one beyond them (e.g. 4.2 m high or 44 t) is refused with HTTP 422, as the router has no profile for it. `hazmat: true` without a code leaves out `hazmat=no` roads and code E tunnels. `:forward` and `:backward` limits count for their direction, `:conditional` limits count as always on, values in feet and inches (`13'6"`), cm, kg, lbs or short tons (`st`) are converted, and `default`, `below_default`, `none` and the like put no limit. Ferries are never left out by these (a ship's own rules aren't in the map). Limits tagged on nodes (a `barrier=height_restrictor`) can't be classes: only the car profile's own 2.0 m check applies to them.

- **A stop on a road the truck may not use** (e.g. a street signed `hgv=destination`, or a dead end behind a low bridge): the route starts or ends on the nearest road it may use, and a `warnings` entry (`truck_stop_moved`) says so and how far.
- **No route keeps to the limits:** HTTP 422 naming the leg and what every route uses, e.g. `leg "road": no route for this vehicle: every route uses tunnels closed to tunnel code D`.
- Each road leg routed with a vehicle has `restrictions`: the vehicle's fields as read, `routed_for` (the limits the roads were chosen for) and `excluded` (the router's classes).
- `vehicle` combines with `alternatives` (every route keeps to the limits; the same rules choose among them) and with `avoid=ferries`, except with dangerous goods: no class combination is left for a tunnel code without ferries, so that is refused (422), and a dangerous-goods leg whose route has a ferry gets no land-only alternative.
- A route joined across two routing regions keeps to the limits on both halves; the crossing point is chosen without them.
- **The road data must be built with `deploy/truck.lua`** (`docker compose up` does that since v0.15.1, and rebuilds data made with another profile). On data built with `/opt/car.lua`, a leg with a vehicle gets HTTP 422 "this server's road routing has no truck data".
- **OSRM 26.6.0 to 26.8.0 can mix up exclusions** ([Project-OSRM/osrm-backend#7817](https://github.com/Project-OSRM/osrm-backend/issues/7817)): its MLD path-unpacking cache doesn't separate requests by excluded classes, so once a router has served requests with different exclusions (with or without a vehicle, or `avoid=ferries`), a route can use roads its vehicle may not, and plain routes can change slightly. A freshly started router, or one that only ever gets one kind of request, is right. It is fixed in OSRM's master (#7818, 24 November 2026) but not yet in a release; until one is out, run a build of 26.8.0 that never creates that cache (sootcase.org does), or restart the router after mixed traffic.
- A vehicle on a leg with a given `distance_km` changes nothing (the leg isn't routed), and the leg's `note` says so. Road legs added to join legs up (`add_road_legs`) are routed without a vehicle.
- Speed: a route with a vehicle asks the router once more for each end farther than 50 m from the road it starts or ends on (to see whether the stop was moved), and, when no route is found, once per class left out (to say which one blocks).

A leg's `from` and `to` can be a code instead of coordinates: `{"code": "NLRTM"}` (UN/LOCODE) or `{"code": "CPH"}` (IATA); in CSV, `from_code` and `to_code`. The place list is embedded (about 180,000 places: GeoNames cities of 5,000 people or more, UN/LOCODE transport locations with coordinates, airports with IATA codes) and rebuilt monthly by `tools/gazetteer`; searches need no outside service.

Protections for running it on a network: at most `-max-concurrent` calculation requests at once (default 4 × CPUs; more get `503` with `Retry-After`), a `-request-timeout` per request (default 30 s, then `504`), `-max-legs` per shipment (default 100), big batches taking turns (batches and reports of `-big-batch` shipments or more, default 1,000, run `-big-concurrent` at a time, default 2; the rest wait in line, first come first served), at most 32 requests at a time to each OSRM server (the rest wait instead of timing out), 10 MiB bodies, 10,000 shipments per batch, panics answered with `500` without taking the server down, and `nosniff`/`no-store` headers. There's no authentication: put it behind your own gateway if it faces the internet.

## Factor datasets

`-factors` (or `SOOTCASE_FACTORS`) takes an embedded dataset name or a JSON file, or several separated by commas to layer them: `-factors desnz-2026,my-hubs.json`. Layers are combined; defining the same factor twice is an error, so nothing is silently overridden. The exceptions are a short alias (such as `container_ship`) or a DAF defined again: it is then the later dataset's.

| Dataset | What |
|---|---|
| `glec-3.3` | GLEC Framework v3.3 default values (Section 3 Module 2) and refrigerant GWPs (Module 3, Table 2), built by `tools/glec/build.py` |
| `desnz-2026` | UK government GHG conversion factors 2026, imported from the official flat file |
| `nl-iww-2026` | Inland waterway factors from the Dutch [CO2 emission factor list](https://www.co2emissiefactoren.nl/) 2026 (CE Delft STREAM 2020) |
| `eu-mrv-2025` | Container ship factors from EU MRV data for 2025, published by EMSA |
| `sample` | Placeholder values, for tests only |

The default is `desnz-2026,nl-iww-2026,eu-mrv-2025,glec-3.3`: GLEC's aliases come last, so they win; the other datasets' vehicle types stay available by their full ids.

A dataset is JSON with `legs` (g CO2e/tkm), `hubs` (g CO2e/t or per container), `fuels` (kg CO2e/unit) and optional `load_models`, `dafs`, `distance_adjustments`, `vehicle_aliases`, `fuel_aliases`, `fuel_regions`, `regions`, `container_loads`, `cargo_types`, `cargo_variants`, `hub_cargo_variants` and `refrigerants`, each factor with its source and year, and a TTW/WTT split where the source gives one. See [`sample.json`](pkg/factors/data/sample.json) for the shape.

**Vehicle types and fuel ids** follow the source's labels, e.g. `hgv_refrigerated_all_diesel/articulated_33t/100pct_laden` or `liquid_fuels/marine_gas_oil/tonnes`. Run `sootcase factors` to list them. Common ones have short aliases; results always show the full id used:

| Mode | Aliases |
|---|---|
| road | `hgv`, `hgv_rigid`, `hgv_artic`, `hgv_artic_33t`, `hgv_reefer`, `van`, `truck_urban` (GLEC, by region), `van_electric`, `truck_electric` (GLEC: Europe × GLEC's European electricity, China, India; elsewhere refused), `truck_bio_lng` (GLEC artic 34–40 t bio-LNG; Europe, South America, Asia, Africa) |
| rail | `freight_train` (GLEC, by region), `freight_train_diesel`, `freight_train_electric` (GLEC Europe), `freight_train_reefer` (GLEC +12%; not for North America) |
| sea | `container_ship`, `container_ship_reefer` (GLEC, by trade lane), `container_ship_short_sea`, `container_ship_deep_sea` (EU MRV), `bulk_carrier`, `general_cargo`, `roro`, `ropax` (DESNZ) |
| air | `air_freight` (GLEC, aircraft type unknown; short-haul under 1,500 km; within India GLEC's Indian value), `air_freighter`, `air_belly` |
| inland_waterway | `barge` (GLEC motor vessel 85–110 m), `container_barge` (GLEC container vessel 110 m) |
| fuel (per litre) | `diesel`, `diesel_mineral`, `petrol`, `hvo`, `jet_fuel` (GLEC Module 1, by region: Europe, North America, China, India), `marine_gas_oil`, `marine_fuel_oil` (DESNZ) |

**GLEC v3.3 regions and trade lanes.** A regional alias looks at the country of both ends of the leg (from the place list): when both are in the same GLEC region it uses that region's value, otherwise the alias's default (Europe and South America). Road: North America (SmartWay, US and Canada), China, India, Asia (except China and India) and Africa (GLEC's +13% for vans, +22% for heavier vehicles on the Europe and South America values), Europe and South America (with Mexico, Central America and the Caribbean; also used for Oceania, which GLEC doesn't cover). The aliases use GLEC's "starting point" for the vehicle class in each region (e.g. 125 g CO2e/t-km WTW for HGVs in Europe); North America has none in GLEC, so SmartWay TL/Dry Van. `hgv_reefer` adds GLEC's +12% for temperature-controlled freight. GLEC road values include its +5% distance conversion, so they are per shortest feasible distance. `container_ship` picks the Clean Cargo trade lane (GLEC Tables 18–19) from the zones of the two ports (North Europe, Mediterranean/Black Sea, NE Asia, SE Asia, Middle East/India, Africa, North America EC/Gulf and WC, South America, Oceania; the country lists are Sootcase's), per TEU-km ÷ 10 t per TEU, GLEC's average; a shipment given in TEU is calculated per TEU-km as published (TEU × km × the value, GLEC's example on p. 134), whatever its net tonnes per TEU (`factor_tonnes` on the leg). A leg's note says which region or lane was used. With a load given, the road aliases keep DESNZ's load models. GLEC values without a vehicle-size-free default (non-container ships, Ro-Ro, RoPax) are available by full id (`glec/sea/bulk_carrier/35000-59999_dwt/vlsfo`), and their aliases stay on DESNZ for now.

**Inland waterways** (`nl-iww-2026`): three bulk vessel classes (`barge_bulk_small`/`medium`/`large`, 300 t to 11,000 t) and four container vessels (`barge_container_40teu`, `96teu`, `208teu`, `348teu`). Factors are per *actual* tonne-km and include sailing empty. Give coordinates with [waterway routing](#inland-waterway-routing) set up, or the river distance as `distance_km`; a shortest feasible distance (`distance_type: sfd`) is used as is, since GLEC needs no DAF for inland waterways. Without routing, a leg with only coordinates is refused: a straight line would undercount a river route, and there's no default correction for it. Source: www.co2emissiefactoren.nl, free to use with attribution.

**Container ships** (`eu-mrv-2025`): from what container ships calling at EU ports reported for 2025 under the EU MRV regulation (Regulation (EU) 2015/757): fuel, CO2e and transport work (cargo mass × distance actually sailed), per ship, as published by the European Maritime Safety Agency ([THETIS-MRV](https://mrv.emsa.europa.eu/#public/emission-report); reproduction authorised with acknowledgement of the source). Ships that emit at least half their voyage CO2 between EU ports count as short-sea (380 ships), the rest as deep-sea (1,848 ships); each factor is its fleet's total CO2e divided by its total transport work, so big ships weigh in by the work they do. Well-to-tank is the fuel they reported × DESNZ's marine fuel oil well-to-tank. Factors are per *actual* tonne-km, so a routed sea distance gets the GLEC sea DAF (× 1.15). In this dataset, `container_ship` means the short-sea factor on legs under 2,000 km and the deep-sea factor from 2,000 km (Sootcase's threshold, not a standard's); in the default layering GLEC's `container_ship` (trade lanes) wins, and `container_ship_short_sea` or `container_ship_deep_sea` choose the EU MRV factors. DESNZ's container ship factors by size stay available by their full ids (e.g. `cargo_ship/container_ship/8000_teu`). Rebuilt by `tools/mrv`.

**A ship's own values** (`vessel_imo` on a sea leg; `GET /v1/vessels?q=` finds ships by name or IMO number): the same EU MRV 2025 publication per ship, for the 10,922 cargo ships (container ships, bulk carriers, tankers, general cargo, ro-ro and vehicle carriers, gas carriers, reefers) with a full-year report whose transport work is cargo mass × distance (`pkg/vessels`, built by `tools/mrv -ships`). The leg takes that ship's TTW (all the CO2e it reported ÷ its transport work) and WTT (its fuel × DESNZ's marine fuel oil well-to-tank) per actual tonne-km, so a routed sea distance gets the GLEC sea DAF (× 1.15); its data type is primary: a year of that ship's operation (GLEC Framework v3.3, pp. 25 and 50: vessel-based categorization). Ships differ a lot: container ships carrying 60,000 t or more on average have a middle half between 4.8 and 7.0 g CO2e per tonne-km well-to-wheel, and short-sea container ships run from 9.9 g (a tenth of them below) to 39.7 g (a tenth above). A ship with no report in the list (one that never calls at EU ports, or reports none that year) takes the leg's `vehicle_type` default value with a `factor_note`; without `vehicle_type`, the leg is refused. Limits: a ship's value is its yearly average over its EU-related voyages, not the voyage at hand; the publication comes out about a year after the year it covers; LNG- and methanol-fuelled ships get the fuel oil well-to-tank too.

Why: DESNZ's container ship factors (about 20 g CO2e per tonne-km on average, 15.5 g for the largest ships) gave Shanghai → Hamburg about 2.4× the highest of six calculators compared in Schramm & Lehner (2024); the deep-sea factor from EU MRV is in their range.

**Notes on the data:**
- Air freight comes `with_rf` and `without_rf` (radiative forcing). ISO 14083 reports without RF.
- Hub factors come from GLEC v3.3 Table 3 (GILA project; Fraunhofer IML, Politecnico di Milano, GreenRouter): `transshipment`, `storage_transshipment`, `warehouse`, `liquid_bulk_terminal`, and for all but the warehouse `_mixed` for mixed ambient and temperature-controlled sites (kg CO2e per tonne; sample sizes in the source); `intermodal_terminal` and `intermodal_terminal_temperature_controlled` are per container handled: give the hub's `containers` (CSV `hub_containers`). Add your own as a layer:

  ```json
  {"name": "my-hubs", "note": "where these values come from",
   "hubs": [{"hub_type": "my_dc", "wtw_g_per_tonne": 0, "source": "…", "year": 2026}]}
  ```
- Air factors are marked as great-circle based and road factors as actual-distance based; the GLEC default DAFs above are added. DESNZ sea factors (from IMO 2009) state no distance basis, so no DAF applies to them; GLEC's own sea default values include +15%.
- GLEC default values: Smart Freight Centre. Global Logistics Emissions Council Framework for Logistics Emissions Accounting and Reporting; v3.3 edition, revised and updated (October 2026). ISBN 978-90-833629-0-8. Used with the permission of Smart Freight Centre, which is acknowledged as the source; no affiliation or endorsement is implied. GLEC Module 1 fuels: `glec/fuel/<eu|na|cn|in|marine|air>/<fuel>/<kg|t|l>` (per litre with GLEC's density; marine per kg or tonne), the biofuel blends (`diesel_b7`, `gasoline_e10`, `diesel_hvo20`, …; GLEC gives no biogenic CO2 for them), biogenic CO2 where GLEC gives it. `diesel` is GLEC's 100% diesel; a blend by its id. Electric trucks use GLEC's European average electricity (92.8 g CO2e/MJ, the only one GLEC confirms includes infrastructure as ISO 14083 asks); the charging country's own mix is more exact through `energy_kwh_per_tkm` with `country`.

**Updating DESNZ** each year: download the "flat file" from [gov.uk](https://www.gov.uk/government/collections/government-conversion-factors-for-company-reporting) and run

```sh
sootcase import-desnz -o pkg/factors/data/desnz-2027.json ghg-conversion-factors-2027-flat-format.xlsx
```

It reports how many rows it imported, skipped as blank, or couldn't match to a well-to-tank factor.

**Updating grid intensities**: `sootcase import-grid -o pkg/factors/data/grid/ember-owid.json owid-energy-data.csv`, with the CSV from [owid/energy-data](https://github.com/owid/energy-data).

**World road routing on one server.** A road graph of the whole planet needs more memory than a 256 GB server has. `-osrm-regions` (or `$SOOTCASE_OSRM_REGIONS`) takes several OSRM servers, each built for an overlapping part of the world, as `name=url@minlon,minlat,maxlon,maxlat;...`; each road leg is routed by the smallest region that holds both its ends. When no region holds both (Shanghai to Hamburg with Asia and Europe built separately), the leg is joined where the two regions overlap: any road between them crosses that overlap, so Sootcase tries points along it (every 0.5°, then every 0.05° near the best), snapped to the road network, and routes the two halves through the best one. The result matches one graph of both regions to within a few kilometres. Regions that don't overlap aren't joined, and the leg is reported as an error.

## Performance

Measured with [`tools/loadtest`](tools/loadtest/main.go) against `sootcase serve` with the default datasets, the server pinned to **one CPU core** and the load generator to another (Go 1.24.7, Linux, Intel Xeon 2.1 GHz cloud VM, 10 November 2026). Each shipment has a road and a sea leg between random points in Europe with the distance given, so this is the calculation alone; routing adds its own time.

| Request | Concurrent | Throughput | Latency p50 / p99 |
|---|---:|---:|---:|
| `/v1/calculate`, one shipment | 1 | 4,900 req/s | 0.18 / 0.44 ms |
| `/v1/calculate`, one shipment | 32 | 11,500 req/s | 2.4 / 10.6 ms |
| `/v1/calculate/batch`, 100 shipments | 4 | 17,000 shipments/s | 20 / 76 ms |
| `/v1/calculate/batch`, 1,000 shipments | 4 | 10,200 shipments/s | 391 / 624 ms |
| `/v1/report`, 1,000 shipments | 4 | 12,100 shipments/s | 320 / 504 ms |

The 1,000-shipment runs send a million different coordinates, more than the server remembers the country of (100,000), so they also measure finding each point's country. Throughput scales with cores. Under overload (32 concurrent 1,000-shipment batches on one core) requests beyond `-max-concurrent` got an immediate `503` with `Retry-After` and throughput held at 10,400 shipments/s. The server takes about 190 MB of memory at rest (most of it the place list) and was at 340 MB after these runs. To run it yourself:

```sh
sootcase serve &
go run ./tools/loadtest -kind calc -c 32 -d 20s
go run ./tools/loadtest -kind batch -batch 1000 -c 4 -d 20s
```

## Layout

| Path | What |
|---|---|
| `pkg/calc` | Domain model and calculation. Stdlib only. |
| `pkg/factors` | Factor datasets, embedded or from file. |
| `pkg/distance` | Great-circle with per-mode adjustment, OSRM road and waterway routing, maritime network routing. |
| `pkg/report` | ISO 14083 style reports over many shipments. |
| `pkg/csvio` | CSV input (in-memory or streaming) and output. |
| `pkg/batch` | Parallel, ordered, bounded-memory batch processing. |
| `pkg/ndjson` | Newline-delimited JSON input and output for streaming. |
| `pkg/toc` | Transport and hub operation categories from operational data. |
| `pkg/ileap` | Results and operation categories in the iLEAP data model, with what iLEAP requires that the data lacks. |
| `pkg/explain` | The step-by-step calculation sheet, with the GLEC page and ISO 14083 clause of each step. |
| `pkg/borders` | Country (and Belgian region or German state) of a point or route line, for km by country and the route's countries in order. Embedded Natural Earth and Statbel data. |
| `pkg/places` | Place search and location codes (embedded GeoNames, UN/LOCODE, OurAirports). |
| `internal/desnz` | DESNZ flat-file importer. |
| `internal/xlsx` | Minimal stdlib-only .xlsx reader. |
| `internal/grid` | Grid intensity importer (Our World in Data / Ember). |
| `internal/api` | HTTP handlers and OpenAPI spec. |
| `cmd/sootcase` | CLI. |
| `pkg/scenario` | What-if comparisons: the same shipments with changed inputs. |
| `pkg/recommend` | Route changes that lower emissions: alternatives per shipment, calculated with the same method. |
| `tools/loadtest` | Load generator for a running server. |
| `tools/gazetteer` | Builds the embedded place list. |
| `tools/glec` | Builds the GLEC v3.3 dataset from the transcribed tables (`build.py`) and checks every value against the PDF (`check.py`). Where a table's printed WTW isn't its printed WTT + TTW (the columns are rounded separately; 86 rows), the total is GLEC's printed WTW and WTT is taken as WTW − TTW, as for the Module 1 fuels; the source text says so. |
| `tools/mrv` | Builds the EU MRV container ship dataset and each cargo ship's own values (`-ships`) from EMSA's data. |
| `tools/borders` | Builds the embedded country and Belgian region borders. |
| `tools/osrmbench` | Measures an OSRM server's throughput. |

## Roadmap

- [x] Intensity and fuel-based methods, hubs
- [x] Factor datasets (embedded + file)
- [x] Great-circle distance
- [x] CLI: `calc`, `batch`, `serve`, `factors`
- [x] HTTP API + OpenAPI
- [x] CI, GoReleaser, Docker image
- [x] Real dataset: UK DESNZ 2026, with importer for future years
- [x] Dataset-level distance adjustments
- [x] GLEC v3.3 worked examples as golden tests (Module 4: road, hybrid fleet, air, bulk sea, hub)
- [x] GLEC v3.3 default values: regional road, rail and air, container trade lanes, hubs
- [x] Short aliases for common vehicle types and fuels
- [x] OSRM road routing
- [x] Sea routing on a maritime network (SeaRoute)
- [x] GLEC distance types and DAFs (air: actual − 95 km → great-circle; road: × 1.05; sea: × 1.15)
- [x] Containers in TEU
- [x] Truck load model (load factor, empty trip factor)
- [x] Electricity by country (213 grids) for electric rail and trucks
- [x] Dataset layering (e.g. DESNZ + your own hub factors)
- [x] Bundled hub / warehouse factors (GLEC v3.3 Table 3, with Smart Freight Centre's permission)
- [x] Web page for `sootcase serve`
- [x] Streaming, parallel batch
- [x] NDJSON stream mode for pipes and Kafka
- [x] Input validation, fuzzing of every parser in CI, API limits
- [x] Docker Compose with OSRM and the sea network
- [x] Transport and hub operation categories from your own data
- [x] Package docs and runnable examples
- [x] Bundled inland waterway factors (Dutch CO2 emission factor list)
- [x] Inland waterway routing (OSRM barge profile on OpenStreetMap)
- [x] ISO 14083 style reports (`sootcase report`, `/v1/report`)
- [x] What-if scenarios (`sootcase scenario`, `/v1/scenario`): road to rail, electric trucks, other fuels, loads
- [x] Recommendations (`sootcase recommend`, `/v1/recommend`): road to rail, waterway or short sea, air to sea or rail, other ports, fuller loads
- [x] Terminal handlings in recommendations and scenarios: new rail, waterway and sea legs between terminals, GLEC v3.3 intermodal terminal value per container
- [x] Missing road legs: gaps between legs, first and last mile to ports, rail terminals and airports
- [x] Cargo-type presets (GLEC v3.3's cargo and load categories)
- [x] iLEAP data model export (ShipmentFootprints, TCEs, TOCs, HOCs), with gaps listed instead of invented

## Releasing

Either:

- **From GitHub** (works on mobile): Actions → Release → Run workflow, enter a version like `v0.1.0`. It runs the tests, creates the tag, then builds.
- **From a terminal**: `git tag v0.1.0 && git push origin v0.1.0`.
- **By a commit**: write the version (e.g. `v0.1.0`) into [`RELEASE`](RELEASE) and push it to `main`.

Binaries for Linux, macOS and Windows go to GitHub Releases, the image to `ghcr.io/majidkabir/sootcase`.

## License

Code: [PolyForm Noncommercial 1.0.0](LICENSE). Free for personal, educational, research, non-profit and government use; commercial use needs a separate licence from the author. This matches the terms of the GLEC Framework, which Sootcase follows.

Required Notice: Copyright 2026 majidkabir (https://github.com/majidkabir/sootcase)

DESNZ data: Crown copyright, contains public sector information licensed under the [Open Government Licence v3.0](https://www.nationalarchives.gov.uk/doc/open-government-licence/version/3/). Grid intensities: Ember via Our World in Data, [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). See [NOTICE](NOTICE).
