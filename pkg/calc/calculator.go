package calc

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// FactorProvider supplies emission factors.
type FactorProvider interface {
	LegFactor(mode Mode, vehicleType string) (Factor, error)
	HubFactor(hubType string) (HubFactor, error)
	FuelFactor(fuel string) (FuelFactor, error)
}

// DistanceFactorProvider is optionally implemented by a FactorProvider whose
// factor for a vehicle type depends on the leg's distance, such as
// "container_ship" meaning a short-sea ship on short legs. note says which
// factor a distance chose ("" when the distance made no difference).
type DistanceFactorProvider interface {
	LegFactorFor(mode Mode, vehicleType string, km float64) (f Factor, note string, err error)
}

// Where is a leg end's country (ISO 3166-1 alpha-2, "" if unknown) and
// coordinates, for factors that depend on the region.
type Where struct {
	Country  string
	Lat, Lon float64
}

// CargoProvider is optionally implemented by a FactorProvider with cargo
// types: CargoFactor returns the factor for cargo instead of f (or f with a
// note when there is none for it); HubCargo the hub type to use.
type CargoProvider interface {
	ValidCargo(cargo string) error
	CargoFactor(mode Mode, f Factor, cargo string) (Factor, string, error)
	HubCargo(hubType, cargo string) (string, string, error)
}

// PlaceFuelProvider is optionally implemented by a FactorProvider whose
// fuel names can depend on where a leg is (e.g. GLEC's regional fuel
// factors). note says which factor was chosen.
type PlaceFuelProvider interface {
	FuelFactorAt(fuel string, from, to Where) (f FuelFactor, note string, err error)
}

// PlaceFactorProvider is optionally implemented by a FactorProvider whose
// vehicle types can depend on where a leg is (e.g. GLEC's regional road
// values or container trade lanes). note says which factor was chosen.
type PlaceFactorProvider interface {
	LegFactorAt(mode Mode, vehicleType string, km float64, from, to Where) (f Factor, note string, err error)
}

// DistanceProvider supplies the distance in km for a leg when it isn't given.
type DistanceProvider interface {
	Distance(ctx context.Context, mode Mode, from, to Location) (float64, error)
}

// DistanceMethoder is optionally implemented by a DistanceProvider to name
// how it obtains distances for a mode (e.g. "osrm", "great_circle"). The
// name is recorded on each leg result.
type DistanceMethoder interface {
	DistanceMethod(mode Mode) string
}

// ContainerLoadProvider is optionally implemented by a FactorProvider to
// resolve container load profiles (e.g. "average") to net tonnes per TEU.
type ContainerLoadProvider interface {
	ContainerLoad(name string) (float64, error)
}

// DistanceGiven is the method recorded when the input supplied distance_km.
const DistanceGiven = "given"

// Calculator computes shipment emissions.
type Calculator struct {
	Factors   FactorProvider
	Distances DistanceProvider
	// FerryVehicle is the sea vehicle type for ferry crossings found on
	// road routes (default DefaultFerryVehicle).
	FerryVehicle string
	// Places turns location codes into coordinates (optional). When it is
	// also a PlaceFinder, legs off their network move to nearby ports and
	// terminals (see connect.go).
	Places Resolver
	// RoadVehicle is the vehicle type of added road legs. Empty: the
	// shipment's first road leg's, else DefaultRoadVehicle.
	RoadVehicle string
	// NoTerminals counts no terminal handlings at changes of mode for
	// shipments that don't ask for them (Shipment.AddTerminals).
	NoTerminals bool
	// NoRoadLegs adds no road legs for shipments that don't ask for them
	// (Shipment.AddRoadLegs); see connect.go.
	NoRoadLegs bool
	// NearestTerminal moves a rail leg end that is off the network to the
	// nearest rail terminal on the network that can be reached by road,
	// instead of the one giving the best trip among the nearest (as the
	// Combined Transport Directive 92/106/EEC describes combined transport:
	// road to the nearest suitable rail station).
	NearestTerminal bool
	// Vessels gives sea legs that name their ship (Leg.VesselIMO) the
	// ship's own reported intensity (optional).
	Vessels VesselProvider
	// RetryWaits are the pauses before CalculateRetrying tries again after
	// a temporary failure (nil: DefaultRetryWaits; empty: no retries).
	RetryWaits []time.Duration
}

// Resolver finds a location by code: a UN/LOCODE or an IATA airport code.
type Resolver interface {
	Resolve(code string) (Location, bool)
}

// ErrUnknownLocation is returned for a location code that isn't known.
var ErrUnknownLocation = errors.New("unknown location code")

// resolve fills in the coordinates of locations given by code. Locations
// with coordinates keep them; the code is then only a label.
func (c Calculator) resolve(s Shipment) (Shipment, error) {
	need := false
	for _, l := range s.Legs {
		need = need || (l.From.Code != "" && isZero(l.From)) || (l.To.Code != "" && isZero(l.To))
	}
	if !need {
		return s, nil
	}
	legs := make([]Leg, len(s.Legs))
	copy(legs, s.Legs)
	for i := range legs {
		for name, p := range map[string]*Location{"from": &legs[i].From, "to": &legs[i].To} {
			if p.Code == "" || !isZero(*p) {
				continue
			}
			if c.Places == nil {
				return s, fmt.Errorf("leg %d %s: %w %q (no place list loaded)", i+1, name, ErrUnknownLocation, p.Code)
			}
			loc, ok := c.Places.Resolve(p.Code)
			if !ok {
				return s, fmt.Errorf("leg %d %s: %w %q (give a UN/LOCODE like NLRTM or an IATA code like CPH)", i+1, name, ErrUnknownLocation, p.Code)
			}
			if p.Name != "" {
				loc.Name = p.Name
			}
			*p = loc
		}
	}
	s.Legs = legs
	return s, nil
}

// Input errors returned by Calculate. Wrapped errors carry details; match
// them with errors.Is.
var (
	ErrInvalidWeight = errors.New("shipment weight must be > 0")
	ErrNoLegs        = errors.New("shipment has no legs")
	ErrInvalidFuel   = errors.New("invalid fuel data")
	ErrInvalidTEU    = errors.New("invalid container data")
)

