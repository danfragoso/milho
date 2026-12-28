package compiler

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/danfragoso/milho/mir"
)

// TranspileProgram translates a list of MIR expressions into one standalone
// JavaScript program. The runtime prelude is emitted once, followed by the
// program statements.
func TranspileProgram(exprs []mir.Expression) (string, error) {
	c := &jsCompiler{risk: map[string]bool{}}
	body, err := c.program(exprs)
	if err != nil {
		return "", err
	}

	var out strings.Builder
	out.WriteString(runtimeJS)
	out.WriteString("\n")
	out.WriteString(c.builtinAliases())
	out.WriteString("\n// --- Milho program ---\n")
	out.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		out.WriteString("\n")
	}
	return out.String(), nil
}

// TranspileProgramBody emits only the generated program statements, without
// the runtime prelude. Useful for REPL previews and embedding.
func TranspileProgramBody(exprs []mir.Expression) (string, error) {
	c := &jsCompiler{risk: map[string]bool{}}
	return c.program(exprs)
}

// TranspileJS keeps the old single-expression entry point. It returns a
// complete runnable program for that expression.
func TranspileJS(expr mir.Expression) string {
	out, err := TranspileProgram([]mir.Expression{expr})
	if err != nil {
		return "throw new Error(" + jsString(err.Error()) + ");\n"
	}
	return out
}

type jsCompiler struct {
	risk map[string]bool
}

func cloneRisk(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (c *jsCompiler) fnResultRisk(forms []mir.Expression, env map[string]bool) bool {
	arities, err := parseArities(forms)
	if err != nil {
		return false
	}
	for _, a := range arities {
		local := cloneRisk(env)
		for _, p := range a.params {
			local[strings.TrimPrefix(p, "+")] = false
		}
		if c.fractionRisk(a.body, local) {
			return true
		}
	}
	return false
}

func (c *jsCompiler) fractionRisk(expr mir.Expression, env map[string]bool) bool {
	switch expr.Type() {
	case mir.NumberExpr:
		return expr.(*mir.NumberExpression).Denominator != 1
	case mir.SymbolExpr:
		return env[expr.(*mir.SymbolExpression).Identifier]
	case mir.ListExpr:
		es := expr.(*mir.ListExpression).Expressions
		if len(es) == 0 {
			return false
		}
		head, ok := formHead(expr)
		if !ok {
			return false
		}
		switch head {
		case "/":
			return true
		case "+", "-", "*", "quot", "rem":
			for _, e := range es[1:] {
				if c.fractionRisk(e, env) {
					return true
				}
			}
			return false
		case "let":
			if len(es) != 3 || es[1].Type() != mir.ListExpr {
				return false
			}
			local := cloneRisk(env)
			bindings := es[1].(*mir.ListExpression).Expressions
			for i := 0; i+1 < len(bindings); i += 2 {
				if bindings[i].Type() == mir.SymbolExpr {
					name := bindings[i].(*mir.SymbolExpression).Identifier
					local[name] = c.fractionRisk(bindings[i+1], local)
				}
			}
			return c.fractionRisk(es[2], local)
		case "do":
			local := cloneRisk(env)
			result := false
			for _, e := range es[1:] {
				if h, ok := formHead(e); ok && h == "def" {
					def := e.(*mir.ListExpression).Expressions
					if len(def) == 3 && def[1].Type() == mir.SymbolExpr {
						name := def[1].(*mir.SymbolExpression).Identifier
						local[name] = c.fractionRisk(def[2], local)
					}
					result = false
				} else {
					result = c.fractionRisk(e, local)
				}
			}
			return result
		case "if":
			if len(es) >= 2 && c.fractionRisk(es[1], env) {
				return true
			}
			if len(es) == 4 && c.fractionRisk(es[2], env) {
				return true
			}
			return false
		case "match":
			for _, cl := range es[2:] {
				if cl.Type() == mir.ListExpr {
					ce := cl.(*mir.ListExpression).Expressions
					if len(ce) == 2 && c.fractionRisk(ce[1], env) {
						return true
					}
				}
			}
			return false
		case "map", "filter", "reduce":
			if len(es) >= 3 {
				if isForm(es[2], "fn") {
					forms := es[2].(*mir.ListExpression).Expressions[1:]
					if c.fnResultRisk(forms, env) {
						return true
					}
				}
			}
			if head == "reduce" && len(es) == 4 && c.fractionRisk(es[3], env) {
				return true
			}
			return false
		}
		return env[head]
	}
	return false
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func jsIntLit(n int64) string {
	if n <= 9007199254740991 && n >= -9007199254740991 {
		return strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10) + "n"
}

var builtinMangle = map[string]string{
	"map-create":              "mapCreate",
	"map-get":                 "mapGet",
	"map-set":                 "mapSet",
	"map-delete":              "mapDelete",
	"map-keys":                "mapKeys",
	"map-from-json":           "mapFromJson",
	"index-of":                "indexOf",
	"url-encode":              "urlEncode",
	"url-decode":              "urlDecode",
	"random-string":           "randomString",
	"random-token":            "randomToken",
	"exec-code":               "execCode",
	"exec-stdout":             "execStdout",
	"exec-stderr":             "execStderr",
	"to-number":               "toNumber",
	"http-fetch":              "httpFetch",
	"geoip-lookup":            "geoipLookup",
	"hmac-sha256":             "hmacSha256",
	"secure-equal":            "secureEqual",
	"http-server-create":      "httpServerCreate",
	"http-server-route":       "httpServerRoute",
	"http-server-start":       "httpServerStart",
	"http-server-start-async": "httpServerStartAsync",
	"http-server-stop":        "httpServerStop",
	"http-request-method":     "httpRequestMethod",
	"http-request-path":       "httpRequestPath",
	"http-request-headers":    "httpRequestHeaders",
	"http-request-body":       "httpRequestBody",
	"http-request-query":      "httpRequestQuery",
	"http-response-status":    "httpResponseStatus",
	"http-response-header":    "httpResponseHeader",
	"http-response-body":      "httpResponseBody",
	"http-response-json":      "httpResponseJson",
	"tcp-connect":             "tcpConnect",
	"tcp-write":               "tcpWrite",
	"tcp-read":                "tcpRead",
	"tcp-read-line":           "tcpReadLine",
	"tcp-close":               "tcpClose",
	"Number?":                 "isNumber",
	"String?":                 "isString",
	"Bool?":                   "isBool",
	"Symbol?":                 "isSymbol",
}

var jsReserved = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true,
	"continue": true, "debugger": true, "default": true, "delete": true, "do": true,
	"else": true, "enum": true, "export": true, "extends": true, "false": true,
	"finally": true, "for": true, "function": true, "if": true, "import": true,
	"in": true, "instanceof": true, "let": true, "new": true, "null": true,
	"return": true, "super": true, "switch": true, "this": true, "throw": true,
	"true": true, "try": true, "typeof": true, "var": true, "void": true,
	"while": true, "with": true, "yield": true, "implements": true, "interface": true,
	"package": true, "private": true, "protected": true, "public": true, "static": true,
}

// mangleName maps a Milho identifier to a readable JavaScript identifier.
func mangleName(name string) string {
	if mapped, ok := builtinMangle[name]; ok {
		return mapped
	}
	if strings.HasPrefix(name, "+") && len(name) > 1 {
		name = name[1:]
	}
	var b strings.Builder
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '$':
			b.WriteRune(r)
		case r >= '0' && r <= '9' && i > 0:
			b.WriteRune(r)
		case r == '-':
			b.WriteByte('_')
		case r == '?':
			b.WriteString("_p")
		case r == '!':
			b.WriteString("_not")
		default:
			fmt.Fprintf(&b, "_x%x_", r)
		}
	}
	out := b.String()
	if out == "" || (out[0] >= '0' && out[0] <= '9') {
		out = "_" + out
	}
	if jsReserved[out] || out == "__m" {
		out = "_" + out
	}
	return out
}

