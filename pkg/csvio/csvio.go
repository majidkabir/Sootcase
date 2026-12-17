// Package csvio reads shipments from CSV and writes results as CSV.
//
// Input has a header row; column order is free and unknown columns are
// ignored. Columns are separated by commas, or by semicolons or tabs when
// the header row has those and no comma; a semicolon file may write its
// numbers with a decimal comma ("12,5"), as spreadsheets do in many
// countries. One row per leg, or per hub stop when hub_type is set. Rows are
// grouped into shipments by shipment_id: anywhere in the file for Read,
// next to each other for the streaming Reader.
//
//	shipment_id                                     required (rows of empty cells are skipped)
//	weight_kg, or teu with teu_net_tonnes or container_load   cargo
//	cargo_type                                      shipment, e.g. container, temperature_controlled (optional)
//	leg_cargo_type                                  leg, overrides the shipment's for that leg (optional)
//	leg_id, mode, vehicle_type, distance_km         leg
//	distance_type                                   leg: sfd, gcd or actual (optional)
//	from_lat, from_lon, to_lat, to_lon              leg, used when distance_km is empty
//	from_code, to_code                              leg, UN/LOCODE or IATA code instead of coordinates
//	fuel, fuel_amount, vehicle_tonne_km             leg, fuel-based method
//	load_factor or load_tonnes, empty_trip_factor   leg, load model method
//	repositioning_km                                leg, empty km for this trip (trucks)
//	energy_kwh_per_tkm, country                     leg, energy method
//	own_wtw_g_per_tkm, own_ttw_g_per_tkm, own_factor_source, own_distance_basis
//	                                                leg, the carrier's or your own intensity (primary data)
//	vessel_imo                                      sea leg, the ship's IMO number: its own reported intensity
//	fuel_unit, fuel_wtw_kg_per_unit, fuel_ttw_kg_per_unit, fuel_factor_source, fuel_biogenic_co2_kg_per_unit
//	                                                leg, the supplier's or your own fuel emission factor
//	hub_id, hub_type                                hub stop
//	hub_containers                                  hub stop, containers handled (per-container hub types)
package csvio

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/majidkabir/sootcase/pkg/calc"
)

// blank reports a row whose cells are all empty: spreadsheets export such
// rows (",,,,") below the data when cells there hold formulas or formatting.
func blank(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// Item is a parsed shipment, or the error that stopped it from parsing.
type Item struct {
	Shipment calc.Shipment
	Err      error
	// Line is the input line where the shipment starts (1 is the first
	// line of the file, including any header).
	Line int
}

// Read parses all shipments from r into memory. Row-level problems are
// reported on the affected shipment's Item, so one bad row doesn't fail the
// whole file. Structural problems (no header, missing required columns)
// return an error. A shipment's rows may be anywhere in the file; for large
// files use Reader, which streams but needs each shipment's rows together.
func Read(r io.Reader) ([]Item, error) {
	cr, col, err := open(r)
	if err != nil {
		return nil, err
	}
	decimalComma := cr.Comma == ';'
	var items []*Item
	byID := map[string]*Item{}
	line := 1
	for {
		rec, err := cr.Read()
		line++
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if blank(rec) {
			continue
		}
		row := rowReader{rec: rec, col: col, decimalComma: decimalComma}
		id := row.str("shipment_id")
		if id == "" {
			return nil, fmt.Errorf("line %d: empty shipment_id", line)
		}
		it, ok := byID[id]
		if !ok {
			it = &Item{Shipment: calc.Shipment{ID: id}, Line: line}
			byID[id] = it
			items = append(items, it)
		}
		if it.Err != nil {
			continue
		}
		if err := addRow(&it.Shipment, row); err != nil {
			it.Err = fmt.Errorf("line %d: %w", line, err)
		}
	}

	out := make([]Item, len(items))
	for i, it := range items {
		out[i] = *it
	}
	return out, nil
}

// open reads the header row. The reader it returns has the file's
// separator as its Comma.
func open(r io.Reader) (*csv.Reader, map[string]int, error) {
	br := bufio.NewReader(r)
	cr := csv.NewReader(br)
	cr.Comma = separator(br)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true

	header, err := cr.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("read header: %w", err)
	}
	col := make(map[string]int, len(header))
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))] = i
	}
	if _, ok := col["shipment_id"]; !ok {
		return nil, nil, errors.New(`missing required column "shipment_id"`)
	}
	_, hasW := col["weight_kg"]
	_, hasT := col["teu"]
	if !hasW && !hasT {
		return nil, nil, errors.New(`need a "weight_kg" or "teu" column`)
	}
	cr.ReuseRecord = true
	return cr, col, nil
}