// Calculate returns the emissions of a shipment: its legs, then its hubs.
//
// A leg is calculated by the first of these its input asks for:
//
//	own factor   (leg.OwnFactor, primary data)        the carrier's own g/tkm
//	ship         (leg.VesselIMO, primary data)        the ship's own reported g/tkm
//	energy       (leg.EnergyKWhPerTkm, modelled)      kWh/tkm x the country's grid
//	fuel         (leg.Fuel, primary data)             measured fuel x its factor
//	load model   (leg.LoadFactor or LoadTonnes)       the vehicle at that load
//	intensity    (otherwise, default values)          the vehicle type's g/tkm
//
// A leg may ask for one only. For the methods per tonne-km:
//
//	tonne-km = (weight_kg / 1000) * distance_km
//	TTW kg   = tonne-km * DAF * TTW g/tkm / 1000
//	WTW kg   = tonne-km * DAF * WTW g/tkm / 1000
//
// where the DAF (see adjust) turns the leg's distance into the type of
// distance the factor is per. For measured fuel:
//
//	share    = tonne-km / vehicle_tonne_km   (1 when vehicle_tonne_km is 0)
//	TTW kg   = fuel_amount * TTW kg/unit * share
//	WTW kg   = fuel_amount * WTW kg/unit * share
//
// Hubs, per tonne or per container handled:
//
//	hub kg   = (weight_kg / 1000) * hub g/t / 1000
//	hub kg   = containers * hub g/container / 1000
//
// Hub values that come as a WTW total only count in WTW and in neither
// TTW nor WTT.
func (c Calculator) Calculate(ctx context.Context, s Shipment) (Result, error) {
	s, err := c.resolve(dropEmptyVehicles(s))
	if err != nil {
		return Result{}, err
	}
	if err := validate(s); err != nil {
		return Result{}, err
	}
	weightKg, basis, profile, err := c.weight(s)
	if err != nil {
		return Result{}, err
	}
	if len(s.Legs) == 0 {
		return Result{}, ErrNoLegs
	}
	tonnes := weightKg / 1000
	res := Result{ShipmentID: s.ID, WeightKg: weightKg, WeightBasis: basis, ContainerLoad: profile,
		Basis: CurrentBasis(), Certification: Certification}
	if basis == "teu" {
		res.TEU = s.TEU
	}
	if n, ok := c.Factors.(DatasetNamer); ok {
		res.Dataset = n.DatasetName()
	}

	legs, warnings, err := c.plan(ctx, s.Legs, c.addRoadLegs(ctx, s))
	if err != nil {
		return Result{}, err
	}
	res.Warnings = warnings
	if err := c.checkCargo(s); err != nil {
		return Result{}, err
	}
	own := 0 // the shipment's own legs so far, to name an unnamed one
	for _, p := range legs {
		if p.added == "" {
			own++
		}
		if p.Leg.CargoType == "" {
			p.Leg.CargoType = s.CargoType
		}
		p.Leg.teu = res.TEU
		lr, err := c.leg(ctx, tonnes, p.Leg)
		if err != nil && p.added != "" && !Temporary(err) {
			// An added leg that can't be calculated is left out, as it
			// would have been without adding it.
			res.Warnings = append(res.Warnings, Warning{WarnAddedLegFailed, fmt.Sprintf("%s It couldn't be calculated, so it isn't counted: %v", p.note, err)})
			continue
		}
		if err != nil {
			if p.ID == "" && p.added == "" {
				return Result{}, fmt.Errorf("leg %d: %w", own, err)
			}
			return Result{}, fmt.Errorf("leg %q: %w", p.ID, err)
		}
		lr.Added, lr.Note = p.added, strings.TrimSpace(p.note+" "+lr.Note)
		lr.CargoType = p.Leg.CargoType // as calculated: the leg's own, the shipment's, or an added leg's
		for _, w := range lr.warnings {
			name := p.ID
			if name == "" {
				name = fmt.Sprint(own)
			}
			res.Warnings = append(res.Warnings, Warning{w.Code, fmt.Sprintf("leg %s: %s", name, w.Text)})
		}
		if !isZero(p.From) && !isZero(p.To) {
			from, to := p.From, p.To
			lr.From, lr.To = &from, &to
		}
		finish(&lr)
		for i := range lr.Alternatives { // each with the fields of a leg result
			a := &lr.Alternatives[i]
			a.From, a.To, a.CargoType = lr.From, lr.To, lr.CargoType
			finish(a)
		}
		res.Legs = append(res.Legs, lr)
		res.TonneKm += lr.TonneKm
		res.TTWKg += lr.TTWKg
		res.WTWKg += lr.WTWKg
		res.BiogenicCO2Kg += lr.BiogenicCO2Kg
	}

	if res.TonneKm > 0 {
		res.IntensityG = res.WTWKg * 1000 / res.TonneKm
	}

	for _, h := range s.Hubs {
		hr, err := c.Hub(h, s.CargoType, tonnes)
		if err != nil {
			return Result{}, err
		}
		res.Hubs = append(res.Hubs, hr)
		res.WTWKg += hr.WTWKg
		if hr.TTWKg != nil {
			res.TTWKg += *hr.TTWKg // a hub value with a split (an operator's HOC)
		}
	}
	if err := c.addTerminals(ctx, s, &res, tonnes); err != nil {
		return Result{}, err
	}
	// A hub value given as a WTW total only (GLEC's) adds to WTW and, for
	// lack of a split, to neither TTW nor WTT.
	res.WTTKg = res.WTWKg - res.TTWKg
	for _, h := range res.Hubs {
		if h.TTWKg == nil {
			res.WTTKg -= h.WTWKg
		}
	}
	res.PrimaryDataShare = primaryShare(res)
	res.GHGProtocol = ghgScopes(res)
	c.airPollutantsOf(&res)
	if err := checkResult(res); err != nil {
		return Result{}, err
	}
	return res, nil
}

// checkCargo refuses a cargo type, of the shipment or of a leg, that the
// dataset doesn't know.
func (c Calculator) checkCargo(s Shipment) error {
	for _, ct := range append([]string{s.CargoType}, legCargo(s.Legs)...) {
		if ct == "" {
			continue
		}
		cp, ok := c.Factors.(CargoProvider)
		if !ok {
			return fmt.Errorf("%w: cargo_type %q: the dataset has no cargo types", ErrInvalidInput, ct)
		}
		if err := cp.ValidCargo(ct); err != nil {
			return err
		}
	}
	return nil
}

// primaryShare is the share of a result's WTW emissions that comes from
// primary data: legs (less their parts), leg parts and hubs labelled so.
func primaryShare(r Result) float64 {
	if !(r.WTWKg > 0) {
		return 0
	}
	var primary float64
	for _, l := range r.Legs {
		rest := l.WTWKg
		for _, p := range l.Parts {
			rest -= p.WTWKg
			if p.DataType == DataPrimary {
				primary += p.WTWKg
			}
		}
		if l.DataType == DataPrimary {
			primary += rest
		}
	}
	for _, h := range r.Hubs {
		if h.DataType == DataPrimary {
			primary += h.WTWKg
		}
	}
	return primary / r.WTWKg
}

