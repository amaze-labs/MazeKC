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
