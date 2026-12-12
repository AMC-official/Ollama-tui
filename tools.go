package main

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type toolSpec struct {
	name        string
	description string
	properties  map[string]interface{}
	required    []string
	run         func(args map[string]interface{}) (string, error)
}

func strProp(desc string) map[string]interface{} {
	return map[string]interface{}{"type": "string", "description": desc}
}

var toolSpecs = []toolSpec{
	{
		name:        "get_current_time",
		description: "Get the current date and time on the user's computer. Leave timezone empty for the user's local time; only set it when the user asks about another place.",
		properties:  map[string]interface{}{"timezone": strProp("Only for another place than the user's own: an IANA time zone name such as Europe/Paris or America/New_York.")},
		run:         toolCurrentTime,
	},
	{
		name:        "calculate",
		description: "Evaluate a math expression exactly instead of guessing. Supports + - * / % ^, parentheses, pi, e and the functions sqrt, abs, round, floor, ceil.",
		properties:  map[string]interface{}{"expression": strProp("The expression, for example (12.5 * 4) / 3.")},
		required:    []string{"expression"},
		run:         toolCalculate,
	},
	{
		name:        "list_files",
		description: "List the files and folders in a folder, relative to the folder the user started this app in. Hidden files are not shown.",
		properties:  map[string]interface{}{"path": strProp("Folder to list. Defaults to the current folder.")},
		run:         toolListFiles,
	},
	{
		name:        "read_file",
		description: "Read a text file (the first 20000 characters), relative to the folder the user started this app in.",
		properties:  map[string]interface{}{"path": strProp("Path of the file to read.")},
		required:    []string{"path"},
		run:         toolReadFile,
	},
}

// activeToolSpecs is every tool the model may use right now. The write tools
// are only there when the user turned them on with :writes on.
func activeToolSpecs() []toolSpec {
	if writeToolsOn() {
		return append(append([]toolSpec(nil), toolSpecs...), writeSpecs...)
	}
	return toolSpecs
}

// toolDefs describes every tool to the model.
func toolDefs() []ToolDef {
	specs := activeToolSpecs()
	defs := make([]ToolDef, 0, len(specs))
	for _, t := range specs {
		required := t.required
		if required == nil {
			required = []string{}
		}
		defs = append(defs, ToolDef{
			Type: "function",
			Function: ToolDefFunction{
				Name:        t.name,
				Description: t.description,
				Parameters: map[string]interface{}{
					"type":       "object",
					"properties": t.properties,
					"required":   required,
				},
			},
		})
	}
	return defs
}

// runTool runs one tool and returns its result as text. Errors come back as
// text too, so the model can read them and try something else.
func runTool(name string, args map[string]interface{}) string {
	// Models sometimes send "Calculate", " calculate" or "functions.calculate".
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimPrefix(name, "functions.")
	for _, t := range activeToolSpecs() {
		if t.name == name {
			out, err := t.run(args)
			if err != nil {
				return "error: " + err.Error()
			}
			return out
		}
	}
	return "error: unknown tool " + name
}

// argText turns one argument value into trimmed text. Only plain values are
// used: a model that sends an object or a list here made a mistake, and
// passing its text on would only confuse the tool.
func argText(v interface{}) (string, bool) {
	switch t := v.(type) {
	case nil:
		return "", false
	case string:
		return strings.TrimSpace(t), true
	case float64, bool, int, int64:
		return strings.TrimSpace(fmt.Sprint(t)), true
	}
	return "", false
}

// argString returns args[key] as text. When the key is missing, the only other
// text argument is used: models often send the value under a name they made up
// ("expr" instead of "expression", "file" instead of "path"), and without
// this the tool would fail on a call that was really fine.
func argString(args map[string]interface{}, key string) string {
	if s, ok := argText(args[key]); ok {
		return s
	}
	only, found := "", 0
	for k, v := range args {
		if k == key {
			continue
		}
		if s, ok := argText(v); ok && s != "" {
			only = s
			found++
		}
	}
	if found == 1 {
		return only
	}
	return ""
}

func toolCurrentTime(args map[string]interface{}) (string, error) {
	now := time.Now()
	if tz := argString(args, "timezone"); tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return "", fmt.Errorf("unknown time zone %q (use a name like Europe/Paris)", tz)
		}
		now = now.In(loc)
	}
	return now.Format("Monday, 2 January 2006, 15:04:05 MST (UTC-07:00)"), nil
}

func toolCalculate(args map[string]interface{}) (string, error) {
	expr := argString(args, "expression")
	if expr == "" {
		return "", fmt.Errorf("missing expression")
	}
	v, err := evalExpr(expr)
	if err != nil {
		return "", err
	}
	return strconv.FormatFloat(v, 'g', 12, 64), nil
}

// safePath resolves p relative to the folder the app was started in and
// refuses anything outside of it (also through symlinks) and hidden files.
func safePath(p string) (string, error) {
	root, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if p == "" {
		p = "."
	}
	full := p
	if !filepath.IsAbs(full) {
		full = filepath.Join(root, full)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	realFull, err := filepath.EvalSymlinks(filepath.Clean(full))
	if err != nil {
		return "", fmt.Errorf("cannot access %q", p)
	}
	rel, err := filepath.Rel(realRoot, realFull)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the folder the app was started in", p)
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part != "." && strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("hidden files and folders are not accessible")
		}
	}
	return realFull, nil
}

func toolListFiles(args map[string]interface{}) (string, error) {
	dir, err := safePath(argString(args, "path"))
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			name += "/"
		}
		names = append(names, name)
		if len(names) == 200 {
			names = append(names, "... (more files not shown)")
			break
		}
	}
	if len(names) == 0 {
		return "(empty folder)", nil
	}
	return strings.Join(names, "\n"), nil
}