// dataType labels a leg by how its emissions were obtained: measured fuel is
// primary data; the load and energy methods model the operation from
// shipment-specific inputs; the intensity method uses published defaults.
func dataType(method string) string {
	switch method {
	case MethodFuel:
		return DataPrimary
	case MethodLoadModel, MethodEnergy:
		return DataModelled
	default:
		return DataDefault
	}
}

// DefaultContainerLoad is the container load profile used for TEU given
// without net tonnes: GLEC Framework v3.3 (Section 1 Chapter 2, p. 21; and
// Chapter 4, sea): when the mass is known only in TEU, an average of 10 t
// per TEU can be assumed.
const DefaultContainerLoad = "average"

// Hub calculates one hub stop for tonnes of cargo of the given cargo type
// ("" for none): per tonne, or per container for hub types whose factor is
// per container.
func (c Calculator) Hub(h HubStop, cargoType string, tonnes float64) (HubResult, error) {
	hubType, cargoNote := h.HubType, ""
	name := h.ID // for errors: the stop's id, or its type when it has none
	if name == "" {
		name = h.HubType
	}
	if cp, ok := c.Factors.(CargoProvider); ok && cargoType != "" {
		var err error
		if hubType, cargoNote, err = cp.HubCargo(h.HubType, cargoType); err != nil {
			return HubResult{}, fmt.Errorf("hub %q: %w", name, err)
		}
	}
	hf, err := c.Factors.HubFactor(hubType)
	if err != nil {
		return HubResult{}, fmt.Errorf("hub %q: %w", name, err)
	}
	if h.Containers < 0 || math.IsNaN(h.Containers) || math.IsInf(h.Containers, 0) {
		return HubResult{}, fmt.Errorf("%w: hub %q: containers must be >= 0", ErrInvalidInput, name)
	}
	hr := HubResult{HubID: h.ID, HubType: hubType, WTWKg: tonnes * hf.WTWPerTonneG / 1000,
		DataType: DataDefault, Source: hf.Source, Note: cargoNote}
	if hf.WTWPerContainerG > 0 {
		if h.Containers == 0 {
			return HubResult{}, fmt.Errorf("%w: hub %q: %s is per container handled; give containers", ErrInvalidInput, name, h.HubType)
		}
		hr.Containers, hr.WTWKg = h.Containers, h.Containers*hf.WTWPerContainerG/1000
	} else if h.Containers != 0 {
		return HubResult{}, fmt.Errorf("%w: hub %q: %s is per tonne of cargo, not per container; leave containers out", ErrInvalidInput, name, hubType)
	}
	if hf.DataType != "" {
		hr.DataType = hf.DataType
	}
	switch {
	case hf.WTWPerContainerG > 0 && hf.TTWPerContainerG != nil && hf.WTTPerContainerG != nil:
		ttw, wtt := h.Containers**hf.TTWPerContainerG/1000, h.Containers**hf.WTTPerContainerG/1000
		hr.TTWKg, hr.WTTKg = &ttw, &wtt
	case hf.WTWPerContainerG == 0 && hf.TTWPerTonneG != nil && hf.WTTPerTonneG != nil:
		ttw, wtt := tonnes**hf.TTWPerTonneG/1000, tonnes**hf.WTTPerTonneG/1000
		hr.TTWKg, hr.WTTKg = &ttw, &wtt
	}
	return hr, nil
}

// weight returns the cargo weight in kg, how it was determined, and the
// container load profile used ("" if none).
func (c Calculator) weight(s Shipment) (float64, string, string, error) {
	if s.TEU == 0 && s.TEUNetTonnes == 0 && s.ContainerLoad == "" {
		if s.WeightKg <= 0 {
			return 0, "", "", ErrInvalidWeight
		}
		return s.WeightKg, "weight", "", nil
	}
	switch {
	case s.WeightKg > 0 && s.TEU == 0:
		return 0, "", "", fmt.Errorf("%w: teu_net_tonnes and container_load go with teu, not with weight_kg", ErrInvalidTEU)
	case s.WeightKg > 0:
		return 0, "", "", fmt.Errorf("%w: give weight_kg or teu, not both", ErrInvalidTEU)
	case s.TEU <= 0:
		return 0, "", "", fmt.Errorf("%w: teu must be > 0", ErrInvalidTEU)
	case s.TEUNetTonnes > 0 && s.ContainerLoad != "":
		return 0, "", "", fmt.Errorf("%w: give teu_net_tonnes or container_load, not both", ErrInvalidTEU)
	}
	perTEU, profile := s.TEUNetTonnes, s.ContainerLoad
	if profile == "" && perTEU == 0 {
		profile = DefaultContainerLoad
	}
	if profile != "" {
		clp, ok := c.Factors.(ContainerLoadProvider)
		if !ok {
			return 0, "", "", fmt.Errorf("%w: give teu_net_tonnes; the dataset has no container load profiles", ErrInvalidTEU)
		}
		var err error
		if perTEU, err = clp.ContainerLoad(profile); err != nil {
			return 0, "", "", fmt.Errorf("%w: %v", ErrInvalidTEU, err)
		}
	}
	if perTEU <= 0 {
		return 0, "", "", fmt.Errorf("%w: need teu_net_tonnes or container_load", ErrInvalidTEU)
	}
	return s.TEU * perTEU * 1000, "teu", profile, nil
}

func (c Calculator) leg(ctx context.Context, tonnes float64, leg Leg) (LegResult, error) {
	rt, method, dtype, err := c.distance(ctx, leg)
	if err != nil {
		return LegResult{}, err
	}
	lr, err := c.onRoute(ctx, tonnes, leg, rt, method, dtype)
	if err != nil {
		return LegResult{}, err
	}
	var restr *Restrictions
	switch {
	case leg.Vehicle != nil && leg.Mode == Road && leg.DistanceKm == 0:
		ex, lim, _ := leg.Vehicle.Exclude() // routed with them, so no error
		restr = &Restrictions{Vehicle: *leg.Vehicle, RoutedFor: lim, Excluded: ex}
	case leg.Vehicle != nil && leg.DistanceKm > 0:
		lr.Note = "The vehicle isn't applied: distance_km is given, so the leg isn't routed."
	}
	lr.Restrictions, lr.warnings = restr, rt.Warnings
	// Other routes, when asked for: each calculated exactly like the
	// leg's own. Not for measured fuel: it was burnt on the route driven.
	if leg.Fuel != nil && len(rt.Alternatives) > 0 {
		lr.Note = strings.TrimSpace(lr.Note + " No alternative routes: the fuel was measured on the route driven.")
		rt.Alternatives = nil
	}
	for i, alt := range rt.Alternatives {
		a, err := c.onRoute(ctx, tonnes, leg, alt, method, dtype)
		if err != nil {
			return LegResult{}, fmt.Errorf("alternative route %d: %w", i+1, err)
		}
		a.ID = fmt.Sprintf("alt%d", i+1)
		a.Restrictions = restr
		lr.Alternatives = append(lr.Alternatives, a)
	}
	return lr, nil
}