// separator finds the column separator from the header row: a comma, or a
// semicolon or tab when the row has one and no comma (column names have
// none of the three).
func separator(br *bufio.Reader) rune {
	head, _ := br.Peek(4096)
	if i := bytes.IndexAny(head, "\r\n"); i >= 0 {
		head = head[:i]
	}
	switch {
	case bytes.IndexByte(head, ',') >= 0:
	case bytes.IndexByte(head, ';') >= 0:
		return ';'
	case bytes.IndexByte(head, '\t') >= 0:
		return '\t'
	}
	return ','
}

// Reader streams shipments from CSV one at a time, so memory stays flat
// however large the file. Each shipment's rows must be next to each other
// (as when the file is sorted or grouped by shipment_id); a shipment_id
// that reappears after another shipment is returned as an error Item.
type Reader struct {
	cr   *csv.Reader
	col  map[string]int
	line int
	cur  *Item
	next []string // a row read ahead that starts the next shipment
	// seen maps a 64-bit hash of each finished shipment_id to its first
	// line, to catch ungrouped files without keeping every id in memory.
	seen map[uint64]int
	done bool
}

// NewReader reads the header and returns a streaming Reader.
func NewReader(r io.Reader) (*Reader, error) {
	cr, col, err := open(r)
	if err != nil {
		return nil, err
	}
	return &Reader{cr: cr, col: col, line: 1, seen: map[uint64]int{}}, nil
}

// Next returns the next shipment, or io.EOF after the last one. Other
// errors are structural (malformed CSV, empty shipment_id) and end the read.
func (r *Reader) Next() (Item, error) {
	for {
		var rec []string
		if r.next != nil {
			rec, r.next = r.next, nil
		} else if !r.done {
			var err error
			rec, err = r.cr.Read()
			r.line++
			switch {
			case errors.Is(err, io.EOF):
				r.done = true
			case err != nil:
				return Item{}, fmt.Errorf("line %d: %w", r.line, err)
			}
		}
		if rec == nil {
			if r.cur == nil {
				return Item{}, io.EOF
			}
			it := *r.cur
			r.cur = nil
			return it, nil
		}

		if blank(rec) {
			continue // a row of empty cells, as spreadsheets export below the data
		}
		row := rowReader{rec: rec, col: r.col, decimalComma: r.cr.Comma == ';'}
		id := row.str("shipment_id")
		if id == "" {
			return Item{}, fmt.Errorf("line %d: empty shipment_id", r.line)
		}
		if r.cur != nil && r.cur.Shipment.ID != id {
			// Hold this row for the next call; it starts another shipment.
			r.next = append([]string(nil), rec...)
			it := *r.cur
			r.cur = nil
			return it, nil
		}
		if r.cur == nil {
			r.cur = &Item{Shipment: calc.Shipment{ID: id}, Line: r.line}
			h := fnv.New64a()
			_, _ = h.Write([]byte(id))
			if first, dup := r.seen[h.Sum64()]; dup {
				r.cur.Err = fmt.Errorf("line %d: rows for shipment %q must be together (first seen on line %d)", r.line, id, first)
			} else {
				r.seen[h.Sum64()] = r.line
			}
		}
		if r.cur.Err == nil {
			if err := addRow(&r.cur.Shipment, row); err != nil {
				r.cur.Err = fmt.Errorf("line %d: %w", r.line, err)
			}
		}
	}
}

