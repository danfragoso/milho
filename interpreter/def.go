package interpreter

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danfragoso/milho/mir"
)

func __def(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, errors.New("Wrong number of args '2' passed to def")
	}

	firstParam := params[0]
	if firstParam.Type() != mir.SymbolExpr {
		return nil, fmt.Errorf("First argument of def should be a symbol")
	}

	value, err := evaluate(params[1], session)
	if err != nil {
		return nil, err
	}

	symbol, err := mir.CreateSymbolExpression(firstParam.(*mir.SymbolExpression).Identifier)
	if err != nil {
		return nil, err
	}

	err = session.AddObject(symbol.Identifier, value)
	if err != nil {
		return nil, err
	}

	return symbol, nil
}

// __let binds name/value pairs in a new scope and evaluates the body there.
// Bindings are evaluated in order, so later values can use earlier names.
// (let (x 2 y (+ x 3)) (* x y)) => 10
func __let(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to let, needs a binding list and a body", len(params))
	}

	firstParam := params[0]
	if firstParam.Type() != mir.ListExpr {
		return nil, fmt.Errorf("First argument of let must be a list of key-value pairs")
	} else if len(firstParam.(*mir.ListExpression).Expressions)%2 != 0 {
		return nil, fmt.Errorf("Wrong number of atoms for key-value list, must be even")
	}

	env := mir.NewEnv(session.Env)
	letSession := session.WithEnv(env)
	seen := map[string]bool{}

	kvPairs := firstParam.(*mir.ListExpression)
	for i := 0; i < len(kvPairs.Expressions); i += 2 {
		key := kvPairs.Expressions[i]
		val := kvPairs.Expressions[i+1]

		if key.Type() != mir.SymbolExpr {
			return nil, fmt.Errorf("Key '%s' for Value '%s' must be a symbol", key.Value(), val.Value())
		}
		if seen[key.Value()] {
			return nil, fmt.Errorf("Can't redeclare variables, '%s' is already defined in this let", key.Value())
		}
		seen[key.Value()] = true

		val, err := evaluate(val, letSession)
		if err != nil {
			return nil, err
		}

		env.Set(key.Value(), val)
	}

	return evaluate(params[1], letSession)
}

func __quote(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, errors.New("Wrong number of args '1' passed to quote")
	}

	return params[0], nil
}

func __type(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, errors.New("Wrong number of args '1' passed to type")
	}

	ev, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	return mir.CreateSymbolExpression(ev.Type().String())
}

// parseArity reads a parameter list and body into an arity. Only the last
// parameter may be variadic (+name); it collects the remaining arguments
// as a list bound to name.
func parseArity(name string, paramList mir.Expression, body mir.Expression) (*mir.FnArity, error) {
	if paramList.Type() != mir.ListExpr {
		return nil, fmt.Errorf("%s: parameters must be a list", name)
	}

	items := paramList.(*mir.ListExpression).Expressions
	var fParams []string
	var hasVariadic bool
	seen := map[string]bool{}

	for i, item := range items {
		if item.Type() != mir.SymbolExpr {
			return nil, fmt.Errorf("%s: every parameter must be a symbol, got %s", name, item.Value())
		}

		param := item.Value()
		if strings.HasPrefix(param, "+") && len(param) > 1 {
			if i+1 != len(items) {
				return nil, fmt.Errorf("%s: only the last parameter can be variadic", name)
			}
			hasVariadic = true
		}
		if seen[strings.TrimPrefix(param, "+")] {
			return nil, fmt.Errorf("%s: parameter %s is repeated", name, param)
		}
		seen[strings.TrimPrefix(param, "+")] = true

		fParams = append(fParams, param)
	}

	return mir.CreateFnArity(hasVariadic, body, fParams), nil
}