func indentLines(code, prefix string) string {
	if code == "" {
		return ""
	}
	lines := strings.Split(code, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func isDirectArrowBlock(code string) bool {
	trimmed := strings.TrimSpace(code)
	if !strings.HasPrefix(trimmed, "(") {
		return false
	}
	depth := 0
	for i, r := range trimmed {
		if r == '(' {
			depth++
		} else if r == ')' {
			depth--
			if depth == 0 {
				rest := strings.TrimSpace(trimmed[i+1:])
				return strings.HasPrefix(rest, "=> {")
			}
		}
	}
	return false
}

func prefixMultiline(code, firstPrefix, contPrefix string) string {
	lines := strings.Split(code, "\n")
	if len(lines) == 1 {
		return firstPrefix + code
	}
	var b strings.Builder
	b.WriteString(firstPrefix + lines[0])
	for _, line := range lines[1:] {
		b.WriteString("\n" + contPrefix + line)
	}
	return b.String()
}

func returnLine(indent, code string) string {
	lines := strings.Split(code, "\n")
	if len(lines) == 1 {
		return indent + "return " + code + ";"
	}
	var b strings.Builder
	b.WriteString(indent + "return " + lines[0])
	for _, line := range lines[1:] {
		b.WriteString("\n" + indent + line)
	}
	b.WriteString(";")
	return b.String()
}

func (c *jsCompiler) builtinAliases() string {
	type alias struct {
		name string
		expr string
	}
	aliases := []alias{
		{"type", "__m.type"},
		{"+", "__m.add"},
		{"-", "__m.sub"},
		{"*", "__m.mul"},
		{"/", "__m.div"},
		{"<", "__m.lt"},
		{">", "__m.gt"},
		{"<=", "__m.lte"},
		{">=", "__m.gte"},
		{"=", "__m.eq"},
		{"!", "__m.not"},
		{"quot", "__m.quot"},
		{"rem", "__m.rem"},
		{"map", "__m.map"},
		{"filter", "__m.filter"},
		{"reduce", "__m.reduce"},
		{"list", "__m.list"},
		{"cons", "__m.cons"},
		{"car", "__m.car"},
		{"cdr", "__m.cdr"},
		{"push", "__m.push"},
		{"len", "__m.len"},
		{"range", "__m.range"},
		{"str", "__m.str"},
		{"split", "__m.split"},
		{"join", "__m.join"},
		{"substring", "__m.substring"},
		{"replace", "__m.replace"},
		{"index-of", "__m.indexOf"},
		{"contains", "__m.contains"},
		{"url-encode", "__m.urlEncode"},
		{"url-decode", "__m.urlDecode"},
		{"to-number", "__m.toNumber"},
		{"map-create", "__m.mapCreate"},
		{"map-get", "__m.mapGet"},
		{"map-set", "__m.mapSet"},
		{"map-delete", "__m.mapDelete"},
		{"map-keys", "__m.mapKeys"},
		{"map-from-json", "__m.mapFromJson"},
		{"print", "__m.print"},
		{"println", "__m.println"},
		{"pr", "__m.pr"},
		{"prn", "__m.prn"},
		{"read", "__m.read"},
		{"getenv", "__m.getenv"},
		{"timestamp", "__m.timestamp"},
		{"sleep", "__m.sleep"},
		{"exit", "__m.exit"},
		{"random-string", "__m.randomString"},
		{"random-token", "__m.randomToken"},
		{"exec", "__m.exec"},
		{"exec-code", "__m.execCode"},
		{"exec-stdout", "__m.execStdout"},
		{"exec-stderr", "__m.execStderr"},
		{"symbols", "__m.symbols"},
		{"eval", `__m.unsupported("eval")`},
		{"http-fetch", `__m.unsupported("http-fetch")`},
		{"geoip-lookup", `__m.unsupported("geoip-lookup")`},
		{"hmac-sha256", `__m.unsupported("hmac-sha256")`},
		{"secure-equal", `__m.unsupported("secure-equal")`},
		{"http-server-create", `__m.unsupported("http-server-create")`},
		{"http-server-route", `__m.unsupported("http-server-route")`},
		{"http-server-start", `__m.unsupported("http-server-start")`},
		{"http-server-start-async", `__m.unsupported("http-server-start-async")`},
		{"http-server-stop", `__m.unsupported("http-server-stop")`},
		{"http-request-method", `__m.unsupported("http-request-method")`},
		{"http-request-path", `__m.unsupported("http-request-path")`},
		{"http-request-headers", `__m.unsupported("http-request-headers")`},
		{"http-request-body", `__m.unsupported("http-request-body")`},
		{"http-request-query", `__m.unsupported("http-request-query")`},
		{"http-response-status", `__m.unsupported("http-response-status")`},
		{"http-response-header", `__m.unsupported("http-response-header")`},
		{"http-response-body", `__m.unsupported("http-response-body")`},
		{"http-response-json", `__m.unsupported("http-response-json")`},
		{"tcp-connect", `__m.unsupported("tcp-connect")`},
		{"tcp-write", `__m.unsupported("tcp-write")`},
		{"tcp-read", `__m.unsupported("tcp-read")`},
		{"tcp-read-line", `__m.unsupported("tcp-read-line")`},
		{"tcp-close", `__m.unsupported("tcp-close")`},
		{"Real", "true"},
		{"Feike", "false"},
		// Runtime helpers used by generated expressions.
		{"truthy", "__m.truthy"},
		{"same", "__m.same"},
		{"add", "__m.add"},
		{"sub", "__m.sub"},
		{"mul", "__m.mul"},
		{"div", "__m.div"},
		{"lt", "__m.lt"},
		{"gt", "__m.gt"},
		{"lte", "__m.lte"},
		{"gte", "__m.gte"},
		{"eq", "__m.eq"},
		{"not", "__m.not"},
		{"match", "__m.match"},
		{"frac", "__m.frac"},
		{"time", "__m.time"},
	}

	var b strings.Builder
	for _, a := range aliases {
		fmt.Fprintf(&b, "var %s = %s;\n", mangleName(a.name), a.expr)
	}
	// Compatibility type predicates from the interpreter prelude.
	predicates := []struct {
		name string
		typ  string
	}{
		{"Number?", "Number"},
		{"String?", "String"},
		{"Bool?", "Boolean"},
		{"Symbol?", "Symbol"},
	}
	for _, p := range predicates {
		fmt.Fprintf(&b, "var %s = function (v) { return __m.eq(__m.type(v), Symbol.for(%s)); };\n",
			mangleName(p.name), jsString(p.typ))
	}
	return b.String()
}

func formHead(expr mir.Expression) (string, bool) {
	if expr.Type() != mir.ListExpr {
		return "", false
	}
	es := expr.(*mir.ListExpression).Expressions
	if len(es) == 0 || es[0].Type() != mir.SymbolExpr {
		return "", false
	}
	return es[0].(*mir.SymbolExpression).Identifier, true
}

func isForm(expr mir.Expression, name string) bool {
	h, ok := formHead(expr)
	return ok && h == name
}

func flattenDo(exprs []mir.Expression) []mir.Expression {
	var out []mir.Expression
	for _, expr := range exprs {
		if isForm(expr, "do") {
			es := expr.(*mir.ListExpression).Expressions
			out = append(out, flattenDo(es[1:])...)
		} else {
			out = append(out, expr)
		}
	}
	return out
}

func (c *jsCompiler) program(exprs []mir.Expression) (string, error) {
	exprs = flattenDo(exprs)
	var b strings.Builder
	for _, expr := range exprs {
		if head, ok := formHead(expr); ok {
			switch head {
			case "def":
				stmt, err := c.defStatement(expr)
				if err != nil {
					return "", err
				}
				b.WriteString(stmt + "\n")
				continue
			case "defn":
				stmt, err := c.defnStatement(expr)
				if err != nil {
					return "", err
				}
				b.WriteString(stmt + "\n")
				continue
			case "import":
				b.WriteString("/* import ignored by JS backend */\n")
				continue
			}
		}
		code, err := c.expr(expr)
		if err != nil {
			return "", err
		}
		if strings.Contains(code, "\n") {
			code = prefixMultiline(code, "", "  ")
		}
		b.WriteString(code + ";\n")
	}
	return b.String(), nil
}

func (c *jsCompiler) defStatement(expr mir.Expression) (string, error) {
	es := expr.(*mir.ListExpression).Expressions
	if len(es) != 3 {
		return "", fmt.Errorf("def: expected a name and a value")
	}
	if es[1].Type() != mir.SymbolExpr {
		return "", fmt.Errorf("def: first argument must be a symbol")
	}
	name := es[1].(*mir.SymbolExpression).Identifier
	value, err := c.expr(es[2])
	if err != nil {
		return "", err
	}
	c.risk[name] = c.fractionRisk(es[2], c.risk)
	stmt := "var " + mangleName(name) + " = " + value + ";"
	if strings.Contains(value, "\n") && !isDirectArrowBlock(value) {
		stmt = prefixMultiline(stmt, "", "  ")
	}
	return stmt, nil
}

func (c *jsCompiler) defnStatement(expr mir.Expression) (string, error) {
	es := expr.(*mir.ListExpression).Expressions
	if len(es) < 3 {
		return "", fmt.Errorf("defn: expected a name and a body")
	}
	if es[1].Type() != mir.SymbolExpr {
		return "", fmt.Errorf("defn: first argument must be a symbol")
	}
	name := es[1].(*mir.SymbolExpression).Identifier
	fn, err := c.function(es[2:])
	if err != nil {
		return "", err
	}
	c.risk[name] = c.fnResultRisk(es[2:], c.risk)
	stmt := "var " + mangleName(name) + " = " + fn + ";"
	if strings.Contains(fn, "\n") && !isDirectArrowBlock(fn) {
		stmt = prefixMultiline(stmt, "", "  ")
	}
	return stmt, nil
}

func (c *jsCompiler) parseDef(expr mir.Expression) (string, string, error) {
	es := expr.(*mir.ListExpression).Expressions
	if len(es) != 3 {
		return "", "", fmt.Errorf("def: expected a name and a value")
	}
	if es[1].Type() != mir.SymbolExpr {
		return "", "", fmt.Errorf("def: first argument must be a symbol")
	}
	value, err := c.expr(es[2])
	if err != nil {
		return "", "", err
	}
	return es[1].(*mir.SymbolExpression).Identifier, value, nil
}

func (c *jsCompiler) parseDefn(expr mir.Expression) (string, string, error) {
	es := expr.(*mir.ListExpression).Expressions
	if len(es) < 3 {
		return "", "", fmt.Errorf("defn: expected a name and a body")
	}
	if es[1].Type() != mir.SymbolExpr {
		return "", "", fmt.Errorf("defn: first argument must be a symbol")
	}
	fn, err := c.function(es[2:])
	if err != nil {
		return "", "", err
	}
	return es[1].(*mir.SymbolExpression).Identifier, fn, nil
}

func (c *jsCompiler) block(raw []mir.Expression) ([]string, string, error) {
	exprs := flattenDo(raw)
	if len(exprs) == 0 {
		return nil, "null", nil
	}

	var stmts []string
	var result string
	for i, expr := range exprs {
		last := i == len(exprs)-1
		if head, ok := formHead(expr); ok {
			switch head {
			case "def":
				stmt, err := c.defStatement(expr)
				if err != nil {
					return nil, "", err
				}
				stmts = append(stmts, stmt)
				if last {
					name := expr.(*mir.ListExpression).Expressions[1].(*mir.SymbolExpression).Identifier
					result = "Symbol.for(" + jsString(name) + ")"
				}
				continue
			case "defn":
				stmt, err := c.defnStatement(expr)
				if err != nil {
					return nil, "", err
				}
				stmts = append(stmts, stmt)
				if last {
					name := expr.(*mir.ListExpression).Expressions[1].(*mir.SymbolExpression).Identifier
					result = mangleName(name)
				}
				continue
			case "import":
				if last {
					result = "null"
				}
				continue
			}
		}

		code, err := c.expr(expr)
		if err != nil {
			return nil, "", err
		}
		if last {
			result = code
		} else {
			stmts = append(stmts, code+";")
		}
	}
	if result == "" {
		result = "null"
	}
	return stmts, result, nil
}

func (c *jsCompiler) iife(exprs []mir.Expression) (string, error) {
	oldRisk := c.risk
	c.risk = cloneRisk(oldRisk)
	defer func() { c.risk = oldRisk }()
	stmts, result, err := c.block(exprs)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("(() => {\n")
	for _, stmt := range stmts {
		b.WriteString(indentLines(stmt, "  ") + "\n")
	}
	b.WriteString(returnLine("  ", result) + "\n")
	b.WriteString("})()")
	return b.String(), nil
}

func (c *jsCompiler) expr(expr mir.Expression) (string, error) {
	switch expr.Type() {
	case mir.ListExpr:
		return c.list(expr.(*mir.ListExpression).Expressions)
	case mir.StringExpr:
		return jsString(expr.(*mir.StringExpression).Val), nil
	case mir.NumberExpr:
		n := expr.(*mir.NumberExpression)
		if n.Denominator == 1 {
			return jsIntLit(n.Numerator), nil
		}
		return "frac(" + strconv.FormatInt(n.Numerator, 10) + ", " + strconv.FormatInt(n.Denominator, 10) + ")", nil
	case mir.BooleanExpr:
		if expr.(*mir.BooleanExpression).Val {
			return "true", nil
		}
		return "false", nil
	case mir.NilExpr:
		return "null", nil
	case mir.ByteExpr:
		return strconv.FormatUint(uint64(expr.(*mir.ByteExpression).Val), 10), nil
	case mir.SymbolExpr:
		name := expr.(*mir.SymbolExpression).Identifier
		switch name {
		case "Nil":
			return "null", nil
		case "True", "Real":
			return "true", nil
		case "False", "Feike":
			return "false", nil
		}
		return mangleName(name), nil
	default:
		return "", fmt.Errorf("js backend: unsupported expression type %s", expr.Type())
	}
}

func (c *jsCompiler) list(es []mir.Expression) (string, error) {
	if len(es) == 0 {
		return "null", nil
	}

	if es[0].Type() == mir.SymbolExpr {
		name := es[0].(*mir.SymbolExpression).Identifier
		switch name {
		case "def", "defn":
			return c.iife([]mir.Expression{&mir.ListExpression{Expressions: es}})
		case "if":
			return c.ifExpr(es[1:])
		case "do":
			return c.iife(es[1:])
		case "let":
			return c.letExpr(es[1:])
		case "fn":
			return c.function(es[1:])
		case "quote":
			if len(es) != 2 {
				return "", fmt.Errorf("quote: expected 1 parameter")
			}
			return c.quoted(es[1])
		case "match":
			return c.matchExpr(es[1:])
		case "map-create":
			return c.mapCreateExpr(es[1:])
		case "list":
			args, err := c.args(es[1:])
			if err != nil {
				return "", err
			}
			return "[" + args + "]", nil
		case "map-get":
			return c.mapGetExpr(es[1:])
		case "time":
			if len(es) == 1 {
				// Some older examples use (time) as a clock value.
				return "__m.timestamp()", nil
			}
			if len(es) != 2 {
				return "", fmt.Errorf("time: expected 0 or 1 parameters")
			}
			body, err := c.expr(es[1])
			if err != nil {
				return "", err
			}
			return "time(() => " + body + ")", nil
		case "import":
			return "null", nil
		}

		if handled, code, err := c.nativeCollectionExpr(name, es[1:]); handled {
			return code, err
		}

		if name == "!" && len(es) == 2 {
			arg, err := c.expr(es[1])
			if err != nil {
				return "", err
			}
			if isBooleanForm(es[1]) {
				if isValidJSIdent(arg) || strings.HasPrefix(arg, "(") {
					return "!" + arg, nil
				}
				return "!(" + arg + ")", nil
			}
			return "not(" + arg + ")", nil
		}

		// Arithmetic and quot/rem use native JS operators when no operand is
		// fraction-risky, and fall back to the exact runtime otherwise.
		if name == "+" || name == "-" || name == "*" || name == "quot" || name == "rem" {
			return c.arithmeticExpr(name, es[1:])
		}

		if name == "=" && len(es) == 3 {
			leftExpr, rightExpr := es[1], es[2]
			if !c.fractionRisk(leftExpr, c.risk) && !c.fractionRisk(rightExpr, c.risk) &&
				(isScalarLiteral(leftExpr) || isScalarLiteral(rightExpr)) {
				left, err := c.expr(leftExpr)
				if err != nil {
					return "", err
				}
				right, err := c.expr(rightExpr)
				if err != nil {
					return "", err
				}
				return parenIfNeeded(left) + " === " + parenIfNeeded(right), nil
			}
		}

		// Two-argument comparisons map to native JS operators.
		if cmpOp, ok := map[string]string{"<": "<", ">": ">", "<=": "<=", ">=": ">="}[name]; ok && len(es) == 3 {
			left, err := c.expr(es[1])
			if err != nil {
				return "", err
			}
			right, err := c.expr(es[2])
			if err != nil {
				return "", err
			}
			return parenIfNeeded(left) + " " + cmpOp + " " + parenIfNeeded(right), nil
		}

		// Remaining operators map to runtime helpers.
		ops := map[string]string{
			"+": "add", "-": "sub", "*": "mul", "/": "div",
			"<": "lt", ">": "gt", "<=": "lte", ">=": "gte",
			"=": "eq", "!": "not", "quot": "quot", "rem": "rem",
		}
		if rt, ok := ops[name]; ok {
			args, err := c.args(es[1:])
			if err != nil {
				return "", err
			}
			return rt + "(" + args + ")", nil
		}

		// Everything else is a normal call through the symbol binding, so
		// user-defined names can shadow builtins (like examples/hello.milho).
		paramExprs := es[1:]
		if (name == "map-set" || name == "map-delete") && len(paramExprs) >= 2 {
			// Map keys normalize symbols and strings to the same key; emit
			// quoted symbols as plain readable strings in key position.
			if key, ok := quotedSymbolName(paramExprs[1]); ok {
				paramExprs = append([]mir.Expression{}, paramExprs...)
				strExpr, _ := mir.CreateStringExpression(key)
				paramExprs[1] = strExpr
			}
		}
		args, err := c.args(paramExprs)
		if err != nil {
			return "", err
		}
		return mangleName(name) + "(" + args + ")", nil
	}

	head, err := c.expr(es[0])
	if err != nil {
		return "", err
	}
	args, err := c.args(es[1:])
	if err != nil {
		return "", err
	}
	return "(" + head + ")(" + args + ")", nil
}

func isScalarLiteral(expr mir.Expression) bool {
	switch expr.Type() {
	case mir.StringExpr, mir.BooleanExpr, mir.NilExpr:
		return true
	case mir.NumberExpr:
		return expr.(*mir.NumberExpression).Denominator == 1
	case mir.ListExpr:
		_, ok := quotedSymbolName(expr)
		return ok
	}
	return false
}

func (c *jsCompiler) arithmeticExpr(name string, args []mir.Expression) (string, error) {
	risky := false
	for _, a := range args {
		if c.fractionRisk(a, c.risk) {
			risky = true
			break
		}
	}
	if risky || name == "/" {
		rt := map[string]string{"+": "add", "-": "sub", "*": "mul", "quot": "quot", "rem": "rem"}[name]
		argCode, err := c.args(args)
		if err != nil {
			return "", err
		}
		return rt + "(" + argCode + ")", nil
	}
	if len(args) == 0 {
		if name == "*" {
			return "1", nil
		}
		return "0", nil
	}
	if name == "quot" || name == "rem" {
		if len(args) != 2 {
			argCode, err := c.args(args)
			if err != nil {
				return "", err
			}
			return name + "(" + argCode + ")", nil
		}
		left, err := c.expr(args[0])
		if err != nil {
			return "", err
		}
		right, err := c.expr(args[1])
		if err != nil {
			return "", err
		}
		if name == "quot" {
			return "Math.trunc(" + parenIfNeeded(left) + " / " + parenIfNeeded(right) + ")", nil
		}
		return "(" + parenIfNeeded(left) + " % " + parenIfNeeded(right) + ")", nil
	}
	parts := make([]string, 0, len(args))
	for _, a := range args {
		code, err := c.expr(a)
		if err != nil {
			return "", err
		}
		parts = append(parts, parenIfNeeded(code))
	}
	if len(parts) == 1 {
		if name == "-" {
			return "-" + parts[0], nil
		}
		return parts[0], nil
	}
	op := name
	return strings.Join(parts, " "+op+" "), nil
}

func (c *jsCompiler) inlineFixedLambda(expr mir.Expression, want int) bool {
	if !isForm(expr, "fn") {
		return false
	}
	arities, err := parseArities(expr.(*mir.ListExpression).Expressions[1:])
	if err != nil || len(arities) != 1 || arities[0].variadic || len(arities[0].params) != want {
		return false
	}
	return true
}

func (c *jsCompiler) nativeCollectionExpr(name string, params []mir.Expression) (bool, string, error) {
	switch name {
	case "map", "filter", "reduce":
		if len(params) < 2 {
			return false, "", nil
		}
		base, err := c.expr(params[0])
		if err != nil {
			return true, "", err
		}
		base = parenIfNeeded(base)
		fnExpr := params[1]
		fnCode, err := c.expr(fnExpr)
		if err != nil {
			return true, "", err
		}
		switch name {
		case "map":
			if c.inlineFixedLambda(fnExpr, 1) {
				return true, base + ".map(" + fnCode + ")", nil
			}
			return true, base + ".map((__x) => " + callCode(fnCode, "__x") + ")", nil
		case "filter":
			if c.inlineFixedLambda(fnExpr, 1) {
				if isForm(fnExpr, "fn") {
					arities, _ := parseArities(fnExpr.(*mir.ListExpression).Expressions[1:])
					if len(arities) == 1 && isBooleanForm(arities[0].body) {
						return true, base + ".filter(" + fnCode + ")", nil
					}
				}
			}
			return true, base + ".filter((__x) => truthy(" + callCode(fnCode, "__x") + "))", nil
		case "reduce":
			if len(params) != 3 {
				return false, "", nil
			}
			initCode, err := c.expr(params[2])
			if err != nil {
				return true, "", err
			}
			if c.inlineFixedLambda(fnExpr, 2) {
				return true, base + ".reduce(" + fnCode + ", " + initCode + ")", nil
			}
			return true, base + ".reduce((__acc, __x) => " + callCode(fnCode, "__acc, __x") + ", " + initCode + ")", nil
		}
	case "split":
		if len(params) == 2 {
			base, err := c.expr(params[0])
			if err != nil {
				return true, "", err
			}
			sep, err := c.expr(params[1])
			if err != nil {
				return true, "", err
			}
			return true, parenIfNeeded(base) + ".split(" + sep + ")", nil
		}
	case "join":
		if len(params) == 2 {
			base, err := c.expr(params[0])
			if err != nil {
				return true, "", err
			}
			sep, err := c.expr(params[1])
			if err != nil {
				return true, "", err
			}
			return true, parenIfNeeded(base) + ".join(" + sep + ")", nil
		}
	case "contains":
		if len(params) == 2 {
			base, err := c.expr(params[0])
			if err != nil {
				return true, "", err
			}
			sub, err := c.expr(params[1])
			if err != nil {
				return true, "", err
			}
			return true, parenIfNeeded(base) + ".includes(" + sub + ")", nil
		}
	}
	return false, "", nil
}

func quotedSymbolName(expr mir.Expression) (string, bool) {
	if expr.Type() != mir.ListExpr {
		return "", false
	}
	es := expr.(*mir.ListExpression).Expressions
	if len(es) != 2 || es[0].Type() != mir.SymbolExpr {
		return "", false
	}
	if es[0].(*mir.SymbolExpression).Identifier != "quote" || es[1].Type() != mir.SymbolExpr {
		return "", false
	}
	return es[1].(*mir.SymbolExpression).Identifier, true
}

func (c *jsCompiler) args(es []mir.Expression) (string, error) {
	parts := make([]string, 0, len(es))
	for _, e := range es {
		code, err := c.expr(e)
		if err != nil {
			return "", err
		}
		parts = append(parts, code)
	}
	return strings.Join(parts, ", "), nil
}

func (c *jsCompiler) ifExpr(params []mir.Expression) (string, error) {
	if len(params) < 2 || len(params) > 3 {
		return "", fmt.Errorf("if: expected 2 or 3 parameters, got %d", len(params))
	}
	cond, err := c.expr(params[0])
	if err != nil {
		return "", err
	}
	if !isBooleanForm(params[0]) {
		cond = "truthy(" + cond + ")"
	}
	thenExpr, err := c.expr(params[1])
	if err != nil {
		return "", err
	}
	elseExpr := "null"
	if len(params) == 3 {
		elseExpr, err = c.expr(params[2])
		if err != nil {
			return "", err
		}
	}
	return "(" + cond + " ? " + thenExpr + " : " + elseExpr + ")", nil
}

func (c *jsCompiler) letExpr(params []mir.Expression) (string, error) {
	if len(params) != 2 {
		return "", fmt.Errorf("let: expected a binding list and a body, got %d parameters", len(params))
	}
	if params[0].Type() != mir.ListExpr {
		return "", fmt.Errorf("let: first argument must be a list of key-value pairs")
	}
	bindings := params[0].(*mir.ListExpression).Expressions
	if len(bindings)%2 != 0 {
		return "", fmt.Errorf("let: binding list must have an even number of items")
	}

	oldRisk := c.risk
	c.risk = cloneRisk(oldRisk)
	defer func() { c.risk = oldRisk }()

	var b strings.Builder
	b.WriteString("(() => {\n")
	var seen = map[string]bool{}
	for i := 0; i < len(bindings); i += 2 {
		if bindings[i].Type() != mir.SymbolExpr {
			return "", fmt.Errorf("let: binding key must be a symbol")
		}
		name := bindings[i].(*mir.SymbolExpression).Identifier
		if seen[name] {
			return "", fmt.Errorf("let: can't redeclare variable %q", name)
		}
		seen[name] = true
		val, err := c.expr(bindings[i+1])
		if err != nil {
			return "", err
		}
		c.risk[name] = c.fractionRisk(bindings[i+1], c.risk)
		fmt.Fprintf(&b, "%s;\n", prefixMultiline(val, "  let "+mangleName(name)+" = ", "  "))
	}

	stmts, result, err := c.block([]mir.Expression{params[1]})
	if err != nil {
		return "", err
	}
	for _, stmt := range stmts {
		b.WriteString(indentLines(stmt, "  ") + "\n")
	}
	b.WriteString(returnLine("  ", result) + "\n")
	b.WriteString("})()")
	return b.String(), nil
}

func (c *jsCompiler) matchExpr(params []mir.Expression) (string, error) {
	if len(params) < 1 {
		return "", fmt.Errorf("match: expected a value")
	}
	value, err := c.expr(params[0])
	if err != nil {
		return "", err
	}

	// Try to lower simple scalar matches to a native JS conditional chain.
	scalar := true
	type clause struct {
		pattern  mir.Expression
		result   string
		literal  string
		wildcard bool
	}
	clauses := make([]clause, 0, len(params)-1)
	for _, cl := range params[1:] {
		if cl.Type() != mir.ListExpr {
			return "", fmt.Errorf("match: each option must be a (pattern result) list")
		}
		es := cl.(*mir.ListExpression).Expressions
		if len(es) != 2 {
			return "", fmt.Errorf("match: each option must have a pattern and a result")
		}
		pat := es[0]
		result, err := c.expr(es[1])
		if err != nil {
			return "", err
		}
		if pat.Type() == mir.SymbolExpr && pat.(*mir.SymbolExpression).Identifier == "_" {
			clauses = append(clauses, clause{result: result, wildcard: true})
			continue
		}
		lit, ok := literalScalarPattern(pat)
		if !ok {
			scalar = false
			break
		}
		clauses = append(clauses, clause{pattern: pat, result: result, literal: lit})
	}

	if scalar {
		// Build a native strict-equality conditional chain. Evaluate a complex
		// match value once by binding it in an arrow wrapper.
		valCode := value
		wrap := false
		if !simpleValueExpr(params[0]) {
			valCode = "__matchValue"
			wrap = true
		}
		var b strings.Builder
		b.WriteString("(")
		closed := false
		for _, cl := range clauses {
			if cl.wildcard {
				b.WriteString(cl.result)
				b.WriteString(")")
				closed = true
				break
			}
			b.WriteString(valCode)
			b.WriteString(" === ")
			b.WriteString(cl.literal)
			b.WriteString(" ? ")
			b.WriteString(cl.result)
			b.WriteString(" : ")
		}
		if !closed {
			b.WriteString("null)")
		}
		chain := b.String()
		if wrap {
			return "((__matchValue) => " + chain + ")(" + value + ")", nil
		}
		return chain, nil
	}

	// Fallback for structural/list patterns: runtime matcher with lazy branches.
	compileClauses := make([]string, 0, len(params)-1)
	for _, cl := range params[1:] {
		es := cl.(*mir.ListExpression).Expressions
		pat, err := c.quoted(es[0])
		if err != nil {
			return "", err
		}
		res, err := c.expr(es[1])
		if err != nil {
			return "", err
		}
		compileClauses = append(compileClauses, "["+pat+", () => "+arrowBody(res)+"]")
	}
	return "match(" + value + ", [" + strings.Join(compileClauses, ", ") + "])", nil
}

func (c *jsCompiler) mapCreateExpr(params []mir.Expression) (string, error) {
	entries := make([]string, 0, len(params))
	for _, param := range params {
		if param.Type() != mir.ListExpr {
			return "", fmt.Errorf("map-create: each entry must be a (key value) list")
		}
		es := param.(*mir.ListExpression).Expressions
		if len(es) != 2 {
			return "", fmt.Errorf("map-create: each entry must have a key and a value")
		}
		if es[0].Type() != mir.SymbolExpr {
			return "", fmt.Errorf("map-create: key must be a symbol")
		}
		key := es[0].(*mir.SymbolExpression).Identifier
		val, err := c.expr(es[1])
		if err != nil {
			return "", err
		}
		if isValidJSIdent(key) && val == key && key != "__proto__" {
			entries = append(entries, key)
		} else {
			entries = append(entries, propertyKey(key)+": "+val)
		}
	}
	return "{" + strings.Join(entries, ", ") + "}", nil
}

func (c *jsCompiler) mapGetExpr(params []mir.Expression) (string, error) {
	if len(params) != 2 {
		return "", fmt.Errorf("map-get: expected a map and a key")
	}
	obj, err := c.expr(params[0])
	if err != nil {
		return "", err
	}
	key := ""
	if name, ok := quotedSymbolName(params[1]); ok {
		key = name
	} else if params[1].Type() == mir.StringExpr {
		key = params[1].(*mir.StringExpression).Val
	} else {
		keyCode, err := c.expr(params[1])
		if err != nil {
			return "", err
		}
		return "mapGet(" + obj + ", " + keyCode + ")", nil
	}
	return memberAccess(obj, key), nil
}

func (c *jsCompiler) quoted(expr mir.Expression) (string, error) {
	switch expr.Type() {
	case mir.ListExpr:
		es := expr.(*mir.ListExpression).Expressions
		parts := make([]string, 0, len(es))
		for _, e := range es {
			code, err := c.quoted(e)
			if err != nil {
				return "", err
			}
			parts = append(parts, code)
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case mir.SymbolExpr:
		return "Symbol.for(" + jsString(expr.(*mir.SymbolExpression).Identifier) + ")", nil
	case mir.StringExpr:
		return jsString(expr.(*mir.StringExpression).Val), nil
	case mir.NumberExpr:
		n := expr.(*mir.NumberExpression)
		if n.Denominator == 1 {
			return jsIntLit(n.Numerator), nil
		}
		return "frac(" + strconv.FormatInt(n.Numerator, 10) + ", " + strconv.FormatInt(n.Denominator, 10) + ")", nil
	case mir.BooleanExpr:
		if expr.(*mir.BooleanExpression).Val {
			return "true", nil
		}
		return "false", nil
	case mir.NilExpr:
		return "null", nil
	default:
		return "", fmt.Errorf("quote: unsupported expression type %s", expr.Type())
	}
}

// ---- Functions --------------------------------------------------------------

type fnArity struct {
	params   []string
	variadic bool
	body     mir.Expression
}

func parseArity(paramList, body mir.Expression) (fnArity, error) {
	if paramList.Type() != mir.ListExpr {
		return fnArity{}, fmt.Errorf("function: parameters must be a list")
	}
	items := paramList.(*mir.ListExpression).Expressions
	a := fnArity{body: body}
	seen := map[string]bool{}
	for i, item := range items {
		if item.Type() != mir.SymbolExpr {
			return fnArity{}, fmt.Errorf("function: every parameter must be a symbol")
		}
		param := item.(*mir.SymbolExpression).Identifier
		if strings.HasPrefix(param, "+") && len(param) > 1 {
			if i+1 != len(items) {
				return fnArity{}, fmt.Errorf("function: only the last parameter can be variadic")
			}
			a.variadic = true
		}
		key := strings.TrimPrefix(param, "+")
		if seen[key] {
			return fnArity{}, fmt.Errorf("function: parameter %s is repeated", param)
		}
		seen[key] = true
		a.params = append(a.params, param)
	}
	return a, nil
}

func parseArities(forms []mir.Expression) ([]fnArity, error) {
	if len(forms) == 0 {
		return nil, fmt.Errorf("function: expected a body")
	}

	isClause := func(form mir.Expression) bool {
		if form.Type() != mir.ListExpr {
			return false
		}
		es := form.(*mir.ListExpression).Expressions
		return len(es) == 2 && es[0].Type() == mir.ListExpr
	}

	multi := true
	for _, form := range forms {
		if !isClause(form) {
			multi = false
			break
		}
	}
	if len(forms) == 2 && forms[0].Type() == mir.ListExpr {
		allSymbols := true
		for _, p := range forms[0].(*mir.ListExpression).Expressions {
			if p.Type() != mir.SymbolExpr {
				allSymbols = false
				break
			}
		}
		if allSymbols {
			multi = false
		}
	}

	var arities []fnArity
	seen := map[int]bool{}
	add := func(a fnArity) error {
		key := len(a.params)
		if a.variadic {
			key = -1
		}
		if seen[key] {
			if key == -1 {
				return fmt.Errorf("function: only one variadic body is allowed")
			}
			return fmt.Errorf("function: two bodies take %d parameters", key)
		}
		seen[key] = true
		arities = append(arities, a)
		return nil
	}

	if multi {
		for _, form := range forms {
			es := form.(*mir.ListExpression).Expressions
			a, err := parseArity(es[0], es[1])
			if err != nil {
				return nil, err
			}
			if err := add(a); err != nil {
				return nil, err
			}
		}
		return arities, nil
	}

	if len(forms) != 2 {
		return nil, fmt.Errorf("function: expected a parameter list and one body")
	}
	a, err := parseArity(forms[0], forms[1])
	if err != nil {
		return nil, err
	}
	if err := add(a); err != nil {
		return nil, err
	}
	return arities, nil
}

func (c *jsCompiler) function(forms []mir.Expression) (string, error) {
	arities, err := parseArities(forms)
	if err != nil {
		return "", err
	}

	oldRisk := c.risk
	c.risk = cloneRisk(oldRisk)
	defer func() { c.risk = oldRisk }()
	for _, a := range arities {
		for _, p := range a.params {
			c.risk[strings.TrimPrefix(p, "+")] = false
		}
	}

	var fixed, variadic []fnArity
	for _, a := range arities {
		if a.variadic {
			variadic = append(variadic, a)
		} else {
			fixed = append(fixed, a)
		}
	}

	// Single-arity functions compile to ordinary concise arrow functions.
	if len(arities) == 1 {
		a := arities[0]
		params := make([]string, 0, len(a.params))
		for i, p := range a.params {
			name := mangleName(p)
			if a.variadic && i == len(a.params)-1 {
				name = "..." + name
			}
			params = append(params, name)
		}
		sig := "(" + strings.Join(params, ", ") + ")"
		stmts, result, err := c.block([]mir.Expression{a.body})
		if err != nil {
			return "", err
		}
		if len(stmts) == 0 {
			return sig + " => " + arrowBody(result), nil
		}
		var b strings.Builder
		b.WriteString(sig + " => {\n")
		for _, stmt := range stmts {
			b.WriteString(indentLines(stmt, "  ") + "\n")
		}
		b.WriteString(returnLine("  ", result) + "\n")
		b.WriteString("}")
		return b.String(), nil
	}

	// Multi-arity functions dispatch on arguments.length.
	var b strings.Builder
	b.WriteString("(...args) => {\n")
	if len(fixed) > 0 {
		b.WriteString("  switch (args.length) {\n")
		for _, a := range fixed {
			fmt.Fprintf(&b, "    case %d: {\n", len(a.params))
			if len(a.params) > 0 {
				names := make([]string, len(a.params))
				for i, p := range a.params {
					names[i] = mangleName(p)
				}
				fmt.Fprintf(&b, "      const [%s] = args;\n", strings.Join(names, ", "))
			}
			stmts, result, err := c.block([]mir.Expression{a.body})
			if err != nil {
				return "", err
			}
			for _, stmt := range stmts {
				b.WriteString(indentLines(stmt, "      ") + "\n")
			}
			b.WriteString(returnLine("      ", result) + "\n")
			b.WriteString("    }\n")
		}
		b.WriteString("  }\n")
	}

	for _, a := range variadic {
		fixedCount := len(a.params) - 1
		if fixedCount == 0 {
			b.WriteString("  {\n")
		} else {
			fmt.Fprintf(&b, "  if (args.length >= %d) {\n", fixedCount)
		}
		if fixedCount > 0 {
			names := make([]string, fixedCount)
			for i := 0; i < fixedCount; i++ {
				names[i] = mangleName(a.params[i])
			}
			fmt.Fprintf(&b, "    const [%s] = args;\n", strings.Join(names, ", "))
		}
		restName := mangleName(a.params[fixedCount])
		if fixedCount == 0 {
			fmt.Fprintf(&b, "    const %s = args;\n", restName)
		} else {
			fmt.Fprintf(&b, "    const %s = args.slice(%d);\n", restName, fixedCount)
		}
		stmts, result, err := c.block([]mir.Expression{a.body})
		if err != nil {
			return "", err
		}
		for _, stmt := range stmts {
			b.WriteString(indentLines(stmt, "    ") + "\n")
		}
		b.WriteString(returnLine("    ", result) + "\n")
		b.WriteString("  }\n")
	}

	b.WriteString("  throw new Error(\"Wrong number of arguments: \" + args.length);\n")
	b.WriteString("}")
	return b.String(), nil
}

func isValidJSIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r == '$') {
				return false
			}
			continue
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '$') {
			return false
		}
	}
	return true
}

