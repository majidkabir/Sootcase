package calc

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Terminal handlings at a change of mode: Calculate adds one at each change
// between legs that go through an intermodal terminal (addTerminals), and
// route changes (recommendations, scenarios) add those their new legs need.
//
// GLEC Framework v3.3 counts hub operations at intermodal terminals per
// container (Module 2, Table 3, p. 97); ISO 14083 makes transshipments part
// of a transport chain's emissions. There is no GLEC default for airports
// or for Ro-Ro and bulk terminals, and GLEC leaves self-driving cargo at
// Ro-Ro terminals out of hub emissions (Section 1 Chapter 4, logistics
// hubs), so those are not counted.

// IntermodalTerminal is the hub type of an added terminal handling.
const IntermodalTerminal = "intermodal_terminal"

// Unitised says whether a leg's cargo goes through an intermodal terminal
// when the mode changes: road and rail always; inland waterway and sea only
// on container vessels; air never (no GLEC default for airports).
func Unitised(l LegResult) bool {
	switch l.Mode {
	case Road, Rail:
		return true
	case InlandWaterway, Sea:
		vt := l.VehicleType
		if l.Factor != nil {
			vt += " " + l.Factor.VehicleType
		}
		return strings.Contains(strings.ToLower(vt), "container")
	}
	return false
}

// TerminalHandlings counts the changes of mode at an intermodal terminal in
// r, and the ends of the legs in newLegs (by leg id) where the shipment
// starts or ends: the cargo was on a truck there before, so it is handled
// at the terminal from or to the truck even when the road to it is too
// short to count (GapKm).
func TerminalHandlings(r Result, newLegs map[string]bool) int {
	n := 0
	for i := 1; i < len(r.Legs); i++ {
		a, b := r.Legs[i-1], r.Legs[i]
		if a.Mode != b.Mode && Unitised(a) && Unitised(b) {
			n++
		}
	}
	if k := len(r.Legs); k > 0 {
		if l := r.Legs[0]; newLegs[l.LegID] && l.Mode != Road && Unitised(l) {
			n++
		}
		if l := r.Legs[k-1]; newLegs[l.LegID] && l.Mode != Road && Unitised(l) {
			n++
		}
	}
	return n
}

// Containers is the number of containers a shipment of weightKg is handled
// in at a terminal, and how it was set: the shipment's TEU, or its tonnes ÷
// GLEC's tonnes per TEU for its cargo type (light, heavy) or the average
// (GLEC Framework v3.3, Section 1 Chapter 4, logistics hubs: 10 t per TEU,
// 6 light, 14.5 heavy). Table 3 gives no container size, so a container is
// counted as one TEU. An error says why it can't be counted.
func (c Calculator) Containers(s Shipment, weightKg float64) (float64, string, error) {
	if _, err := c.Factors.HubFactor(IntermodalTerminal); err != nil {
		return 0, "", errors.New("the factor set has no intermodal terminal value")
	}
	if s.TEU > 0 {
		return s.TEU, "the shipment's TEU", nil
	}
	clp, ok := c.Factors.(ContainerLoadProvider)
	if !ok {
		return 0, "", errors.New("the factor set has no tonnes per TEU")
	}
	profile := DefaultContainerLoad
	if s.CargoType == "light" || s.CargoType == "heavy" {
		profile = s.CargoType
	}
	perTEU, err := clp.ContainerLoad(profile)
	if err != nil || perTEU <= 0 {
		return 0, "", errors.New("the factor set has no tonnes per TEU")
	}
	if weightKg <= 0 {
		return 0, "", errors.New("no weight")
	}
	return weightKg / 1000 / perTEU, fmt.Sprintf("TEU = tonnes ÷ %g, GLEC %s", perTEU, profile), nil
}

// FactorCargo is the GLEC cargo category a default value is for, from its
// id: "temperature_controlled", "light", "heavy" or "container" (a whole
// id segment: India's "heavy_cv_1" is a vehicle class); "" for an
// average/mixed load or no value.
func FactorCargo(f *Factor) string {
	if f == nil {
		return ""
	}
	vt := f.VehicleType
	if strings.Contains(vt, "temperature_controlled") || strings.HasSuffix(vt, "/refrigerated") || strings.HasSuffix(vt, "/reefer") ||
		strings.HasPrefix(vt, "hgv_refrigerated") { // DESNZ's refrigerated HGVs ("hgv_non_refrigerated_..." aren't)
		return "temperature_controlled"
	}
	for _, seg := range strings.Split(vt, "/") {
		if seg == "light" || seg == "heavy" || seg == "container" {
			return seg
		}
	}
	return ""
}