// onRoute calculates a leg over the route rt.
func (c Calculator) onRoute(ctx context.Context, tonnes float64, leg Leg, rt Route, method, dtype string) (LegResult, error) {
	dist, routeParts := rt.Km, rt.Parts

	// Split off parts calculated differently, and calculate the rest of the
	// leg (mainKm) as usual.
	mainKm := dist
	var parts []LegPart
	if ferryKm := routeParts[PartFerry]; leg.Mode == Road && ferryKm > 0 {
		if ferryKm >= dist {
			return LegResult{}, fmt.Errorf("%w: the road route is all ferry; give it as a sea leg", ErrInvalidInput)
		}
		p, err := c.ferry(tonnes, ferryKm, dtype)
		if err != nil {
			return LegResult{}, err
		}
		parts = append(parts, p)
		mainKm -= ferryKm
	}
	givenVT := leg.VehicleType // as given, for the result
	if leg.Mode == Rail && leg.EnergyKWhPerTkm != 0 {
		// One way of calculating per leg, checked before the energy is
		// split off below (main checks what is left).
		if err := oneMethod(leg); err != nil {
			return LegResult{}, err
		}
	}
	dieselNote := ""
	// Electric rail with known non-electrified track: that track runs on
	// a diesel train's factor (dieselTrain), the rest on electricity. Track
	// with unknown electrification follows the input (electric).
	if dieselKm := routeParts[PartNotElectrified]; leg.Mode == Rail && leg.EnergyKWhPerTkm != 0 && dieselKm > 0 && dieselKm < dist {
		p, err := c.electricPart(tonnes, dist-dieselKm, leg)
		if err != nil {
			return LegResult{}, err
		}
		parts = append(parts, p)
		mainKm = dieselKm
		leg.EnergyKWhPerTkm, leg.Country = 0, ""
		leg.VehicleType, dieselNote = c.dieselTrain(leg, dieselKm)
	} else if leg.Mode == Rail && leg.EnergyKWhPerTkm != 0 && dieselKm >= dist {
		// No electrified track at all: a diesel train for all of it.
		leg.EnergyKWhPerTkm, leg.Country = 0, ""
		leg.VehicleType, dieselNote = c.dieselTrain(leg, dieselKm)
	}

	// A default rail value of unknown traction, on a route whose track
	// electrification is known: GLEC's electric and diesel values by track.
	var tractionNote string
	if leg.Mode == Rail {
		var tp []LegPart
		var err error
		leg, mainKm, tp, tractionNote, err = c.tractionByTrack(tonnes, mainKm, dtype, leg, routeParts)
		if err != nil {
			return LegResult{}, err
		}
		parts = append(parts, tp...)
	}

	lr, err := c.main(tonnes, mainKm, dtype, leg)
	if err != nil {
		return LegResult{}, err
	}
	if tractionNote != "" {
		lr.FactorNote = strings.TrimSpace(tractionNote + " " + lr.FactorNote)
	}
	if dieselNote != "" {
		lr.FactorNote = strings.TrimSpace(dieselNote + " " + lr.FactorNote)
	}
	if leg.CargoType != "" && lr.Method != MethodIntensity {
		lr.FactorNote = strings.TrimSpace(lr.FactorNote + fmt.Sprintf(" Cargo type %q isn't applied here: it chooses default values, "+
			"and this leg is calculated from its own %s.", leg.CargoType, map[string]string{MethodFuel: "fuel", MethodLoadModel: "load",
			MethodEnergy: "energy use"}[lr.Method]))
	}
	lr.LegID, lr.Mode, lr.VehicleType = leg.ID, leg.Mode, givenVT
	lr.DistanceKm, lr.DistanceMethod, lr.DistanceType = dist, method, dtype
	lr.TonneKm = tonnes * dist
	lr.RouteParts = routeParts
	lr.CountryKm, lr.RegionKm, lr.CountrySections = rt.CountryKm, rt.RegionKm, rt.CountrySections
	lr.Path = rt.Path
	lr.Summary, lr.DurationH = rt.Summary, round3(rt.DurationH)
	if WantPath(ctx) && len(lr.Path) == 0 && !isZero(leg.From) && !isZero(leg.To) {
		lr.Path = [][2]float64{{leg.From.Lon, leg.From.Lat}, {leg.To.Lon, leg.To.Lat}}
	}
	for _, p := range parts {
		lr.TTWKg += p.TTWKg
		lr.WTWKg += p.WTWKg
	}
	lr.Parts = parts
	return lr, nil
}

