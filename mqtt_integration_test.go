// Derived from P001 local MQTT integration test; Apache-2.0; modified for P036.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"encoding/json"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"net/http"
)

// Optional local broker test. No production broker, containers, or platform used.
// The broker accepts local anonymous connections; this checks the MQTT wire
// payload and status only, not a ThingsPanel broker authorization policy.
func TestLocalMQTTBroker(t *testing.T) {
	path, err := exec.LookPath("mosquitto")
	if err != nil {
		t.Skip("local mosquitto unavailable")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "mosquitto.conf")
	if err = os.WriteFile(file, []byte(fmt.Sprintf("listener %d 127.0.0.1\nallow_anonymous true\npersistence false\n", port)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-c", file)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, e := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if e == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("local broker not ready")
		}
		time.Sleep(25 * time.Millisecond)
	}
	broker := "tcp://" + addr
	received := make(chan string, 10)
	sub := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(broker).SetClientID("tp819-local-test-subscriber").SetAutoReconnect(false))
	ct := sub.Connect()
	if !ct.WaitTimeout(3*time.Second) || ct.Error() != nil {
		t.Fatal("subscriber connect")
	}
	defer sub.Disconnect(100)
	st := sub.Subscribe("devices/#", 1, func(_ mqtt.Client, m mqtt.Message) { received <- m.Topic() + " " + string(m.Payload()) })
	if !st.WaitTimeout(3*time.Second) || st.Error() != nil {
		t.Fatal("subscriber failed")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/cookie":
			http.SetCookie(w, &http.Cookie{Name: "ovmsapisession", Value: "lab", Path: "/api/"})
			w.Write([]byte("ok"))
		case "/api/vehicles":
			json.NewEncoder(w).Encode([]map[string]any{{"id": "LABCAR"}})
		case "/api/status/LABCAR":
			json.NewEncoder(w).Encode(map[string]any{"soc": "0", "m_msgage_s": 0, "m_msgtime_s": time.Now().UTC().Format("2006-01-02 15:04:05")})
		default:
			w.WriteHeader(405)
		}
	}))
	defer upstream.Close()
	h := newHandler(sdk.ConnectorInfo{MQTTBroker: broker})
	defer h.clearBindings()
	cfg := map[string]any{"owner_managed": true, "base_url": upstream.URL, "username": "owner", "password": "test", "vehicle_id": "LABCAR"}
	b, _ := json.Marshal(cfg)
	ds, e := h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: string(b)})
	if e != nil || ds.Total != 1 {
		t.Fatal(e)
	}
	var p map[string]any
	json.Unmarshal([]byte(ds.List[0].ProtocolConfig), &p)
	for k, v := range p {
		cfg[k] = v
	}
	if err = h.OnDeviceAdd(context.Background(), sdk.DeviceAddRequest{DeviceID: "local-device", AccessToken: "fake-device-token", DeviceConfig: cfg}); err != nil {
		t.Fatal(err)
	}
	h.runJob(context.Background(), h.jobs()[0])
	got := map[string]bool{}
	for len(got) < 2 {
		select {
		case msg := <-received:
			if strings.HasPrefix(msg, `devices/telemetry `) && strings.Contains(msg, `"battery_soc_pct":0`) && strings.Contains(msg, `"observed_at"`) {
				got["telemetry"] = true
			}
			if msg == "devices/status/local-device 1" {
				got["online"] = true
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("missing telemetry/status: %v", got)
		}
	}
}
