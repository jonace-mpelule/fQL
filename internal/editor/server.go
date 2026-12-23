// Package editor exposes FQL diagnostics and completion over LSP stdio.
package editor

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/jonace-mpelule/fQL/internal/project"
	"github.com/jonace-mpelule/fQL/internal/schema"
	"github.com/jonace-mpelule/fQL/internal/syntax"
)

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}
type document struct {
	URI     string `json:"uri"`
	Text    string `json:"text"`
	Version int    `json:"version"`
}
type diagnostic struct {
	Range struct {
		Start position `json:"start"`
		End   position `json:"end"`
	} `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

const maxMessage = 8 << 20

func readMessage(reader *bufio.Reader) ([]byte, error) {
	length := -1
	for n := 0; n < 32; n++ {
		raw, err := reader.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		line := strings.TrimSuffix(string(raw), "\r\n")
		if line == "" {
			if length < 0 || length > maxMessage {
				return nil, fmt.Errorf("invalid LSP content length")
			}
			body := make([]byte, length)
			_, err := io.ReadFull(reader, body)
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return body, err
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("invalid LSP header")
		}
		if strings.EqualFold(key, "Content-Length") {
			if length >= 0 {
				return nil, fmt.Errorf("duplicate LSP content length")
			}
			length, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil || length < 0 {
				return nil, fmt.Errorf("invalid LSP content length")
			}
		}
	}
	return nil, fmt.Errorf("too many LSP headers")
}

func send(out io.Writer, message map[string]any) error {
	message["jsonrpc"] = "2.0"
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return err
}

func syntaxDiagnostics(doc document) ([]diagnostic, schema.Schema) {
	results := []diagnostic{}
	tree, err := syntax.Parse(doc.URI, []byte(doc.Text))
	if err == nil {
		return results, tree
	}
	return []diagnostic{makeDiagnostic(doc, err)}, tree
}

func makeDiagnostic(doc document, err error) diagnostic {
	item := diagnostic{Source: "fql", Severity: 1, Message: err.Error()}
	var d schema.Diagnostic
	if errors.As(err, &d) {
		item.Message = d.Message
		lines := strings.Split(doc.Text, "\n")
		if d.Position.Line > 0 && d.Position.Line <= len(lines) {
			line := []rune(lines[d.Position.Line-1])
			col := max(0, min(len(line), d.Position.Column-1))
			item.Range.Start = position{d.Position.Line - 1, len(utf16.Encode(line[:col]))}
			item.Range.End = position{d.Position.Line - 1, len(utf16.Encode(line[:min(col+1, len(line))]))}
		}
	}
	return item
}

func schemaPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") || !filepath.IsAbs(u.Path) || !project.IsSchemaPath(u.Path) {
		return ""
	}
	return filepath.Clean(u.Path)
}

func savedDiagnostics(doc document, path string) []diagnostic {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		cfg := filepath.Join(dir, "fQL", "fql.config")
		if info, err := os.Lstat(cfg); err == nil && info.Mode().IsRegular() {
			p, err := project.Load(dir)
			var issue schema.Diagnostic
			if errors.As(err, &issue) && filepath.Join(p.Root, filepath.FromSlash(issue.Position.File)) == path {
				return []diagnostic{makeDiagnostic(doc, issue)}
			}
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return []diagnostic{}
}

func completions(trees map[string]schema.Schema) []map[string]any {
	items := map[string]int{}
	for _, word := range strings.Fields("schema model enum object fields collection parent collectionGroup access indexes index claims policy string bool int float date timestamp list ref required optional nullable default immutable unique requireTarget min max minLength maxLength minItems maxItems oneOf serverCreated serverUpdated read get list create update delete deny authenticated owner auth existing incoming now exists getAfter and or not true false null asc desc") {
		items[word] = 14
	}
	for _, tree := range trees {
		for _, e := range tree.Enums {
			items[e.Name] = 13
		}
		for _, o := range tree.Objects {
			items[o.Name] = 7
		}
		for _, m := range tree.Models {
			items[m.Name] = 7
		}
	}
	names := make([]string, 0, len(items))
	for name := range items {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]map[string]any, 0, len(names))
	for _, name := range names {
		result = append(result, map[string]any{"label": name, "kind": items[name]})
	}
	return result
}

// Serve implements the initialize and shutdown lifecycle and full text synchronization.
func Serve(in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	trees := map[string]schema.Schema{}
	initialized, shutdown := false, false
	for {
		body, err := readMessage(reader)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var request struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if err := json.Unmarshal(body, &request); err != nil {
			if err := send(out, map[string]any{"id": nil, "error": map[string]any{"code": -32700, "message": "Invalid JSON"}}); err != nil {
				return err
			}
			continue
		}
		reply := func(result any) error {
			return send(out, map[string]any{"id": request.ID, "result": result})
		}
		reject := func(code int, message string) error {
			return send(out, map[string]any{"id": request.ID, "error": map[string]any{"code": code, "message": message}})
		}
		if request.Method == "exit" {
			if !shutdown {
				return fmt.Errorf("editor exited before shutdown")
			}
			return nil
		}
		if request.Method == "initialize" && !initialized && len(request.ID) > 0 {
			initialized = true
			if err := reply(map[string]any{"capabilities": map[string]any{"textDocumentSync": map[string]any{"openClose": true, "change": 1, "save": map[string]any{"includeText": true}}, "completionProvider": map[string]any{}}}); err != nil {
				return err
			}
			continue
		}
		if !initialized || shutdown {
			if len(request.ID) > 0 {
				code := -32002
				if shutdown {
					code = -32600
				}
				if err := reject(code, "Language server is unavailable"); err != nil {
					return err
				}
			}
			continue
		}
		switch request.Method {
		case "shutdown":
			if len(request.ID) > 0 {
				shutdown = true
				if err := reply(nil); err != nil {
					return err
				}
			}
		case "textDocument/completion":
			if len(request.ID) > 0 {
				if err := reply(completions(trees)); err != nil {
					return err
				}
			}
		case "textDocument/didOpen", "textDocument/didChange", "textDocument/didClose", "textDocument/didSave":
			var params struct {
				TextDocument   document `json:"textDocument"`
				Text           string   `json:"text"`
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				continue
			}
			doc := params.TextDocument
			path := schemaPath(doc.URI)
			if path == "" {
				continue
			}
			results := []diagnostic{}
			if request.Method == "textDocument/didClose" {
				delete(trees, doc.URI)
			} else {
				if _, exists := trees[doc.URI]; !exists && len(trees) >= 128 {
					continue
				}
				if request.Method == "textDocument/didChange" {
					if len(params.ContentChanges) == 0 {
						continue
					}
					doc.Text = params.ContentChanges[len(params.ContentChanges)-1].Text
				}
				if request.Method == "textDocument/didSave" {
					doc.Text = params.Text
				}
				issues, tree := syntaxDiagnostics(doc)
				if len(issues) == 0 && (request.Method == "textDocument/didSave" || request.Method == "textDocument/didOpen") {
					issues = savedDiagnostics(doc, path)
				}
				results = issues
				if len(issues) == 0 {
					trees[doc.URI] = tree
				} else {
					trees[doc.URI] = schema.Schema{}
				}
			}
			if err := send(out, map[string]any{"method": "textDocument/publishDiagnostics", "params": map[string]any{"uri": doc.URI, "diagnostics": results}}); err != nil {
				return err
			}
		default:
			if len(request.ID) > 0 {
				if err := reject(-32601, "Method not supported"); err != nil {
					return err
				}
			}
		}
	}
}
