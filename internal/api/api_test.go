package api

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/majidkabir/sootcase/pkg/calc"
	"github.com/majidkabir/sootcase/pkg/distance"
	"github.com/majidkabir/sootcase/pkg/factors"
	"github.com/majidkabir/sootcase/pkg/places"
	"github.com/majidkabir/sootcase/pkg/vessels"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	ds, err := factors.Embedded("sample")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Calc: calc.Calculator{Factors: ds, Distances: distance.GreatCircle{}, Places: places.Codes{}}, Factors: ds}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url, body string) (*http.Response, map[string]any) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return resp, out
}

func TestCalculate(t *testing.T) {
	srv := newTestServer(t)
	// sample truck_40t: 60 + 15 g/tkm. 10 t x 500 km -> 375 kg WTW
	resp, out := post(t, srv.URL+"/v1/calculate",
		`{"id":"s1","weight_kg":10000,"legs":[{"id":"l1","mode":"road","vehicle_type":"truck_40t","distance_km":500}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %v", resp.StatusCode, out)
	}
	if out["wtw_kg"].(float64) != 375 {
		t.Errorf("wtw_kg = %v, want 375", out["wtw_kg"])
	}
}

func TestCalculate_Errors(t *testing.T) {
	srv := newTestServer(t)
	cases := []struct {
		name, body string
		status     int
	}{
		{"bad json", `{`, http.StatusBadRequest},
		{"unknown field", `{"weight_kg":1,"legz":[]}`, http.StatusBadRequest},
		{"zero weight", `{"weight_kg":0,"legs":[{"mode":"road"}]}`, http.StatusUnprocessableEntity},
		{"unknown vehicle", `{"weight_kg":1,"legs":[{"mode":"road","vehicle_type":"x","distance_km":1}]}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, out := post(t, srv.URL+"/v1/calculate", tc.body)
			if resp.StatusCode != tc.status || out["error"] == "" {
				t.Errorf("status %d body %v, want %d with error", resp.StatusCode, out, tc.status)
			}
		})
	}
}