// tractionByTrack splits a rail leg whose default value is GLEC's
// "traction unknown" by the track its route uses, as the rail router reports
// it from OpenStreetMap's electrified tags: electrified track takes GLEC's
// electric value, track that isn't electrified the diesel one (the same
// region and cargo), and track whose electrification isn't recorded keeps
// traction unknown. GLEC gives values by traction where it is known (v3.3
// Module 2, rail); here the track is taken as the train's traction. The
// kind with the most km stays the leg's own (its returned leg and km); the
// others become parts. Only for a leg calculated from a default value on a
// vehicle type that isn't a dataset id: an id (e.g.
// "glec/rail/eu/average_traction_unknown") is used as given.
func (c Calculator) tractionByTrack(tonnes, dist float64, dtype string, leg Leg, routeParts map[string]float64) (Leg, float64, []LegPart, string, error) {
	eKm, dKm := routeParts[PartElectrified], routeParts[PartNotElectrified]
	if eKm+dKm <= 0 || leg.EnergyKWhPerTkm != 0 || leg.Fuel != nil || leg.OwnFactor != nil ||
		leg.LoadFactor != 0 || leg.LoadTonnes != 0 || strings.Contains(leg.VehicleType, "/") {
		return leg, dist, nil, "", nil
	}
	cp, _ := c.Factors.(CargoProvider)
	final := func(vt string) (Factor, bool) { // the value main would take for vt
		l := leg
		l.VehicleType = vt
		f, _, err := c.legFactor(l, dist)
		if err == nil && cp != nil && leg.CargoType != "" {
			f, _, err = cp.CargoFactor(Rail, f, leg.CargoType)
		}
		return f, err == nil
	}
	f0, _, err := c.legFactor(leg, dist)
	if err != nil {
		return leg, dist, nil, "", nil // main reports it
	}
	const unknown = "average_traction_unknown"
	if f, ok := final(leg.VehicleType); !ok || !strings.Contains(f0.VehicleType, unknown) || !strings.Contains(f.VehicleType, unknown) {
		return leg, dist, nil, "", nil
	}
	eID := strings.Replace(f0.VehicleType, unknown, "electric/average_mixed", 1)
	dID := strings.Replace(f0.VehicleType, unknown, "diesel/average_mixed", 1)
	fe, okE := final(eID)
	fd, okD := final(dID)
	if !okE || !okD || strings.Contains(fe.VehicleType, unknown) || strings.Contains(fd.VehicleType, unknown) {
		return leg, dist, nil, "", nil
	}
	uKm := max(dist-eKm-dKm, 0)
	kinds := []struct {
		kind, vt, name string
		km             float64
	}{
		{PartElectrified, eID, fe.VehicleType, eKm},
		{PartNotElectrified, dID, fd.VehicleType, dKm},
		{PartElectrificationUnknown, leg.VehicleType, "", uKm},
	}
	own := 0
	for i, k := range kinds {
		if k.km > kinds[own].km {
			own = i
		}
	}
	var parts []LegPart
	var said []string
	for i, k := range kinds {
		if k.km <= 0 {
			continue
		}
		switch k.kind {
		case PartElectrified:
			said = append(said, fmt.Sprintf("%.1f km of electrified track on %s", k.km, k.name))
		case PartNotElectrified:
			said = append(said, fmt.Sprintf("%.1f km of track that isn't electrified on %s", k.km, k.name))
		default:
			said = append(said, fmt.Sprintf("%.1f km of track without recorded electrification on the traction-unknown value", k.km))
		}
		if i == own {
			continue
		}
		l := leg
		l.VehicleType = k.vt
		r, err := c.main(tonnes, k.km, dtype, l)
		if err != nil {
			return leg, dist, nil, "", err
		}
		parts = append(parts, LegPart{Kind: k.kind, Mode: Rail, DistanceKm: k.km, TonneKm: r.TonneKm,
			TTWKg: r.TTWKg, WTTKg: r.WTWKg - r.TTWKg, WTWKg: r.WTWKg, Method: r.Method, DataType: r.DataType,
			Factor: r.Factor, DAF: r.DAF, DAFSource: r.DAFSource})
	}
	leg.VehicleType = kinds[own].vt
	note := "Traction from the track (electrification in OpenStreetMap): " + strings.Join(said, ", ") +
		". GLEC gives rail values by traction; the track's electrification is taken as the train's."
	return leg, kinds[own].km, parts, note, nil
}

// legFactor is the factor for a leg of km, by the leg's places where the
// dataset has regional values.
func (c Calculator) legFactor(leg Leg, km float64) (Factor, string, error) {
	if pp, ok := c.Factors.(PlaceFactorProvider); ok {
		return pp.LegFactorAt(leg.Mode, leg.VehicleType, km, c.where(leg.From), c.where(leg.To))
	}
	if dp, ok := c.Factors.(DistanceFactorProvider); ok {
		return dp.LegFactorFor(leg.Mode, leg.VehicleType, km)
	}
	f, err := c.Factors.LegFactor(leg.Mode, leg.VehicleType)
	return f, "", err
}

// main calculates a leg, or the part of it left after LegParts, over km.
func (c Calculator) main(tonnes, dist float64, dtype string, leg Leg) (LegResult, error) {
	lr := LegResult{TonneKm: tonnes * dist}

	if leg.LoadFactor != 0 && leg.LoadTonnes != 0 {
		return LegResult{}, fmt.Errorf("%w: give load_factor or load_tonnes, not both", ErrInvalidLoad)
	}
	if leg.RepositioningKm != 0 {
		if leg.Mode != Road {
			return LegResult{}, fmt.Errorf("%w: repositioning_km is for trucks (road legs); for other modes it is in the vehicle's factor or measured fuel", ErrInvalidLoad)
		}
		if leg.Fuel != nil || leg.EnergyKWhPerTkm != 0 {
			return LegResult{}, fmt.Errorf("%w: repositioning_km uses the load model; with measured fuel or energy, include the empty km in the fuel or energy", ErrInvalidLoad)
		}
		if leg.LoadFactor == 0 && leg.LoadTonnes == 0 {
			leg.LoadTonnes = tonnes // a dedicated truck: the shipment is its whole load
		}
	}
	if err := oneMethod(leg); err != nil { // after repositioning's load: own_factor with it is two ways
		return LegResult{}, err
	}
	// Fields only one way of calculating uses, refused with any other
	// (they would be ignored without a word).
	if leg.Country != "" && leg.EnergyKWhPerTkm == 0 {
		return LegResult{}, fmt.Errorf("%w: country is only used with energy_kwh_per_tkm", ErrInvalidEnergy)
	}
	if leg.EmptyTripFactor != 0 && leg.LoadFactor == 0 && leg.LoadTonnes == 0 {
		return LegResult{}, fmt.Errorf("%w: empty_trip_factor needs load_factor or load_tonnes", ErrInvalidLoad)
	}
	if leg.OwnFactor != nil {
		return c.ownLeg(lr, leg, tonnes, dist, dtype)
	}
	vesselNote := ""
	if leg.VesselIMO != "" {
		vr, note, ok, err := c.vesselLeg(lr, leg, tonnes, dist, dtype)
		if err != nil {
			return LegResult{}, err
		}
		if ok {
			vr.FactorNote = note
			return vr, nil
		}
		vesselNote = note
	}
	if leg.EnergyKWhPerTkm != 0 || leg.Fuel != nil {
		// Energy per tonne-km and the shipment's share of measured fuel
		// take the leg's tonne-km as they are: no factor says what kind of
		// distance it wants, but it must be one of the mode (see adjust).
		if _, _, err := c.adjust(leg.Mode, dtype, "", dist); err != nil {
			return LegResult{}, err
		}
	}
	if leg.EnergyKWhPerTkm != 0 {
		return c.energyLeg(lr, leg)
	}
	if leg.Fuel != nil {
		return c.fuelLeg(lr, *leg.Fuel, c.where(leg.From), c.where(leg.To))
	}
	if leg.LoadFactor != 0 || leg.LoadTonnes != 0 {
		return c.loadLeg(lr, leg, tonnes, dist, dtype)
	}

	f, note, err := c.legFactor(leg, dist)
	if err == nil && leg.Mode == Air && dtype == DistActual && f.DistanceBasis == DistGCD {
		// A factor by haul (GLEC's air rows: short < 1,500 km, long) is
		// per great-circle km: choose it by the flight's great circle.
		if gcd, _, aerr := c.adjust(Air, DistActual, DistGCD, dist); aerr == nil && gcd != dist {
			f, note, err = c.legFactor(leg, gcd)
		}
	}
	if err != nil {
		return LegResult{}, err
	}
	lr.FactorNote = strings.TrimSpace(vesselNote + " " + note)
	if cp, ok := c.Factors.(CargoProvider); ok && leg.CargoType != "" {
		var note string
		if f, note, err = cp.CargoFactor(leg.Mode, f, leg.CargoType); err != nil {
			return LegResult{}, err
		}
		lr.FactorNote = strings.TrimSpace(lr.FactorNote + " " + note)
	}
	if f.TonnesPerTEU > 0 && leg.teu > 0 {
		// Published per TEU-km and the cargo is given in TEU: per TEU, not
		// per tonne (GLEC Framework v3.3 p. 134: TEU × km × g/TEU-km).
		tonnes = leg.teu * f.TonnesPerTEU
		lr.FactorTonnes = tonnes
		lr.FactorNote = strings.TrimSpace(lr.FactorNote + " " + fmt.Sprintf("Per TEU-km, as published: %g TEU × %g t per TEU the value is held at.", leg.teu, f.TonnesPerTEU))
	}
	return c.perTonneKm(lr, MethodIntensity, leg.Mode, f, tonnes, dist, dtype)
}

