package sim_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/snopoke/gumption/cmd/gumption/sim"
)

func TestDefaultProfileRoundTrips(t *testing.T) {
	data, err := json.Marshal(sim.DefaultProfile())
	if err != nil {
		t.Fatal(err)
	}
	p, err := sim.LoadProfile(data)
	if err != nil {
		t.Fatalf("LoadProfile(default): %v", err)
	}
	again, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(data) {
		t.Fatal("the default profile changed in a JSON round trip")
	}
}

func TestLoadProfileRejects(t *testing.T) {
	long := strings.Repeat("x", 256)
	tests := []struct {
		name, json, wantErr string
	}{
		{"not JSON", `{`, "profile:"},
		{"unknown field", `{"workers":1,"task_typez":[]}`, "unknown field"},
		{"trailing data", `{"workers":1,"task_types":[` + task(``) + `]} {}`, "trailing"},
		{"no task types", `{"workers":1,"task_types":[]}`, "at least one task type"},
		{"no workers", `{"workers":0,"task_types":[` + task(``) + `]}`, "workers"},
		{"long env", `{"env":"` + long + `","workers":1,"task_types":[` + task(``) + `]}`, "env"},
		{"short heartbeat", `{"workers":1,"heartbeat_ms":10,"task_types":[` + task(``) + `]}`, "heartbeat_ms"},
		{"long tenant", `{"workers":1,"tenants":["` + strings.Repeat("t", 201) + `"],"task_types":[` + task(``) + `]}`, "tenant"},
		{"empty tag key", `{"workers":1,"tags":{"":["a"]},"task_types":[` + task(``) + `]}`, "tag key"},
		{"no tag values", `{"workers":1,"tags":{"a":[]},"task_types":[` + task(``) + `]}`, "at least one value"},
		{"zero weights", `{"workers":1,"task_types":[` + task(`,"weight":0`) + `]}`, "weights"},
		{"negative weight", `{"workers":1,"task_types":[` + task(`,"weight":-1`) + `]}`, "weight"},
		{"no name", `{"workers":1,"task_types":[` + strings.Replace(task(``), `"name":"t"`, `"name":""`, 1) + `]}`, "name"},
		{"long queue", `{"workers":1,"task_types":[` + task(`,"queue":"`+long+`"`) + `]}`, "queue"},
		{"rate above 1", `{"workers":1,"task_types":[` + task(`,"failure_rate":1.5`) + `]}`, "failure_rate"},
		{"negative rate", `{"workers":1,"task_types":[` + task(`,"slow_rate":-0.1`) + `]}`, "slow_rate"},
		{"retries", `{"workers":1,"task_types":[` + task(`,"max_retries":1000`) + `]}`, "max_retries"},
		{"slow factor", `{"workers":1,"task_types":[` + task(`,"slow_rate":0.1,"slow_factor":0.5`) + `]}`, "slow_factor"},
		{"p95 below median", `{"workers":1,"task_types":[` + task(`,"duration":{"median_ms":10,"p95_ms":5}`) + `]}`, "p95_ms"},
		{"zero median", `{"workers":1,"task_types":[` + task(`,"wait":{"median_ms":0,"p95_ms":5}`) + `]}`, "median_ms"},
		{"error type", `{"workers":1,"task_types":[` + task(`,"errors":[{"type":""}]`) + `]}`, "errors[0].type"},
		{"error message", `{"workers":1,"task_types":[` + task(`,"errors":[{"type":"E","message":"`+strings.Repeat("m", 8193)+`"}]`) + `]}`, "message"},
		{"too many tags", `{"workers":1,"tenants":["a"],"tags":{` + manyTags(32) + `},"task_types":[` + task(``) + `]}`, "33 tags"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := sim.LoadProfile([]byte(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

// task returns a valid task type; extra fields after the defaults override
// them (encoding/json keeps the last duplicate key).
func task(extra string) string {
	return `{"name":"t","weight":1,"duration":{"median_ms":10,"p95_ms":20},"wait":{"median_ms":1,"p95_ms":2}` + extra + `}`
}

func manyTags(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = `"k` + strings.Repeat("x", i) + `":["v"]`
	}
	return strings.Join(parts, ",")
}