func TestCalculateBatch(t *testing.T) {
	srv := newTestServer(t)
	resp, out := post(t, srv.URL+"/v1/calculate/batch", `{"shipments":[
		{"id":"ok","weight_kg":1000,"legs":[{"mode":"road","vehicle_type":"truck_40t","distance_km":100}]},
		{"id":"bad","weight_kg":0,"legs":[{"mode":"road"}]}
	]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	results := out["results"].([]any)
	if len(results) != 2 || out["failed"].(float64) != 1 {
		t.Fatalf("got %v", out)
	}
	if results[0].(map[string]any)["result"] == nil || results[1].(map[string]any)["error"] == nil {
		t.Errorf("got %v", results)
	}
}

func TestGetEndpoints(t *testing.T) {
	srv := newTestServer(t)
	for _, path := range []string{"/", "/healthz", "/v1/factors", "/openapi.yaml"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
	}
	resp, err := http.Get(srv.URL + "/v1/calculate")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /v1/calculate: status %d, want 405", resp.StatusCode)
	}
}

func TestReport(t *testing.T) {
	srv := newTestServer(t)
	body := `{"organisation":"Acme","period_from":"2026-01-01","period_to":"2026-03-31","shipments":[
		{"id":"ok","weight_kg":10000,"legs":[{"mode":"road","vehicle_type":"truck_40t","distance_km":500}]},
		{"id":"bad","weight_kg":0,"legs":[{"mode":"road"}]}]}`
	resp, out := post(t, srv.URL+"/v1/report", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %v", resp.StatusCode, out)
	}
	total := out["total"].(map[string]any)
	cov := out["coverage"].(map[string]any)
	if total["wtw_kg"].(float64) != 375 || cov["failed"].(float64) != 1 || out["organisation"] != "Acme" {
		t.Errorf("got total %v coverage %v", total, cov)
	}

	r, err := http.Post(srv.URL+"/v1/report?format=md", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var md strings.Builder
	_, _ = io.Copy(&md, r.Body)
	if r.StatusCode != http.StatusOK || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/markdown") ||
		!strings.Contains(md.String(), "**375.0**") {
		t.Errorf("markdown %d %q:\n%s", r.StatusCode, r.Header.Get("Content-Type"), md.String())
	}

	// Results each fine, totals beyond float64: refused, not a 500.
	var big []string
	for i := 0; i < 100; i++ {
		big = append(big, `{"id":"b`+strconv.Itoa(i)+`","weight_kg":1e305,"legs":[{"mode":"road","vehicle_type":"truck_40t","distance_km":500}]}`)
	}
	for _, f := range []string{"", "?format=md"} {
		if resp, _ := post(t, srv.URL+"/v1/report"+f, `{"shipments":[`+strings.Join(big, ",")+`]}`); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("overflowing totals %q: status %d", f, resp.StatusCode)
		}
	}

	for name, bad := range map[string]string{
		"bad date":  `{"period_from":"1 Jan","shipments":[]}`,
		"long text": `{"title":"` + strings.Repeat("x", maxMetaLen+1) + `","shipments":[]}`,
		"unknown":   `{"tittle":"x","shipments":[]}`,
	} {
		if resp, _ := post(t, srv.URL+"/v1/report", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}
}

func TestReport_CSV(t *testing.T) {
	srv := newTestServer(t)
	csv := "shipment_id,weight_kg,mode,vehicle_type,distance_km\nA,10000,road,truck_40t,500\nB,1000,road,truck_40t,abc\n"
	resp, err := http.Post(srv.URL+"/v1/report?organisation=Acme&period_from=2026-01-01", "text/csv; charset=utf-8", strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	cov := out["coverage"].(map[string]any)
	if resp.StatusCode != 200 || out["total"].(map[string]any)["wtw_kg"].(float64) != 375 ||
		cov["shipments"].(float64) != 2 || cov["failed"].(float64) != 1 || out["organisation"] != "Acme" {
		t.Errorf("status %d: %v", resp.StatusCode, out)
	}
	for name, bad := range map[string]string{"no header": "", "no id": "weight_kg\n1\n"} {
		r, _ := http.Post(srv.URL+"/v1/report", "text/csv", strings.NewReader(bad))
		r.Body.Close()
		if r.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, r.StatusCode)
		}
	}
	r, _ := http.Post(srv.URL+"/v1/report?period_to=yesterday", "text/csv", strings.NewReader(csv))
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Errorf("bad date: status %d", r.StatusCode)
	}
}

func TestReport_WithResultsAndMarkdown(t *testing.T) {
	srv := newTestServer(t)
	csv := "shipment_id,weight_kg,mode,vehicle_type,distance_km\nB,1000,road,truck_40t,abc\nA,10000,road,truck_40t,500\nC,2000,road,truck_40t,100\n"
	resp, err := http.Post(srv.URL+"/v1/report?results=true&markdown=true", "text/csv", strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out ReportResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || out.Coverage.Shipments != 3 || !strings.Contains(out.Markdown, "# ") || len(out.Results) != 3 {
		t.Fatalf("status %d, coverage %+v, markdown %d bytes, %d results", resp.StatusCode, out.Coverage, len(out.Markdown), len(out.Results))
	}
	// File order, the failed row included.
	for i, want := range []string{"B", "A", "C"} {
		if out.Results[i].ShipmentID != want {
			t.Errorf("result %d is %s, want %s", i, out.Results[i].ShipmentID, want)
		}
	}
	if out.Results[0].Error == "" || out.Results[1].Result == nil || out.Results[1].Result.WTWKg != 375 || len(out.Results[1].Result.Legs) != 1 {
		t.Errorf("results: %+v", out.Results)
	}
	// Without the flags, the report alone.
	r, _ := http.Post(srv.URL+"/v1/report", "text/csv", strings.NewReader(csv))
	var plain map[string]any
	_ = json.NewDecoder(r.Body).Decode(&plain)
	r.Body.Close()
	if _, ok := plain["results"]; ok {
		t.Error("results without ?results=true")
	}
}

func TestPlaces(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Get(srv.URL + "/v1/places?q=rotterdam&kind=port&limit=3")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out PlacesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || len(out.Places) == 0 || out.Places[0].Code != "NLRTM" || len(out.Places) > 3 {
		t.Fatalf("status %d: %+v", resp.StatusCode, out)
	}
	resp2, err := http.Get(srv.URL + "/v1/places?q=")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	b, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != 200 || !strings.Contains(string(b), `"places":[]`) {
		t.Fatalf("empty query: %d %s", resp2.StatusCode, b)
	}
}

func TestCalculate_LocationCode(t *testing.T) {
	srv := newTestServer(t)
	resp, out := post(t, srv.URL+"/v1/calculate",
		`{"weight_kg":1000,"legs":[{"mode":"air","vehicle_type":"freighter","from":{"code":"CPH"},"to":{"code":"HAM"}}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %v", resp.StatusCode, out)
	}
	resp, out = post(t, srv.URL+"/v1/calculate",
		`{"weight_kg":1000,"legs":[{"mode":"road","vehicle_type":"truck_40t","from":{"code":"QQQQQ"},"to":{"code":"DEHAM"}}]}`)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(out["error"]), "unknown location code") {
		t.Fatalf("unknown code: %d %v", resp.StatusCode, out)
	}
}

func TestCalculate_Path(t *testing.T) {
	srv := newTestServer(t)
	body := `{"weight_kg":1000,"legs":[{"mode":"air","vehicle_type":"freighter","from":{"code":"CPH"},"to":{"code":"HAM"}},{"mode":"road","vehicle_type":"truck_40t","distance_km":40}]}`
	_, out := post(t, srv.URL+"/v1/calculate?path=true", body)
	legs := out["legs"].([]any)
	if p, ok := legs[0].(map[string]any)["path"].([]any); !ok || len(p) != 2 {
		t.Fatalf("leg 1 path: %v", legs[0].(map[string]any)["path"])
	}
	if _, ok := legs[1].(map[string]any)["path"]; ok {
		t.Error("a leg without coordinates got a path")
	}
	_, out = post(t, srv.URL+"/v1/calculate", body)
	if _, ok := out["legs"].([]any)[0].(map[string]any)["path"]; ok {
		t.Error("path without asking")
	}
	for _, d := range []string{"simplified", "detailed", "full"} {
		if _, out = post(t, srv.URL+"/v1/calculate?path="+d, body); out["legs"].([]any)[0].(map[string]any)["path"] == nil {
			t.Errorf("path=%s: no path", d)
		}
	}
	if resp, out := post(t, srv.URL+"/v1/calculate?path=huge", body); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("path=huge: %d %v", resp.StatusCode, out)
	}
	resp, err := http.Get(srv.URL + "/static/leaflet.js")
	if err != nil || resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("leaflet.js: %v %v", resp, err)
	}
	resp.Body.Close()
	if resp, _ := http.Get(srv.URL + "/static/LICENSE"); resp.StatusCode != 404 {
		t.Error("other files served from static")
	}
}

