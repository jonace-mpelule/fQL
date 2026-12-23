// Package migrate previews and applies explicit, optimistic Firestore backfills.
package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jonace-mpelule/fQL/internal/audit"
	"github.com/jonace-mpelule/fQL/internal/data"
	"github.com/jonace-mpelule/fQL/internal/schema"
)

type Edit struct {
	Model      string
	ID         string
	ParentID   string
	UpdateTime string
	Set        map[string]json.RawMessage
	Remove     []string
}

type Plan struct {
	Project  string
	Database string
	Edits    []Edit
}

type Report struct {
	Validated int `json:"validated"`
	Applied   int `json:"applied"`
}

type Options struct {
	Emulator string
	Token    string
	Apply    bool
	Client   *http.Client
}

func Load(path string) (Plan, error) {
	var plan Plan
	f, err := os.Open(path)
	if err != nil {
		return plan, fmt.Errorf("could not open migration plan")
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return plan, fmt.Errorf("migration plan exceeds 1 MiB or could not be read")
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&plan) != nil || d.Decode(new(any)) != io.EOF {
		return Plan{}, fmt.Errorf("invalid migration plan JSON")
	}
	return plan, nil
}

type restDocument struct {
	Name       string                     `json:"name"`
	UpdateTime string                     `json:"updateTime,omitempty"`
	Fields     map[string]json.RawMessage `json:"fields"`
}

type write struct {
	Update restDocument `json:"update"`
	Mask   struct {
		FieldPaths []string `json:"fieldPaths"`
	} `json:"updateMask"`
	Current struct {
		UpdateTime string `json:"updateTime"`
	} `json:"currentDocument"`
}

