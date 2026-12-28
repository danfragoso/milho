package interpreter

import (
	"fmt"

	"github.com/danfragoso/milho/mir"
	"github.com/danfragoso/milho/parser"
	"github.com/danfragoso/milho/tokenizer"
)

func CreateSession(node *parser.Node) (*mir.Session, error) {
	sess := mir.NewSession(node)
	tokens, err := tokenizer.Tokenize(builtinInjector + functionInjector)
	if err != nil {
		return nil, fmt.Errorf("prelude: %s", err)
	}
	nodes, err := parser.Parse(tokens)
	if err != nil {
		return nil, fmt.Errorf("prelude: %s", err)
	}

	if _, err := RunFromSession(nodes, sess); err != nil {
		return nil, fmt.Errorf("prelude: %s", err)
	}
	return sess, nil
}

func updateSession(session *mir.Session, node *parser.Node) error {
	session.SyntaxTree = node

	return nil
}
