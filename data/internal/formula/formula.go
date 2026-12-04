package formula

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxNodes = 128
	maxDepth = 16
	maxBytes = 4096
)

type argumentCount struct{ min, max int }

var functions = map[string]argumentCount{
	"safe_div": {2, 3}, "round": {2, 2}, "floor": {1, 1}, "ceil": {1, 1},
	"abs": {1, 1}, "min": {2, maxNodes}, "max": {2, maxNodes},
	"if": {3, 3}, "coalesce": {2, maxNodes}, "concat": {1, maxNodes},
	"lower": {1, 1}, "upper": {1, 1}, "len": {1, 1},
}

// Functions lists the available formula functions in display order.
func Functions() []string {
	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Spec defines a calculated output column.
type Spec struct {
	Key        string
	Expression string
}

// Validate checks one expression against the variable names available to it.
func Validate(source string, variables []string) error {
	_, err := Compile([]Spec{{Key: "", Expression: source}}, variables)
	return err
}

type calculated struct {
	key  string
	root *node
}

// Program evaluates a collection of columns in dependency order.
type Program struct {
	steps     []calculated
	variables []string
}

// Variables returns the external variables referenced by the program.
func (program Program) Variables() []string { return slices.Clone(program.variables) }

// Eval assigns calculated outputs to the provided variable environment.
func (program Program) Eval(environment map[string]any) error {
	for _, step := range program.steps {
		value, err := step.root.eval(environment)
		if err != nil {
			return fmt.Errorf("%s: %w", step.key, err)
		}
		environment[step.key] = value
	}
	return nil
}

// Compile checks syntax, function arity, references and cycles before evaluation.
func Compile(specs []Spec, variables []string) (Program, error) {
	if len(specs) > maxNodes {
		return Program{}, fmt.Errorf("at most %d formulas are allowed", maxNodes)
	}
	external := make(map[string]bool, len(variables))
	for _, variable := range variables {
		external[variable] = true
	}
	type expression struct {
		root *node
		vars []string
	}
	parsed := make(map[string]expression, len(specs))
	for _, spec := range specs {
		if _, exists := parsed[spec.Key]; exists || external[spec.Key] {
			return Program{}, fmt.Errorf("duplicate formula variable %q", spec.Key)
		}
		p := parser{lexer: lexer{source: spec.Expression}}
		if len(spec.Expression) > maxBytes {
			return Program{}, fmt.Errorf("formula exceeds %d bytes", maxBytes)
		}
		p.advance()
		root := p.expression(1, 1)
		if p.err == nil && p.token.kind != "end" {
			p.err = fmt.Errorf("unexpected token %q", p.token.text)
		}
		if p.err != nil {
			return Program{}, fmt.Errorf("%s: %w", spec.Key, p.err)
		}
		parsed[spec.Key] = expression{root, p.vars}
	}
	states := make(map[string]uint8, len(specs))
	var program Program
	used := make(map[string]bool)
	var visit func(string) error
	visit = func(key string) error {
		switch states[key] {
		case 1:
			return fmt.Errorf("circular formula reference to %q", key)
		case 2:
			return nil
		}
		states[key] = 1
		item := parsed[key]
		for _, name := range item.vars {
			if external[name] {
				if !used[name] {
					program.variables = append(program.variables, name)
					used[name] = true
				}
				continue
			}
			if _, ok := parsed[name]; !ok {
				return fmt.Errorf("%s: unknown variable %q", key, name)
			}
			if err := visit(name); err != nil {
				return err
			}
		}
		program.steps = append(program.steps, calculated{key, item.root})
		states[key] = 2
		return nil
	}
	for _, spec := range specs {
		if err := visit(spec.Key); err != nil {
			return Program{}, err
		}
	}
	return program, nil
}

type token struct {
	kind string
	text string
}

type lexer struct{ source string }

func letter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' }
func digit(c byte) bool  { return c >= '0' && c <= '9' }

func (lex *lexer) next() (token, error) {
	s := strings.TrimLeft(lex.source, " \t\r\n")
	if s == "" {
		return token{kind: "end"}, nil
	}
	kind, n := "", 1
	switch c := s[0]; {
	case letter(c):
		kind = "name"
		for n < len(s) && (letter(s[n]) || digit(s[n])) {
			n++
		}
	case digit(c) || (c == '.' && len(s) > 1 && digit(s[1])):
		kind = "number"
		for n < len(s) && (digit(s[n]) || s[n] == '.') {
			n++
		}
		if n < len(s) && (s[n] == 'e' || s[n] == 'E') {
			n++
			if n < len(s) && (s[n] == '+' || s[n] == '-') {
				n++
			}
			for n < len(s) && digit(s[n]) {
				n++
			}
		}
	case c == '\'' || c == '"':
		var value strings.Builder
		tail := s[1:]
		for len(tail) > 0 && tail[0] != c {
			if tail[0] < ' ' {
				return token{}, fmt.Errorf("invalid string literal")
			}
			r, multiByte, rest, err := strconv.UnquoteChar(tail, c)
			if err != nil {
				return token{}, fmt.Errorf("invalid string literal")
			}
			if multiByte {
				value.WriteRune(r)
			} else {
				value.WriteByte(byte(r))
			}
			tail = rest
		}
		if tail == "" {
			return token{}, fmt.Errorf("unterminated string literal")
		}
		lex.source = tail[1:]
		return token{"string", value.String()}, nil
	default:
		if len(s) > 1 {
			switch s[:2] {
			case "==", "!=", ">=", "<=", "&&", "||":
				n = 2
			}
		}
		if n == 1 && !strings.ContainsRune("+-*/%><!(),", rune(c)) {
			return token{}, fmt.Errorf("unexpected character %q", c)
		}
		kind = s[:n]
	}
	lex.source = s[n:]
	return token{kind, s[:n]}, nil
}

type node struct {
	kind, text string
	value      any
	children   []*node
	depth      int
}

type parser struct {
	lexer lexer
	token token
	err   error
	nodes int
	vars  []string
}

func (p *parser) advance() {
	if p.err == nil {
		p.token, p.err = p.lexer.next()
	}
}

func (p *parser) makeNode(kind, text string, value any, children ...*node) *node {
	result := &node{kind: kind, text: text, value: value, children: children, depth: 1}
	if p.err != nil {
		return result
	}
	p.nodes++
	for _, child := range children {
		result.depth = max(result.depth, child.depth+1)
	}
	if p.nodes > maxNodes || result.depth > maxDepth {
		p.err = fmt.Errorf("formula exceeds expression limits")
	}
	return result
}

func precedence(kind string) int {
	switch kind {
	case "||":
		return 1
	case "&&":
		return 2
	case "==", "!=":
		return 3
	case ">", ">=", "<", "<=":
		return 4
	case "+", "-":
		return 5
	case "*", "/", "%":
		return 6
	default:
		return 0
	}
}

func (p *parser) expression(minPrecedence, depth int) *node {
	if depth > maxDepth {
		p.err = fmt.Errorf("formula exceeds expression limits")
	}
	if p.err != nil {
		return &node{}
	}
	left := p.primary(depth)
	for p.err == nil && precedence(p.token.kind) >= minPrecedence {
		op := p.token.kind
		p.advance()
		right := p.expression(precedence(op)+1, depth+1)
		left = p.makeNode("binary", op, nil, left, right)
	}
	return left
}

func (p *parser) primary(depth int) *node {
	current := p.token
	p.advance()
	switch current.kind {
	case "(", "+", "-", "!":
		if current.kind == "(" {
			item := p.expression(1, depth+1)
			p.expect(")")
			return item
		}
		return p.makeNode("unary", current.kind, nil, p.expression(7, depth+1))
	case "number":
		value, err := strconv.ParseFloat(current.text, 64)
		if err != nil && p.err == nil {
			p.err = fmt.Errorf("invalid number %q", current.text)
		}
		return p.makeNode("literal", "", value)
	case "string":
		return p.makeNode("literal", "", current.text)
	case "name":
		if p.token.kind == "(" {
			p.advance()
			return p.call(current.text, depth)
		}
		switch current.text {
		case "true", "false":
			return p.makeNode("literal", "", current.text == "true")
		case "null":
			return p.makeNode("literal", "", nil)
		default:
			p.vars = append(p.vars, current.text)
			return p.makeNode("variable", current.text, nil)
		}
	default:
		if p.err == nil {
			p.err = fmt.Errorf("expected an expression, got %q", current.text)
		}
		return &node{}
	}
}

func (p *parser) expect(kind string) {
	if p.err != nil {
		return
	}
	if p.token.kind != kind {
		p.err = fmt.Errorf("expected %q, got %q", kind, p.token.text)
		return
	}
	p.advance()
}

func (p *parser) call(name string, depth int) *node {
	arity, ok := functions[name]
	if !ok && p.err == nil {
		p.err = fmt.Errorf("unknown function %q", name)
	}
	var args []*node
	if p.token.kind != ")" {
		for p.err == nil {
			args = append(args, p.expression(1, depth+1))
			if p.token.kind != "," {
				break
			}
			p.advance()
		}
	}
	p.expect(")")
	if p.err == nil && (len(args) < arity.min || len(args) > arity.max) {
		p.err = fmt.Errorf("invalid argument count for %s", name)
	}
	return p.makeNode("call", name, nil, args...)
}

func (item *node) eval(env map[string]any) (any, error) {
	switch item.kind {
	case "literal":
		return item.value, nil
	case "variable":
		return env[item.text], nil
	case "call":
		return item.evalCall(env)
	}
	left, err := item.children[0].eval(env)
	if err != nil {
		return nil, err
	}
	if item.text == "!" || item.text == "&&" || item.text == "||" {
		test, err := boolean(left)
		if err != nil {
			return nil, err
		}
		if item.text == "!" {
			return !test, nil
		}
		if (item.text == "&&" && !test) || (item.text == "||" && test) {
			return test, nil
		}
		value, err := item.children[1].eval(env)
		if err != nil {
			return nil, err
		}
		return boolean(value)
	}
	if item.kind == "unary" {
		if left == nil {
			return nil, nil
		}
		value, ok := numeric(left)
		if !ok {
			return nil, fmt.Errorf("%s requires a number", item.text)
		}
		if item.text == "-" {
			value = -value
		}
		return value, nil
	}
	right, err := item.children[1].eval(env)
	if err != nil {
		return nil, err
	}
	if op := precedence(item.text); op == 3 || op == 4 {
		return compare(item.text, left, right)
	}
	if left == nil || right == nil {
		return nil, nil
	}
	a, aok := numeric(left)
	b, bok := numeric(right)
	if !aok || !bok {
		return nil, fmt.Errorf("%s requires numbers", item.text)
	}
	switch item.text {
	case "+":
		return finite(a + b)
	case "-":
		return finite(a - b)
	case "*":
		return finite(a * b)
	case "/":
		if b != 0 {
			return finite(a / b)
		}
	case "%":
		if b != 0 {
			return finite(math.Mod(a, b))
		}
	}
	return float64(0), nil
}

func numeric(value any) (float64, bool) {
	switch value := value.(type) {
	case int:
		return float64(value), true
	case int8:
		return float64(value), true
	case int16:
		return float64(value), true
	case int32:
		return float64(value), true
	case int64:
		return float64(value), true
	case uint:
		return float64(value), true
	case uint8:
		return float64(value), true
	case uint16:
		return float64(value), true
	case uint32:
		return float64(value), true
	case uint64:
		return float64(value), true
	case float32:
		return float64(value), true
	case float64:
		return value, true
	case json.Number:
		result, err := value.Float64()
		return result, err == nil
	default:
		return 0, false
	}
}

func compare(op string, left, right any) (bool, error) {
	if left == nil || right == nil {
		switch op {
		case "==":
			return left == nil && right == nil, nil
		case "!=":
			return left != nil || right != nil, nil
		default:
			return false, nil
		}
	}
	var order int
	a, aok := numeric(left)
	b, bok := numeric(right)
	switch {
	case aok && bok:
		switch {
		case a < b:
			order = -1
		case a > b:
			order = 1
		}
	default:
		switch a := left.(type) {
		case string:
			b, ok := right.(string)
			if !ok {
				return op == "!=", nil
			}
			order = strings.Compare(a, b)
		case bool:
			b, ok := right.(bool)
			if !ok || (op != "==" && op != "!=") {
				return op == "!=", nil
			}
			return (a == b) == (op == "=="), nil
		case time.Time:
			b, ok := right.(time.Time)
			if !ok {
				return op == "!=", nil
			}
			order = a.Compare(b)
		default:
			return op == "!=", nil
		}
	}
	switch op {
	case "==":
		return order == 0, nil
	case "!=":
		return order != 0, nil
	case ">":
		return order > 0, nil
	case ">=":
		return order >= 0, nil
	case "<":
		return order < 0, nil
	default:
		return order <= 0, nil
	}
}

func boolean(value any) (bool, error) {
	if value == nil {
		return false, nil
	}
	if result, ok := value.(bool); ok {
		return result, nil
	}
	return false, fmt.Errorf("expected a boolean")
}

func finite(value float64) (float64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("formula result is outside the numeric range")
	}
	return value, nil
}

