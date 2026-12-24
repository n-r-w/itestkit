package itestkit

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Template tokens start with the steps namespace. Other braces are literal text.
const (
	templateStart    = "{{steps."
	templateEnd      = "}}"
	templateEscaped  = `\{\{steps.`
	templateResponse = "response"
)

// stepDynamicRequest keeps the compiled fixture request until prior outputs are available.
type stepDynamicRequest struct {
	// tree contains literal values and processed template instructions.
	tree any
}

// stepTemplateReference identifies a prior output and optional child segments.
type stepTemplateReference struct {
	// id names the step producing the output.
	id string
	// path selects children relative to the response root.
	path []string
}

// parseStepTemplateReference parses the text between the token delimiters.
func parseStepTemplateReference(expression string) (stepTemplateReference, error) {
	parts := strings.Split(expression, ".")
	const minParts = 2
	if len(parts) < minParts || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) != templateResponse {
		return stepTemplateReference{}, fmt.Errorf("invalid step template %q: expected {{steps.<id>.response[.<path>]}}",
			expression)
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return stepTemplateReference{}, fmt.Errorf("invalid step template %q: empty path segment", expression)
		}
	}
	return stepTemplateReference{id: parts[0], path: parts[minParts:]}, nil
}

// resolve looks up a reference in the canonical output snapshot.
func (ref stepTemplateReference) resolve(outputs map[string]any) (any, error) {
	value, found := outputs[ref.id]
	if !found {
		return nil, fmt.Errorf("step template references step %q, but its output is not available", ref.id)
	}
	for _, seg := range ref.path {
		child, err := resolveOutputSegment(value, seg)
		if err != nil {
			return nil, fmt.Errorf("step template %q path %q: %w", ref.id, strings.Join(ref.path, "."), err)
		}
		value = child
	}
	return value, nil
}

// templatePart is either a source literal or a reference to a prior output.
type templatePart struct {
	// text is the literal content of a non-reference part.
	text string
	// ref is non-nil for a step reference.
	ref *stepTemplateReference
}

// inlineTemplate carries the scanner's instructions for one JSON string.
type inlineTemplate struct {
	// parts preserves the order of literals and references.
	parts []templatePart
	// whole is true if the only non-whitespace content is one step reference.
	whole bool
}

// resolve interpolates scalars without re-scanning inserted data.
func (tpl inlineTemplate) resolve(outputs map[string]any) (any, error) {
	if tpl.whole {
		return tpl.parts[0].ref.resolve(outputs)
	}
	var text strings.Builder
	for _, part := range tpl.parts {
		if part.ref == nil {
			text.WriteString(part.text)
			continue
		}
		value, err := part.ref.resolve(outputs)
		if err != nil {
			return nil, err
		}
		switch value := value.(type) {
		case string:
			text.WriteString(value)
		case JSONNumber:
			text.WriteString(string(value))
		case bool:
			text.WriteString(strconv.FormatBool(value))
		default:
			return nil, fmt.Errorf("step template interpolation requires a string, number, or boolean, got %T", value)
		}
	}
	return text.String(), nil
}

// scanInlineTemplate scans decoded fixture text for escapes and references in one pass.
func scanInlineTemplate(source string) (value any, dynamic, escaped bool, err error) {
	scanner := templateScanner{rest: source, parts: nil, literal: strings.Builder{}, escaped: false}
	for scanner.rest != "" {
		i := strings.IndexAny(scanner.rest, `\{`)
		if i < 0 {
			scanner.literal.WriteString(scanner.rest)
			break
		}
		scanner.literal.WriteString(scanner.rest[:i])
		scanner.rest = scanner.rest[i:]
		if scanErr := scanner.scanMarker(); scanErr != nil {
			return nil, false, false, scanErr
		}
	}
	if len(scanner.parts) == 0 {
		return scanner.literal.String(), false, scanner.escaped, nil
	}
	if len(scanner.parts) == 1 && strings.TrimSpace(scanner.literal.String()) == "" {
		return inlineTemplate{parts: scanner.parts, whole: true}, true, scanner.escaped, nil
	}
	if len(scanner.parts) == 2 && scanner.parts[0].ref == nil && strings.TrimSpace(scanner.parts[0].text) == "" &&
		strings.TrimSpace(scanner.literal.String()) == "" {
		return inlineTemplate{parts: scanner.parts[1:], whole: true}, true, scanner.escaped, nil
	}
	scanner.parts = append(scanner.parts, templatePart{text: scanner.literal.String(), ref: nil})
	return inlineTemplate{parts: scanner.parts, whole: false}, true, scanner.escaped, nil
}