// finish fills in a leg result's WTT, intensity and data type.
func finish(lr *LegResult) {
	lr.WTTKg = lr.WTWKg - lr.TTWKg
	if lr.TonneKm > 0 {
		lr.IntensityG = lr.WTWKg * 1000 / lr.TonneKm
	}
	lr.DataType = dataType(lr.Method)
	if lr.Method == MethodIntensity && lr.Factor != nil && lr.Factor.DataType != "" {
		lr.DataType = lr.Factor.DataType
	}
}

// oneMethod refuses a leg given more than one way of calculating it.
func oneMethod(leg Leg) error {
	if leg.LoadFactor != 0 && leg.LoadTonnes != 0 {
		return fmt.Errorf("%w: give load_factor or load_tonnes, not both", ErrInvalidLoad)
	}
	methods := 0
	for _, set := range []bool{leg.Fuel != nil, leg.LoadFactor != 0 || leg.LoadTonnes != 0, leg.EnergyKWhPerTkm != 0, leg.OwnFactor != nil, leg.VesselIMO != ""} {
		if set {
			methods++
		}
	}
	if methods > 1 {
		return fmt.Errorf("%w: a leg takes one of fuel, a load (load_factor or load_tonnes), energy_kwh_per_tkm, own_factor and vessel_imo, not several", ErrInvalidInput)
	}
	return nil
}

// dieselTrain is the vehicle type for track that isn't electrified on a
// rail leg calculated from electricity, and a note when it isn't the
// leg's own: when the leg's own value includes electric traction (an
// electric row, or an average with an electric part), its diesel
// counterpart for the same region, commodity and temperature control
// (".../electric/..." → ".../diesel/...", "average_traction_unknown" →
// "diesel/average_mixed"), else the dataset's "freight_train_diesel".
// A diesel value (GLEC's North American average) or one that can't be
// split (India's) stays as it is. A leg without a type starts from the
// dataset's "freight_train" (by region), else "freight_train_diesel".
func (c Calculator) dieselTrain(leg Leg, km float64) (string, string) {
	if leg.VehicleType == "" { // no type given: the dataset's regional rail value ("freight_train") where there is one
		leg.VehicleType = "freight_train"
		if _, err := c.Factors.LegFactor(Rail, leg.VehicleType); err != nil {
			leg.VehicleType = "freight_train_diesel"
		}
	}
	f, _, err := c.legFactor(leg, km)
	if err != nil {
		return leg.VehicleType, "" // main reports an error
	}
	if !(electricFactor(f.VehicleType) || f.ElectricityG > 0) {
		return leg.VehicleType, fmt.Sprintf("Track that isn't electrified: %s (diesel).", f.VehicleType)
	}
	var try []string
	parts := strings.Split(f.VehicleType, "/")
	for i, p := range parts {
		if p == "electric" {
			q := append([]string(nil), parts...)
			q[i] = "diesel"
			try = append(try, strings.Join(q, "/"))
		}
	}
	if strings.Contains(f.VehicleType, "average_traction_unknown") {
		try = append(try, strings.Replace(f.VehicleType, "average_traction_unknown", "diesel/average_mixed", 1))
	}
	try = append(try, "freight_train_diesel")
	for _, vt := range try {
		if d, err := c.Factors.LegFactor(Rail, vt); err == nil && !electricFactor(d.VehicleType) && d.ElectricityG == 0 {
			return vt, fmt.Sprintf("Track that isn't electrified: %s (diesel), the diesel counterpart of %s.", d.VehicleType, f.VehicleType)
		}
	}
	return leg.VehicleType, ""
}

// perTonneKm fills in a leg calculated from an emission intensity:
// emissions = tonne-km x DAF x intensity (GLEC Framework, ISO 14083), the
// DAF turning the leg's distance into the type of distance f is per.
func (c Calculator) perTonneKm(lr LegResult, method string, mode Mode, f Factor, tonnes, dist float64, dtype string) (LegResult, error) {
	adjKm, daf, err := c.adjust(mode, dtype, f.DistanceBasis, dist)
	if err != nil {
		return LegResult{}, err
	}
	if daf != nil && dist > 0 {
		lr.DAF, lr.DAFSource = adjKm/dist, daf.Source
	}
	adjTkm := tonnes * adjKm
	lr.Method = method
	lr.Factor = &f
	lr.TTWKg = adjTkm * f.TTW / 1000
	lr.WTWKg = adjTkm * f.WTW() / 1000
	return lr, nil
}

// where is a location's country, from Places when it can tell.
func (c Calculator) where(l Location) Where {
	w := Where{Lat: l.Lat, Lon: l.Lon}
	if cr, ok := c.Places.(Countrier); ok && !isZero(l) {
		w.Country = cr.Country(l)
	}
	return w
}

