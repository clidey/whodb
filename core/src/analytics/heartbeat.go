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
	"encoding/json"
	"os"
	"runtime"
	"time"

	"github.com/google/uuid"
	"github.com/posthog/posthog-go/v2"

	"github.com/clidey/whodb/core/src/common/config"
	"github.com/clidey/whodb/core/src/common/datadir"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/log"
)

const (
	heartbeatEvent    = "telemetry.heartbeat"
	heartbeatInterval = 24 * time.Hour

	// HeartbeatEnabledEnv requires explicit permission for installation measurement.
	HeartbeatEnabledEnv = "WHODB_HEARTBEAT_ENABLED"

	// HeartbeatDisabledEnv disables the installation heartbeat when set
	// to "true". It does not affect the consent-gated product analytics.
	HeartbeatDisabledEnv = "WHODB_HEARTBEAT_DISABLED"

	telemetryConfigSection = "telemetry-v2"
)

// heartbeatDisabled reports whether the install heartbeat is switched off.
// CI runs are always skipped: each CI job is a fresh container with a fresh
// install id and would pollute install counts.
func heartbeatDisabled() bool {
	return os.Getenv(HeartbeatEnabledEnv) != "true" || os.Getenv(HeartbeatDisabledEnv) == "true" || os.Getenv("CI") == "true"
}

// InstallID returns a pseudonymous product identifier for opted-in CLI usage.
// The separate installation heartbeat cannot be joined using this identifier.
func InstallID(opts datadir.Options) string {
	return installID(opts, "cli-analytics-v2")
}

func storedID(fields config.RawConfig) string {
	var id string
	if json.Unmarshal(fields["installId"], &id) != nil {
		return ""
	}
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.Version() != 4 || parsed.Variant() != uuid.RFC4122 || parsed.String() != id {
		return ""
	}
	return id
}

func installID(opts datadir.Options, sectionName string) string {
	var existing config.RawConfig
	if err := config.ReadSection(sectionName, &existing, opts); err == nil {
		if id := storedID(existing); id != "" {
			return id
		}
	}

	// A simultaneous first start must not mint two identifiers. Never use
	// arbitrary values from an edited config as outgoing identifiers.
	var id string
	err := config.EditSectionFields(sectionName, opts, func(fields config.RawConfig) error {
		if id = storedID(fields); id != "" {
			return nil
		}
		id = uuid.NewString()
		fields["installId"] = json.RawMessage(`"` + id + `"`)
		return nil
	})
	if err != nil {
		log.Debug("Telemetry: unable to persist installation ID")
		return ""
	}
	return id
}

func heartbeatOptions() datadir.Options {
	return datadir.Options{AppName: "whodb", Development: env.IsDevelopment}
}

// PrepareHeartbeat applies the startup choice before the telemetry client is
// considered. A restart without permission ends the current reporting period.
func PrepareHeartbeat() func() {
	if os.Getenv("CI") == "true" {
		return nil
	}
	if !heartbeatDisabled() {
		return startHeartbeat
	}

	opts := heartbeatOptions()
	var fields config.RawConfig
	if err := config.ReadSection(telemetryConfigSection, &fields, opts); err != nil {
		log.Warn("Telemetry: unable to check for a previous installation ID")
	} else if fields["installId"] != nil {
		if err := config.PatchSection(telemetryConfigSection, config.RawConfig{"installId": nil}, opts); err != nil {
			log.Warn("Telemetry: unable to remove the previous installation ID")
		}
	}
	return nil
}

// sendHeartbeat enqueues one pseudonymous heartbeat event using the stable
// install id, so unique installs, retention, and version adoption are
// measurable over time. It intentionally bypasses the user-controlled
// Enabled() gate and the request-metadata enrichment in buildProperties: the
// heartbeat carries no request context, no person profile, and no IP, and is
// governed by the separate heartbeat settings.
func sendHeartbeat(id string, now time.Time) {
	c := loadClient()
	if c == nil {
		return
	}

	// Release artifacts have the version stamped via ldflags; an empty version
	// means a source/dev build (go run, local compile). Tag rather than skip:
	// some people genuinely run from source, so keep them countable but
	// filterable.
	cfg := loadConfig()
	if cfg.Edition != "ce" {
		return
	}
	version := cfg.AppVersion
	if version == "" {
		version = "dev"
	}

	props := posthog.NewProperties().
		Set("build_edition", cfg.Edition).
		Set("app_version", version).
		Set("dev_build", version == "dev").
		Set("os", runtime.GOOS).
		Set("arch", runtime.GOARCH).
		Set("source", cfg.Source).
		// Do not create or update a person profile.
		Set("$process_person_profile", false).
		// Request IP suppression at ingestion.
		Set("$ip", "")

	message := posthog.Capture{
		Event:      heartbeatEvent,
		DistinctId: id,
		Timestamp:  now.UTC(),
		Properties: props,
	}

	if err := c.Enqueue(message); err != nil {
		log.WithError(err).Debug("Telemetry: failed to enqueue heartbeat")
	}
}

// startHeartbeat reports a CE installation at startup and then
// every 24 hours only with WHODB_HEARTBEAT_ENABLED=true. It is a no-op when
// WHODB_HEARTBEAT_DISABLED=true or when the PostHog client is not configured.
// Call once after Initialize.
func startHeartbeat() {
	if !Configured() || loadConfig().Edition != "ce" || heartbeatDisabled() {
		return
	}

	id := installID(heartbeatOptions(), telemetryConfigSection)
	if id == "" {
		return
	}
	sendHeartbeat(id, time.Now())

	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for now := range ticker.C {
			sendHeartbeat(id, now)
		}
	}()
}