// templateScanner tracks the unread suffix and accumulated parts of a decoded JSON string.
type templateScanner struct {
	// rest is source text not yet consumed by the scanner.
	rest string
	// parts contains literal text and references preceding the pending literal.
	parts []templatePart
	// literal buffers adjacent non-template text.
	literal strings.Builder
	// escaped records a literal marker that required unescaping.
	escaped bool
}

// scanMarker handles a token start, an escaped start, or an ordinary character.
func (scanner *templateScanner) scanMarker() error {
	switch {
	case strings.HasPrefix(scanner.rest, templateEscaped):
		scanner.escaped = true
		scanner.literal.WriteString(templateStart)
		scanner.rest = scanner.rest[len(templateEscaped):]
	case strings.HasPrefix(scanner.rest, templateStart):
		return scanner.scanReference()
	default:
		scanner.literal.WriteByte(scanner.rest[0])
		scanner.rest = scanner.rest[1:]
	}
	return nil
}

// scanReference consumes one un-nested token and its preceding text.
func (scanner *templateScanner) scanReference() error {
	expression, rest, found := strings.Cut(scanner.rest[len(templateStart):], templateEnd)
	if !found || strings.Contains(expression, "{{") {
		return fmt.Errorf("unclosed or nested step template %q", scanner.rest)
	}
	ref, err := parseStepTemplateReference(expression)
	if err != nil {
		return err
	}
	if scanner.literal.Len() > 0 {
		scanner.parts = append(scanner.parts, templatePart{text: scanner.literal.String(), ref: nil})
		scanner.literal.Reset()
	}
	scanner.parts = append(scanner.parts, templatePart{text: "", ref: &ref})
	scanner.rest = rest
	return nil
}

// templateCompiler records whether any fixture strings require resolution or re-encoding.
type templateCompiler struct {
	// dynamic indicates at least one runtime reference.
	dynamic bool
	// escaped indicates at least one transformed literal.
	escaped bool
}

// compile converts fixture strings to instructions without examining object keys.
func (c *templateCompiler) compile(node any) (any, error) {
	return mapTemplateTree(node, func(value any) (any, error) {
		text, ok := value.(string)
		if !ok {
			return value, nil
		}
		compiled, dynamic, escaped, err := scanInlineTemplate(text)
		c.dynamic = c.dynamic || dynamic
		c.escaped = c.escaped || escaped
		return compiled, err
	})
}

// resolveTemplateTree resolves instructions once, preserving matcher positions.
func resolveTemplateTree(node any, outputs map[string]any) (any, error) {
	return mapTemplateTree(node, func(value any) (any, error) {
		if tpl, ok := value.(inlineTemplate); ok {
			return tpl.resolve(outputs)
		}
		return value, nil
	})
}

// mapTemplateTree transforms leaves without traversing inserted leaf values.
func mapTemplateTree(node any, transform func(any) (any, error)) (any, error) {
	switch node := node.(type) {
	case jsonMatcher:
		arg, err := mapTemplateTree(node.argument, transform)
		return jsonMatcher{name: node.name, argument: arg}, err
	case map[string]any:
		mapped := make(map[string]any, len(node))
		for _, key := range slices.Sorted(maps.Keys(node)) {
			val, err := mapTemplateTree(node[key], transform)
			if err != nil {
				return nil, err
			}
			mapped[key] = val
		}
		return mapped, nil
	case []any:
		mapped := make([]any, len(node))
		for i, val := range node {
			got, err := mapTemplateTree(val, transform)
			if err != nil {
				return nil, err
			}
			mapped[i] = got
		}
		return mapped, nil
	default:
		return transform(node)
	}
}

// resolveOutputSegment traverses objects and zero-based array indexes in a canonical tree.
func resolveOutputSegment(value any, seg string) (any, error) {
	switch value := value.(type) {
	case map[string]any:
		if child, ok := value[seg]; ok {
			return child, nil
		}
		return nil, fmt.Errorf("key %q is not found", seg)
	case []any:
		index, err := strconv.Atoi(seg)
		if err != nil || index < 0 || index >= len(value) {
			return nil, fmt.Errorf("invalid array index %q", seg)
		}
		return value[index], nil
	default:
		return nil, fmt.Errorf("value type %T does not support path access", value)
	}
}

// resolveStepRequest decodes a runtime request only after all template references are bound.
func resolveStepRequest[C any](step Step[C], outputs map[string]any) (any, error) {
	tpl, ok := step.Request.(stepDynamicRequest)
	if !ok {
		return step.Request, nil
	}
	tree, err := resolveTemplateTree(tpl.tree, outputs)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(tree, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("marshal resolved request: %w", err)
	}
	request, err := step.Handler.DecodeRequest(raw)
	if err != nil {
		return nil, fmt.Errorf("decode dynamic request: %w", err)
	}
	return request, nil
}
