package interpreter

import (
	"fmt"
	"math"
	"math/big"

	"github.com/danfragoso/milho/mir"
)

// Numbers are exact fractions (numerator/denominator, always reduced, the
// denominator positive). Arithmetic goes through math/big and fails with
// an error instead of silently wrapping when a result leaves int64.

func toRat(name string, param mir.Expression, session *mir.Session) (*big.Rat, error) {
	value, err := evaluate(param, session)
	if err != nil {
		return nil, err
	}
	n, ok := value.(*mir.NumberExpression)
	if !ok {
		return nil, fmt.Errorf("%s: expected a number, got %s %s", name, value.Type(), value.Value())
	}
	if n.Denominator == 0 {
		return nil, fmt.Errorf("%s: invalid number %s", name, n.Value())
	}
	return big.NewRat(n.Numerator, n.Denominator), nil
}

func fromRat(name string, r *big.Rat) (mir.Expression, error) {
	num, den := r.Num(), r.Denom()
	if !num.IsInt64() || !den.IsInt64() {
		return nil, fmt.Errorf("%s: result %s does not fit in 64 bits", name, r.RatString())
	}
	return mir.CreateNumberExpression(num.Int64(), den.Int64())
}

func __add(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	acc := new(big.Rat)
	for _, param := range params {
		r, err := toRat("+", param, session)
		if err != nil {
			return nil, err
		}
		acc.Add(acc, r)
	}
	return fromRat("+", acc)
}

func __mul(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	acc := big.NewRat(1, 1)
	for _, param := range params {
		r, err := toRat("*", param, session)
		if err != nil {
			return nil, err
		}
		acc.Mul(acc, r)
	}
	return fromRat("*", acc)
}

// (- x) negates, (- x y z) is x - y - z
func __sub(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) == 0 {
		return nil, fmt.Errorf("-: expected at least 1 parameter")
	}
	acc, err := toRat("-", params[0], session)
	if err != nil {
		return nil, err
	}
	if len(params) == 1 {
		return fromRat("-", acc.Neg(acc))
	}
	for _, param := range params[1:] {
		r, err := toRat("-", param, session)
		if err != nil {
			return nil, err
		}
		acc.Sub(acc, r)
	}
	return fromRat("-", acc)
}

// (/ x) is 1/x, (/ x y z) is x / y / z. The result is an exact fraction:
// (/ 1 3) => 1/3. Use quot for whole-number division.
func __div(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) == 0 {
		return nil, fmt.Errorf("/: expected at least 1 parameter")
	}
	acc, err := toRat("/", params[0], session)
	if err != nil {
		return nil, err
	}
	rest := params[1:]
	if len(rest) == 0 {
		rest = params
		acc = big.NewRat(1, 1)
	}
	for _, param := range rest {
		r, err := toRat("/", param, session)
		if err != nil {
			return nil, err
		}
		if r.Sign() == 0 {
			return nil, fmt.Errorf("Divide by zero error")
		}
		acc.Quo(acc, r)
	}
	return fromRat("/", acc)
}

// (quot x y) is x / y rounded toward zero, (rem x y) the remainder.
func __quot(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	a, b, err := wholePair("quot", params, session)
	if err != nil {
		return nil, err
	}
	return mir.CreateNumberExpression(a/b, 1)
}

func __rem(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	a, b, err := wholePair("rem", params, session)
	if err != nil {
		return nil, err
	}
	return mir.CreateNumberExpression(a%b, 1)
}

func wholePair(name string, params []mir.Expression, session *mir.Session) (int64, int64, error) {
	if len(params) != 2 {
		return 0, 0, fmt.Errorf("%s: expected 2 parameters, got %d", name, len(params))
	}
	var out [2]int64
	for i, param := range params {
		r, err := toRat(name, param, session)
		if err != nil {
			return 0, 0, err
		}
		if !r.IsInt() {
			return 0, 0, fmt.Errorf("%s: expected whole numbers, got %s", name, r.RatString())
		}
		out[i] = r.Num().Int64()
	}
	if out[1] == 0 {
		return 0, 0, fmt.Errorf("Divide by zero error")
	}
	if out[0] == math.MinInt64 && out[1] == -1 {
		return 0, 0, fmt.Errorf("%s: result does not fit in 64 bits", name)
	}
	return out[0], out[1], nil
}

// compareChain checks that every neighbouring pair satisfies ok, so
// (< 1 2 3) is true. Numbers compare by value; strings compare
// lexicographically. Mixing the two is an error.
func compareChain(name string, params []mir.Expression, session *mir.Session, ok func(cmp int) bool) (mir.Expression, error) {
	if len(params) < 2 {
		return nil, fmt.Errorf("%s: expected at least 2 parameters, got %d", name, len(params))
	}

	values := make([]mir.Expression, len(params))
	for i, param := range params {
		value, err := evaluate(param, session)
		if err != nil {
			return nil, err
		}
		if value.Type() != mir.NumberExpr && value.Type() != mir.StringExpr {
			return nil, fmt.Errorf("%s: can only compare numbers or strings, got %s %s", name, value.Type(), value.Value())
		}
		if i > 0 && value.Type() != values[0].Type() {
			return nil, fmt.Errorf("%s: can't compare %s with %s", name, values[0].Type(), value.Type())
		}
		values[i] = value
	}

	for i := 1; i < len(values); i++ {
		var cmp int
		if values[0].Type() == mir.NumberExpr {
			a := values[i-1].(*mir.NumberExpression)
			b := values[i].(*mir.NumberExpression)
			cmp = big.NewRat(a.Numerator, a.Denominator).Cmp(big.NewRat(b.Numerator, b.Denominator))
		} else {
			a := values[i-1].(*mir.StringExpression).Val
			b := values[i].(*mir.StringExpression).Val
			switch {
			case a < b:
				cmp = -1
			case a > b:
				cmp = 1
			}
		}
		if !ok(cmp) {
			return mir.CreateBooleanExpression(false)
		}
	}
	return mir.CreateBooleanExpression(true)
}

func __lt(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	return compareChain("<", params, session, func(c int) bool { return c < 0 })
}

func __gt(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	return compareChain(">", params, session, func(c int) bool { return c > 0 })
}

func __le(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	return compareChain("<=", params, session, func(c int) bool { return c <= 0 })
}

func __ge(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	return compareChain(">=", params, session, func(c int) bool { return c >= 0 })
}
