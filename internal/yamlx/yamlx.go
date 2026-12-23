// Package yamlx is the only package in gear allowed to import a YAML
// library. Every decode goes through Unmarshal, which enforces strict field
// checking, so an unknown key such as ignore_erros is a load-time error
// rather than a silent no-op.
package yamlx

import (
	"bytes"
	"errors"
	"io"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

// Node is the library's node type, re-exported so callers never import the
// underlying YAML library directly.
type Node = yaml.Node

// Node.Kind values, re-exported for the same reason - a custom
// UnmarshalYAML that must tell a scalar from a sequence (e.g. with.items'
// variable-name-or-list) should not need its own import of the library.
const (
	ScalarNode   = yaml.ScalarNode
	SequenceNode = yaml.SequenceNode
	MappingNode  = yaml.MappingNode
)

// Unmarshal decodes data into v with unknown fields rejected. path names the
// source for error reporting; pass "" for data that did not come from a
// file. Errors are returned as *Error or Errors, positioned against data.
func Unmarshal(path string, data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return wrap(path, data, err)
	}
	// Gear files contain one document. Stopping after the first would
	// silently discard later declarations in both validation and execution.
	var extra Node
	if err := dec.Decode(&extra); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return wrap(path, data, err)
	}
	return newError(path, data, extra.Line, extra.Column, "expected a single YAML document")
}

// Decode decodes node into v with unknown fields rejected. It is for use
// inside a custom UnmarshalYAML implementation, where the library does not
// otherwise carry strict mode down into nested nodes. A nested decode has
// no access to the enclosing file's path or raw bytes, so the errors it
// raises carry line and column alone; the outer Unmarshal fills in the path
// and the source caret on the way back out.
func Decode(node *Node, v any) error {
	if err := node.Load(v, yaml.WithKnownFields()); err != nil {
		return wrap("", nil, err)
	}
	return nil
}

// NodeTag returns a node's tag with its leading "!" stripped, e.g. "shell"
// for !shell.
func NodeTag(n *Node) string {
	return strings.TrimPrefix(n.Tag, "!")
}
