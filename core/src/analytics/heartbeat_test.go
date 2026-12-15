/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package analytics

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/posthog/posthog-go/v2"

	"github.com/clidey/whodb/core/src/common/config"
	"github.com/clidey/whodb/core/src/common/datadir"
)

func isolateHeartbeatConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_DATA_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(key, dir)
	}
	config.ResetConfigPath()
	t.Cleanup(config.ResetConfigPath)
}

func TestSeparateProductAndHeartbeatIDs(t *testing.T) {
	isolateHeartbeatConfig(t)
	opts := datadir.Options{AppName: "whodb-analytics-test"}
	product, heartbeat := InstallID(opts), installID(opts, telemetryConfigSection)
	if product == "" || heartbeat == "" || product == heartbeat || product != InstallID(opts) || heartbeat != installID(opts, telemetryConfigSection) {
		t.Fatal("expected stable, separate installation IDs")
	}
}

func TestSendHeartbeatUsesStableInstallID(t *testing.T) {
	t.Cleanup(resetAnalyticsState)

	client := &fakePosthogClient{}
	storeClient(client)
	cfg = Config{Edition: "ce", AppVersion: "1.2.3", Source: "backend"}

	sendHeartbeat("install-1", time.Date(2026, 7, 14, 10, 0, 0, 0, time.UTC))
	sendHeartbeat("install-1", time.Date(2026, 8, 20, 10, 0, 0, 0, time.UTC))

	if len(client.messages) != 2 {
		t.Fatalf("expected two heartbeats, got %d", len(client.messages))
	}
	first := client.messages[0].(posthog.Capture)
	second := client.messages[1].(posthog.Capture)
	if first.DistinctId != "install-1" || second.DistinctId != "install-1" {
		t.Fatalf("expected the stable install id across days, got %s / %s", first.DistinctId, second.DistinctId)
	}
}

func TestSendHeartbeatEmitsMinimalEvent(t *testing.T) {
	t.Cleanup(resetAnalyticsState)

	client := &fakePosthogClient{}
	storeClient(client)
	// Heartbeat must send even when consent-gated analytics is disabled.
	enabled.Store(false)
	cfg = Config{Edition: "ce", AppVersion: "1.2.3", Source: "backend"}

	sendHeartbeat("install-1", time.Date(2026, 7, 14, 10, 0, 0, 0, time.UTC))

	if len(client.messages) != 1 {
		t.Fatalf("expected one heartbeat to be enqueued, got %d", len(client.messages))
	}
	capture, ok := client.messages[0].(posthog.Capture)
	if !ok {
		t.Fatalf("expected capture message, got %T", client.messages[0])
	}
	if capture.Event != heartbeatEvent {
		t.Fatalf("expected %s event, got %s", heartbeatEvent, capture.Event)
	}
	if capture.Properties["$process_person_profile"] != false {
		t.Fatalf("expected no person profile")
	}
	if capture.Properties["$ip"] != "" {
		t.Fatalf("expected sender ip to be discarded")
	}
	if capture.Properties["build_edition"] != "ce" || capture.Properties["source"] != "backend" {
		t.Fatalf("expected edition and source to be stamped")
	}
	if capture.Properties["dev_build"] != false {
		t.Fatalf("expected stamped version to mark dev_build=false")
	}
	for _, forbidden := range []string{"$host", "domain", "user_agent", "path", "error_message"} {
		if _, exists := capture.Properties[forbidden]; exists {
			t.Fatalf("heartbeat must not carry %s", forbidden)
		}
	}
}

func TestHeartbeatRequiresExplicitPermission(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv(HeartbeatDisabledEnv, "")
	for _, value := range []string{"", "false", "1", "true"} {
		t.Setenv(HeartbeatEnabledEnv, value)
		if heartbeatDisabled() != (value != "true") {
			t.Fatalf("incorrect heartbeat decision for %q", value)
		}
	}
}

func TestStartHeartbeatRespectsKillSwitch(t *testing.T) {
	t.Cleanup(resetAnalyticsState)
	t.Setenv(HeartbeatEnabledEnv, "true")
	t.Setenv(HeartbeatDisabledEnv, "true")

	client := &fakePosthogClient{}
	storeClient(client)
	cfg = Config{Edition: "ce", AppVersion: "1.2.3", Source: "backend"}

	startHeartbeat()

	if len(client.messages) != 0 {
		t.Fatalf("expected no heartbeat when %s=true", HeartbeatDisabledEnv)
	}
}

func TestStartHeartbeatSkipsCI(t *testing.T) {
	t.Cleanup(resetAnalyticsState)
	t.Setenv(HeartbeatDisabledEnv, "")
	t.Setenv(HeartbeatEnabledEnv, "true")
	t.Setenv("CI", "true")

	client := &fakePosthogClient{}
	storeClient(client)
	cfg = Config{Edition: "ce", AppVersion: "1.2.3", Source: "backend"}

	startHeartbeat()

	if len(client.messages) != 0 {
		t.Fatalf("expected no heartbeat in CI")
	}
}

