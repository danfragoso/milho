package interpreter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/danfragoso/milho/mir"
	"github.com/danfragoso/milho/parser"
	"github.com/danfragoso/milho/tokenizer"
)

func milhoPath() string {
	envPath := os.Getenv("MILHO_STD_PATH")
	if envPath != "" {
		return envPath
	}

	// Default to ~/.milho/core/ (cross-platform, user-writable)
	homeDir, err := os.UserHomeDir()
	if err != nil {
		fmt.Printf("Warning: could not determine home directory, using ./core/\n")
		return "./core/"
	}

	defaultPath := homeDir + "/.milho/core/"
	return defaultPath
}

// (exit) exits with code 0, (exit n) with code n.
func __exit(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	code := int64(0)
	if len(params) > 1 {
		return nil, fmt.Errorf("exit: expected at most 1 parameter, got %d", len(params))
	}
	if len(params) == 1 {
		value, err := evaluate(params[0], session)
		if err != nil {
			return nil, err
		}
		n, ok := value.(*mir.NumberExpression)
		if !ok || n.Denominator != 1 {
			return nil, fmt.Errorf("exit: the code must be a whole number, got %s", value.Value())
		}
		code = n.Numerator
	}

	os.Exit(int(code))
	return mir.CreateNilExpression()
}

// resolveImport finds a module file. A string path is tried as written
// (relative to the working directory), then relative to the importing
// module's directory, then by file name in MILHO_STD_PATH. A symbol names a
// module in MILHO_STD_PATH.
func resolveImport(path mir.Expression, session *mir.Session) (string, error) {
	var candidates []string
	switch path.Type() {
	case mir.StringExpr:
		pathStr := path.(*mir.StringExpression).Val
		candidates = append(candidates, pathStr)
		if !filepath.IsAbs(pathStr) {
			root := session.Root()
			if n := len(root.ModuleDirs); n > 0 {
				candidates = append(candidates, filepath.Join(root.ModuleDirs[n-1], pathStr))
			}
			candidates = append(candidates, filepath.Join(milhoPath(), filepath.Base(pathStr)))
		}
	case mir.SymbolExpr:
		candidates = append(candidates, filepath.Join(milhoPath(), path.Value()+".milho"))
	default:
		return "", fmt.Errorf("first param to import must be either a symbol or a string got: %s", path.Value())
	}

	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			abs, err := filepath.Abs(candidate)
			if err != nil {
				return "", err
			}
			return abs, nil
		}
	}
	return "", fmt.Errorf("module not found, tried %s", strings.Join(candidates, ", "))
}

// __import runs a module in the global scope, once per session: importing
// the same file again (directly or through another module) does nothing.
func __import(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) == 0 {
		return nil, fmt.Errorf("expected at least 1 parameter, got %d, parameters must be the path to a .milho file or a symbol for a relative module or installed at MILHO_STD_PATH", len(params))
	}

	pathStr, err := resolveImport(params[0], session)
	if err != nil {
		return nil, fmt.Errorf("failed to import module %s: %s", params[0].Value(), err)
	}

	root := session.Root()
	if !root.MarkImported(pathStr) {
		return mir.CreateNilExpression()
	}

	src, err := os.ReadFile(pathStr)
	if err != nil {
		return nil, fmt.Errorf("failed to import module %s: %s", params[0].Value(), err)
	}

	tokens, err := tokenizer.Tokenize(string(src))
	if err != nil {
		return nil, fmt.Errorf("tokenization failed for module %s: %s", params[0].Value(), err)
	}

	nodes, err := parser.Parse(tokens)
	if err != nil {
		return nil, fmt.Errorf("parsing failed for module %s: %s", params[0].Value(), err)
	}

	root.ModuleDirs = append(root.ModuleDirs, filepath.Dir(pathStr))
	_, err = RunFromSession(nodes, root)
	root.ModuleDirs = root.ModuleDirs[:len(root.ModuleDirs)-1]
	if err != nil {
		return nil, fmt.Errorf("session error for module %s: %s", params[0].Value(), err)
	}

	return mir.CreateNilExpression()
}

func __read(params []mir.Expression, session *mir.Session) (mir.Expression, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("expected 1 parameter, got %d", len(params))
	}

	expr, err := evaluate(params[0], session)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate parameter: %s", err)
	}

	if expr.Type() != mir.StringExpr {
		return nil, fmt.Errorf("parameter must be of type string, got: %s", expr.Value())
	}

	pathStr := expr.(*mir.StringExpression).Val
	src, err := os.ReadFile(pathStr)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %s", pathStr, err)
	}

	return mir.CreateStringExpression(string(src))
}