// parseArities accepts either a single (params) body pair or, for
// multi-arity functions, a list of ((params) body) clauses.
func parseArities(name string, forms []mir.Expression) (map[int]*mir.FnArity, error) {
	arities := map[int]*mir.FnArity{}
	add := func(arity *mir.FnArity) error {
		key := len(arity.Parameters())
		if arity.HasVariadic() {
			key = -1
		}
		if arities[key] != nil {
			if key == -1 {
				return fmt.Errorf("%s: only one variadic body is allowed", name)
			}
			return fmt.Errorf("%s: two bodies take %d parameters", name, key)
		}
		arities[key] = arity
		return nil
	}

	isClause := func(form mir.Expression) bool {
		if form.Type() != mir.ListExpr {
			return false
		}
		exprs := form.(*mir.ListExpression).Expressions
		return len(exprs) == 2 && exprs[0].Type() == mir.ListExpr
	}

	multi := len(forms) > 0
	for _, form := range forms {
		if !isClause(form) {
			multi = false
			break
		}
	}
	// (params) body also looks like a clause list when the body is a
	// two-element list, so a single pair whose first form is a parameter
	// list of symbols is read as one arity.
	if len(forms) == 2 && forms[0].Type() == mir.ListExpr {
		allSymbols := true
		for _, p := range forms[0].(*mir.ListExpression).Expressions {
			if p.Type() != mir.SymbolExpr {
				allSymbols = false
			}
		}
		if allSymbols {
			multi = false
		}
	}

	if multi {
		for _, form := range forms {
			exprs := form.(*mir.ListExpression).Expressions
			arity, err := parseArity(name, exprs[0], exprs[1])
			if err != nil {
				return nil, err
			}
			if err := add(arity); err != nil {
				return nil, err
			}
		}
		return arities, nil
	}

	if len(forms) != 2 {
		return nil, fmt.Errorf("%s: expected a parameter list and one body (wrap several expressions in do)", name)
	}
	arity, err := parseArity(name, forms[0], forms[1])
	if err != nil {
		return nil, err
	}
	if err := add(arity); err != nil {
		return nil, err
	}
	return arities, nil
}

// (fn (x) body) or (fn ((x) body) ((x y) body))
func __fn(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	arities, err := parseArities("fn", params)
	if err != nil {
		return nil, err
	}

	fExp, err := mir.CreateFunctionExpression("", arities)
	if err != nil {
		return nil, err
	}
	fExp.Env = session.Env
	return fExp, nil
}

// (defn name (x) body) or (defn name ((x) body) ((x y) body))
func __defn(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) < 2 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to defn, needs a name and a body", len(params))
	}

	firstParam := params[0]
	if firstParam.Type() != mir.SymbolExpr {
		return nil, fmt.Errorf("First argument of defn must be a symbol")
	}

	arities, err := parseArities("defn "+firstParam.Value(), params[1:])
	if err != nil {
		return nil, err
	}

	fExp, err := mir.CreateFunctionExpression(firstParam.Value(), arities)
	if err != nil {
		return nil, err
	}
	fExp.Env = session.Env

	err = session.AddObject(firstParam.Value(), fExp)
	if err != nil {
		return nil, err
	}

	return fExp, nil
}

func __time(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to time, only one is allowed", len(params))
	}

	start := time.Now()
	ev, err := evaluate(params[0], session)

	if err != nil {
		return nil, err
	}

	duration, _ := mir.CreateStringExpression(fmt.Sprint(time.Since(start)))
	return mir.CreateListExpression(duration, ev)
}

func __do(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	var res mir.Expression
	var err error

	res, err = mir.CreateNilExpression()
	for _, param := range params {
		res, err = evaluate(param, session)
		if err != nil {
			return nil, err
		}
	}

	return res, nil
}

func __eval(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to eval, only one is allowed", len(params))
	}

	param, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	return evaluate(param, session)
}

func __mapCreate(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	exprMap := map[string]mir.Expression{}

	if len(params) < 1 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to mapCreate, needs to be at least 1", len(params))
	}

	for _, param := range params {
		if param.Type() != mir.ListExpr {
			return nil, fmt.Errorf("Wrong type of param '%s' passed to mapCreate, only list is allowed", param.Type())
		}

		lst := param.(*mir.ListExpression)
		if len(lst.Expressions) != 2 {
			return nil, fmt.Errorf("Wrong number of items in list passed to mapCreate, only 2 is allowed")
		}

		if lst.Expressions[0].Type() != mir.SymbolExpr {
			return nil, fmt.Errorf("First item of list passed to mapCreate must be a symbol")
		}

		value, err := evaluate(lst.Expressions[1], session)
		if err != nil {
			return nil, err
		}
		exprMap[lst.Expressions[0].Value()] = value
	}

	return mir.CreateMapExpression(exprMap)
}