func TestCalculate_OwnFactors(t *testing.T) {
	srv := newTestServer(t)
	body := `{"weight_kg":10000,"legs":[{"mode":"road","distance_km":300,"own_factor":{"wtw_g_per_tkm":80,"ttw_g_per_tkm":64,"source":"Carrier X 2025"}},` +
		`{"mode":"road","vehicle_type":"truck_40t","distance_km":300,"fuel":{"fuel":"hvo","amount":100,"factor":{"unit":"l","wtw_kg_per_unit":0.5,"ttw_kg_per_unit":0.03,"source":"Supplier Y"}}}]}`
	resp, out := post(t, srv.URL+"/v1/calculate", body)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %v", resp.StatusCode, out)
	}
	legs := out["legs"].([]any)
	l0, l1 := legs[0].(map[string]any), legs[1].(map[string]any)
	if l0["data_type"] != "primary" || math.Abs(l0["wtw_kg"].(float64)-240) > 1e-9 || l1["data_type"] != "primary" || math.Abs(l1["wtw_kg"].(float64)-50) > 1e-9 {
		t.Errorf("legs: %v %v", l0, l1)
	}
	if out["primary_data_share"].(float64) != 1 {
		t.Errorf("primary share %v", out["primary_data_share"])
	}
	if resp, out := post(t, srv.URL+"/v1/calculate", `{"weight_kg":1000,"legs":[{"mode":"road","distance_km":10,"own_factor":{"wtw_g_per_tkm":80}}]}`); resp.StatusCode != 422 && resp.StatusCode != 400 {
		t.Errorf("no source: %d %v", resp.StatusCode, out)
	}
}