func TestHeartbeatCannotSendFromAnotherEdition(t *testing.T) {
	t.Cleanup(resetAnalyticsState)
	client := &fakePosthogClient{}
	storeClient(client)
	cfg = Config{Edition: "other", Source: "backend"}
	sendHeartbeat("old-install", time.Now())
	if len(client.messages) != 0 {
		t.Fatal("unexpected heartbeat outside CE")
	}
}

func TestSendHeartbeatTagsDevBuilds(t *testing.T) {
	t.Cleanup(resetAnalyticsState)

	client := &fakePosthogClient{}
	storeClient(client)
	cfg = Config{Edition: "ce", AppVersion: "", Source: "backend"}

	sendHeartbeat("install-1", time.Date(2026, 7, 14, 10, 0, 0, 0, time.UTC))

	capture := client.messages[0].(posthog.Capture)
	if capture.Properties["app_version"] != "dev" || capture.Properties["dev_build"] != true {
		t.Fatalf("expected unstamped version to be tagged as dev build, got %v / %v",
			capture.Properties["app_version"], capture.Properties["dev_build"])
	}
}

func TestHeartbeatWithdrawalAndRenewal(t *testing.T) {
	isolateHeartbeatConfig(t)
	t.Setenv("CI", "")
	t.Setenv(HeartbeatDisabledEnv, "")
	t.Setenv(HeartbeatEnabledEnv, "")
	opts := heartbeatOptions()
	if PrepareHeartbeat() != nil {
		t.Fatal("fresh installation opted in")
	}
	path, err := config.GetPath(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("default-off startup should not write a config file")
	}
	product := InstallID(opts)
	t.Setenv(HeartbeatEnabledEnv, "true")
	if PrepareHeartbeat() == nil {
		t.Fatal("missing CE callback after opt-in")
	}
	first := installID(opts, telemetryConfigSection)
	t.Setenv("CI", "true")
	if PrepareHeartbeat() != nil || first != installID(opts, telemetryConfigSection) {
		t.Fatal("CI should neither start reporting nor withdraw a saved choice")
	}
	t.Setenv("CI", "")
	for _, killSwitch := range []bool{false, true} {
		if killSwitch {
			t.Setenv(HeartbeatDisabledEnv, "true")
		} else {
			t.Setenv(HeartbeatEnabledEnv, "")
		}
		if PrepareHeartbeat() != nil {
			t.Fatal("reporting still active after withdrawal")
		}
		var fields config.RawConfig
		if err := config.ReadSection(telemetryConfigSection, &fields, opts); err != nil || fields["installId"] != nil {
			t.Fatalf("previous ID not removed: %v", err)
		}
		t.Setenv(HeartbeatEnabledEnv, "true")
		t.Setenv(HeartbeatDisabledEnv, "")
		next := installID(opts, telemetryConfigSection)
		if next == "" || next == first || next == product || InstallID(opts) != product {
			t.Fatal("only the installation identifier should rotate")
		}
		first = next
	}
}

func TestHeartbeatRejectsNonUUIDAndPreservesCorruptConfig(t *testing.T) {
	isolateHeartbeatConfig(t)
	opts := heartbeatOptions()
	if err := config.WriteSection(telemetryConfigSection, map[string]string{"installId": "private@example.test"}, opts); err != nil {
		t.Fatal(err)
	}
	if id := installID(opts, telemetryConfigSection); id == "" || id == "private@example.test" {
		t.Fatal("expected replacement UUID")
	}
	path, err := config.GetPath(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if id := installID(opts, telemetryConfigSection); id != "" {
		t.Fatal("must skip reporting when persistence fails")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Fatal("telemetry overwrote a damaged config")
	}
}

func TestHeartbeatOnlyRelayBatch(t *testing.T) {
	isolateHeartbeatConfig(t)
	t.Cleanup(resetAnalyticsState)
	t.Setenv("CI", "")
	t.Setenv(HeartbeatEnabledEnv, "true")
	t.Setenv(HeartbeatDisabledEnv, "")
	heartbeatID := installID(heartbeatOptions(), telemetryConfigSection)
	productID := InstallID(heartbeatOptions())
	var batches atomic.Int32
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/i/v1/analytics/events" {
			t.Errorf("unexpected relay request %s %s", r.Method, r.URL.Path)
		}
		data := acknowledgeBatch(t, w, r)
		if bytes.Count(data, []byte(heartbeatEvent)) != 1 ||
			!bytes.Contains(data, []byte(heartbeatID)) || bytes.Contains(data, []byte(productID)) {
			t.Error("expected only the installation identity in the relay batch")
		}
		batches.Add(1)
	}))
	defer relay.Close()
	cfg := Config{Host: relay.URL, Environment: "test", Source: "backend", Edition: "ce", APIKey: "synthetic"}
	// Exercise the real SDK once without starting the process-lifetime timer.
	err := InitializeRuntime(cfg, false, func() { sendHeartbeat(heartbeatID, time.Now()) })
	if err != nil {
		t.Fatal(err)
	}
	SetEnabled(true)
	if Enabled() {
		t.Fatal("heartbeat enabled product reporting")
	}
	Shutdown()
	if batches.Load() != 1 {
		t.Fatalf("received %d batches, want one", batches.Load())
	}
}
