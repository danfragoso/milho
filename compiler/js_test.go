package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danfragoso/milho/mir"
	"github.com/danfragoso/milho/parser"
	"github.com/danfragoso/milho/tokenizer"
)

func transpileForTest(t *testing.T, src string) string {
	t.Helper()
	tokens, err := tokenizer.Tokenize(src)
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	ast, err := parser.Parse(tokens)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	exprs := make([]mir.Expression, 0, len(ast))
	for _, node := range ast {
		expr, err := mir.GenerateMIR(node)
		if err != nil {
			t.Fatalf("mir: %v", err)
		}
		exprs = append(exprs, expr)
	}
	out, err := TranspileProgram(exprs)
	if err != nil {
		t.Fatalf("transpile: %v", err)
	}
	return out
}

func runNode(t *testing.T, js string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.js")
	if err := os.WriteFile(path, []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).CombinedOutput()
	if err != nil {
		t.Fatalf("node failed: %v\n%s", err, out)
	}
	return string(out)
}

func TestTranspileCoreFeatures(t *testing.T) {
	src := `
(defn adder (n) (fn (x) (+ x n)))
(println (str "closure: " ((adder 5) 1)))
(println (let (x 2 y (+ x 3)) (* x y)))
(println (str "frac: " (/ 1 3) " " (+ (/ 1 3) (/ 2 3))))
(println (str "list: " (map '(1 2 3) (fn (n) (* n n)))))
(println (str "filter: " (filter '(1 2 3 4) (fn (n) (= (rem n 2) 0)))))
(println (str "reduce: " (reduce '(1 2 3) (fn (a b) (+ a b)) 0)))
(def m (map-create (name "Me") (year 2008)))
(println (str "map: " (map-get m 'name) " " (map-get m 'year)))
(defn multi ((x) x) ((x y) (+ x y)) ((x +rest) (str x ":" (join +rest ","))))
(println (str "multi: " (multi 4) " " (multi 4 5) " " (multi "a" "b" "c")))
(println (str "types: " (type "x") " " (type 'x) " " (type '(1 2)) " " (type m) " " (type Nil)))
(println (str "match: " (match 2 (1 "one") (2 "two") (_ "other"))))
(println (str "eq: " (= (/ 1 3) (/ 2 6)) " " (= '(1 2) (list 1 2)) " " (= Nil '())))
`
	want := strings.Join([]string{
		"closure: 6",
		"10",
		"frac: 1/3 1",
		"list: (1 4 9)",
		"filter: (2 4)",
		"reduce: 6",
		"map: Me 2008",
		"multi: 4 9 a:b,c",
		"types: String Symbol List Map Nil",
		"match: two",
		"eq: True True True",
		"",
	}, "\n")
	got := runNode(t, transpileForTest(t, src))
	if got != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", got, want)
	}
}

func TestTranspileRecursionAndShadowing(t *testing.T) {
	src := `
(defn fat (n) (if (= n 0) 1 (* n (fat (- n 1)))))
(println (fat 10))
(defn println (x y z) (print x))
(println "Hello" "World" "!")
`
	got := runNode(t, transpileForTest(t, src))
	want := "3628800\nHello"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