func __mapSet(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 3 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to mapSet, needs to be 3", len(params))
	}

	mapExpr, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}
	if mapExpr.Type() != mir.MapExpr {
		return nil, fmt.Errorf("First argument of mapSet must be a map")
	}

	keyExpr, err := evaluate(params[1], session)
	if err != nil {
		return nil, err
	}
	key, err := mapKey(keyExpr)
	if err != nil {
		return nil, fmt.Errorf("Second argument of mapSet %s", err)
	}

	valueExpr, err := evaluate(params[2], session)
	if err != nil {
		return nil, err
	}

	mapExpr.(*mir.MapExpression).Values[key] = valueExpr

	return mapExpr, nil
}

func __mapGet(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to mapGet, needs to be 2", len(params))
	}

	mapExpr, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}
	if mapExpr.Type() != mir.MapExpr {
		return nil, fmt.Errorf("First argument of mapGet must be a map")
	}

	keyExpr, err := evaluate(params[1], session)
	if err != nil {
		return nil, err
	}
	key, err := mapKey(keyExpr)
	if err != nil {
		return nil, fmt.Errorf("Second argument of mapGet %s", err)
	}

	value, ok := mapExpr.(*mir.MapExpression).Values[key]
	if !ok || value == nil {
		return mir.CreateNilExpression()
	}
	return value, nil
}

func __mapDelete(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to mapDelete, needs to be 2", len(params))
	}

	mapExpr, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}
	if mapExpr.Type() != mir.MapExpr {
		return nil, fmt.Errorf("First argument of mapDelete must be a map")
	}

	keyExpr, err := evaluate(params[1], session)
	if err != nil {
		return nil, err
	}
	key, err := mapKey(keyExpr)
	if err != nil {
		return nil, fmt.Errorf("Second argument of mapDelete %s", err)
	}

	delete(mapExpr.(*mir.MapExpression).Values, key)

	return mapExpr, nil
}

func __mapFromJSON(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to mapFromJSON, needs to be 1", len(params))
	}

	jsonExpr, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}
	if jsonExpr.Type() != mir.StringExpr {
		return nil, fmt.Errorf("First argument of mapFromJSON must be a string")
	}

	jsonValue := jsonExpr.(*mir.StringExpression).Val

	var mp interface{}
	decoder := json.NewDecoder(strings.NewReader(jsonValue))
	decoder.UseNumber()
	if err := decoder.Decode(&mp); err != nil {
		return nil, fmt.Errorf("map-from-json: %s", err)
	}

	return resolveExprFromJSON(mp)
}

func resolveExprFromJSON(mp interface{}) (mir.Expression, error) {
	var expr mir.Expression
	switch mp := mp.(type) {
	case string:
		expr, _ = mir.CreateStringExpression(mp)

	case json.Number:
		// Exact: 1.5 becomes 3/2
		number, err := mir.ParseNumber(mp.String())
		if err != nil {
			return nil, fmt.Errorf("map-from-json: %s", err)
		}
		expr = number

	case nil:
		expr, _ = mir.CreateNilExpression()

	case bool:
		expr, _ = mir.CreateBooleanExpression(mp)

	case map[string]interface{}:
		expr, _ = mir.CreateMapExpression(map[string]mir.Expression{})
		for k, v := range mp {
			exprV, err := resolveExprFromJSON(v)
			if err != nil {
				return nil, err
			}

			expr.(*mir.MapExpression).Values[k] = exprV
		}

	case []interface{}:
		expr, _ = mir.CreateListExpression()
		for _, v := range mp {
			exprV, err := resolveExprFromJSON(v)
			if err != nil {
				return nil, err
			}

			expr.(*mir.ListExpression).Expressions = append(expr.(*mir.ListExpression).Expressions, exprV)
		}
	}

	return expr, nil
}

func __mapKeys(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("Wrong number of args '%d' passed to mapKeys, needs to be 1", len(params))
	}

	mapExpr, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}
	if mapExpr.Type() != mir.MapExpr {
		return nil, fmt.Errorf("First argument of mapKeys must be a map")
	}

	var keys []mir.Expression
	for k := range mapExpr.(*mir.MapExpression).Values {
		key, _ := mir.CreateSymbolExpression(k)
		keys = append(keys, key)
	}

	return mir.CreateListExpression(keys...)
}

// mapKey accepts a symbol (the original form) or a string as a map key.
func mapKey(keyExpr mir.Expression) (string, error) {
	switch keyExpr.Type() {
	case mir.SymbolExpr:
		return keyExpr.Value(), nil
	case mir.StringExpr:
		return keyExpr.(*mir.StringExpression).Val, nil
	}
	return "", fmt.Errorf("must be a symbol or a string")
}
