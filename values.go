package caddyfilevalues

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	maxFileBytes = 1 << 20
	maxDocuments = 64
	maxDepth     = 128
)

// scalar holds the text to give Caddy without losing numeric precision.
type scalar string

func (r *resolver) resolve(name, selector string) (string, error) {
	parts, err := pointerParts(selector)
	if err != nil {
		return "", err
	}
	doc, err := r.document(name)
	if err != nil {
		return "", err
	}
	for _, part := range parts {
		switch v := doc.(type) {
		case map[string]any:
			var found bool
			doc, found = v[part]
			if !found {
				return "", fmt.Errorf("key %q not found", part)
			}
		case []any:
			if part == "" || (len(part) > 1 && part[0] == '0') || strings.Trim(part, "0123456789") != "" {
				return "", fmt.Errorf("%q is not a zero-based array index", part)
			}
			n, err := strconv.Atoi(part)
			if err != nil || n >= len(v) {
				return "", fmt.Errorf("array index %q is out of range", part)
			}
			doc = v[n]
		default:
			return "", fmt.Errorf("cannot look up %q inside a scalar or null", part)
		}
	}
	v, ok := doc.(scalar)
	if !ok {
		return "", fmt.Errorf("expected a string, number or boolean; found an object, array or null")
	}
	value := string(v)
	if !singleLine(value) {
		line, trailing := strings.CutSuffix(value, "\n")
		if trailing && singleLine(line) && !strings.EqualFold(filepath.Ext(name), ".json") {
			return "", fmt.Errorf("value must be single-line, but ends with a line break; YAML block scalars written with | or > keep one, use |- or >- instead")
		}
		return "", fmt.Errorf("value must be single-line UTF-8 without control characters")
	}
	return value, nil
}

func singleLine(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, func(ch rune) bool {
		return unicode.IsControl(ch) || ch == '\u2028' || ch == '\u2029'
	}) < 0
}

func pointerParts(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	suffix, ok := strings.CutPrefix(pointer, "/")
	if !ok {
		return nil, fmt.Errorf("JSON Pointer must be empty or start with /")
	}
	parts := strings.SplitN(suffix, "/", maxDepth+1)
	if len(parts) > maxDepth {
		return nil, fmt.Errorf("JSON Pointer has more than %d segments", maxDepth)
	}
	for i, part := range parts {
		if !strings.Contains(part, "~") {
			continue
		}
		var out strings.Builder
		for j := 0; j < len(part); j++ {
			if part[j] != '~' {
				out.WriteByte(part[j])
				continue
			}
			j++
			if j == len(part) || (part[j] != '0' && part[j] != '1') {
				return nil, fmt.Errorf("invalid JSON Pointer escape; use ~0 for ~ and ~1 for /")
			}
			if part[j] == '0' {
				out.WriteByte('~')
			} else {
				out.WriteByte('/')
			}
		}
		parts[i] = out.String()
	}
	return parts, nil
}

func (r *resolver) document(name string) (any, error) {
	if r.dir == "" {
		return nil, fmt.Errorf("a named Caddyfile is required; use --config /path/to/Caddyfile instead of stdin or a raw API body")
	}
	name = strings.TrimPrefix(name, "./")
	local, err := filepath.Localize(name)
	if err != nil || name == "." || strings.ContainsAny(name, ":\\") {
		return nil, fmt.Errorf("use a relative path below the main Caddyfile directory, without ..")
	}
	ext := strings.ToLower(filepath.Ext(local))
	switch ext {
	case ".json", ".yaml", ".yml":
	default:
		return nil, fmt.Errorf("expected a .json, .yaml or .yml file")
	}
	if doc, ok := r.docs[local]; ok {
		return doc, nil
	}
	if len(r.docs) >= maxDocuments {
		return nil, fmt.Errorf("at most %d data files are allowed per adaptation", maxDocuments)
	}
	if r.root == nil {
		root, err := os.OpenRoot(r.dir)
		if err != nil {
			return nil, fmt.Errorf("open Caddyfile directory: %w", err)
		}
		r.root = root
		r.docs = make(map[string]any)
	}
	data, err := readRegularFile(r.root, local)
	if err != nil {
		return nil, err
	}
	var doc any
	if ext == ".json" {
		doc, err = decodeJSON(data)
	} else {
		doc, err = decodeYAML(data)
	}
	if err != nil {
		return nil, err
	}
	r.docs[local] = doc
	return doc, nil
}

