// Package caddyfilevalues registers an HTTP Caddyfile adapter with local YAML and JSON references.
package caddyfilevalues

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
)

// Name is the adapter name to pass to Caddy's --adapter flag.
const Name = "caddyfile-values"

const (
	refStart      = "{value:"
	escapeHint    = "write {!value: for literal text"
	maxTokenBytes = 64 << 10
)

// refPattern matches a reference start, or an escaped one when "!" marks are captured.
var refPattern = regexp.MustCompile(`\{(!*)value:`)

func init() {
	caddyconfig.RegisterAdapter(Name, Adapter{})
}

// Adapter resolves file references at adaptation time, then uses Caddy's HTTP server type.
type Adapter struct{}

func (Adapter) Adapt(body []byte, options map[string]any) ([]byte, []caddyconfig.Warning, error) {
	filename, _ := options["filename"].(string)
	var r resolver
	if filename != "" && filename != "-" {
		r.dir = filepath.Dir(filename)
	}
	defer func() {
		if r.root != nil {
			_ = r.root.Close()
		}
	}()

	// Keep Caddy's normal lexer, imports, formatting warnings and JSON serialization.
	base := caddyfile.Adapter{ServerType: valueServer{r: &r}}
	return base.Adapt(body, maps.Clone(options))
}

type valueServer struct {
	r *resolver
}

func (s valueServer) Setup(blocks []caddyfile.ServerBlock, options map[string]any) (*caddy.Config, []caddyconfig.Warning, error) {
	for i := range blocks {
		block := &blocks[i]
		for j := range block.Keys {
			// The only key of a named route is its name, not a site address.
			if err := s.r.expand(&block.Keys[j], !block.IsNamedRoute); err != nil {
				return nil, nil, err
			}
		}
		for _, segment := range block.Segments {
			for j := range segment {
				if err := s.r.expand(&segment[j], false); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	return (httpcaddyfile.ServerType{}).Setup(blocks, options)
}

type resolver struct {
	dir  string
	root *os.Root
	docs map[string]any
}

// Expand already-lexed tokens, never reparse file values as Caddyfile text.
func (r *resolver) expand(token *caddyfile.Token, address bool) error {
	if !refPattern.MatchString(token.Text) {
		return nil
	}
	fail := func(err error) error {
		return fmt.Errorf("%s:%d: value reference: %w", token.File, token.Line, err)
	}
	var out strings.Builder
	appendText := func(text string) error {
		if len(text) > maxTokenBytes-out.Len() {
			return fail(fmt.Errorf("expanded token exceeds %d bytes", maxTokenBytes))
		}
		out.WriteString(text)
		return nil
	}
	remaining := token.Text
	for {
		loc := refPattern.FindStringSubmatchIndex(remaining)
		if loc == nil {
			if err := appendText(remaining); err != nil {
				return err
			}
			break
		}
		if err := appendText(remaining[:loc[0]]); err != nil {
			return err
		}
		after := remaining[loc[1]:]
		// "{!value:" is literal text: drop one "!" and look nothing up. Unlike "\{",
		// this form is left alone by the replacer Caddy runs on imported tokens.
		if marks := remaining[loc[2]:loc[3]]; marks != "" {
			if err := appendText("{" + marks[1:] + "value:"); err != nil {
				return err
			}
			remaining = after
			continue
		}
		ref, rest, closed := strings.Cut(after, "}")
		if !closed || strings.ContainsAny(ref, "{\r\n") {
			return fail(fmt.Errorf("expected {value:relative-file@/pointer}; %s", escapeHint))
		}
		name, selector, found := strings.Cut(ref, "@")
		if !found || name == "" {
			return fail(fmt.Errorf("expected a file name followed by @ and a JSON Pointer; %s", escapeHint))
		}
		value, err := r.resolve(name, selector)
		if err != nil {
			return fail(fmt.Errorf("%q: %w", ref, err))
		}
		if err := appendText(value); err != nil {
			return err
		}
		remaining = rest
	}

	result := out.String()
	if address && (result == "" || strings.Contains(result, ",") || strings.IndexFunc(result, unicode.IsSpace) >= 0) {
		return fail(fmt.Errorf("a site address must resolve to one non-empty address without spaces or commas"))
	}
	if !token.Quoted() && (result == "{" || result == "}" || result == "{}") {
		return fail(fmt.Errorf("quote the reference to use braces as a literal argument"))
	}
	token.Text = result
	return nil
}

var _ caddyconfig.Adapter = Adapter{}
var _ caddyfile.ServerType = valueServer{}
