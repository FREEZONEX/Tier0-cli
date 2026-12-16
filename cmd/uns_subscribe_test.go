package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestProfile(t *testing.T, baseURL, apiKey string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".tier0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	profile := fmt.Sprintf(`{"baseURL":%q,"apiKey":%q}`, baseURL, apiKey)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestUnsSubscribeStreamsSSEAndCountsNonHeartbeatEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openapi/v2/uns/samples:subscribe" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("collectionId") != "col-1" || len(r.URL.Query()["recordIds"]) != 1 || r.URL.Query().Get("recordIds") != "rec-1" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		if r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("x-api-key") != "key-1" {
			t.Errorf("headers = %#v", r.Header)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: heartbeat\ndata: {\"at\":1}\n\n")
		fmt.Fprint(w, "event: change\ndata: {\"recordId\":\"rec-1\",\"quality\":\"Good\"}\n\n")
	}))
	defer server.Close()
	writeTestProfile(t, server.URL, "key-1")

	stdout, stderr, err := executeRootForTest(
		"uns", "subscribe", "--collection-id", "col-1", "--record-id", "rec-1",
		"--count", "1", "--timeout", "5s", "--json",
	)
	if err != nil {
		t.Fatalf("execute error: %v\nstderr: %s", err, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 NDJSON events, got %d: %q", len(lines), stdout)
	}
	var heartbeat, change sampleSSEOutput
	if err := json.Unmarshal([]byte(lines[0]), &heartbeat); err != nil {
		t.Fatal(err)
	}
	if heartbeat.Event != "heartbeat" || !heartbeat.Heart {
		t.Fatalf("unexpected heartbeat: %#v", heartbeat)
	}
	if err := json.Unmarshal([]byte(lines[1]), &change); err != nil {
		t.Fatal(err)
	}
	if change.Event != "change" {
		t.Fatalf("unexpected change: %#v", change)
	}
	data, ok := change.Data.(map[string]any)
	if !ok || data["recordId"] != "rec-1" {
		t.Fatalf("unexpected change data: %#v", change)
	}
}

func TestUnsSubscribeValidation(t *testing.T) {
	stdout, stderr, err := executeRootForTest("uns", "subscribe", "--collection-id", "col-1", "--json")
	if err == nil || stdout != "" {
		t.Fatalf("expected validation error, stdout=%q err=%v", stdout, err)
	}
	if !strings.Contains(stderr, `"param":"--record-id"`) {
		t.Fatalf("unexpected validation error: %s", stderr)
	}
	stdout, stderr, err = executeRootForTest("uns", "subscribe", "--subscription-id", "sub-1", "--collection-id", "col-1", "--json")
	if err == nil || stdout != "" {
		t.Fatalf("expected scope validation error, stdout=%q err=%v", stdout, err)
	}
	if !strings.Contains(stderr, `"param":"--subscription-id"`) {
		t.Fatalf("unexpected scope error: %s", stderr)
	}
}

func TestSampleSubscriptionDryRuns(t *testing.T) {
	t.Setenv("TIER0_BASE_URL", "https://example.test")
	stdout, stderr, err := executeRootForTest("uns", "sample-subscriptions", "create", "--dry-run", "--json")
	if err != nil {
		t.Fatalf("create dry-run error: %v\nstderr: %s", err, stderr)
	}
	var envelope dryRunTestEnvelope
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	if call := envelope.Data.API[0]; call.URL != "https://example.test/openapi/v2/uns/sample-subscriptions" || call.Method != "POST" {
		t.Fatalf("unexpected create dry-run: %#v", call)
	}

	stdout, stderr, err = executeRootForTest(
		"uns", "sample-subscriptions", "register",
		"--subscription-id", "sub-1", "--collection-id", "col-1",
		"--record-id", "rec-1", "--expected-version", "1", "--dry-run", "--json",
	)
	if err != nil {
		t.Fatalf("register dry-run error: %v\nstderr: %s", err, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	call := envelope.Data.API[0]
	if call.URL != "https://example.test/openapi/v2/uns/sample-subscriptions:register" {
		t.Fatalf("unexpected register URL: %#v", call)
	}
	if call.Body["subscriptionId"] != "sub-1" || call.Body["collectionId"] != "col-1" || call.Body["expectedVersion"] != float64(1) {
		t.Fatalf("unexpected register body: %#v", call.Body)
	}
}

func TestReadSSEEventMultilineData(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("event: change\ndata: {\"a\":1}\ndata: {\"b\":2}\n\n"))
	event, data, err := readSSEEvent(reader)
	if err != nil {
		t.Fatal(err)
	}
	if event != "change" || data != "{\"a\":1}\n{\"b\":2}" {
		t.Fatalf("event=%q data=%q", event, data)
	}
}