// A report, scenario or recommendation needs at least one shipment, as CSV
// or JSON.
func TestNoShipments(t *testing.T) {
	srv := newTestServer(t)
	header := "shipment_id,weight_kg,mode,vehicle_type,distance_km\n"
	for _, path := range []string{"/v1/report", "/v1/scenario?plan=%7B%22changes%22%3A%5B%5D%7D", "/v1/recommend"} {
		resp, err := http.Post(srv.URL+path, "text/csv", strings.NewReader(header))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "no shipments") {
			t.Errorf("%s with no rows: %d %s", path, resp.StatusCode, b)
		}
	}
	for _, path := range []string{"/v1/report", "/v1/scenario", "/v1/recommend"} {
		body := `{"shipments":[]}`
		if path == "/v1/scenario" {
			body = `{"shipments":[],"plan":{"changes":[]}}`
		}
		resp, _ := post(t, srv.URL+path, body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s with no shipments (JSON): %d", path, resp.StatusCode)
		}
	}
}

// The page's script and styles come from versioned files, and its policy
// allows no inline script but the one in its head.
func TestPageAssets(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'sha256-") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Errorf("policy %q", csp)
	}
	if n := strings.Count(string(page), "<script>"); n != 1 {
		t.Errorf("%d inline scripts, want only the one in the head", n)
	}
	for _, f := range []string{"app.js", "app.css"} {
		i := strings.Index(string(page), "static/"+f+"?v=")
		if i < 0 {
			t.Fatalf("page doesn't link %s with a version", f)
		}
		link := string(page)[i:]
		link = link[:strings.IndexByte(link, '"')]
		r, err := http.Get(srv.URL + "/" + link)
		if err != nil || r.StatusCode != http.StatusOK || r.ContentLength == 0 {
			t.Errorf("%s: %v %v", link, err, r.StatusCode)
		}
		r.Body.Close()
	}
}

