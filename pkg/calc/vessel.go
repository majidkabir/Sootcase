package calc

import (
	"fmt"
	"regexp"
	"strings"
)

// groups is a number written in groups of three digits (9,811,000).
var groups = regexp.MustCompile(`^\d{1,3}([,. ']\d{3})+$`)

// Vessel is a ship and its own emission intensity, from what it reported
// for a year (the EU MRV system: Regulation (EU) 2015/757).
type Vessel struct {
	IMO      string `json:"imo"`
	Name     string `json:"name"`
	ShipType string `json:"ship_type"`
	Year     int    `json:"year"`
	// CargoT is the cargo it carried on average (tonnes on board).
	CargoT float64 `json:"cargo_t"`
	// TTW and WTW are g CO2e per tonne-km of distance actually sailed.
	TTW float64 `json:"ttw_g_per_tkm"`
	WTW float64 `json:"wtw_g_per_tkm"`
}

// VesselProvider finds a ship by IMO number (seven digits) and its own
// intensity as a factor per tonne-km of distance actually sailed.
type VesselProvider interface {
	Vessel(imo string) (Vessel, Factor, bool)
}

// IMO reads an IMO ship number ("9811000", "IMO 9811000") and checks its
// check digit: the first six digits times 7, 6, 5, 4, 3 and 2 add up to a
// number whose last digit is the seventh.
func IMO(s string) (string, error) {
	n := strings.ToUpper(strings.TrimSpace(s))
	n = strings.TrimSpace(strings.TrimPrefix(n, "IMO"))
	n = strings.TrimSpace(strings.TrimPrefix(n, ":"))
	// As a spreadsheet may write it: 9811000.0, or in groups of three.
	n = strings.TrimSuffix(n, ".0")
	if groups.MatchString(n) {
		n = strings.NewReplacer(",", "", ".", "", " ", "", "'", "").Replace(n)
	}
	ok := len(n) == 7
	sum := 0
	for i := 0; ok && i < 7; i++ {
		if n[i] < '0' || n[i] > '9' {
			ok = false
			break
		}
		if i < 6 {
			sum += int(n[i]-'0') * (7 - i)
		}
	}
	if !ok || sum%10 != int(n[6]-'0') {
		return "", fmt.Errorf("%w: vessel_imo %q is not an IMO number (seven digits, the last a check digit)", ErrInvalidInput, s)
	}
	return n, nil
}

// vesselLeg calculates a sea leg with its ship's own reported intensity,
// or says why it can't: ok is false for a ship with no report, and the
// note says so (the leg then takes its vehicle type's default value).
func (c Calculator) vesselLeg(lr LegResult, leg Leg, tonnes, dist float64, dtype string) (LegResult, string, bool, error) {
	if leg.Mode != Sea {
		return LegResult{}, "", false, fmt.Errorf("%w: vessel_imo is for sea legs", ErrInvalidInput)
	}
	imo, err := IMO(leg.VesselIMO)
	if err != nil {
		return LegResult{}, "", false, err
	}
	var v Vessel
	var f Factor
	found := false
	if c.Vessels != nil {
		v, f, found = c.Vessels.Vessel(imo)
	}
	if !found {
		if leg.VehicleType == "" {
			return LegResult{}, "", false, fmt.Errorf("%w: ship IMO %s has no full-year EU MRV report in Sootcase's list; "+
				"give vehicle_type too, for a default value", ErrInvalidInput, imo)
		}
		return lr, fmt.Sprintf("Ship IMO %s has no full-year EU MRV report in Sootcase's list: the default value for %s is used.", imo, leg.VehicleType), false, nil
	}
	var notes []string
	if leg.VehicleType != "" {
		notes = append(notes, fmt.Sprintf("Vehicle type %q isn't used: the leg takes the ship's own reported value.", leg.VehicleType))
	}
	if leg.CargoType != "" {
		notes = append(notes, fmt.Sprintf("Cargo type %q isn't applied here: it chooses default values, and this leg uses the ship's own reported value.", leg.CargoType))
	}
	lr, err = c.perTonneKm(lr, MethodIntensity, Sea, f, tonnes, dist, dtype)
	if err != nil {
		return LegResult{}, "", false, err
	}
	lr.Vessel = &v
	return lr, strings.Join(notes, " "), true, nil
}