func (item *node) evalCall(env map[string]any) (any, error) {
	switch item.text {
	case "if":
		value, err := item.children[0].eval(env)
		if err != nil {
			return nil, err
		}
		test, err := boolean(value)
		if err != nil {
			return nil, err
		}
		if test {
			return item.children[1].eval(env)
		}
		return item.children[2].eval(env)
	case "coalesce":
		for _, argument := range item.children {
			value, err := argument.eval(env)
			if err != nil || value != nil {
				return value, err
			}
		}
		return nil, nil
	case "safe_div":
		top, err := item.children[0].eval(env)
		if err != nil {
			return nil, err
		}
		bottom, err := item.children[1].eval(env)
		if err != nil {
			return nil, err
		}
		a, aok := numeric(top)
		b, bok := numeric(bottom)
		if (top != nil && !aok) || (bottom != nil && !bok) {
			return nil, fmt.Errorf("safe_div requires numbers")
		}
		if top == nil || b == 0 {
			if len(item.children) == 3 {
				return item.children[2].eval(env)
			}
			return float64(0), nil
		}
		return finite(a / b)
	case "concat":
		var output strings.Builder
		for _, argument := range item.children {
			value, err := argument.eval(env)
			if err != nil {
				return nil, err
			}
			if value != nil {
				output.WriteString(fmt.Sprint(value))
			}
			if output.Len() > 65536 {
				return nil, fmt.Errorf("formula text result is too long")
			}
		}
		return output.String(), nil
	case "lower", "upper", "len":
		value, err := item.children[0].eval(env)
		if err != nil || value == nil {
			return nil, err
		}
		word, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%s requires text", item.text)
		}
		switch item.text {
		case "lower":
			return strings.ToLower(word), nil
		case "upper":
			return strings.ToUpper(word), nil
		default:
			return utf8.RuneCountInString(word), nil
		}
	}
	values := make([]float64, 0, len(item.children))
	for _, argument := range item.children {
		value, err := argument.eval(env)
		if err != nil || value == nil {
			return nil, err
		}
		number, ok := numeric(value)
		if !ok {
			return nil, fmt.Errorf("%s requires numbers", item.text)
		}
		values = append(values, number)
	}
	number := values[0]
	switch item.text {
	case "floor":
		return finite(math.Floor(number))
	case "ceil":
		return finite(math.Ceil(number))
	case "abs":
		return finite(math.Abs(number))
	case "round":
		digits := values[1]
		if digits != math.Trunc(digits) || digits < -15 || digits > 15 {
			return nil, fmt.Errorf("round digits must be an integer between -15 and 15")
		}
		factor := math.Pow10(int(digits))
		return finite(math.Round(number*factor) / factor)
	case "min":
		for _, value := range values[1:] {
			number = min(number, value)
		}
	case "max":
		for _, value := range values[1:] {
			number = max(number, value)
		}
	}
	return finite(number)
}
