package migrate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jonace-mpelule/fQL/internal/migrate"
	"github.com/jonace-mpelule/fQL/internal/schema"
)

func TestPreviewCommitAndConflict(t *testing.T) {
	const version = "2026-12-01T08:00:00.000001Z"
	const name = "projects/demo-fql/databases/(default)/documents/users/alice"
	s := schema.Schema{Models: []schema.Model{{Name: "User", Collection: "users", Fields: []schema.Field{
		{Name: "name", Type: "string"},
		{Name: "bio", Type: "string", Optional: true},
	}}}}
	plan := migrate.Plan{Project: "demo-fql", Edits: []migrate.Edit{{
		Model: "User", ID: "alice", UpdateTime: version,
		Set: map[string]json.RawMessage{"name": json.RawMessage(`{"stringValue":"Updated"}`)}, Remove: []string{"bio"},
	}}}
	for _, tc := range []struct {
		name        string
		apply       bool
		code        int
		stale       bool
		wantApplied int
	}{
		{"preview", false, 200, false, 0},
		{"commit", true, 200, false, 1},
		{"stale preview", false, 200, true, 0},
		{"concurrent write", true, 409, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commits := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					commits <- struct{}{}
					var body struct {
						Writes []struct {
							Current map[string]string `json:"currentDocument"`
							Mask    struct {
								Paths []string `json:"fieldPaths"`
							} `json:"updateMask"`
						} `json:"writes"`
					}
					if r.URL.Path != "/v1/projects/demo-fql/databases/(default)/documents:commit" ||
						json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Writes) != 1 ||
						body.Writes[0].Current["updateTime"] != version ||
						strings.Join(body.Writes[0].Mask.Paths, ",") != "bio,name" {
						t.Error("invalid atomic commit request")
					}
					w.WriteHeader(tc.code)
					return
				}
				updateTime := version
				if tc.stale {
					updateTime = "2026-12-01T08:00:00.000002Z"
				}
				fmt.Fprintf(w, `{"name":%q,"updateTime":%q,"fields":{"name":{"stringValue":"Original"},"bio":{"stringValue":"Existing"}}}`, name, updateTime)
			}))
			defer server.Close()
			got, err := migrate.Run(context.Background(), s, plan, migrate.Options{Emulator: strings.TrimPrefix(server.URL, "http://"), Apply: tc.apply})
			if (err != nil) != (tc.stale || tc.code != 200) || got.Applied != tc.wantApplied {
				t.Fatalf("report=%+v, err=%v", got, err)
			}
			if (len(commits) == 1) != tc.apply {
				t.Fatal("unexpected commit count")
			}
		})
	}
}
