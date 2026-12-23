package editor_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jonace-mpelule/fQL/internal/editor"
	"github.com/jonace-mpelule/fQL/internal/project"
)

func TestEditorSession(t *testing.T) {
	root := t.TempDir()
	if err := project.Init(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "fQL", "schemas", "messages.fql")
	bad := strings.Replace(project.MessageSchema, "body string", "body Unknown", 1)
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(realRoot, "fQL", "schemas", "messages.fql"))}).String()
	var input, output bytes.Buffer
	frame := func(body string) { fmt.Fprintf(&input, "Content-Length: %d\r\n\r\n%s", len(body), body) }
	frame(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	frame(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":%q,"text":%q}}}`, uri, bad))
	frame(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":%q},"contentChanges":[{"text":%q}]}}`, uri, project.MessageSchema+"\nenum Delivery { sent }\n"))
	frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":%q},"position":{"line":0,"character":0}}}`, uri))
	frame(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":%q},"contentChanges":[{"text":%q}]}}`, uri, "schema \"0.1\"\nmodel"))
	frame(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/didClose","params":{"textDocument":{"uri":%q}}}`, uri))
	frame(`{"jsonrpc":"2.0","id":3,"method":"shutdown"}`)
	frame(`{"jsonrpc":"2.0","method":"exit"}`)
	if err := editor.Serve(&input, &output); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(&output)
	for _, want := range []string{
		`"textDocumentSync"`, `"diagnostics":[{`, `"diagnostics":[]`, `"label":"Delivery"`,
		`"message":"expected identifier"`, `"diagnostics":[]`, `"id":3,"jsonrpc":"2.0","result":null`,
	} {
		header, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		length, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(header, "Content-Length: ")))
		if err != nil {
			t.Fatal(err)
		}
		if blank, err := reader.ReadString('\n'); err != nil || blank != "\r\n" {
			t.Fatalf("invalid separator %q: %v", blank, err)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			t.Fatal(err)
		}
		if !json.Valid(body) || !bytes.Contains(body, []byte(want)) {
			t.Fatalf("expected %q in %s", want, body)
		}
	}
}
