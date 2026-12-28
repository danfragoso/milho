package interpreter

import (
	"fmt"
	"strings"

	"github.com/danfragoso/milho/mir"
)

func evaluate(expr mir.Expression, session *mir.Session) (mir.Expression, error) {
	switch expr.Type() {
	case mir.ListExpr:
		return evaluateList(expr, session)

	case mir.SymbolExpr:
		return evaluateSymbol(expr, session)
	}

	return expr, nil
}

// evaluateSymbol resolves a symbol in the current scope chain and the
// globals. An unknown symbol is an error; quote it ('name) to use a symbol
// as a value.
func evaluateSymbol(expr mir.Expression, session *mir.Session) (mir.Expression, error) {
	symbol := expr.(*mir.SymbolExpression)
	if strings.HasPrefix(symbol.Identifier, "#!/") && strings.HasSuffix(symbol.Identifier, "milho") {
		return mir.CreateNilExpression()
	}

	return session.FindObject(symbol.Identifier)
}

func evaluateList(expr mir.Expression, session *mir.Session) (mir.Expression, error) {
	expressions := expr.(*mir.ListExpression).Expressions
	if len(expressions) == 0 {
		return mir.CreateNilExpression()
	}

	callee, err := evaluate(expressions[0], session)
	if err != nil {
		return nil, err
	}

	session.CallStack.Push(expressions)

	var result mir.Expression
	switch callee.Type() {
	case mir.BuiltInExpr:
		result, err = callee.(*mir.BuiltInExpression).Function(expressions[1:], session)
	case mir.FunctionExpr:
		result, err = evaluateUserFunction(callee.(*mir.FunctionExpression), expressions[1:], session)
	default:
		err = fmt.Errorf("%s is a %s, not a function", expressions[0].Value(), callee.Type())
	}

	if err != nil {
		return nil, err
	}

	session.CallStack.Pop()
	return result, nil
}

// evaluateUserFunction calls fn with unevaluated argument expressions, which
// are evaluated in the caller's scope.
func evaluateUserFunction(fn *mir.FunctionExpression, params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	args := make([]mir.Expression, len(params))
	for i, param := range params {
		value, err := evaluate(param, session)
		if err != nil {
			return nil, err
		}
		args[i] = value
	}

	return applyFunction(fn, args, session)
}

// applyFunction calls fn with argument values that are already evaluated.
// The body runs in a fresh scope whose parent is the function's closure.
func applyFunction(fn *mir.FunctionExpression, args []mir.Expression, session *mir.Session) (mir.Expression, error) {
	arity := fn.Arities[len(args)]
	if arity == nil && fn.Variadic != nil && len(args) >= len(fn.Variadic.Parameters())-1 {
		arity = fn.Variadic
	}
	if arity == nil {
		return nil, fmt.Errorf("Wrong number of args (%d) passed to function %s", len(args), fn.Value())
	}

	env := mir.NewEnv(fn.Env)
	parameters := arity.Parameters()
	for i, name := range parameters {
		if arity.HasVariadic() && i == len(parameters)-1 {
			rest, err := mir.CreateListExpression(args[i:]...)
			if err != nil {
				return nil, err
			}
			// Bound as both rest and +rest: lang.md uses the bare name,
			// older code the prefixed one.
			env.Set(strings.TrimPrefix(name, "+"), rest)
			env.Set(name, rest)
			break
		}
		env.Set(name, args[i])
	}

	return evaluate(arity.Body(), session.WithEnv(env))
}

// applyCallable calls a user function or a built-in with argument values.
// Built-ins evaluate their parameters, so each value is quoted to reach
// them unchanged (a list value must not run as a call).
func applyCallable(callee mir.Expression, args []mir.Expression, session *mir.Session) (mir.Expression, error) {
	switch callee.Type() {
	case mir.FunctionExpr:
		return applyFunction(callee.(*mir.FunctionExpression), args, session)
	case mir.BuiltInExpr:
		quoted := make([]mir.Expression, len(args))
		for i, arg := range args {
			quoted[i] = quoteValue(arg)
		}
		return callee.(*mir.BuiltInExpression).Function(quoted, session)
	}
	return nil, fmt.Errorf("%s is a %s, not a function", callee.Value(), callee.Type())
}

var quoteSymbol = &mir.SymbolExpression{Identifier: ".__quote"}

func quoteValue(value mir.Expression) mir.Expression {
	switch value.Type() {
	case mir.ListExpr, mir.SymbolExpr:
		list, _ := mir.CreateListExpression(quoteSymbol, value)
		return list
	}
	return value
}

func evalCallable(name string, param mir.Expression, session *mir.Session) (mir.Expression, error) {
	fn, err := evaluate(param, session)
	if err != nil {
		return nil, err
	}
	if fn.Type() != mir.BuiltInExpr && fn.Type() != mir.FunctionExpr {
		return nil, fmt.Errorf("%s: expected a function, got %s", name, fn.Type())
	}
	return fn, nil
}
