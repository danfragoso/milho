package interpreter

import (
	"fmt"
	"strings"
	"time"

	"github.com/danfragoso/milho/mir"
)

func resolveTypedExpression(exprType mir.ExpressionType, expr mir.Expression, session *mir.Session) (mir.Expression, error) {
	var err error
	expr, err = evaluate(expr, session)
	if err != nil {
		return nil, err
	}

	if expr.Type() != exprType {
		return nil, fmt.Errorf("expected resolved expression %s type to be %s, instead got %s", expr.Value(), exprType, expr.Type())
	}

	return expr, err
}

// display renders values the way print shows them: strings without quotes
// or escapes, everything else as its literal, separated by single spaces.
func display(params []mir.Expression, session *mir.Session, raw bool) (string, error) {
	parts := make([]string, 0, len(params))
	for _, param := range params {
		value, err := evaluate(param, session)
		if err != nil {
			return "", err
		}
		if raw && value.Type() == mir.StringExpr {
			parts = append(parts, value.(*mir.StringExpression).Val)
		} else {
			parts = append(parts, value.Value())
		}
	}
	return strings.Join(parts, " "), nil
}

// pr and prn print values as literals (strings quoted); print and println
// print strings as they are. The ln variants end the line.
func __pr(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	out, err := display(params, session, false)
	if err != nil {
		return nil, err
	}
	fmt.Print(out)
	return mir.CreateNilExpression()
}

func __prn(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	out, err := display(params, session, false)
	if err != nil {
		return nil, err
	}
	fmt.Println(out)
	return mir.CreateNilExpression()
}

func __print(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	out, err := display(params, session, true)
	if err != nil {
		return nil, err
	}
	fmt.Print(out)
	return mir.CreateNilExpression()
}

func __println(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	out, err := display(params, session, true)
	if err != nil {
		return nil, err
	}
	fmt.Println(out)
	return mir.CreateNilExpression()
}

// __symbols prints the defined globals (a REPL helper).
func __symbols(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	for _, name := range session.GlobalNames() {
		value, _ := session.FindObject(name)
		fmt.Printf("%s [%s:%s]\n", name, value.Value(), value.Type())
	}

	return mir.CreateNilExpression()
}

func __sleep(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("expected 1 parameter, instead got %d", len(params))
	}

	duration, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	if duration.Type() != mir.NumberExpr {
		return nil, fmt.Errorf("expected sleep parameter to be an number, instead got %s", params[0].Type())
	}

	sleepTime := duration.(*mir.NumberExpression).Numerator
	time.Sleep(time.Duration(sleepTime) * time.Millisecond)

	return mir.CreateNilExpression()
}

// (range min max) => (min ... max), both ends included
func __range(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("range: expected 2 parameters (min, max), got %d", len(params))
	}

	bounds := make([]int64, 2)
	for i, param := range params {
		value, err := evaluate(param, session)
		if err != nil {
			return nil, err
		}
		n, ok := value.(*mir.NumberExpression)
		if !ok || n.Denominator != 1 {
			return nil, fmt.Errorf("range: expected whole numbers, got %s", value.Value())
		}
		bounds[i] = n.Numerator
	}

	min, max := bounds[0], bounds[1]
	if min > max {
		return nil, fmt.Errorf("range: min must not be greater than max, got %d and %d", min, max)
	}

	expressions := []mir.Expression{}
	for i := min; i <= max; i++ {
		expr, _ := mir.CreateNumberExpression(i, 1)
		expressions = append(expressions, expr)
	}

	return mir.CreateListExpression(expressions...)
}
