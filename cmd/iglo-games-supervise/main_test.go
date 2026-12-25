package main

import (
	"encoding/json"
	"testing"
)

func TestOptionalDevices(t *testing.T) {
	var legacy config
	if err := json.Unmarshal([]byte(`{"Device":"tv","Run":{"ClientID":1}}`), &legacy); err != nil || legacy.Devices != nil || legacy.Run.ClientID != 1 {
		t.Fatal("legacy config changed")
	}
	var shared config
	if err := json.Unmarshal([]byte(`{"Device":"tv","Devices":[{"Name":"tv","ClientID":16752882705214180832},{"Name":"phone","ClientID":2}]}`), &shared); err != nil || len(shared.Devices) != 2 || shared.Devices[0].ClientID != 16752882705214180832 {
		t.Fatal("invalid device list")
	}
	for _, list := range []string{"null", "[]", `[{"Name":"tv","ClientID":1,"extra":true}]`} {
		if json.Unmarshal([]byte(`{"Devices":`+list+`}`), new(config)) == nil {
			t.Errorf("accepted %s", list)
		}
	}
}