func addRow(s *calc.Shipment, row rowReader) error {
	// Shipment-level values may be given on the first row only.
	for _, f := range []struct {
		col string
		dst *float64
	}{{"weight_kg", &s.WeightKg}, {"teu", &s.TEU}, {"teu_net_tonnes", &s.TEUNetTonnes}} {
		v, err := row.float(f.col)
		if err != nil {
			return err
		}
		switch {
		case v == 0:
		case *f.dst == 0:
			*f.dst = v
		case *f.dst != v:
			return fmt.Errorf("%s %v conflicts with earlier %v", f.col, v, *f.dst)
		}
	}
	if ct := row.str("cargo_type"); ct != "" {
		if s.CargoType != "" && s.CargoType != ct {
			return fmt.Errorf("cargo_type %q conflicts with earlier %q", ct, s.CargoType)
		}
		s.CargoType = ct
	}
	if cl := row.str("container_load"); cl != "" {
		if s.ContainerLoad != "" && s.ContainerLoad != cl {
			return fmt.Errorf("container_load %q conflicts with earlier %q", cl, s.ContainerLoad)
		}
		s.ContainerLoad = cl
	}

	if ht := row.str("hub_type"); ht != "" {
		for _, c := range legColumns {
			if row.str(c) != "" {
				return fmt.Errorf("a hub row (hub_type %q) has %s filled: put the leg on a row of its own", ht, c)
			}
		}
		n, err := row.float("hub_containers")
		if err != nil {
			return err
		}
		s.Hubs = append(s.Hubs, calc.HubStop{ID: row.str("hub_id"), HubType: ht, Containers: n})
		return nil
	}

	leg := calc.Leg{
		ID:           row.str("leg_id"),
		Mode:         calc.Mode(strings.ToLower(row.str("mode"))),
		VehicleType:  row.str("vehicle_type"),
		DistanceType: strings.ToLower(row.str("distance_type")),
	}
	for _, c := range []string{"hub_id", "hub_containers"} {
		if row.str(c) != "" {
			return fmt.Errorf("%s is filled but hub_type isn't: a hub needs its hub_type", c)
		}
	}
	if leg.Mode == "" {
		return errors.New("leg row without mode")
	}
	var errs []error
	get := func(name string) float64 {
		v, err := row.float(name)
		errs = append(errs, err)
		return v
	}
	// opt is a number that may be left empty (nil), as opposed to 0.
	opt := func(name string) *float64 {
		if row.str(name) == "" {
			return nil
		}
		v := get(name)
		return &v
	}
	leg.DistanceKm = get("distance_km")
	leg.From = calc.Location{Code: row.str("from_code"), Lat: get("from_lat"), Lon: get("from_lon")}
	leg.To = calc.Location{Code: row.str("to_code"), Lat: get("to_lat"), Lon: get("to_lon")}
	leg.LoadFactor = get("load_factor")
	leg.LoadTonnes = get("load_tonnes")
	leg.EmptyTripFactor = get("empty_trip_factor")
	leg.RepositioningKm = get("repositioning_km")
	leg.EnergyKWhPerTkm = get("energy_kwh_per_tkm")
	leg.Country = row.str("country")
	leg.CargoType = row.str("leg_cargo_type")
	leg.VesselIMO = row.str("vessel_imo")
	// A way of calculating is on when any of its cells is filled, so a
	// half-filled one is refused (as in JSON), not silently left out.
	ownFuel := row.any("fuel_factor_source", "fuel_wtw_kg_per_unit", "fuel_ttw_kg_per_unit", "fuel_biogenic_co2_kg_per_unit", "fuel_unit")
	if ownFuel || row.any("fuel", "fuel_amount", "vehicle_tonne_km") {
		leg.Fuel = &calc.FuelUse{Fuel: row.str("fuel"), Amount: get("fuel_amount"), VehicleTonneKm: get("vehicle_tonne_km")}
		if ownFuel {
			leg.Fuel.Factor = &calc.OwnFuelFactor{Unit: row.str("fuel_unit"), WTW: get("fuel_wtw_kg_per_unit"), TTW: opt("fuel_ttw_kg_per_unit"),
				Source: row.str("fuel_factor_source"), BiogenicCO2: get("fuel_biogenic_co2_kg_per_unit")}
		}
	}
	if row.any("own_factor_source", "own_wtw_g_per_tkm", "own_ttw_g_per_tkm", "own_distance_basis") {
		src, wtw := row.str("own_factor_source"), get("own_wtw_g_per_tkm")
		leg.OwnFactor = &calc.OwnFactor{WTW: wtw, TTW: opt("own_ttw_g_per_tkm"), Source: src,
			DistanceBasis: strings.ToLower(row.str("own_distance_basis"))}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	s.Legs = append(s.Legs, leg)
	return nil
}

// any says whether any of the named cells is filled.
func (r rowReader) any(names ...string) bool {
	for _, n := range names {
		if r.str(n) != "" {
			return true
		}
	}
	return false
}

type rowReader struct {
	rec []string
	col map[string]int
	// decimalComma reads "12,5" as 12.5 (files separated by semicolons).
	decimalComma bool
}

func (r rowReader) str(name string) string {
	i, ok := r.col[name]
	if !ok || i >= len(r.rec) {
		return ""
	}
	return strings.TrimSpace(r.rec[i])
}

// legColumns are the columns only a leg row reads (leg_id may name a hub row).
var legColumns = []string{"mode", "vehicle_type", "distance_type", "distance_km", "from_code", "from_lat", "from_lon",
	"to_code", "to_lat", "to_lon", "country", "empty_trip_factor", "energy_kwh_per_tkm", "fuel", "fuel_amount", "fuel_unit",
	"fuel_wtw_kg_per_unit", "fuel_ttw_kg_per_unit", "fuel_factor_source", "leg_cargo_type", "load_factor", "load_tonnes",
	"own_distance_basis", "own_factor_source", "own_ttw_g_per_tkm", "own_wtw_g_per_tkm", "repositioning_km", "vehicle_tonne_km", "vessel_imo"}

// thousands is a number with dots between groups of three digits: in a
// file separated by semicolons it may be 12.000 = 12,000 as a spreadsheet
// shows it, or 12.000 = 12 with a decimal point.
// (0.500 can't be thousands, nor can a latitude or longitude).
var thousands = regexp.MustCompile(`^[-+]?[1-9]\d{0,2}(\.\d{3})+$`)

// float returns 0 for an empty or missing cell.
func (r rowReader) float(name string) (float64, error) {
	s := r.str(name)
	if s == "" {
		return 0, nil
	}
	if r.decimalComma && thousands.MatchString(s) && !strings.HasSuffix(name, "_lat") && !strings.HasSuffix(name, "_lon") {
		return 0, fmt.Errorf("%s: %q could be thousands or a decimal point: write it without the dot (12000) or with a decimal comma (12,5)", name, s)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && r.decimalComma && strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		v, err = strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	}
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a number", name, s)
	}
	return v, nil
}

