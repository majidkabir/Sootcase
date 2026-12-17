package vessels

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/majidkabir/sootcase/pkg/calc"
	"github.com/majidkabir/sootcase/pkg/factors"
)

func TestDefault(t *testing.T) {
	l, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() < 10_000 || l.Year != 2025 || !strings.Contains(l.Version, "version") {
		t.Fatalf("list: %d ships, year %d, %q", l.Len(), l.Year, l.Version)
	}
	types := map[string]int{}
	for _, s := range l.Ships {
		types[s.Type]++
	}
	if types["Container ship"] < 2000 || types["Bulk carrier"] < 3000 || types["Oil tanker"] < 1000 {
		t.Errorf("ship types %v", types)
	}
	// HMM Copenhagen, a 24,000 TEU ship: 3.37 g WTW per tonne-km from its own report.
	h := l.Search("hmm copenhagen", 5)
	if len(h) == 0 || h[0].Name != "HMM COPENHAGEN" || math.Abs(h[0].WTW-3.37) > 0.02 {
		t.Fatalf("search: %+v", h)
	}
	v, f, ok := l.Vessel(h[0].IMO)
	if !ok || v != h[0] || f.DataType != calc.DataPrimary || f.DistanceBasis != calc.DistActual || f.Mode != calc.Sea ||
		math.Abs(f.WTW()-v.WTW) > 0.011 || !strings.Contains(f.Source, "HMM COPENHAGEN (IMO "+v.IMO) {
		t.Fatalf("vessel %+v factor %+v", v, f)
	}
	if byIMO := l.Search(v.IMO, 5); len(byIMO) != 1 || byIMO[0].IMO != v.IMO {
		t.Errorf("search by IMO: %+v", byIMO)
	}
	if l.Search("", 5) != nil || len(l.Search("MSC", 3)) != 3 {
		t.Error("search limits")
	}
}

func TestIMO(t *testing.T) {
	for in, want := range map[string]string{"9811000": "9811000", "IMO 9811000": "9811000", " imo:9074729 ": "9074729", "9811000.0": "9811000", "9,811,000": "9811000", "9.811.000": "9811000"} {
		if got, err := calc.IMO(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"9811001", "981100", "98110000", "IMO", "abcdefg", ""} {
		if _, err := calc.IMO(in); !errors.Is(err, calc.ErrInvalidInput) {
			t.Errorf("%q accepted", in)
		}
	}
}

// A sea leg naming its ship takes the ship's own value; a ship without a
// report takes the vehicle type's default value with a note.
func TestCalculate(t *testing.T) {
	l, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	ds, err := factors.Open(factors.Default)
	if err != nil {
		t.Fatal(err)
	}
	c := calc.Calculator{Factors: ds, Distances: ds.Distances(), Vessels: l}
	v := l.Search("hmm copenhagen", 1)[0]
	ship := func(leg calc.Leg) (calc.LegResult, error) {
		leg.Mode, leg.ID = calc.Sea, "sea"
		r, err := c.Calculate(context.Background(), calc.Shipment{ID: "s", WeightKg: 10_000, Legs: []calc.Leg{leg}})
		if err != nil {
			return calc.LegResult{}, err
		}
		return r.Legs[0], nil
	}
	lr, err := ship(calc.Leg{VesselIMO: "IMO " + v.IMO, DistanceKm: 1000, DistanceType: calc.DistActual})
	if err != nil {
		t.Fatal(err)
	}
	if lr.Vessel == nil || lr.Vessel.IMO != v.IMO || lr.DataType != calc.DataPrimary || lr.DAF != 0 ||
		math.Abs(lr.WTWKg-10*1000*v.WTW/1000) > 0.2 || math.Abs(lr.TTWKg-10*1000*v.TTW/1000) > 1e-6 {
		t.Fatalf("own report: %+v", lr)
	}
	// A shortest feasible distance takes GLEC's sea adjustment (x 1.15), as the ship's value is per distance sailed.
	if lr, err := ship(calc.Leg{VesselIMO: v.IMO, DistanceKm: 1000, DistanceType: calc.DistSFD}); err != nil || math.Abs(lr.DAF-1.15) > 1e-9 {
		t.Fatalf("sfd: %+v %v", lr, err)
	}
	if lr, err := ship(calc.Leg{VesselIMO: v.IMO, VehicleType: "container_ship", CargoType: "temperature_controlled",
		DistanceKm: 1000, DistanceType: calc.DistActual}); err != nil || lr.Vessel == nil ||
		!strings.Contains(lr.FactorNote, `"container_ship" isn't used`) || !strings.Contains(lr.FactorNote, "temperature_controlled") {
		t.Fatalf("type and cargo given: %+v %v", lr, err)
	}
	// 9074729 is a valid IMO number with no report in the list.
	if _, _, ok := l.Vessel("9074729"); ok {
		t.Skip("9074729 is in the list")
	}
	lr, err = ship(calc.Leg{VesselIMO: "9074729", VehicleType: "container_ship", DistanceKm: 1000, DistanceType: calc.DistActual})
	if err != nil || lr.Vessel != nil || lr.DataType == calc.DataPrimary || !strings.Contains(lr.FactorNote, "no full-year EU MRV report") {
		t.Fatalf("no report: %+v %v", lr, err)
	}
	for _, leg := range []calc.Leg{
		{VesselIMO: "9074729", DistanceKm: 1000},                                // no report, no vehicle type
		{VesselIMO: "1234568", VehicleType: "container_ship", DistanceKm: 1000}, // not an IMO number (check digit)
		{VesselIMO: v.IMO, DistanceKm: 1000, Fuel: &calc.FuelUse{Fuel: "diesel", Amount: 1}},
	} {
		if _, err := ship(leg); !errors.Is(err, calc.ErrInvalidInput) {
			t.Errorf("%+v: %v", leg, err)
		}
	}
	if _, err := c.Calculate(context.Background(), calc.Shipment{ID: "s", WeightKg: 1000, Legs: []calc.Leg{
		{ID: "r", Mode: calc.Road, VehicleType: "hgv_artic", VesselIMO: v.IMO, DistanceKm: 100}}}); !errors.Is(err, calc.ErrInvalidInput) {
		t.Errorf("road leg with a ship: %v", err)
	}
}