// Inputs that would otherwise be silently misread are refused.
func TestStrictInputs(t *testing.T) {
	srv := newTestServer(t)
	leg := `{"mode":"road","vehicle_type":"truck_40t","distance_km":500}`
	ship := `{"id":"s","weight_kg":1000,"legs":[` + leg + `]}`
	csv := "shipment_id,weight_kg,mode,vehicle_type,distance_km\ns,1000,road,truck_40t,500\n"
	for name, c := range map[string]struct{ path, ct, body string }{
		"trailing data":     {"/v1/calculate", "application/json", ship + ` x`},
		"second value":      {"/v1/calculate/batch", "application/json", `{"shipments":[` + ship + `]} {}`},
		"plan typo":         {"/v1/scenario?plan=" + url.QueryEscape(`{"changes":[{"type":"road_to_rail","min_road_kms":10}]}`), "text/csv", csv},
		"settings typo":     {"/v1/recommend?settings=" + url.QueryEscape(`{"kindz":["rail"]}`), "text/csv", csv},
		"results flag typo": {"/v1/report?results=yes", "application/json", `{"shipments":[` + ship + `]}`},
		"explain flag typo": {"/v1/calculate?explain=yes", "application/json", ship},
	} {
		resp, err := http.Post(srv.URL+c.path, c.ct, strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
	resp, err := http.Get(srv.URL + "/v1/places?q=rotterdam&limit=abc")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("places limit=abc: %d", resp.StatusCode)
	}
}

// Report results keep every shipment, also without ids or with repeats.
func TestReport_ResultsWithoutIDs(t *testing.T) {
	srv := newTestServer(t)
	ship := `{"weight_kg":1000,"legs":[{"mode":"road","vehicle_type":"truck_40t","distance_km":500}]}`
	resp, out := post(t, srv.URL+"/v1/report?results=true", `{"shipments":[`+ship+`,`+ship+`,`+ship+`]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %v", resp.StatusCode, out)
	}
	if n := len(out["results"].([]any)); n != 3 {
		t.Errorf("results: %d, want 3", n)
	}
}

// alternatives takes 1 to 5; 1 changes nothing; avoid takes ferries.
func TestCalculate_RouteOptions(t *testing.T) {
	srv := newTestServer(t)
	body := `{"id":"s1","weight_kg":10000,"legs":[{"id":"l1","mode":"road","vehicle_type":"truck_40t","distance_km":500}]}`
	get := func(q string) (int, string) {
		resp, err := http.Post(srv.URL+"/v1/calculate"+q, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	for _, q := range []string{"?alternatives=0", "?alternatives=6", "?alternatives=two", "?alternatives=", "?avoid=tolls", "?avoid="} {
		if code, b := get(q); code != http.StatusBadRequest && !(q == "?avoid=" && code == 200) {
			t.Errorf("%s: %d %s", q, code, b)
		}
	}
	_, plain := get("")
	for _, q := range []string{"?alternatives=1", "?alternatives=3", "?avoid=ferries&alternatives=5"} {
		// A given distance isn't routed: the same result, field for field.
		if code, b := get(q); code != 200 || b != plain {
			t.Errorf("%s: %d %s", q, code, b)
		}
	}
}

// Parameters a request can't use are refused, not ignored: alternative
// routes off /v1/calculate, a report format other than json or md, and
// measured fuel of nothing.
func TestRefusedParameters(t *testing.T) {
	srv := newTestServer(t)
	ship := `{"id":"A","weight_kg":1000,"legs":[{"mode":"air","from":{"lat":50,"lon":8},"to":{"lat":51,"lon":0}}]}`
	for _, c := range []struct{ path, body string }{
		{"/v1/calculate/batch?alternatives=3", `{"shipments":[` + ship + `]}`},
		{"/v1/calculate/batch?avoid=ferries", `{"shipments":[` + ship + `]}`},
		{"/v1/report?alternatives=2", `{"shipments":[` + ship + `]}`},
		{"/v1/report?format=xml", `{"shipments":[` + ship + `]}`},
		{"/v1/calculate", `{"id":"F","weight_kg":1000,"legs":[{"mode":"road","distance_km":100,"fuel":{"fuel":"diesel","amount":0}}]}`},
	} {
		if resp, out := post(t, srv.URL+c.path, c.body); resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s %s: HTTP %d %v, want it refused", c.path, c.body, resp.StatusCode, out)
		}
	}
	if resp, out := post(t, srv.URL+"/v1/report?format=json", `{"shipments":[`+ship+`]}`); resp.StatusCode != 200 {
		t.Errorf("format=json: HTTP %d %v", resp.StatusCode, out)
	}
}

// A response with a number beyond float64 (a sum of many results) is a
// 422 the caller can act on, not a 500.
func TestWriteJSON_Overflow(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]float64{"wtw_kg": math.Inf(1)})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "too large") {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// Fields a leg's way of calculating doesn't use are refused, not ignored.
func TestCalculate_UnusedFieldsRefused(t *testing.T) {
	srv := newTestServer(t)
	own := `"own_factor":{"wtw_g_per_tkm":100,"ttw_g_per_tkm":80,"source":"carrier"}`
	for name, leg := range map[string]string{
		"own + empty_trip_factor":    own + `,"empty_trip_factor":0.4`,
		"own + country":              own + `,"country":"FRA"`,
		"energy + empty_trip_factor": `"energy_kwh_per_tkm":0.05,"country":"DEU","empty_trip_factor":0.4`,
		"teu_net_tonnes + weight":    `"x":1`,
	} {
		body := `{"id":"s","weight_kg":1000,"legs":[{"mode":"road","vehicle_type":"truck_40t","distance_km":500,` + leg + `}]}`
		if name == "teu_net_tonnes + weight" {
			body = `{"id":"s","weight_kg":1000,"teu_net_tonnes":7,"legs":[{"mode":"road","vehicle_type":"truck_40t","distance_km":500}]}`
		}
		resp, out := post(t, srv.URL+"/v1/calculate", body)
		if resp.StatusCode < 400 || resp.StatusCode >= 500 || !strings.Contains(fmt.Sprint(out["error"]), map[string]string{
			"own + empty_trip_factor": "empty_trip_factor", "own + country": "country", "energy + empty_trip_factor": "empty_trip_factor",
			"teu_net_tonnes + weight": "teu"}[name]) {
			t.Errorf("%s: status %d %v", name, resp.StatusCode, out)
		}
		if name == "teu_net_tonnes + weight" && !strings.Contains(fmt.Sprint(out["error"]), "go with teu") {
			t.Errorf("teu message: %v", out["error"])
		}
	}
}

func TestVessels(t *testing.T) {
	ships, err := vessels.Default()
	if err != nil {
		t.Fatal(err)
	}
	ds, err := factors.Open(factors.Default)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&Server{Calc: calc.Calculator{Factors: ds, Distances: ds.Distances(), Vessels: ships}}).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/vessels?q=hmm%20copenhagen&limit=2")
	if err != nil {
		t.Fatal(err)
	}
	var vr VesselsResponse
	if err := json.NewDecoder(resp.Body).Decode(&vr); err != nil || resp.StatusCode != 200 || len(vr.Vessels) == 0 || vr.Vessels[0].IMO != "9863302" {
		t.Fatalf("%d %+v %v", resp.StatusCode, vr, err)
	}
	resp.Body.Close()
	body := `{"id":"s","weight_kg":10000,"legs":[{"id":"sea","mode":"sea","vessel_imo":"IMO 9863302","distance_km":1000,"distance_type":"actual"}]}`
	resp, err = http.Post(srv.URL+"/v1/calculate", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var r calc.Result
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || resp.StatusCode != 200 || r.Legs[0].Vessel == nil || r.Legs[0].Vessel.Name != "HMM COPENHAGEN" {
		t.Fatalf("%d %+v %v", resp.StatusCode, r, err)
	}
	resp.Body.Close()
	for _, b := range []string{
		`{"id":"s","weight_kg":10000,"legs":[{"id":"sea","mode":"sea","vessel_imo":"9863303","distance_km":1000}]}`,
		`{"id":"s","weight_kg":10000,"legs":[{"id":"r","mode":"road","vehicle_type":"hgv_artic","vessel_imo":"9863302","distance_km":100}]}`,
	} {
		resp, err := http.Post(srv.URL+"/v1/calculate", "application/json", strings.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 422 {
			t.Errorf("%s: %d", b, resp.StatusCode)
		}
		resp.Body.Close()
	}
}