// ownLeg calculates a leg with the carrier's or the user's own intensity:
// primary data (ISO 14083 7.2.3), with a DAF when its distance basis
// differs from the leg's distance.
func (c Calculator) ownLeg(lr LegResult, leg Leg, tonnes, dist float64, dtype string) (LegResult, error) {
	o := *leg.OwnFactor
	switch {
	case !(o.WTW > 0) || math.IsInf(o.WTW, 0):
		return LegResult{}, fmt.Errorf("%w: own_factor.wtw_g_per_tkm must be > 0", ErrInvalidInput)
	case o.TTW == nil:
		return LegResult{}, fmt.Errorf("%w: own_factor needs ttw_g_per_tkm too, the tank-to-wheel part of wtw_g_per_tkm "+
			"(0 only when no fuel is burnt in the vehicle, e.g. electric): without it TTW, WTT and the GHG Protocol scopes can't be split", ErrInvalidInput)
	case !(*o.TTW >= 0) || *o.TTW > o.WTW:
		return LegResult{}, fmt.Errorf("%w: own_factor.ttw_g_per_tkm must be between 0 and wtw_g_per_tkm", ErrInvalidInput)
	case strings.TrimSpace(o.Source) == "":
		return LegResult{}, fmt.Errorf("%w: own_factor needs a source: who measured it, and for what", ErrInvalidInput)
	}
	basis := o.DistanceBasis
	switch basis {
	case "":
		// Per the leg's own kind of distance, which must be one of the mode.
		if _, _, err := c.adjust(leg.Mode, dtype, "", dist); err != nil {
			return LegResult{}, err
		}
		basis = dtype
	case DistSFD, DistGCD, DistActual:
	default:
		return LegResult{}, fmt.Errorf("%w: own_factor.distance_basis must be sfd, gcd or actual", ErrInvalidInput)
	}
	vt := leg.VehicleType
	if vt == "" {
		vt = "own"
	}
	f := Factor{Mode: leg.Mode, VehicleType: vt, TTW: *o.TTW, WTT: o.WTW - *o.TTW, Source: "Own value: " + strings.TrimSpace(o.Source),
		DataType: DataPrimary, DistanceBasis: basis}
	if leg.CargoType != "" {
		lr.FactorNote = fmt.Sprintf("Cargo type %q isn't applied here: it chooses default values, and this leg uses its own intensity.", leg.CargoType)
	}
	return c.perTonneKm(lr, MethodIntensity, leg.Mode, f, tonnes, dist, dtype)
}

func (c Calculator) fuelLeg(lr LegResult, fu FuelUse, from, to Where) (LegResult, error) {
	if strings.TrimSpace(fu.Fuel) == "" {
		return LegResult{}, fmt.Errorf("%w: give the fuel's name (e.g. diesel)", ErrInvalidFuel)
	}
	if !(fu.Amount > 0) || math.IsInf(fu.Amount, 0) || !(fu.VehicleTonneKm >= 0) {
		return LegResult{}, fmt.Errorf("%w: amount must be > 0 and vehicle_tonne_km >= 0", ErrInvalidFuel)
	}
	share := 1.0
	if fu.VehicleTonneKm > 0 {
		share = lr.TonneKm / fu.VehicleTonneKm
		if share > 1+1e-9 {
			return LegResult{}, fmt.Errorf("%w: shipment tonne-km %.2f exceeds vehicle tonne-km %.2f",
				ErrInvalidFuel, lr.TonneKm, fu.VehicleTonneKm)
		}
	}
	var ff FuelFactor
	var err error
	if o := fu.Factor; o != nil {
		switch {
		case !(o.WTW > 0) || math.IsInf(o.WTW, 0):
			return LegResult{}, fmt.Errorf("%w: fuel.factor.wtw_kg_per_unit must be > 0", ErrInvalidFuel)
		case o.TTW == nil:
			return LegResult{}, fmt.Errorf("%w: fuel.factor needs ttw_kg_per_unit too, the tank-to-wheel part of wtw_kg_per_unit "+
				"(0 only for energy not burnt in the vehicle, e.g. electricity): without it TTW, WTT and the GHG Protocol scopes can't be split", ErrInvalidFuel)
		case !(*o.TTW >= 0) || *o.TTW > o.WTW:
			return LegResult{}, fmt.Errorf("%w: fuel.factor.ttw_kg_per_unit must be between 0 and wtw_kg_per_unit", ErrInvalidFuel)
		case !(o.BiogenicCO2 >= 0) || math.IsInf(o.BiogenicCO2, 0):
			return LegResult{}, fmt.Errorf("%w: fuel.factor.biogenic_co2_kg_per_unit must be >= 0", ErrInvalidFuel)
		case strings.TrimSpace(o.Source) == "" || strings.TrimSpace(o.Unit) == "":
			return LegResult{}, fmt.Errorf("%w: fuel.factor needs a unit and a source", ErrInvalidFuel)
		}
		ff = FuelFactor{Fuel: fu.Fuel, Unit: o.Unit, TTW: *o.TTW, WTT: o.WTW - *o.TTW, Source: "Own value: " + strings.TrimSpace(o.Source),
			BiogenicCO2: o.BiogenicCO2}
	} else if pf, ok := c.Factors.(PlaceFuelProvider); ok {
		ff, lr.FactorNote, err = pf.FuelFactorAt(fu.Fuel, from, to)
	} else {
		ff, err = c.Factors.FuelFactor(fu.Fuel)
	}
	if err != nil {
		return LegResult{}, err
	}
	lr.Method = MethodFuel
	lr.FuelFactor = &ff
	lr.AllocationShare = share
	lr.TTWKg = fu.Amount * ff.TTW * share
	lr.WTWKg = fu.Amount * ff.WTW() * share
	lr.BiogenicCO2Kg = fu.Amount * ff.BiogenicCO2 * share
	return lr, nil
}