func isBooleanForm(expr mir.Expression) bool {
	switch expr.Type() {
	case mir.BooleanExpr:
		return true
	case mir.ListExpr:
		head, ok := formHead(expr)
		if !ok {
			return false
		}
		switch head {
		case "=", "!", "<", ">", "<=", ">=", "contains", "Number?", "String?", "Bool?", "Symbol?":
			return true
		}
	}
	return false
}

func memberAccess(obj, key string) string {
	base := obj
	if !isValidJSIdent(base) {
		base = "(" + base + ")"
	}
	if isValidJSIdent(key) {
		return base + "." + key
	}
	return base + "[" + jsString(key) + "]"
}

func propertyKey(key string) string {
	if isValidJSIdent(key) {
		return key
	}
	return jsString(key)
}

func callCode(fn, args string) string {
	if isValidJSIdent(fn) || strings.HasPrefix(fn, "(") {
		return fn + "(" + args + ")"
	}
	return "(" + fn + ")(" + args + ")"
}

func parenIfNeeded(code string) string {
	if strings.Contains(code, "?") || strings.Contains(code, "\n") {
		return "(" + code + ")"
	}
	return code
}

func arrowBody(code string) string {
	trimmed := strings.TrimSpace(code)
	if strings.HasPrefix(trimmed, "{") {
		return "(" + code + ")"
	}
	return code
}

