package mir

import (
	"fmt"
	"sort"

	"github.com/danfragoso/milho/parser"
)

// Env is a lexical scope: the parameters and local definitions of one
// function call or let. Lookups walk the parent chain and then fall back to
// the session globals. Every call gets a fresh Env, so recursion and
// concurrent calls never share their locals, and a function created inside
// another one keeps (closes over) the Env it was created in.
type Env struct {
	vars   map[string]Expression
	parent *Env
}

func NewEnv(parent *Env) *Env {
	return &Env{vars: map[string]Expression{}, parent: parent}
}

func (e *Env) Lookup(identifier string) (Expression, bool) {
	for env := e; env != nil; env = env.parent {
		if value, ok := env.vars[identifier]; ok {
			return value, true
		}
	}
	return nil, false
}

func (e *Env) Set(identifier string, value Expression) {
	e.vars[identifier] = value
}

type Session struct {
	ExprTree   Expression
	SyntaxTree *parser.Node

	CallStack *CallStack

	// Env is the current local scope, nil at the top level.
	Env *Env

	// root holds the globals; it is nil for the root session itself.
	root    *Session
	globals map[string]Expression

	// imported tracks modules already run in this session, by absolute path.
	imported map[string]bool
	// ModuleDirs is the stack of directories of the modules being imported,
	// used to resolve imports relative to the importing file.
	ModuleDirs []string
}

func NewSession(syntaxTree *parser.Node) *Session {
	return &Session{
		SyntaxTree: syntaxTree,
		CallStack:  &CallStack{},
		globals:    map[string]Expression{},
		imported:   map[string]bool{},
	}
}

// Root returns the session that owns the globals.
func (s *Session) Root() *Session {
	if s.root != nil {
		return s.root
	}
	return s
}

// WithEnv returns a view of this session that evaluates in env. Globals,
// the call stack and imports stay shared with the root session.
func (s *Session) WithEnv(env *Env) *Session {
	root := s.Root()
	return &Session{
		ExprTree:   root.ExprTree,
		SyntaxTree: root.SyntaxTree,
		CallStack:  root.CallStack,
		Env:        env,
		root:       root,
	}
}

type CallStack struct {
	expressions [][]Expression
}

func (s *CallStack) IsEmpty() bool {
	return len(s.expressions) == 0
}

func (s *CallStack) Push(params []Expression) {
	s.expressions = append(s.expressions, params)
}

func (s *CallStack) Pop() {
	if s.IsEmpty() {
		return
	} else {
		index := len(s.expressions) - 1
		s.expressions = s.expressions[:index]
	}
}

func spaceMul(space string, mul int) string {
	fullSpace := space
	for i := 0; i < mul; i++ {
		fullSpace += space
	}

	return fullSpace
}

func callString(call []Expression) string {
	callStr := ""
	for i, expr := range call {
		callStr += expr.Value()
		if len(call) != i+1 {
			callStr += " "
		}
	}

	return callStr
}

func (s *CallStack) ToString(e error) string {
	callStack := "\n"
	if len(s.expressions) == 0 {
		return e.Error()
	}

	for step, call := range s.expressions {
		callStack += fmt.Sprintf("|%s (%s ", spaceMul("  ", step), callString(call))

		if len(s.expressions) == (step + 1) {
			callStack += fmt.Sprintf("\n|%s    Error@%s[%s]%s", spaceMul("  ", step), call[0].Value(), e.Error(), spaceMul(")", step))
		}

		callStack += "\n"
	}

	return callStack + "\n"
}

// FindObject resolves an identifier: built-ins, then the local scopes from
// the innermost out, then the globals.
func (s *Session) FindObject(identifier string) (Expression, error) {
	builtIn := BuiltIns[identifier]
	if builtIn != nil {
		return builtIn, nil
	}

	if s.Env != nil {
		if value, ok := s.Env.Lookup(identifier); ok {
			return value, nil
		}
	}

	if value, ok := s.Root().globals[identifier]; ok {
		return value, nil
	}

	return nil, fmt.Errorf("Symbol %s couldn't be resolved", identifier)
}

// AddObject defines identifier in the current scope: the innermost local
// scope inside a function or let, the globals at the top level.
func (s *Session) AddObject(identifier string, expr Expression) error {
	if s.Env != nil {
		s.Env.Set(identifier, expr)
		return nil
	}

	s.Root().globals[identifier] = expr
	return nil
}

// AddGlobal always defines identifier as a global.
func (s *Session) AddGlobal(identifier string, expr Expression) {
	s.Root().globals[identifier] = expr
}

// GlobalNames lists the defined globals, sorted.
func (s *Session) GlobalNames() []string {
	globals := s.Root().globals
	names := make([]string, 0, len(globals))
	for name := range globals {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// MarkImported records a module path and reports whether it was new.
func (s *Session) MarkImported(path string) bool {
	root := s.Root()
	if root.imported[path] {
		return false
	}
	root.imported[path] = true
	return true
}

// Clone copies the globals into a new root session with its own call
// stack. Values themselves are shared, so a map mutated with map-set is
// visible to both.
func (s *Session) Clone() *Session {
	root := s.Root()
	globals := make(map[string]Expression, len(root.globals))
	for name, value := range root.globals {
		globals[name] = value
	}
	imported := make(map[string]bool, len(root.imported))
	for path := range root.imported {
		imported[path] = true
	}

	return &Session{
		ExprTree:   root.ExprTree,
		SyntaxTree: root.SyntaxTree,
		CallStack:  &CallStack{},
		globals:    globals,
		imported:   imported,
	}
}