// CarriedCargo is the cargo type a new leg replacing l (whose own value is
// f) takes: l's own, else the shipment's, else, for a value given for
// temperature-controlled or container cargo by its vehicle type, that
// category, so the new vehicle's value is for the same cargo ("" for
// none). A leg's own "average" stays: the shipment's doesn't apply to it.
func CarriedCargo(l Leg, shipmentCargo string, f *Factor) string {
	if l.CargoType != "" {
		return l.CargoType // "average" too: the shipment's doesn't apply to the leg
	}
	if shipmentCargo != "" && shipmentCargo != "average" {
		return "" // the shipment's applies to the new leg too
	}
	if k := FactorCargo(f); k == "temperature_controlled" || k == "container" {
		return k
	}
	return ""
}

// AddedModeChange marks a terminal handling the calculator added at a
// change of mode (HubResult.Added).
const AddedModeChange = "mode_change"

type noTerminals struct{}

// WithoutTerminals makes Calculate count no terminal handlings at changes
// of mode for shipments that don't say (Shipment.AddTerminals nil).
func WithoutTerminals(ctx context.Context) context.Context {
	return context.WithValue(ctx, noTerminals{}, true)
}

func (c Calculator) terminalsOn(ctx context.Context, s Shipment) bool {
	if s.AddTerminals != nil {
		return *s.AddTerminals
	}
	off, _ := ctx.Value(noTerminals{}).(bool)
	return !off && !c.NoTerminals
}

// AddedTerminals is the number of terminal handlings Calculate added to r
// at changes of mode.
func AddedTerminals(r Result) int {
	n := 0
	for _, h := range r.Hubs {
		if h.Added == AddedModeChange {
			n++
		}
	}
	return n
}

// addTerminals adds to res a handling at an intermodal terminal at each
// change of mode between legs whose cargo goes through one (Unitised): ISO
// 14083 counts hub operations in a transport chain's emissions, and GLEC
// v3.3 gives intermodal terminals per container (Module 2, Table 3, p. 97;
// temperature-controlled where a leg on either side carries such cargo).
// Not when the shipment lists hubs itself (they say where its cargo is
// handled) or turns it off, nor with a factor set that has no intermodal
// terminal value; when the containers can't be counted, a warning says so.
func (c Calculator) addTerminals(ctx context.Context, s Shipment, res *Result, tonnes float64) error {
	if len(s.Hubs) > 0 || !c.terminalsOn(ctx, s) {
		return nil
	}
	var at [][2]LegResult
	for i := 1; i < len(res.Legs); i++ {
		a, b := res.Legs[i-1], res.Legs[i]
		if a.Mode != b.Mode && Unitised(a) && Unitised(b) {
			at = append(at, [2]LegResult{a, b})
		}
	}
	if len(at) == 0 {
		return nil
	}
	if _, err := c.Factors.HubFactor(IntermodalTerminal); err != nil {
		return nil // a factor set without GLEC's terminal value (a custom one): nothing to count with
	}
	n, rule, err := c.Containers(s, res.WeightKg)
	if err != nil {
		res.Warnings = append(res.Warnings, Warning{WarnTerminals,
			fmt.Sprintf("%d terminal handling(s) at a change of mode not counted: %v", len(at), err)})
		return nil
	}
	for k, ab := range at {
		// The legs' cargo as calculated (a leg's own "average" stays ambient
		// though the shipment's is temperature-controlled).
		cargo := ""
		for _, l := range ab {
			if l.CargoType == "temperature_controlled" || FactorCargo(l.Factor) == "temperature_controlled" {
				cargo = "temperature_controlled"
			}
		}
		h, err := c.Hub(HubStop{ID: fmt.Sprintf("terminal-%d", k+1), HubType: IntermodalTerminal, Containers: n}, cargo, tonnes)
		if err != nil {
			return err
		}
		h.Added = AddedModeChange
		what := fmt.Sprintf("Added: %s to %s at a terminal, %s containers (%s).", ab[0].Mode, ab[1].Mode, strconv.FormatFloat(round3(n), 'f', -1, 64), rule)
		h.Note = strings.TrimSpace(what + " " + h.Note)
		res.Hubs = append(res.Hubs, h)
		res.WTWKg += h.WTWKg
		if h.TTWKg != nil {
			res.TTWKg += *h.TTWKg
		}
	}
	return nil
}
