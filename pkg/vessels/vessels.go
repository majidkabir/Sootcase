// Package vessels gives cargo ships their own emission intensity, from
// what each ship reported for a year under the EU MRV system (Regulation
// (EU) 2015/757), as published by EMSA (THETIS-MRV). EMSA allows
// reproduction with acknowledgement of the source.
//
// A ship's TTW is all the CO2e it reported divided by its transport work
// (cargo mass times distance actually sailed); its WTT is its fuel times
// a well-to-tank factor per tonne of fuel. Both are per tonne-km of
// distance actually sailed. A year of one ship's operation is primary data
// (GLEC Framework v3.3, p. 25: "aggregated values that reflect energy
// consumption or emission intensity for a year's worth of vehicle
// movements"), and the vessel-based way to categorize sea transport (p. 50).
//
// The data file is built by tools/mrv (-ships).
package vessels

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/majidkabir/sootcase/pkg/calc"
)

//go:embed data/*.json.gz
var embedded embed.FS

// File is the embedded file Default reads.
const File = "data/eu-mrv-2025.json.gz"

// List is a year's ships, by IMO number.
type List struct {
	Year      int     `json:"year"`
	Version   string  `json:"version"`
	WTTKgPerT float64 `json:"wtt_kg_per_t"`
	Ships     []Ship  `json:"ships"`

	byIMO map[string]int
}

// Ship is one ship's own values for the year.
type Ship struct {
	IMO    string  `json:"imo"`
	Name   string  `json:"name"`
	Type   string  `json:"type"`
	TTW    float64 `json:"ttw"`     // g CO2e per tonne-km actually sailed
	WTT    float64 `json:"wtt"`     // g CO2e per tonne-km, from its fuel
	CargoT float64 `json:"cargo_t"` // average cargo on board, tonnes
	CO2eT  float64 `json:"co2e_t"`  // all the CO2e it reported, tonnes
	MTkm   float64 `json:"mtkm"`    // its transport work, million tonne-km
}

var (
	once    sync.Once
	defList *List
	defErr  error
)

// Default is the embedded list, read once.
func Default() (*List, error) {
	once.Do(func() {
		b, err := embedded.ReadFile(File)
		if err != nil {
			defErr = err
			return
		}
		defList, defErr = Read(b)
	})
	return defList, defErr
}

// Read reads a gzipped list (as tools/mrv writes it).
func Read(gz []byte) (*List, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	var l List
	dec := json.NewDecoder(zr)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return nil, fmt.Errorf("vessel list: %w", err)
	}
	l.byIMO = make(map[string]int, len(l.Ships))
	for i, s := range l.Ships {
		if _, err := calc.IMO(s.IMO); err != nil {
			return nil, fmt.Errorf("vessel list: %v", err)
		}
		if _, dup := l.byIMO[s.IMO]; dup {
			return nil, fmt.Errorf("vessel list: IMO %s twice", s.IMO)
		}
		if !(s.TTW > 0) || !(s.WTT >= 0) || !(s.CargoT > 0) || !(s.MTkm > 0) {
			return nil, fmt.Errorf("vessel list: IMO %s: values must be > 0", s.IMO)
		}
		l.byIMO[s.IMO] = i
	}
	return &l, nil
}

// Len is the number of ships.
func (l *List) Len() int { return len(l.Ships) }

// Vessel implements calc.VesselProvider.
func (l *List) Vessel(imo string) (calc.Vessel, calc.Factor, bool) {
	i, ok := l.byIMO[imo]
	if !ok {
		return calc.Vessel{}, calc.Factor{}, false
	}
	s := l.Ships[i]
	v := l.vessel(s)
	f := calc.Factor{
		Mode: calc.Sea, VehicleType: fmt.Sprintf("eu_mrv_%d/%s/%s", l.Year, strings.ReplaceAll(strings.ToLower(s.Type), " ", "_"), s.IMO), Year: l.Year,
		TTW: s.TTW, WTT: s.WTT, DataType: calc.DataPrimary, DistanceBasis: calc.DistActual,
		Source: fmt.Sprintf("EU MRV %d (EMSA THETIS-MRV, %s): %s (IMO %s, %s), its own full-year report: %s t CO2e "+
			"over %s million tonne-km, %s t of cargo on board on average. TTW: the CO2e (CO2, CH4, N2O) it reported divided by its "+
			"transport work (cargo mass x distance actually sailed). WTT: its fuel x DESNZ 2026 marine fuel oil well-to-tank "+
			"(%.1f kg CO2e/t). A year of this ship's operation: primary data (GLEC Framework v3.3, pp. 25, 50).",
			l.Year, l.Version, s.Name, s.IMO, strings.ToLower(s.Type), thousands(s.CO2eT), thousands(s.MTkm), thousands(s.CargoT), l.WTTKgPerT),
	}
	return v, f, true
}

func (l *List) vessel(s Ship) calc.Vessel {
	return calc.Vessel{IMO: s.IMO, Name: s.Name, ShipType: s.Type, Year: l.Year, CargoT: s.CargoT,
		TTW: s.TTW, WTW: round2(s.TTW + s.WTT)}
}

// Search finds ships by IMO number (or its start) or by name (any part,
// any case), the closest first: exact IMO or name, then names that start
// with q, then the rest by name. At most limit.
func (l *List) Search(q string, limit int) []calc.Vessel {
	q = strings.ToUpper(strings.TrimSpace(q))
	q = strings.TrimSpace(strings.TrimPrefix(q, "IMO"))
	if q == "" || limit <= 0 {
		return nil
	}
	type hit struct {
		rank int
		s    Ship
	}
	var hits []hit
	for _, s := range l.Ships {
		name := strings.ToUpper(s.Name)
		switch {
		case s.IMO == q || name == q:
			hits = append(hits, hit{0, s})
		case strings.HasPrefix(s.IMO, q) || strings.HasPrefix(name, q):
			hits = append(hits, hit{1, s})
		case strings.Contains(name, q):
			hits = append(hits, hit{2, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank < hits[j].rank
		}
		return hits[i].s.Name < hits[j].s.Name
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]calc.Vessel, 0, len(hits))
	for _, h := range hits {
		out = append(out, l.vessel(h.s))
	}
	return out
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// thousands writes v with a comma between groups of three digits, and one
// decimal when it has one.
func thousands(v float64) string {
	s := fmt.Sprintf("%.1f", v)
	s = strings.TrimSuffix(s, ".0")
	intPart, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if frac != "" {
		b.WriteString("." + frac)
	}
	return b.String()
}
