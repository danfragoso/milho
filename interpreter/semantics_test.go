package interpreter

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/danfragoso/milho/parser"
	"github.com/danfragoso/milho/tokenizer"
)

// eval runs src and returns the literal of its last value, or the error.
func eval(src string) (string, error) {
	tokens, err := tokenizer.Tokenize(src)
	if err != nil {
		return "", err
	}
	ast, err := parser.Parse(tokens)
	if err != nil {
		return "", err
	}
	values, err := Run(ast)
	if err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "", nil
	}
	return values[len(values)-1].Value(), nil
}

// Each case pins down one behavior that used to be wrong or undefined.
func TestSemantics(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		// Scopes
		{"recursion keeps the caller's parameters", `(defn f (n) (if (= n 0) 0 (+ (f (- n 1)) n))) (f 4)`, "10"},
		{"def inside a function is local", `(defn g () (do (def secret 1) secret)) (g)`, "1"},
		{"closures capture their own values", `(defn adder (n) (fn (x) (+ x n))) (def a5 (adder 5)) (def a10 (adder 10)) (list (a5 1) (a10 1))`, "(6 11)"},
		{"calling a function held in a parameter", `(defn apply1 (f x) (f x)) (apply1 (fn (y) (* y 2)) 21)`, "42"},
		{"calling a function held in let", `(let (sq (fn (x) (* x x))) (sq 5))`, "25"},
		{"calling a fn literal directly", `((fn (x) (+ x 1)) 1)`, "2"},
		{"let binds in order", `(let (x 2 y (+ x 3)) (* x y))`, "10"},
		{"let shadows", `(let (x 1) (let (x 2) x))`, "2"},
		{"top-level do defines globals", `(do (def q 3)) q`, "3"},
		{"mutual recursion", `(defn ev? (n) (if (= n 0) True (od? (- n 1)))) (defn od? (n) (if (= n 0) False (ev? (- n 1)))) (ev? 10)`, "True"},

		// Functions
		{"variadic rest", `(def v (fn (a +rest) rest)) (list (v 1 2 3) (v 1))`, "((2 3) ())"},
		{"variadic also bound as +rest", `(def v (fn (+rest) +rest)) (v 1 2)`, "(1 2)"},
		{"multi-arity defn", `(defn m ((a) 1) ((a b) 2) ((a b +more) more)) (list (m 0) (m 0 0) (m 0 0 7 8))`, "(1 2 (7 8))"},

		// Strings
		{"escapes are read once", `"a\nb\t\"q\"\\"`, `"a\nb\t\"q\"\\"`},
		{"string ending in a backslash", `(len "a\\")`, "2"},
		{"string functions don't unescape data", `(len (str (substring "a\\nb" 1 3)))`, "2"},
		{"semicolon in a string", `(split "a=1; b=2" "; ")`, `("a=1" "b=2")`},
		{"split keeps quotes in data", `(car (split "\"a\",b" ","))`, `"\"a\""`},
		{"len counts characters", `(list (len "Olá") (index-of "Olá mundo" "mundo") (substring "Olá mundo" 4))`, `(3 4 "mundo")`},

		// Numbers
		{"division is exact", `(/ 1 3)`, "1/3"},
		{"fractions add up", `(+ 1/3 2/3)`, "1"},
		{"fraction literals are reduced", `-2/4`, "-1/2"},
		{"quot and rem", `(list (quot 7 2) (rem 7 2))`, "(3 1)"},
		{"comparisons chain and see fractions", `(list (< 1 2 3) (< 1/3 1/2) (>= 2 2 1) (< "a" "b"))`, "(True True True True)"},

		// Truthiness: only False and Nil are false
		{"truthiness", `(list (if 0 1 2) (if "" 1 2) (if Nil 1 2) (if False 1 2) (! Nil))`, "(1 1 2 2 True)"},

		// Lists
		{"list builds a list", `(list 1 "two" (+ 1 2))`, `(1 "two" 3)`},
		{"car of a one-item list", `(car (list 1))`, "1"},
		{"car and cdr of Nil", `(list (car Nil) (cdr Nil))`, "(Nil Nil)"},
		{"cons evaluates", `(cons 1 '(2 3))`, "(1 2 3)"},
		{"map passes list items unevaluated", `(map '((1 2) (3 4)) car)`, "(1 3)"},
		{"filter", `(filter '(1 2 3 4) (fn (x) (< 2 x)))`, "(3 4)"},
		{"reduce", `(reduce '(1 2 3) + 0)`, "6"},
		{"range takes variables", `(def n 3) (range 1 n)`, "(1 2 3)"},

		// Maps and JSON
		{"map-get with a string key", `(map-get (map-from-json "{\"a\":\"x\"}") "a")`, `"x"`},
		{"missing key is Nil", `(map-get (map-from-json "{}") "a")`, "Nil"},
		{"JSON numbers are exact, null is Nil", `(def m (map-from-json "{\"a\":1.5,\"b\":null}")) (list (map-get m "a") (map-get m "b"))`, "(3/2 Nil)"},

		{"maps print sorted, so = is stable", `(= (map-from-json "{\"b\":1,\"a\":2,\"c\":3}") (map-from-json "{\"c\":3,\"a\":2,\"b\":1}"))`, "True"},
		{"empty list is Nil and false", `(list (= (filter '(1) (fn (x) False)) Nil) (if (list) 1 2) (= '() Nil))`, "(True 2 True)"},

		// Prelude
		{"Bool?", `(Bool? True)`, "True"},
	}

	for _, c := range cases {
		got, err := eval(c.src)
		if err != nil {
			t.Errorf("%s: %s\n  error: %s", c.name, c.src, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: %s\n  got  %s\n  want %s", c.name, c.src, got, c.want)
		}
	}
}