func readRegularFile(root *os.Root, name string) ([]byte, error) {
	// Check before opening (e.g. a FIFO could block), and again on the descriptor.
	check := func(info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular data file")
		}
		if info.Size() > maxFileBytes {
			return fmt.Errorf("data file exceeds %d bytes", maxFileBytes)
		}
		return nil
	}
	if err := check(root.Stat(name)); err != nil {
		return nil, err
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if err := check(file.Stat()); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("data file exceeds %d bytes", maxFileBytes)
	}
	return data, nil
}

func decodeJSON(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("JSON data must be UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := jsonValue(d, 0)
	if err != nil {
		return nil, fmt.Errorf("invalid JSON at byte %d: %w", d.InputOffset(), err)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after the JSON value at byte %d", d.InputOffset())
	}
	return value, nil
}

func jsonValue(d *json.Decoder, depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("document nesting exceeds %d levels", maxDepth)
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t := token.(type) {
	case nil:
		return nil, nil
	case string:
		return scalar(t), nil
	case bool:
		return scalar(strconv.FormatBool(t)), nil
	case json.Number:
		return scalar(t.String()), nil
	case json.Delim:
		switch t {
		case '{':
			obj := make(map[string]any)
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return nil, err
				}
				name, ok := key.(string)
				if !ok {
					return nil, fmt.Errorf("expected an object key")
				}
				if _, ok := obj[name]; ok {
					return nil, fmt.Errorf("duplicate key %q", name)
				}
				v, err := jsonValue(d, depth+1)
				if err != nil {
					return nil, err
				}
				obj[name] = v
			}
			return obj, jsonEnd(d, '}')
		case '[':
			var arr []any
			for d.More() {
				v, err := jsonValue(d, depth+1)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			return arr, jsonEnd(d, ']')
		}
	}
	return nil, fmt.Errorf("expected a JSON value")
}

func jsonEnd(d *json.Decoder, end json.Delim) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token != end {
		return fmt.Errorf("expected %q", end)
	}
	return nil
}

func decodeYAML(data []byte) (any, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid or empty YAML: %w", err)
	}
	if err := d.Decode(new(yaml.Node)); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("invalid YAML after first document: %w", err)
		}
		return nil, fmt.Errorf("expected exactly one YAML document")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, fmt.Errorf("expected a single YAML root node")
	}
	return yamlValue(doc.Content[0], 0)
}

func yamlValue(n *yaml.Node, depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("YAML line %d: document nesting exceeds %d levels", n.Line, maxDepth)
	}
	switch n.Kind {
	case yaml.MappingNode:
		if n.ShortTag() == "!!map" {
			obj := make(map[string]any, len(n.Content)/2)
			for i := 0; i < len(n.Content); i += 2 {
				key := n.Content[i]
				if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
					return nil, fmt.Errorf("YAML line %d: expected a string key (merge keys are not supported)", key.Line)
				}
				if _, ok := obj[key.Value]; ok {
					return nil, fmt.Errorf("YAML line %d: duplicate key %q", key.Line, key.Value)
				}
				v, err := yamlValue(n.Content[i+1], depth+1)
				if err != nil {
					return nil, err
				}
				obj[key.Value] = v
			}
			return obj, nil
		}
	case yaml.SequenceNode:
		if n.ShortTag() == "!!seq" {
			arr := make([]any, 0, len(n.Content))
			for _, child := range n.Content {
				v, err := yamlValue(child, depth+1)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			return arr, nil
		}
	case yaml.ScalarNode:
		switch tag := n.ShortTag(); tag {
		case "!!str":
			return scalar(n.Value), nil
		case "!!int", "!!float", "!!timestamp", "!!null":
			// Validate explicit tags without reformatting the scalar text.
			if n.Style&yaml.TaggedStyle != 0 {
				if err := n.Decode(new(any)); err != nil {
					return nil, fmt.Errorf("YAML line %d: invalid %s value", n.Line, tag)
				}
			}
			if tag == "!!null" {
				return nil, nil
			}
			return scalar(n.Value), nil
		case "!!bool":
			var b bool
			if err := n.Decode(&b); err != nil {
				return nil, fmt.Errorf("YAML line %d: invalid boolean", n.Line)
			}
			return scalar(strconv.FormatBool(b)), nil
		}
	case yaml.AliasNode:
		return nil, fmt.Errorf("YAML line %d: aliases are not supported", n.Line)
	}
	return nil, fmt.Errorf("YAML line %d: unsupported tag %q", n.Line, n.ShortTag())
}