func (c Calculator) loadLeg(lr LegResult, leg Leg, tonnes, dist float64, dtype string) (LegResult, error) {
	lmp, ok := c.Factors.(LoadModelProvider)
	if !ok {
		return LegResult{}, fmt.Errorf("%w: dataset has no load models", ErrInvalidLoad)
	}
	m, err := lmp.LoadModel(leg.Mode, leg.VehicleType)
	if err != nil {
		return LegResult{}, err
	}
	// A load factor is a share of the model's payload: the dataset's average
	// full load, not the truck's rated payload (as in GLEC and EcoTransIT),
	// so the source says how many tonnes it means.
	// Repositioning km are empty running for this trip: as empty km per
	// loaded km (actual), they join the empty trip factor.
	adjKm, _, err := c.adjust(leg.Mode, dtype, m.DistanceBasis, dist)
	if err != nil {
		return LegResult{}, err
	}
	etf := leg.EmptyTripFactor
	if leg.RepositioningKm > 0 {
		if adjKm <= 0 {
			return LegResult{}, fmt.Errorf("%w: repositioning_km needs a loaded distance > 0", ErrInvalidLoad)
		}
		etf += leg.RepositioningKm / adjKm
	}
	lf, load := leg.LoadFactor, fmt.Sprintf("load factor %g = %.1f t on the vehicle, a share of the model's %.1f t payload "+
		"(an average full load, not the rated payload; give load_tonnes to set the tonnes)", leg.LoadFactor, leg.LoadFactor*m.PayloadT, m.PayloadT)
	var ttw, wtt float64
	if leg.LoadTonnes != 0 {
		// Tonnes on the vehicle, as a share of the model's payload. Loads
		// above it are real (its "100% laden" is an average full load, not
		// the legal maximum), so the model is extended linearly up to
		// MaxLoadFactor.
		if !(leg.LoadTonnes > 0) {
			return LegResult{}, fmt.Errorf("%w: load_tonnes must be > 0, got %v", ErrInvalidLoad, leg.LoadTonnes)
		}
		if leg.LoadTonnes < tonnes*(1-1e-9) {
			return LegResult{}, fmt.Errorf("%w: load_tonnes %g t is less than the shipment's own %g t: it is all cargo on the vehicle, this shipment's included",
				ErrInvalidLoad, leg.LoadTonnes, round3(tonnes))
		}
		lf = leg.LoadTonnes / m.PayloadT
		if lf > MaxLoadFactor {
			return LegResult{}, fmt.Errorf("%w: load_tonnes %g t is more than this vehicle's load model goes: %.1f t (%g × its %.1f t payload)",
				ErrInvalidLoad, leg.LoadTonnes, MaxLoadFactor*m.PayloadT, MaxLoadFactor, m.PayloadT)
		}
		load = fmt.Sprintf("load %g t, %.0f%% of the model's payload", leg.LoadTonnes, lf*100)
		if lf > 1 {
			load += ", extended beyond its 100% laden"
		}
		ttw, wtt, err = m.perTonneKm(lf, etf, MaxLoadFactor)
	} else {
		// The same rule as load_tonnes: the vehicle carries at least this
		// shipment.
		if onVehicle := leg.LoadFactor * m.PayloadT; onVehicle < tonnes*(1-1e-9) {
			return LegResult{}, fmt.Errorf("%w: load_factor %g is %.2f t on the vehicle (of the model's %.1f t payload), less than the shipment's own %g t; give load_tonnes for all cargo on the vehicle",
				ErrInvalidLoad, leg.LoadFactor, onVehicle, m.PayloadT, round3(tonnes))
		}
		ttw, wtt, err = m.PerTonneKm(lf, etf)
	}
	if err != nil {
		return LegResult{}, err
	}
	f := Factor{
		Mode: m.Mode, VehicleType: m.VehicleType, TTW: ttw, WTT: wtt, Year: m.Year,
		Source: fmt.Sprintf("load model (%s, empty trip factor %g%s, payload %.1f t) from %s",
			load, round3(etf), repoText(leg.RepositioningKm), m.PayloadT, m.Source),
	}
	f.DistanceBasis = m.DistanceBasis
	lr.LoadFactor, lr.LoadTonnes, lr.EmptyTripFactor, lr.PayloadT = lf, leg.LoadTonnes, etf, m.PayloadT
	lr.RepositioningKm = leg.RepositioningKm
	return c.perTonneKm(lr, MethodLoadModel, leg.Mode, f, tonnes, dist, dtype)
}

func (c Calculator) distance(ctx context.Context, leg Leg) (rt Route, method, dtype string, err error) {
	if leg.DistanceKm > 0 {
		return Route{Km: leg.DistanceKm}, DistanceGiven, leg.DistanceType, nil
	}
	if leg.DistanceType != "" {
		return Route{}, "", "", fmt.Errorf("%w: distance_type describes distance_km, which is not given", ErrInvalidInput)
	}
	if c.Distances == nil {
		return Route{}, "", "", errors.New("no distance given and no distance provider")
	}
	if leg.Vehicle != nil && leg.Mode == Road {
		ctx = WithVehicle(ctx, leg.Vehicle)
	}
	if r, ok := c.Distances.(Router); ok {
		rt, err = r.Route(ctx, leg.Mode, leg.From, leg.To)
	} else if leg.Vehicle != nil && leg.Mode == Road {
		return Route{}, "", "", fmt.Errorf("%w: road routing here can't keep to a vehicle's limits", ErrNoTruckRoute)
	} else {
		rt.Km, err = c.Distances.Distance(ctx, leg.Mode, leg.From, leg.To)
	}
	if err != nil {
		return Route{}, "", "", fmt.Errorf("distance: %w", err)
	}
	for _, r := range append([]Route{rt}, rt.Alternatives...) {
		if err := checkRoute(r); err != nil {
			return Route{}, "", "", err
		}
	}
	if dm, ok := c.Distances.(DistanceMethoder); ok {
		method = dm.DistanceMethod(leg.Mode)
	}
	if dt, ok := c.Distances.(DistanceTyper); ok {
		dtype = dt.DistanceType(leg.Mode)
	}
	return rt, method, dtype, nil
}

// checkRoute checks what a router returned: parts within the route, and
// km by country and region adding up.
func checkRoute(rt Route) error {
	d := rt.Km
	for k, v := range rt.Parts {
		if !(v >= 0) || v > d*(1+1e-9) {
			return fmt.Errorf("distance: route part %s of %v km in a %v km route", k, v, d)
		}
	}
	countries, err := kmWithin(rt.CountryKm, d, "country", "route")
	if err != nil {
		return err
	}
	if _, err = kmWithin(rt.RegionKm, countries, "region", "km by country"); err != nil {
		return err
	}
	return sectionsWithin(rt.CountrySections, d)
}

// sectionsWithin checks a route's country sections: end to end from 0 to
// the route's km, and each section's regions end to end over it.
func sectionsWithin(secs []CountrySection, km float64) error {
	at := 0.0
	for _, s := range secs {
		if !(s.FromKm == at && s.ToKm > s.FromKm) {
			return fmt.Errorf("distance: country section %s %v-%v km after %v km", s.Country, s.FromKm, s.ToKm, at)
		}
		rat := s.FromKm
		for _, r := range s.Regions {
			if !(r.FromKm == rat && r.ToKm > r.FromKm) {
				return fmt.Errorf("distance: region section %s %v-%v km after %v km", r.Region, r.FromKm, r.ToKm, rat)
			}
			rat = r.ToKm
		}
		if len(s.Regions) > 0 && rat != s.ToKm {
			return fmt.Errorf("distance: regions of country section %s end at %v km, the section at %v km", s.Country, rat, s.ToKm)
		}
		at = s.ToKm
	}
	if len(secs) > 0 && math.Abs(at-km) > 1e-6*km+1e-3 {
		return fmt.Errorf("distance: country sections end at %v km in a %v km route", at, km)
	}
	return nil
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// kmWithin checks a split of km (by country or region): no negative or
// NaN parts, adding up to at most total (within rounding). It returns
// their sum.
func kmWithin(km map[string]float64, total float64, what, of string) (float64, error) {
	var sum float64
	for k, v := range km {
		if !(v >= 0) {
			return 0, fmt.Errorf("distance: %v km in %s %s", v, what, k)
		}
		sum += v
	}
	if sum > total*(1+1e-6)+1e-3 {
		return 0, fmt.Errorf("distance: %v km by %s in %v %s", sum, what, total, of)
	}
	return sum, nil
}

func repoText(km float64) string {
	if km <= 0 {
		return ""
	}
	return fmt.Sprintf(", including %g km repositioning", km)
}

func legCargo(legs []Leg) []string {
	var out []string
	for _, l := range legs {
		out = append(out, l.CargoType)
	}
	return out
}