// Each case must fail with an error (not a panic, not a silent value).
func TestSemanticsErrors(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		message string
	}{
		{"unknown symbol", `(println undefined-thing)`, "couldn't be resolved"},
		{"def does not leak", `(defn g () (do (def secret 1) secret)) (g) secret`, "couldn't be resolved"},
		{"calling a number", `(1 2)`, "not a function"},
		{"arithmetic type error", `(- "a" 1)`, "expected a number"},
		{"division by zero", `(/ 1 0)`, "Divide by zero"},
		{"overflow", `(* 9223372036854775807 2)`, "does not fit"},
		{"wrong arity", `(defn h (a b) a) (h 1)`, "Wrong number of args"},
		{"unterminated string", `(println "abc)`, "unterminated string"},
		{"comparing a string with a number", `(< "a" 1)`, "can't compare"},
	}

	for _, c := range cases {
		_, err := eval(c.src)
		if err == nil {
			t.Errorf("%s: %s: expected an error", c.name, c.src)
			continue
		}
		if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: %s: error %q does not mention %q", c.name, c.src, err, c.message)
		}
	}
}

// Handlers running at the same time must not see each other's locals.
// Run with -race: it also proves the evaluator shares no mutable state
// between calls.
func TestConcurrentHandlers(t *testing.T) {
	previous := SerializeHTTPHandlers
	SerializeHTTPHandlers = false
	defer func() { SerializeHTTPHandlers = previous }()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	src := fmt.Sprintf(`
(defn fib (n) (if (< n 2) n (+ (fib (- n 1)) (fib (- n 2)))))
(defn make-greeter (greeting) (fn (name) (str greeting " " name)))
(def server (http-server-create %d "127.0.0.1"))
(http-server-route server "GET" "/fib"
  (fn (req res)
    (do
      (def n (to-number (map-get (http-request-query req) "n")))
      (def greet (make-greeter (str "fib" n)))
      (http-response-body res (str (greet "=") " " (fib n))))))
(http-server-start-async server)
server`, port)
	if _, err := eval(src); err != nil {
		t.Fatal(err)
	}

	fib := func(n int) int {
		a, b := 0, 1
		for i := 0; i < n; i++ {
			a, b = b, a+b
		}
		return a
	}

	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for i := 0; i < 200; i++ {
		n := i % 15
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/fib?n=%d", port, n))
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			want := fmt.Sprintf("fib%d = %d", n, fib(n))
			if string(body) != want {
				errs <- fmt.Errorf("n=%d: got %q, want %q", n, body, want)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestRequestBodyLimit(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	src := fmt.Sprintf(`
(def server (http-server-create %d "127.0.0.1"))
(http-server-route server "POST" "/" (fn (req res) (http-response-body res (str (len (http-request-body req))))))
(http-server-start-async server)
server`, port)
	if _, err := eval(src); err != nil {
		t.Fatal(err)
	}

	post := func(size int64) (int, string) {
		resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/", port), "text/plain", strings.NewReader(strings.Repeat("x", int(size))))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	if code, body := post(1000); code != 200 || body != "1000" {
		t.Errorf("small body: got %d %q", code, body)
	}
	if code, _ := post(httpMaxRequestBody + 1); code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: got %d, want 413", code)
	}
}
