package interpreter

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/danfragoso/milho/mir"
)

func __cdr(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, errors.New("Wrong number of args '1' passed to cdr")
	}

	ev, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	if ev.Type() == mir.NilExpr {
		return mir.CreateNilExpression()
	}

	if ev.Type() != mir.ListExpr {
		return nil, fmt.Errorf("cdr parameter must be a list, instead got %s", ev.Type())
	}

	exprs := ev.(*mir.ListExpression).Expressions
	if len(exprs) <= 1 {
		return mir.CreateNilExpression()
	}

	return mir.CreateListExpression(exprs[1:]...)
}

func __car(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, errors.New("Wrong number of args '1' passed to car")
	}

	ev, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	if ev.Type() == mir.NilExpr {
		return mir.CreateNilExpression()
	}

	if ev.Type() != mir.ListExpr {
		return nil, fmt.Errorf("car parameter must be a list, instead got %s", ev.Type())
	}

	exprs := ev.(*mir.ListExpression).Expressions
	if len(exprs) == 0 {
		return mir.CreateNilExpression()
	}

	return exprs[0], nil
}

func __push(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, errors.New("Wrong number of args '2' passed to push")
	}

	var exprs []mir.Expression

	ev, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	exprs = append(exprs, ev)

	evn, err := evaluate(params[1], session)
	if err != nil {
		return nil, err
	}

	if evn.Type() != mir.ListExpr {
		return nil, fmt.Errorf("push second parameter must be a list, instead got %s", evn.Type())
	}

	exprs = append(exprs, evn.(*mir.ListExpression).Expressions...)
	return mir.CreateListExpression(exprs...)
}

// (cons x '(a b)) => (x a b)
func __cons(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, errors.New("Wrong number of args '2' passed to cons")
	}

	head, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	tail, err := evaluate(params[1], session)
	if err != nil {
		return nil, err
	}

	exprs := []mir.Expression{head}
	switch tail.Type() {
	case mir.ListExpr:
		exprs = append(exprs, tail.(*mir.ListExpression).Expressions...)
	case mir.NilExpr:
	default:
		return nil, fmt.Errorf("cons second parameter must be a list, instead got %s", tail.Type())
	}

	return mir.CreateListExpression(exprs...)
}

// (list 1 2 3) => (1 2 3)
func __list(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	values := make([]mir.Expression, len(params))
	for i, param := range params {
		value, err := evaluate(param, session)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	return mir.CreateListExpression(values...)
}

// listItems evaluates param as a list; Nil counts as the empty list.
func listItems(name string, param mir.Expression, session *mir.Session) ([]mir.Expression, error) {
	value, err := evaluate(param, session)
	if err != nil {
		return nil, err
	}
	switch value.Type() {
	case mir.ListExpr:
		return value.(*mir.ListExpression).Expressions, nil
	case mir.NilExpr:
		return nil, nil
	}
	return nil, fmt.Errorf("%s: expected a list, got %s", name, value.Type())
}

// (map '(1 2) fn) => list of (fn item)
func __map(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, errors.New("Wrong number of args '2' passed to map")
	}

	items, err := listItems("map", params[0], session)
	if err != nil {
		return nil, err
	}

	fn, err := evalCallable("map", params[1], session)
	if err != nil {
		return nil, err
	}

	results := make([]mir.Expression, 0, len(items))
	for _, item := range items {
		r, err := applyCallable(fn, []mir.Expression{item}, session)
		if err != nil {
			return nil, fmt.Errorf("map function returned error: %s", err)
		}
		results = append(results, r)
	}

	return mir.CreateListExpression(results...)
}

// (filter '(1 2 3) fn) => the items for which (fn item) is truthy
func __filter(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("filter: expected a list and a function, got %d parameters", len(params))
	}

	items, err := listItems("filter", params[0], session)
	if err != nil {
		return nil, err
	}

	fn, err := evalCallable("filter", params[1], session)
	if err != nil {
		return nil, err
	}

	kept := []mir.Expression{}
	for _, item := range items {
		r, err := applyCallable(fn, []mir.Expression{item}, session)
		if err != nil {
			return nil, fmt.Errorf("filter function returned error: %s", err)
		}
		if isTruthy(r) {
			kept = append(kept, item)
		}
	}

	return mir.CreateListExpression(kept...)
}

// (reduce '(1 2 3) fn init) => (fn (fn (fn init 1) 2) 3)
func __reduce(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 3 {
		return nil, fmt.Errorf("reduce: expected a list, a function and an initial value, got %d parameters", len(params))
	}

	items, err := listItems("reduce", params[0], session)
	if err != nil {
		return nil, err
	}

	fn, err := evalCallable("reduce", params[1], session)
	if err != nil {
		return nil, err
	}

	acc, err := evaluate(params[2], session)
	if err != nil {
		return nil, err
	}

	for _, item := range items {
		acc, err = applyCallable(fn, []mir.Expression{acc, item}, session)
		if err != nil {
			return nil, fmt.Errorf("reduce function returned error: %s", err)
		}
	}

	return acc, nil
}

// (len x): characters in a string, items in a list, keys in a map; Nil is 0.
func __len(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("len: expected 1 parameter, got %d", len(params))
	}

	value, err := evaluate(params[0], session)
	if err != nil {
		return nil, err
	}

	var n int
	switch v := value.(type) {
	case *mir.StringExpression:
		n = utf8.RuneCountInString(v.Val)
	case *mir.ListExpression:
		n = len(v.Expressions)
	case *mir.MapExpression:
		n = len(v.Values)
	case *mir.NilExpression:
		n = 0
	default:
		return nil, fmt.Errorf("len: expected a string, list or map, got %s", value.Type())
	}

	return mir.CreateNumberExpression(int64(n), 1)
}
