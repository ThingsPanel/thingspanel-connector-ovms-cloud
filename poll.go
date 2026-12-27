package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type pollConfig struct {
	Endpoint, Username, Password, VehicleID        string
	IntervalSeconds, TimeoutSeconds, MaxAgeSeconds int
}
type sample struct {
	ID, Name string
	Values   map[string]any
	Observed time.Time
	Err      error
}
type pollError struct {
	reason     string
	retryAfter time.Duration
}

func (e *pollError) Error() string { return e.reason }

var vehiclePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func number(v any) (float64, bool) {
	var f float64
	var e error
	switch n := v.(type) {
	case float64:
		f = n
	case int:
		f = float64(n)
	case string:
		f, e = strconv.ParseFloat(n, 64)
	case json.Number:
		f, e = n.Float64()
	default:
		return 0, false
	}
	return f, e == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}
func seconds(v map[string]any, k string, d, min, max int) (int, error) {
	raw, ok := v[k]
	if !ok {
		return d, nil
	}
	n, ok := number(raw)
	if !ok || math.Trunc(n) != n || n < float64(min) || n > float64(max) {
		return 0, fmt.Errorf("invalid %s", k)
	}
	return int(n), nil
}
func parseConfig(v map[string]any) (pollConfig, error) {
	if v["owner_managed"] != true {
		return pollConfig{}, errors.New("owner-managed server with redacted logs required")
	}
	c := pollConfig{Username: value(v, "username"), VehicleID: value(v, "vehicle_id")}
	c.Password, _ = v["password"].(string)
	u, e := url.Parse(value(v, "base_url"))
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") {
		return c, errors.New("invalid HTTPS origin")
	}
	// HTTP is permitted only for literal loopback synthetic tests.
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return c, errors.New("HTTPS required")
	}
	if ip != nil && blockedAddress(ip) {
		return c, errors.New("invalid destination")
	}
	if !vehiclePattern.MatchString(c.VehicleID) || c.Username == "" || len(c.Username) > 128 || c.Password == "" || len(c.Password) > 1024 || strings.ContainsAny(c.Username+c.Password, "\r\n") {
		return c, errors.New("authorized server user/token and vehicle ID required")
	}
	c.Endpoint = u.Scheme + "://" + strings.ToLower(u.Host)
	if c.IntervalSeconds, e = seconds(v, "interval_seconds", 900, 60, 86400); e != nil {
		return c, e
	}
	if c.TimeoutSeconds, e = seconds(v, "timeout_seconds", 15, 1, 30); e != nil {
		return c, e
	}
	if c.MaxAgeSeconds, e = seconds(v, "max_age_seconds", 3600, 60, 86400); e != nil {
		return c, e
	}
	return c, nil
}
func groupKey(c pollConfig) string {
	b, _ := json.Marshal(c)
	v := sha256.Sum256(b)
	return hex.EncodeToString(v[:])
}
func remoteIdentity(c pollConfig) string {
	v := sha256.Sum256([]byte(c.Endpoint + "\x00" + c.Username + "\x00" + c.VehicleID))
	return hex.EncodeToString(v[:16])
}
func deviceNumber(_ pollConfig, id string) string { return "ovms-" + id }
func get(ctx context.Context, client *http.Client, u string, out any) error {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if e != nil {
		return errors.New("invalid server request")
	}
	res, e := client.Do(req)
	if e != nil {
		return errors.New("server request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		n, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		if n < 60 {
			n = 60
		}
		if n > 86400 {
			n = 86400
		}
		return &pollError{"rate limited", time.Duration(n) * time.Second}
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return errors.New("authorization denied")
	}
	if res.StatusCode != 200 {
		return errors.New("server returned invalid status")
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 65537))
	if e != nil || len(b) > 65536 {
		return errors.New("invalid server response")
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		return errors.New("invalid server JSON")
	}
	return nil
}
func poll(ctx context.Context, c pollConfig, client *http.Client, now time.Time) ([]sample, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	jar, _ := cookiejar.New(nil)
	client.Jar = jar
	u, _ := url.Parse(c.Endpoint + "/api/cookie")
	// OVMS documented cookie authentication requires query parameters. Only HTTPS
	// production and owner-controlled redacted server logs; credentials NEVER logged.
	q := u.Query()
	q.Set("username", c.Username)
	q.Set("password", c.Password)
	u.RawQuery = q.Encode()
	if e := get(ctx, client, u.String(), nil); e != nil {
		return nil, e
	}
	if client.Jar == nil || len(client.Jar.Cookies(u)) == 0 {
		return nil, errors.New("no authenticated session")
	}
	var vehicles []map[string]any
	if e := get(ctx, client, c.Endpoint+"/api/vehicles", &vehicles); e != nil {
		return nil, e
	}
	count := 0
	for _, v := range vehicles {
		if value(v, "id") == c.VehicleID {
			count++
		}
	}
	if count != 1 {
		return nil, errors.New("vehicle not authorized")
	}
	// Status is a server-stored record read; never call /api/vehicle (connect),
	// /api/protocol, commands, location or any write.
	var row map[string]any
	if e := get(ctx, client, c.Endpoint+"/api/status/"+c.VehicleID, &row); e != nil {
		return nil, e
	}
	soc, ok := number(row["soc"])
	if !ok || soc < 0 || soc > 100 {
		return nil, errors.New("invalid SOC")
	}
	age, ok := number(row["m_msgage_s"])
	if !ok || age < 0 || age > float64(c.MaxAgeSeconds) {
		return nil, errors.New("stale status")
	}
	ts, e := time.Parse("2006-01-02 15:04:05", value(row, "m_msgtime_s"))
	if e != nil || ts.After(now.Add(2*time.Minute)) || now.Sub(ts) > time.Duration(c.MaxAgeSeconds+120)*time.Second {
		return nil, errors.New("invalid status timestamp")
	}
	vals := map[string]any{"battery_soc_pct": soc, "source_age_seconds": age, "source_time": ts.UTC().Format(time.RFC3339)}
	if n, ok := number(row["estimatedrange"]); ok && n >= 0 && n <= 10000 {
		switch value(row, "units") {
		case "M":
			vals["estimated_range_km"] = n * 1.609344
		case "K":
			vals["estimated_range_km"] = n
		}
	}
	return []sample{{ID: remoteIdentity(c), Name: "OVMS vehicle", Values: vals, Observed: now.UTC()}}, nil
}