// ResultHeader is the header row written by Writer.
// added_road_legs counts the road legs the calculator added; warnings are
// the result's warnings, joined by " | ". The operator_* columns split WTW
// by GHG Protocol scope for the operator of the vehicles (calc.GHGScopes);
// for a shipper all of wtw_kg is scope 3, category 4 or 9. basis and
// certification are this build's (calc.CurrentBasis, calc.Certification),
// the same on every row. biogenic_co2_kg is reported apart from WTW (GLEC
// p. 64). The air pollutant columns (GLEC v3.3 Module 6) are empty where
// there is no factor; they are too low when some leg has no figure (see
// the JSON's air_pollutants.partial).
var ResultHeader = []string{"shipment_id", "weight_kg", "tonne_km", "ttw_kg", "wtt_kg", "wtw_kg",
	"intensity_g_per_tkm", "primary_data_share", "dataset", "error", "added_road_legs", "warnings",
	"operator_scope1_kg", "operator_scope2_kg", "operator_scope3_cat3_kg", "hubs_kg", "basis", "certification", "biogenic_co2_kg",
	"nox_kg", "so2_kg", "pm10_kg", "pm2_5_kg", "bc_kg", "co_kg"}

// Writer writes one summary row per shipment.
type Writer struct{ cw *csv.Writer }

// NewWriter writes the header and returns a Writer.
func NewWriter(w io.Writer) (*Writer, error) {
	cw := csv.NewWriter(w)
	if err := cw.Write(ResultHeader); err != nil {
		return nil, err
	}
	return &Writer{cw: cw}, nil
}

// Write writes a result, or the error for that shipment.
func (w *Writer) Write(id string, r calc.Result, err error) error {
	if err != nil {
		return w.cw.Write([]string{id, "", "", "", "", "", "", "", "", err.Error(), "", "", "", "", "", "",
			calc.CurrentBasis().String(), calc.Certification, "", "", "", "", "", "", ""})
	}
	added := 0
	for _, l := range r.Legs {
		if l.Added != "" {
			added++
		}
	}
	return w.cw.Write([]string{id, num(r.WeightKg), num(r.TonneKm), num(r.TTWKg), num(r.WTTKg), num(r.WTWKg),
		num(r.IntensityG), num(r.PrimaryDataShare), r.Dataset, "", strconv.Itoa(added), strings.Join(calc.WarningTexts(r.Warnings), " | "),
		num(r.GHGProtocol.OperatorScope1Kg), num(r.GHGProtocol.OperatorScope2Kg), num(r.GHGProtocol.OperatorScope3Cat3Kg), num(r.GHGProtocol.HubsKg),
		calc.CurrentBasis().String(), calc.Certification, num(r.BiogenicCO2Kg),
		air(r, "nox"), air(r, "so2"), air(r, "pm10"), air(r, "pm2_5"), air(r, "bc"), air(r, "co")})
}

// Flush flushes buffered rows and reports any write error.
func (w *Writer) Flush() error {
	w.cw.Flush()
	return w.cw.Error()
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

// air is a result's air pollutant total as a CSV cell, "" when it has none.
func air(r calc.Result, p string) string {
	if r.AirPollutants == nil {
		return ""
	}
	a := r.AirPollutants.AirPollutants
	v := map[string]*float64{"nox": a.NOxKg, "so2": a.SO2Kg, "pm10": a.PM10Kg, "pm2_5": a.PM25Kg, "bc": a.BCKg, "co": a.COKg}[p]
	if v == nil {
		return ""
	}
	return num(*v)
}