var fieldID = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,63}$`)
var resourceID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)

func validDocID(s string) bool {
	return utf8.ValidString(s) && len(s) > 0 && len(s) <= 1500 &&
		s != "." && s != ".." && !strings.Contains(s, "/") && !strings.HasPrefix(s, "__")
}

func Run(ctx context.Context, s schema.Schema, plan Plan, o Options) (Report, error) {
	var report Report
	db := plan.Database
	if db == "" {
		db = "(default)"
	}
	if !resourceID.MatchString(plan.Project) || (db != "(default)" && !resourceID.MatchString(db)) ||
		len(plan.Edits) == 0 || len(plan.Edits) > 100 {
		return report, fmt.Errorf("expected valid project and database IDs and 1–100 edits")
	}
	base := "https://firestore.googleapis.com/v1"
	if o.Emulator != "" {
		host, port, err := net.SplitHostPort(o.Emulator)
		number, portErr := strconv.Atoi(port)
		ip := net.ParseIP(host)
		if err != nil || portErr != nil || number < 1 || number > 65535 || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return report, fmt.Errorf("migration emulator must use a loopback host and port")
		}
		base, o.Token = "http://"+net.JoinHostPort(host, port)+"/v1", "owner"
	}
	if o.Token == "" {
		return report, fmt.Errorf("migration requires FQL_ACCESS_TOKEN or an emulator")
	}
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(method, endpoint string, body []byte) ([]byte, int, error) {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, 0, fmt.Errorf("could not construct Firestore request")
		}
		req.Header.Set("Authorization", "Bearer "+o.Token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := noRedirect.Do(req)
		if err != nil {
			return nil, 0, fmt.Errorf("Firestore request failed")
		}
		defer res.Body.Close()
		result, err := io.ReadAll(io.LimitReader(res.Body, 4<<20+1))
		if err != nil || len(result) > 4<<20 {
			return nil, res.StatusCode, fmt.Errorf("could not read bounded Firestore response")
		}
		return result, res.StatusCode, nil
	}
	database := "projects/" + plan.Project + "/databases/" + db
	writes := make([]write, 0, len(plan.Edits))
	models := map[string]schema.Model{}
	for _, model := range s.Models {
		models[model.Name] = model
	}
	seen := map[string]bool{}
	for i, edit := range plan.Edits {
		fail := func(message string) (Report, error) { return report, fmt.Errorf("edit %d: %s", i+1, message) }
		model, ok := models[edit.Model]
		version, err := time.Parse(time.RFC3339Nano, edit.UpdateTime)
		if !ok || !validDocID(edit.ID) || err != nil || version.Nanosecond()%1000 != 0 {
			return fail("expected a model, valid document ID, and microsecond-aligned updateTime")
		}
		for _, field := range model.Fields {
			if field.Unique || field.RequireTarget {
				return fail("migration cannot edit models with enforced relationships")
			}
		}
		parts := []string{model.Collection, edit.ID}
		if model.Parent != "" {
			if !validDocID(edit.ParentID) {
				return fail("valid parent ID required")
			}
			parts = append([]string{model.ParentCollection, edit.ParentID}, parts...)
		} else if edit.ParentID != "" {
			return fail("root models do not take a parent ID")
		}
		name := database + "/documents/" + strings.Join(parts, "/")
		if seen[name] {
			return fail("duplicate document")
		}
		seen[name] = true
		w := write{Update: restDocument{Name: name, Fields: map[string]json.RawMessage{}}}
		w.Current.UpdateTime = edit.UpdateTime
		changed := map[string]bool{}
		for field, value := range edit.Set {
			if f, ok := model.FieldNamed(field); !ok || f.Immutable || f.Server != "" {
				return fail("set must name writable declared root fields")
			}
			changed[field] = true
			w.Update.Fields[field] = value
		}
		for _, field := range edit.Remove {
			if f, ok := model.FieldNamed(field); !fieldID.MatchString(field) || changed[field] || (ok && (f.Immutable || f.Server != "")) {
				return fail("remove must name distinct writable root fields")
			}
			changed[field] = true
		}
		if len(changed) == 0 {
			return fail("expected set or remove changes")
		}
		for field := range changed {
			w.Mask.FieldPaths = append(w.Mask.FieldPaths, field)
		}
		sort.Strings(w.Mask.FieldPaths)
		for j, part := range parts {
			parts[j] = url.PathEscape(part)
		}
		body, status, err := request(http.MethodGet, base+"/"+database+"/documents/"+strings.Join(parts, "/"), nil)
		if err != nil || status != http.StatusOK {
			return fail(fmt.Sprintf("document read failed (HTTP %d)", status))
		}
		var doc restDocument
		if json.Unmarshal(body, &doc) != nil || doc.Name != name {
			return fail("invalid Firestore document response")
		}
		actual, err := time.Parse(time.RFC3339Nano, doc.UpdateTime)
		if err != nil || !actual.Equal(version) {
			return fail("document updateTime changed")
		}
		values := make(map[string]any, len(doc.Fields))
		for field, value := range doc.Fields {
			values[field] = audit.DecodeValue(value)
		}
		for _, field := range edit.Remove {
			delete(values, field)
		}
		for field, value := range edit.Set {
			values[field] = audit.DecodeValue(value)
		}
		if issues := data.Validate(model.Fields, values); len(issues) > 0 {
			return fail(fmt.Sprintf("proposed document fails schema validation (%d issues)", len(issues)))
		}
		writes = append(writes, w)
		report.Validated++
	}
	if !o.Apply {
		return report, nil
	}
	body, err := json.Marshal(map[string]any{"writes": writes})
	if err != nil || len(body) > 2<<20 {
		return report, fmt.Errorf("could not encode bounded migration commit")
	}
	_, status, err := request(http.MethodPost, base+"/"+database+"/documents:commit", body)
	if status != 0 && status != http.StatusOK && status < 500 {
		return report, fmt.Errorf("migration commit rejected (HTTP %d)", status)
	}
	if err != nil || status != http.StatusOK {
		return report, fmt.Errorf("migration commit outcome unknown (HTTP %d); inspect documents before retrying", status)
	}
	report.Applied = len(writes)
	return report, nil
}
