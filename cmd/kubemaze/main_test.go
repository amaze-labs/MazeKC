// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"strings"
	"testing"
)

func TestReadPasswordFromReaderWithoutNewline(t *testing.T) {
	input := strings.NewReader("hunter2")
	password, err := readPasswordFromReader(input)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if password != "hunter2" {
		t.Errorf("expected 'hunter2', got %q", password)
	}
}

func TestReadPasswordFromReaderWithNewline(t *testing.T) {
	input := strings.NewReader("hunter2\n")
	password, err := readPasswordFromReader(input)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if password != "hunter2" {
		t.Errorf("expected 'hunter2', got %q", password)
	}
}

func TestReadPasswordFromReaderWithCRLF(t *testing.T) {
	input := strings.NewReader("hunter2\r\n")
	password, err := readPasswordFromReader(input)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if password != "hunter2" {
		t.Errorf("expected 'hunter2', got %q", password)
	}
}

func TestReadPasswordFromReaderEmpty(t *testing.T) {
	input := strings.NewReader("")
	password, err := readPasswordFromReader(input)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if password != "" {
		t.Errorf("expected empty string, got %q", password)
	}
}

func TestConfigPathPrecedence(t *testing.T) {
	t.Setenv("KUBEMAZE_CONFIG", "/from/env.yaml")
	if p, _ := configPath("check", nil); p != "/from/env.yaml" {
		t.Errorf("env: %q", p)
	}
	if p, _ := configPath("check", []string{"-config", "/flag.yaml"}); p != "/flag.yaml" {
		t.Errorf("flag: %q", p)
	}
}

func TestHashRefusesShortPassword(t *testing.T) {
	_, err := hashPassword("elevenchars")
	if err == nil || !strings.Contains(err.Error(), "at least 12") {
		t.Fatalf("err = %v, want a refusal naming the minimum", err)
	}
	if _, err := hashPassword("twelve-chars"); err != nil {
		t.Errorf("12 characters refused: %v", err)
	}
}

func TestPasswordHashFromEnv(t *testing.T) {
	t.Setenv("KUBEMAZE_PASSWORD_HASH", "")
	if _, err := passwordHashFromEnv(); err == nil || !strings.Contains(err.Error(), "not set") {
		t.Fatalf("unset: err = %v", err)
	}
	// An unquoted hash after Compose's interpolation: "$2a$12$abc…" → "a…".
	t.Setenv("KUBEMAZE_PASSWORD_HASH", "a.ci.smoke.hash")
	if _, err := passwordHashFromEnv(); err == nil || !strings.Contains(err.Error(), "not a bcrypt hash") || !strings.Contains(err.Error(), "quote it") {
		t.Fatalf("mangled: err = %v", err)
	}
	good, err := hashPassword("twelve-chars")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBEMAZE_PASSWORD_HASH", good)
	if h, err := passwordHashFromEnv(); err != nil || h != good {
		t.Fatalf("valid: %q, %v", h, err)
	}
}
