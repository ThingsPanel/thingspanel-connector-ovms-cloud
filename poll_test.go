package main

import (
	"context"
	"encoding/json"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStoredStatusNoConnect(t *testing.T) {
	now := time.Now().UTC()
	var calls atomic.Int64
	var mode int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" {
			t.Errorf("bad method")
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/api/cookie":
			if r.URL.Query().Get("username") != "owner" || r.URL.Query().Get("password") != "synthetic&token" {
				w.WriteHeader(403)
				return
			}
			if mode == 3 {
				w.WriteHeader(200)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "ovmsapisession", Value: "test", Path: "/api/"})
			w.Write([]byte("Login ok"))
		case "/api/vehicles":
			if _, e := r.Cookie("ovmsapisession"); e != nil || r.URL.RawQuery != "" {
				w.WriteHeader(401)
				return
			}
			id := "LABCAR"
			if mode == 1 {
				id = "other"
			}
			json.NewEncoder(w).Encode([]map[string]any{{"id": id}})
		case "/api/status/LABCAR":
			if _, e := r.Cookie("ovmsapisession"); e != nil {
				w.WriteHeader(401)
				return
			}
			age := 0
			if mode == 2 {
				age = 4000
			}
			json.NewEncoder(w).Encode(map[string]any{"soc": "0", "units": "M", "estimatedrange": "100", "m_msgage_s": age, "m_msgtime_s": now.Format("2006-01-02 15:04:05"), "secret_location": "ignored"})
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(405)
		}
	}))
	defer s.Close()
	v := map[string]any{"owner_managed": true, "base_url": s.URL, "username": "owner", "password": "synthetic&token", "vehicle_id": "LABCAR"}
	c, e := parseConfig(v)
	if e != nil {
		t.Fatal(e)
	}
	nets, _ := parseAllowCIDRs("127.0.0.1/32")
	client := makeHTTPClient(c, nets...)
	rows, e := poll(context.Background(), c, client, now)
	if e != nil || len(rows) != 1 {
		t.Fatal(e)
	}
	if rows[0].Values["battery_soc_pct"] != float64(0) || rows[0].Values["estimated_range_km"] != 160.9344 || rows[0].Values["secret_location"] != nil {
		t.Fatal(rows)
	}
	for _, m := range []int{1, 2, 3} {
		mode = m
		if r, e := poll(context.Background(), c, client, now); e == nil || r != nil {
			t.Fatal("failed closed")
		}
	}
	mode = 0
	h := newHandler(sdk.ConnectorInfo{})
	b, _ := json.Marshal(v)
	res, e := h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: string(b)})
	if e != nil || res.Total != 1 {
		t.Fatal(e, res)
	}
	d := res.List[0]
	if strings.Contains(d.ProtocolConfig, "LABCAR") || strings.Contains(d.ProtocolConfig, "synthetic") {
		t.Fatal("identity leak")
	}
	var p map[string]any
	json.Unmarshal([]byte(d.ProtocolConfig), &p)
	for k, x := range p {
		v[k] = x
	}
	if e = h.OnDeviceAdd(context.Background(), sdk.DeviceAddRequest{DeviceID: "lab", AccessToken: "sdk-test", DeviceConfig: v}); e != nil {
		t.Fatal(e)
	}
	if len(h.jobs()) != 1 {
		t.Fatal("binding")
	}
	if e = h.OnDeviceDelete(context.Background(), sdk.DeviceDeleteRequest{DeviceID: "lab"}); e != nil || len(h.jobs()) != 0 {
		t.Fatal("unbind")
	}
}
func TestConfigTLSAndIdentity(t *testing.T) {
	v := map[string]any{"owner_managed": true, "base_url": "http://example.invalid", "username": "owner", "password": "token", "vehicle_id": "A"}
	if _, e := parseConfig(v); e == nil {
		t.Fatal("insecure origin")
	}
	v["base_url"] = "https://example.invalid:6869"
	c, e := parseConfig(v)
	if e != nil {
		t.Fatal(e)
	}
	x := remoteIdentity(c)
	c.Password = "new"
	if remoteIdentity(c) != x {
		t.Fatal("token rotation changed identity")
	}
	c.Username = "another"
	if remoteIdentity(c) == x {
		t.Fatal("account collision")
	}
}