func literalScalarPattern(expr mir.Expression) (string, bool) {
	switch expr.Type() {
	case mir.StringExpr:
		return jsString(expr.(*mir.StringExpression).Val), true
	case mir.NumberExpr:
		n := expr.(*mir.NumberExpression)
		if n.Denominator != 1 {
			return "", false
		}
		return jsIntLit(n.Numerator), true
	case mir.BooleanExpr:
		if expr.(*mir.BooleanExpression).Val {
			return "true", true
		}
		return "false", true
	case mir.SymbolExpr:
		return "Symbol.for(" + jsString(expr.(*mir.SymbolExpression).Identifier) + ")", true
	}
	return "", false
}

func simpleValueExpr(expr mir.Expression) bool {
	switch expr.Type() {
	case mir.SymbolExpr, mir.StringExpr, mir.NumberExpr, mir.BooleanExpr:
		return true
	}
	return false
}

const runtimeJS = `// --- Milho JS runtime ---
var __m = (function () {
  "use strict";

  function isFrac(v) { return v !== null && typeof v === "object" && v.__milho_frac === true; }
  function isNumber(v) { return typeof v === "number" || typeof v === "bigint" || isFrac(v); }
  function absBig(n) { return n < 0n ? -n : n; }
  function gcdBig(a, b) {
    a = absBig(a); b = absBig(b);
    while (b !== 0n) { var t = a % b; a = b; b = t; }
    return a;
  }
  function safeBig(n) {
    var max = 9007199254740991n;
    if (n >= -max && n <= max) return Number(n);
    return n;
  }
  function normFrac(n, d) {
    if (d === 0n) throw new Error("Divide by zero error");
    if (d < 0n) { n = -n; d = -d; }
    if (n === 0n) return 0;
    var g = gcdBig(n, d);
    if (g !== 0n) { n = n / g; d = d / g; }
    if (d === 1n) return safeBig(n);
    return { __milho_frac: true, n: n, d: d, valueOf: function () { return Number(n) / Number(d); }, toString: function () { return n.toString() + "/" + d.toString(); } };
  }
  function frac(n, d) { return normFrac(BigInt(n), BigInt(d)); }

  function parseNumberString(s) {
    s = String(s).trim();
    var m = /^([+-]?)(\d+)(?:\.(\d+))?(?:[eE]([+-]?\d+))?$/.exec(s);
    if (!m) throw new Error("invalid number: " + s);
    var sign = m[1] === "-" ? -1n : 1n;
    var intPart = m[2] || "0";
    var fracPart = m[3] || "";
    var digits = BigInt(intPart + fracPart);
    var exp = parseInt(m[4] || "0", 10) - fracPart.length;
    var num = digits * sign;
    if (exp >= 0) return normFrac(num * (10n ** BigInt(exp)), 1n);
    return normFrac(num, 10n ** BigInt(-exp));
  }

  function toRat(v) {
    if (isFrac(v)) return [v.n, v.d];
    if (typeof v === "bigint") return [v, 1n];
    if (typeof v === "number") {
      if (!isFinite(v)) throw new Error("expected a finite number");
      if (Number.isInteger(v)) return [BigInt(v), 1n];
      var r = parseNumberString(String(v));
      return isFrac(r) ? [r.n, r.d] : [BigInt(r), 1n];
    }
    throw new Error("expected a number, got " + typeName(v));
  }

  function ratString(v) {
    if (isFrac(v)) return v.n.toString() + "/" + v.d.toString();
    return String(v);
  }

  function isMap(v) {
    return v !== null && v !== undefined && typeof v === "object" && !Array.isArray(v) && !isFrac(v);
  }
  function typeName(v) {
    if (v === null || v === undefined) return "Nil";
    if (Array.isArray(v)) return "List";
    if (isMap(v)) return "Map";
    if (isFrac(v) || typeof v === "number" || typeof v === "bigint") return "Number";
    if (typeof v === "boolean") return "Boolean";
    if (typeof v === "string") return "String";
    if (typeof v === "symbol") return "Symbol";
    if (typeof v === "function") return "FunctionExpr";
    return "Unknown";
  }
  function type(v) { return Symbol.for(typeName(v)); }

  function isEmpty(v) { return v === null || v === undefined || (Array.isArray(v) && v.length === 0); }
  function truthy(v) {
    if (v === false || v === null || v === undefined) return false;
    if (Array.isArray(v) && v.length === 0) return false;
    return true;
  }
  function not(v) { return !truthy(v); }

  function symbolName(s) {
    var k = Symbol.keyFor(s);
    return k !== undefined ? k : (s.description !== undefined ? s.description : String(s));
  }
  function mapKey(k) {
    if (typeof k === "symbol") return symbolName(k);
    if (typeof k === "string") return k;
    throw new Error("map key must be a symbol or a string");
  }

  function valueString(v) {
    if (v === null || v === undefined) return "Nil";
    if (typeof v === "string") return JSON.stringify(v);
    if (typeof v === "boolean") return v ? "True" : "False";
    if (isFrac(v) || typeof v === "number" || typeof v === "bigint") return ratString(v);
    if (typeof v === "symbol") return symbolName(v);
    if (typeof v === "function") return "fn@";
    if (Array.isArray(v)) return "(" + v.map(valueString).join(" ") + ")";
    if (isMap(v)) {
      var keys = Object.keys(v).sort();
      var parts = [];
      for (var i = 0; i < keys.length; i++) parts.push(keys[i] + " " + valueString(v[keys[i]]));
      return "{" + parts.join(" ") + "}";
    }
    return String(v);
  }
  function displayArg(v, raw) {
    if (raw && typeof v === "string") return v;
    return valueString(v);
  }
  function out(s) {
    if (typeof process !== "undefined" && process.stdout && typeof process.stdout.write === "function") {
      process.stdout.write(s);
    } else if (typeof console !== "undefined") {
      console.log(s);
    }
  }
  function print() {
    var parts = [];
    for (var i = 0; i < arguments.length; i++) parts.push(displayArg(arguments[i], true));
    out(parts.join(" "));
    return null;
  }
  function println() {
    var parts = [];
    for (var i = 0; i < arguments.length; i++) parts.push(displayArg(arguments[i], true));
    out(parts.join(" ") + "\n");
    return null;
  }
  function pr() {
    var parts = [];
    for (var i = 0; i < arguments.length; i++) parts.push(displayArg(arguments[i], false));
    out(parts.join(" "));
    return null;
  }
  function prn() {
    var parts = [];
    for (var i = 0; i < arguments.length; i++) parts.push(displayArg(arguments[i], false));
    out(parts.join(" ") + "\n");
    return null;
  }

  function numCmp(a, b) {
    var ra = toRat(a), rb = toRat(b);
    var left = ra[0] * rb[1], right = rb[0] * ra[1];
    if (left < right) return -1;
    if (left > right) return 1;
    return 0;
  }
  function sameValue(a, b) {
    if (isEmpty(a) && isEmpty(b)) return true;
    if (Array.isArray(a) && Array.isArray(b)) {
      if (a.length !== b.length) return false;
      for (var i = 0; i < a.length; i++) if (!sameValue(a[i], b[i])) return false;
      return true;
    }
    if (isMap(a) && isMap(b)) {
      var ak = Object.keys(a), bk = Object.keys(b);
      if (ak.length !== bk.length) return false;
      for (var j = 0; j < ak.length; j++) {
        var k = ak[j];
        if (!Object.prototype.hasOwnProperty.call(b, k)) return false;
        if (!sameValue(a[k], b[k])) return false;
      }
      return true;
    }
    if (isNumber(a) && isNumber(b)) return numCmp(a, b) === 0;
    if (typeof a === "symbol" && typeof b === "symbol") return a === b;
    return a === b;
  }
  function eq() {
    if (arguments.length === 0) throw new Error("Wrong number of args '0' passed to =");
    for (var i = 1; i < arguments.length; i++) {
      if (!sameValue(arguments[i - 1], arguments[i])) return false;
    }
    return true;
  }
  function cmpChain(args, pred) {
    if (args.length < 2) throw new Error("comparison expects at least 2 parameters");
    for (var i = 1; i < args.length; i++) {
      var a = args[i - 1], b = args[i];
      if (isNumber(a) && isNumber(b)) {
        if (!pred(numCmp(a, b))) return false;
      } else if (typeof a === "string" && typeof b === "string") {
        var c = a < b ? -1 : (a > b ? 1 : 0);
        if (!pred(c)) return false;
      } else {
        throw new Error("can only compare numbers or strings");
      }
    }
    return true;
  }
  function lt() { return cmpChain(arguments, function (c) { return c < 0; }); }
  function gt() { return cmpChain(arguments, function (c) { return c > 0; }); }
  function lte() { return cmpChain(arguments, function (c) { return c <= 0; }); }
  function gte() { return cmpChain(arguments, function (c) { return c >= 0; }); }

  function add() {
    var n = 0n, d = 1n;
    for (var i = 0; i < arguments.length; i++) {
      var r = toRat(arguments[i]);
      n = n * r[1] + r[0] * d;
      d = d * r[1];
      var g = gcdBig(n, d);
      if (g !== 0n) { n = n / g; d = d / g; }
    }
    return normFrac(n, d);
  }
  function mul() {
    var n = 1n, d = 1n;
    for (var i = 0; i < arguments.length; i++) {
      var r = toRat(arguments[i]);
      n = n * r[0];
      d = d * r[1];
      var g = gcdBig(n, d);
      if (g !== 0n) { n = n / g; d = d / g; }
    }
    return normFrac(n, d);
  }
  function sub() {
    if (arguments.length === 0) throw new Error("-: expected at least 1 parameter");
    if (arguments.length === 1) return mul(arguments[0], -1);
    var acc = arguments[0];
    for (var i = 1; i < arguments.length; i++) acc = add(acc, mul(arguments[i], -1));
    return acc;
  }
  function inv(v) {
    var r = toRat(v);
    if (r[0] === 0n) throw new Error("Divide by zero error");
    return normFrac(r[1], r[0]);
  }
  function div() {
    if (arguments.length === 0) throw new Error("/: expected at least 1 parameter");
    if (arguments.length === 1) return inv(arguments[0]);
    var acc = arguments[0];
    for (var i = 1; i < arguments.length; i++) acc = mul(acc, inv(arguments[i]));
    return acc;
  }
  function quot(a, b) {
    var ra = toRat(a), rb = toRat(b);
    if (ra[1] !== 1n || rb[1] !== 1n) throw new Error("quot: expected whole numbers");
    if (rb[0] === 0n) throw new Error("Divide by zero error");
    return normFrac(ra[0] / rb[0], 1n);
  }
  function rem(a, b) {
    var ra = toRat(a), rb = toRat(b);
    if (ra[1] !== 1n || rb[1] !== 1n) throw new Error("rem: expected whole numbers");
    if (rb[0] === 0n) throw new Error("Divide by zero error");
    return normFrac(ra[0] % rb[0], 1n);
  }

  function str() {
    var outStr = "";
    for (var i = 0; i < arguments.length; i++) {
      var v = arguments[i];
      outStr += typeof v === "string" ? v : valueString(v);
    }
    return outStr;
  }
  function split(s, sep) {
    if (typeof s !== "string" || typeof sep !== "string") throw new Error("split: expected strings");
    return s.split(sep);
  }
  function join(list, sep) {
    if (!Array.isArray(list)) {
      if (isEmpty(list)) return "";
      throw new Error("join: expected a list");
    }
    if (typeof sep !== "string") throw new Error("join: expected a string separator");
    for (var i = 0; i < list.length; i++) {
      if (typeof list[i] !== "string") throw new Error("join: expected list to contain only strings");
    }
    return list.join(sep);
  }
  function substring(s, start, end) {
    if (typeof s !== "string") throw new Error("substring: expected a string");
    var chars = Array.from(s);
    var a = Number(start);
    if (!isFinite(a)) throw new Error("substring: start must be a number");
    a = Math.trunc(a);
    if (a < 0) a = 0;
    if (a > chars.length) a = chars.length;
    if (arguments.length === 2) return chars.slice(a).join("");
    var b = Number(end);
    if (!isFinite(b)) throw new Error("substring: end must be a number");
    b = Math.trunc(b);
    if (b < 0) b = 0;
    if (b > chars.length) b = chars.length;
    if (b < a) b = a;
    return chars.slice(a, b).join("");
  }
  function replace(s, oldS, newS) {
    if (typeof s !== "string" || typeof oldS !== "string" || typeof newS !== "string") {
      throw new Error("replace: expected strings");
    }
    return s.split(oldS).join(newS);
  }
  function indexOf(s, sub) {
    if (typeof s !== "string" || typeof sub !== "string") throw new Error("index-of: expected strings");
    var idx = s.indexOf(sub);
    if (idx < 0) return -1;
    return Array.from(s.slice(0, idx)).length;
  }
  function contains(s, sub) {
    if (typeof s !== "string" || typeof sub !== "string") throw new Error("contains: expected strings");
    return s.indexOf(sub) !== -1;
  }
  function urlEncode(s) {
    return encodeURIComponent(String(s)).replace(/%20/g, "+")
      .replace(/[!'()*]/g, function (c) { return "%" + c.charCodeAt(0).toString(16).toUpperCase(); });
  }
  function urlDecode(s) {
    try { return decodeURIComponent(String(s).replace(/\+/g, " ")); }
    catch (e) { return String(s).replace(/\+/g, " "); }
  }
  function toNumber(s) {
    if (typeof s !== "string") throw new Error("to-number: expected a string");
    var t = s.trim();
    if (!/^[+-]?\d+$/.test(t)) return null;
    return safeBig(BigInt(t));
  }

  function toList(v) {
    if (v === null || v === undefined) return [];
    if (Array.isArray(v)) return v;
    throw new Error("expected a list, got " + typeName(v));
  }
  function list() {
    var res = [];
    for (var i = 0; i < arguments.length; i++) res.push(arguments[i]);
    return res;
  }
  function cons(x, l) { return [x].concat(toList(l)); }
  function car(l) {
    if (l === null || l === undefined) return null;
    if (!Array.isArray(l)) throw new Error("car parameter must be a list");
    return l.length ? l[0] : null;
  }
  function cdr(l) {
    if (l === null || l === undefined) return null;
    if (!Array.isArray(l)) throw new Error("cdr parameter must be a list");
    return l.length <= 1 ? null : l.slice(1);
  }
  function push(item, l) { return [item].concat(toList(l)); }
  function map(listValue, fn) {
    var arr = toList(listValue);
    if (typeof fn !== "function") throw new Error("map: expected a function");
    var res = [];
    for (var i = 0; i < arr.length; i++) res.push(fn(arr[i]));
    return res;
  }
  function filter(listValue, fn) {
    var arr = toList(listValue);
    if (typeof fn !== "function") throw new Error("filter: expected a function");
    var res = [];
    for (var i = 0; i < arr.length; i++) if (truthy(fn(arr[i]))) res.push(arr[i]);
    return res;
  }
  function reduce(listValue, fn, init) {
    var arr = toList(listValue);
    if (typeof fn !== "function") throw new Error("reduce: expected a function");
    var acc = init;
    for (var i = 0; i < arr.length; i++) acc = fn(acc, arr[i]);
    return acc;
  }
  function len(v) {
    if (typeof v === "string") return Array.from(v).length;
    if (Array.isArray(v)) return v.length;
    if (isMap(v)) return Object.keys(v).length;
    if (v === null || v === undefined) return 0;
    throw new Error("len: expected a string, list or map");
  }
  function range(a, b) {
    var ra = toRat(a), rb = toRat(b);
    if (ra[1] !== 1n || rb[1] !== 1n) throw new Error("range: expected whole numbers");
    var lo = Number(ra[0]), hi = Number(rb[0]);
    if (lo > hi) throw new Error("range: min must not be greater than max");
    var res = [];
    for (var i = lo; i <= hi; i++) res.push(i);
    return res;
  }

  function setMapKey(m, k, value) {
    Object.defineProperty(m, k, { value: value, enumerable: true, writable: true, configurable: true });
  }
  function mapCreate(pairs) {
    var m = {};
    if (!Array.isArray(pairs)) throw new Error("map-create: expected pairs");
    for (var i = 0; i < pairs.length; i++) {
      var pair = pairs[i];
      if (!Array.isArray(pair) || pair.length !== 2) throw new Error("map-create: expected key/value pairs");
      setMapKey(m, mapKey(pair[0]), pair[1]);
    }
    return m;
  }
  function mapGet(m, key) {
    if (!isMap(m)) throw new Error("map-get: first argument must be a map");
    var k = mapKey(key);
    return Object.prototype.hasOwnProperty.call(m, k) ? m[k] : null;
  }
  function mapSet(m, key, value) {
    if (!isMap(m)) throw new Error("map-set: first argument must be a map");
    setMapKey(m, mapKey(key), value);
    return m;
  }
  function mapDelete(m, key) {
    if (!isMap(m)) throw new Error("map-delete: first argument must be a map");
    delete m[mapKey(key)];
    return m;
  }
  function mapKeys(m) {
    if (!isMap(m)) throw new Error("map-keys: first argument must be a map");
    return Object.keys(m).map(function (k) { return Symbol.for(k); });
  }
  function fromJsonValue(v) {
    if (v === null || v === undefined) return null;
    if (typeof v === "number") return parseNumberString(String(v));
    if (Array.isArray(v)) {
      var arr = [];
      for (var i = 0; i < v.length; i++) arr.push(fromJsonValue(v[i]));
      return arr;
    }
    if (typeof v === "object") {
      var m = {};
      var keys = Object.keys(v);
      for (var j = 0; j < keys.length; j++) setMapKey(m, keys[j], fromJsonValue(v[keys[j]]));
      return m;
    }
    return v;
  }
  function mapFromJson(s) {
    if (typeof s !== "string") throw new Error("map-from-json: expected a string");
    return fromJsonValue(JSON.parse(s));
  }

  function matchAlike(pattern, value) {
    if (typeof pattern === "symbol" && symbolName(pattern) === "_") return true;
    if (Array.isArray(pattern) && Array.isArray(value)) {
      if (pattern.length !== value.length) return false;
      for (var i = 0; i < pattern.length; i++) {
        if (!matchAlike(pattern[i], value[i])) return false;
      }
      return true;
    }
    return sameValue(pattern, value);
  }
  function match(value, clauses) {
    for (var i = 0; i < clauses.length; i++) {
      if (matchAlike(clauses[i][0], value)) return clauses[i][1]();
    }
    return null;
  }

  function time(fn) {
    var start = Date.now();
    var value = fn();
    var ms = Date.now() - start;
    return [ms + "ms", value];
  }
  function timestamp() { return Math.floor(Date.now() / 1000); }
  function sleep(ms) {
    var end = Date.now() + Number(ms);
    while (Date.now() < end) {}
    return null;
  }
  function randomString(length) {
    var chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789";
    var n = Number(length);
    var res = "";
    for (var i = 0; i < n; i++) res += chars[Math.floor(Math.random() * chars.length)];
    return res;
  }
  function randomToken(bytes) {
    var n = Number(bytes);
    if (typeof crypto !== "undefined" && crypto.getRandomValues) {
      var buf = new Uint8Array(n);
      crypto.getRandomValues(buf);
      return Array.from(buf).map(function (b) { return b.toString(16).padStart(2, "0"); }).join("");
    }
    var res = "";
    for (var i = 0; i < n; i++) res += Math.floor(Math.random() * 256).toString(16).padStart(2, "0");
    return res;
  }
  function getenv(name) {
    if (typeof process !== "undefined" && process.env && Object.prototype.hasOwnProperty.call(process.env, name)) {
      return process.env[name];
    }
    return null;
  }
  function read(path) {
    if (typeof require === "function") return require("fs").readFileSync(String(path), "utf8");
    throw new Error("read is not available in this environment");
  }
  function execResult(cmd, args) {
    if (typeof require !== "function") throw new Error("exec is not available in this environment");
    var cp = require("child_process");
    var r = cp.spawnSync(cmd, args, { encoding: "utf8" });
    var code = r.status === null || r.status === undefined ? -1 : r.status;
    var stdout = (r.stdout || "").replace(/^\n+|\n+$/g, "");
    var stderr = (r.stderr || "").replace(/^\n+|\n+$/g, "");
    return [code, stdout, stderr];
  }
  function exec() {
    var args = Array.prototype.slice.call(arguments).map(String);
    if (args.length === 0) throw new Error("exec: expected a command");
    return execResult(args[0], args.slice(1));
  }
  function execCode() { return exec.apply(null, arguments)[0]; }
  function execStdout() { return execResult(arguments[0], Array.prototype.slice.call(arguments, 1))[1]; }
  function execStderr() { return execResult(arguments[0], Array.prototype.slice.call(arguments, 1))[2]; }
  function exitCode(code) {
    var n = code === undefined ? 0 : Number(code);
    if (typeof process !== "undefined" && process.exit) process.exit(n);
    throw new Error("exit " + n);
  }
  function unsupported(name) {
    return function () { throw new Error(name + " is not supported in the JS backend"); };
  }

  return {
    frac: frac,
    type: type,
    truthy: truthy,
    add: add, sub: sub, mul: mul, div: div, quot: quot, rem: rem,
    lt: lt, gt: gt, lte: lte, gte: gte, eq: eq, not: not, same: sameValue,
    map: map, filter: filter, reduce: reduce, list: list, cons: cons,
    car: car, cdr: cdr, push: push, len: len, range: range,
    str: str, split: split, join: join, substring: substring,
    replace: replace, indexOf: indexOf, contains: contains,
    urlEncode: urlEncode, urlDecode: urlDecode, toNumber: toNumber,
    mapCreate: mapCreate, mapGet: mapGet, mapSet: mapSet,
    mapDelete: mapDelete, mapKeys: mapKeys, mapFromJson: mapFromJson,
    print: print, println: println, pr: pr, prn: prn,
    match: match, time: time, timestamp: timestamp, sleep: sleep,
    randomString: randomString, randomToken: randomToken,
    getenv: getenv, read: read,
    exec: exec, execCode: execCode, execStdout: execStdout, execStderr: execStderr,
    exit: exitCode, symbols: function () { return null; },
    unsupported: unsupported
  };
})();
`