func toolReadFile(args map[string]interface{}) (string, error) {
	path, err := safePath(argString(args, "path"))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("that is a folder, use list_files instead")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	capped := limitsOn() // decided once, used for the read and the cut
	data, err := io.ReadAll(limitedReader(f, maxAttachBytes, capped))
	if err != nil {
		return "", err
	}
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return "", fmt.Errorf("that looks like a binary file, not text")
	}
	return cutText(string(data), capped), nil
}

// --- A small, safe calculator (no eval, no dependencies) ---

const (
	maxExprLen   = 500 // most characters in one calculator expression
	maxExprDepth = 64  // most levels of nesting (parentheses, functions, signs, powers)
)

type exprParser struct {
	s      string
	pos    int
	depth  int
	capped bool // caps decided once, at the start of the expression
}

// enter marks one more level of nesting. It fails past maxExprDepth, so a
// deeply nested expression cannot overflow the stack.
func (p *exprParser) enter() error {
	if p.capped && p.depth >= maxExprDepth {
		return fmt.Errorf("expression is nested too deep (max %d levels)", maxExprDepth)
	}
	p.depth++
	return nil
}

func (p *exprParser) leave() { p.depth-- }

// evalExpr evaluates + - * / % ^, parentheses, unary minus, pi, e and a few functions.
func evalExpr(s string) (float64, error) {
	capped := limitsOn() // one decision for the whole expression
	if capped && len(s) > maxExprLen {
		return 0, fmt.Errorf("expression is too long (max %d characters)", maxExprLen)
	}
	p := &exprParser{s: s, capped: capped}
	v, err := p.expr()
	if err != nil {
		return 0, err
	}
	if p.peek() != 0 {
		return 0, fmt.Errorf("unexpected %q at position %d", p.s[p.pos], p.pos+1)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("the result is not a finite number")
	}
	return v, nil
}

// peek returns the next byte that is not a space (0 at the end).
func (p *exprParser) peek() byte {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t') {
		p.pos++
	}
	if p.pos < len(p.s) {
		return p.s[p.pos]
	}
	return 0
}

func (p *exprParser) expr() (float64, error) {
	left, err := p.term()
	if err != nil {
		return 0, err
	}
	for {
		op := p.peek()
		if op != '+' && op != '-' {
			return left, nil
		}
		p.pos++
		right, err := p.term()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *exprParser) term() (float64, error) {
	left, err := p.unary()
	if err != nil {
		return 0, err
	}
	for {
		op := p.peek()
		if op != '*' && op != '/' && op != '%' {
			return left, nil
		}
		p.pos++
		right, err := p.unary()
		if err != nil {
			return 0, err
		}
		switch op {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			left = math.Mod(left, right)
		}
	}
}

func (p *exprParser) unary() (float64, error) {
	switch p.peek() {
	case '-', '+':
		op := p.peek()
		p.pos++
		if err := p.enter(); err != nil {
			return 0, err
		}
		v, err := p.unary()
		p.leave()
		if op == '-' {
			return -v, err
		}
		return v, err
	}
	return p.power()
}

// power is right-associative (2^3^2 = 2^9) and binds tighter than unary minus (-2^2 = -4).
func (p *exprParser) power() (float64, error) {
	base, err := p.primary()
	if err != nil {
		return 0, err
	}
	if p.peek() == '^' {
		p.pos++
		if err := p.enter(); err != nil {
			return 0, err
		}
		exp, err := p.unary()
		p.leave()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

func (p *exprParser) primary() (float64, error) {
	c := p.peek()
	switch {
	case c == 0:
		return 0, fmt.Errorf("the expression ends too early")

	case c == '(':
		p.pos++
		if err := p.enter(); err != nil {
			return 0, err
		}
		v, err := p.expr()
		p.leave()
		if err != nil {
			return 0, err
		}
		if p.peek() != ')' {
			return 0, fmt.Errorf("missing closing parenthesis")
		}
		p.pos++
		return v, nil

	case isDigit(c) || c == '.':
		start := p.pos
		for p.pos < len(p.s) && (isDigit(p.s[p.pos]) || p.s[p.pos] == '.') {
			p.pos++
		}
		v, err := strconv.ParseFloat(p.s[start:p.pos], 64)
		if err != nil {
			return 0, fmt.Errorf("bad number %q", p.s[start:p.pos])
		}
		return v, nil

	case isLetter(c):
		start := p.pos
		for p.pos < len(p.s) && isLetter(p.s[p.pos]) {
			p.pos++
		}
		name := strings.ToLower(p.s[start:p.pos])
		switch name {
		case "pi":
			return math.Pi, nil
		case "e":
			return math.E, nil
		}
		if p.peek() != '(' {
			return 0, fmt.Errorf("unknown name %q", name)
		}
		p.pos++
		if err := p.enter(); err != nil {
			return 0, err
		}
		arg, err := p.expr()
		p.leave()
		if err != nil {
			return 0, err
		}
		if p.peek() != ')' {
			return 0, fmt.Errorf("missing closing parenthesis")
		}
		p.pos++
		switch name {
		case "sqrt":
			if arg < 0 {
				return 0, fmt.Errorf("sqrt of a negative number")
			}
			return math.Sqrt(arg), nil
		case "abs":
			return math.Abs(arg), nil
		case "round":
			return math.Round(arg), nil
		case "floor":
			return math.Floor(arg), nil
		case "ceil":
			return math.Ceil(arg), nil
		}
		return 0, fmt.Errorf("unknown function %q", name)
	}
	return 0, fmt.Errorf("unexpected %q at position %d", c, p.pos+1)
}
