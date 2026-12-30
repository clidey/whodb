/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 */

package cmd

import (
	"io"
	"strings"
	"testing"
)

func TestParsePackageBindings(t *testing.T) {
	bindings, err := parsePackageBindings([]string{" source:erp = source-123 ", "secret:api=secret-456"})
	if err != nil {
		t.Fatalf("parsePackageBindings() error = %v", err)
	}
	if len(bindings) != 2 || bindings[0]["key"] != "source:erp" || bindings[0]["targetId"] != "source-123" {
		t.Fatalf("parsePackageBindings() = %#v", bindings)
	}
}

func TestParsePackageBindingsRejectsMissingTarget(t *testing.T) {
	if _, err := parsePackageBindings([]string{"source:erp="}); err == nil {
		t.Fatal("parsePackageBindings() expected an error")
	}
}

func TestPackageAccessWritesRequireYes(t *testing.T) {
	for _, action := range []string{"grant", "revoke"} {
		t.Run(action, func(t *testing.T) {
			cmd := packageAccessCommand()
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{action, "package-id", "recipient-org-id"})
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "without --yes") {
				t.Fatalf("expected --yes before connecting to WhoDB, got %v", err)
			}
		})
	}
}
